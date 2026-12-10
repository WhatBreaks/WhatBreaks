//! Present compatibility claims and their possible topology impact for a version upgrade.

use std::fmt::{self, Display, Formatter};

use crate::{
    CompatibilityAssessmentReason, FindingStatus, ImpactAnswer, VersionCompatibilityAssessment,
    VersionTransition,
};

/// Severity supported by the matched upgrade evidence and observed topology.
#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub enum UpgradeRiskSeverity {
    /// The evidence or topology cannot support a rating.
    Unknown,
    /// Verified non-breaking findings only.
    Low,
    /// A verified breaking finding with direct dependents.
    Medium,
    /// A verified breaking finding with indirect dependents.
    High,
}

/// A human-readable report over one transition and its core-engine results.
///
/// Pass the assessment from [`crate::analyze_version_compatibility`] and the
/// optional result of [`crate::candidate_dependency_impact`] for that assessment.
/// The report keeps source claims and inferred topology paths separate.
///
/// ```
/// use wb_core_engine::{
///     analyze_version_compatibility, DottedNumericOrdering, UpgradeRiskReport,
///     VersionRef, VersionTransition,
/// };
///
/// let transition = VersionTransition::new(
///     "postgresql", VersionRef::unknown("dotted"), VersionRef::known("dotted", "17.0"),
/// );
/// let assessment = analyze_version_compatibility(&transition, &[], &DottedNumericOrdering);
/// let report = UpgradeRiskReport::new(&transition, &assessment, None);
/// assert!(report.to_string().contains("Confirm both versions"));
/// ```
#[derive(Debug)]
pub struct UpgradeRiskReport<'a> {
    transition: &'a VersionTransition,
    assessment: &'a VersionCompatibilityAssessment<'a>,
    impact: Option<&'a ImpactAnswer>,
}

impl<'a> UpgradeRiskReport<'a> {
    /// Compose the report from outputs for the same version transition.
    pub fn new(
        transition: &'a VersionTransition,
        assessment: &'a VersionCompatibilityAssessment<'a>,
        impact: Option<&'a ImpactAnswer>,
    ) -> Self {
        Self {
            transition,
            assessment,
            impact,
        }
    }

    /// Rate the matching evidence, limited to the observed graph and traversal depth.
    /// Criticality is unavailable here, so this rubric never produces a critical rating.
    pub fn severity(&self) -> UpgradeRiskSeverity {
        if self.assessment.status != FindingStatus::Verified {
            return UpgradeRiskSeverity::Unknown;
        }
        if self.assessment.breaking_claims.is_empty() {
            return UpgradeRiskSeverity::Low;
        }
        match self.impact.filter(|impact| impact.is_complete()) {
            Some(impact) if impact.summary.indirect_count > 0 => UpgradeRiskSeverity::High,
            Some(impact) if impact.summary.direct_count > 0 => UpgradeRiskSeverity::Medium,
            _ => UpgradeRiskSeverity::Unknown,
        }
    }
}

impl Display for UpgradeRiskReport<'_> {
    fn fmt(&self, f: &mut Formatter<'_>) -> fmt::Result {
        let transition = self.transition;
        let assessment = self.assessment;
        writeln!(
            f,
            "Upgrade risk report for {}",
            transition.component.escape_debug()
        )?;
        for (heading, version) in [
            ("Current", &transition.current),
            ("Target", &transition.target),
        ] {
            if version.is_unknown() {
                writeln!(f, "{heading} version: unknown")?;
            } else {
                writeln!(
                    f,
                    "{heading} version: {} ({})",
                    version.raw.escape_debug(),
                    version.knowledge.as_str(),
                )?;
            }
        }
        writeln!(f, "Compatibility confidence: {}", assessment.status)?;
        writeln!(
            f,
            "Severity: unknown (the evidence has no severity rating)."
        )?;

        if let Some(reason) = assessment.reason {
            use CompatibilityAssessmentReason::*;
            let guidance = match reason {
                UnknownVersion => "Confirm both versions before assessing compatibility.",
                IncomparableVersions => "Confirm version schemes and comparable version values.",
                NotAnUpgrade => {
                    "Check the transition. The target must be newer than the current version."
                }
                NoApplicableEvidence => {
                    "Review release notes for the full transition and validate in staging."
                }
            };
            writeln!(f, "{guidance}")?;
        } else if assessment.status == FindingStatus::Conflicting {
            writeln!(
                f,
                "Compare the conflicting sources and validate the behavior in staging."
            )?;
        }

        for (claims, validation) in [
            (
                &assessment.breaking_claims,
                "Check where the behavior is used and test it before upgrading.",
            ),
            (
                &assessment.non_breaking_claims,
                "Confirm this documented behavior for the planned versions.",
            ),
        ] {
            for claim in claims {
                writeln!(
                    f,
                    "{} [{}]: {}",
                    claim.effect.as_str(),
                    claim.id.as_str().escape_debug(),
                    claim.claim.escape_debug()
                )?;
                let source = &claim.source;
                writeln!(
                    f,
                    "  Source: {} ({}) – {}",
                    source.title.escape_debug(),
                    source.authority.as_str(),
                    source.url.escape_debug()
                )?;
                writeln!(f, "  Validation: {validation}")?;
            }
        }

        if assessment.breaking_claims.is_empty() {
            return writeln!(
                f,
                "No applicable breaking claim. Overall upgrade safety remains uncertain."
            );
        }
        let Some(impact) = self.impact else {
            return writeln!(
                f,
                "Dependency impact is unavailable. Gather topology evidence before upgrading."
            );
        };
        writeln!(
            f,
            "Possible dependents of {}",
            impact.target.to_string().escape_debug()
        )?;
        for resource in &impact.impacted_resources {
            writeln!(
                f,
                "- {} ({} hops)",
                resource.resource.to_string().escape_debug(),
                resource.depth
            )?;
        }
        for path in &impact.paths {
            let names: Vec<_> = path.resources.iter().map(ToString::to_string).collect();
            writeln!(f, "  Path: {}", names.join(" -> ").escape_debug())?;
        }
        for reason in &impact.completeness.reasons {
            writeln!(f, "  Topology gap: {}", reason.escape_debug())?;
        }
        writeln!(f, "Validate which dependents use the affected behavior before treating a path as an impact.")
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{
        analyze_version_compatibility, candidate_dependency_impact, AnalysisCompleteness,
        ClaimEffect, DottedNumericOrdering, Graph, KnowledgeEvidence, KnowledgeEvidenceId,
        ProvenanceStore, Provider, Relationship, RelationshipKind, ResourceIdentity, ResourceKind,
        SourceAuthority, SourceRef, VersionRange, VersionRef,
    };
    use std::num::NonZeroUsize;

    fn claim(id: &str, effect: ClaimEffect) -> KnowledgeEvidence {
        KnowledgeEvidence {
            id: KnowledgeEvidenceId::new(id),
            component: "example".into(),
            applies_from: VersionRange::unbounded("semver"),
            applies_to: VersionRange::unbounded("semver"),
            effect,
            claim: format!("Behavior from {id}"),
            source: SourceRef {
                url: format!("https://example.test/{id}"),
                title: format!("Release note {id}"),
                reviewed_on: "2026-11-29".into(),
                content_hash: id.into(),
                authority: SourceAuthority::Official,
            },
        }
    }

    fn resource(name: &str) -> ResourceIdentity {
        ResourceIdentity::new(
            Provider::new("fixture"),
            ResourceKind::new("workload"),
            name,
        )
    }

    fn render(records: &[KnowledgeEvidence], graph: Option<&Graph>) -> String {
        let transition = VersionTransition::new(
            "example",
            VersionRef::known("semver", "1.0"),
            VersionRef::known("semver", "2.0"),
        );
        let assessment =
            analyze_version_compatibility(&transition, records, &DottedNumericOrdering);
        let impact = graph.and_then(|graph| {
            candidate_dependency_impact(
                &assessment,
                &resource("upgraded"),
                NonZeroUsize::new(2).unwrap(),
                graph,
                &ProvenanceStore::new(),
                &[],
            )
        });
        UpgradeRiskReport::new(&transition, &assessment, impact.as_ref()).to_string()
    }

    #[test]
    fn scores_only_verified_findings_and_adequate_topology() {
        use UpgradeRiskSeverity::*;

        let transition = VersionTransition::new(
            "example",
            VersionRef::known("semver", "1.0"),
            VersionRef::known("semver", "2.0"),
        );
        let records = [claim("breaking", ClaimEffect::Breaking)];
        let assessment =
            analyze_version_compatibility(&transition, &records, &DottedNumericOrdering);
        let mut graph = Graph::new();
        let target = resource("upgraded");
        let direct = resource("api");
        let indirect = resource("web");
        for node in [&target, &direct, &indirect] {
            graph.add_observed_resource(node.clone());
        }
        for (source, destination) in [(&direct, &target), (&indirect, &direct)] {
            graph.add_relationship(Relationship::new(
                source.clone(),
                destination.clone(),
                RelationshipKind::DEPENDS_ON,
            ));
        }
        let impact_at = |depth| {
            candidate_dependency_impact(
                &assessment,
                &target,
                NonZeroUsize::new(depth).unwrap(),
                &graph,
                &ProvenanceStore::new(),
                &[],
            )
            .unwrap()
        };
        let direct_impact = impact_at(1);
        let mut indirect_impact = impact_at(2);
        assert_eq!(
            UpgradeRiskReport::new(&transition, &assessment, Some(&direct_impact)).severity(),
            Medium,
        );
        assert_eq!(
            UpgradeRiskReport::new(&transition, &assessment, Some(&indirect_impact)).severity(),
            High,
        );
        indirect_impact.completeness =
            AnalysisCompleteness::partial(vec!["missing observation".into()]);
        assert_eq!(
            UpgradeRiskReport::new(&transition, &assessment, Some(&indirect_impact)).severity(),
            Unknown,
        );
        assert_eq!(
            UpgradeRiskReport::new(&transition, &assessment, None).severity(),
            Unknown,
        );

        let non_breaking = [claim("non-breaking", ClaimEffect::NonBreaking)];
        let conflicting = [records[0].clone(), non_breaking[0].clone()];
        for (records, severity) in [
            (&non_breaking[..], Low),
            (&conflicting[..], Unknown),
            (&[][..], Unknown),
        ] {
            let assessment =
                analyze_version_compatibility(&transition, records, &DottedNumericOrdering);
            assert_eq!(
                UpgradeRiskReport::new(&transition, &assessment, None).severity(),
                severity,
            );
        }
        let inferred = VersionTransition::new(
            "example",
            VersionRef::inferred("semver", "1.0"),
            VersionRef::known("semver", "2.0"),
        );
        let assessment = analyze_version_compatibility(&inferred, &records, &DottedNumericOrdering);
        assert_eq!(
            UpgradeRiskReport::new(&inferred, &assessment, Some(&direct_impact)).severity(),
            Unknown,
        );
    }

    #[test]
    fn reports_conflicting_claims_and_paths_in_stable_order() {
        let mut records = [
            claim("z", ClaimEffect::Breaking),
            claim("a", ClaimEffect::Breaking),
            claim("b", ClaimEffect::NonBreaking),
        ];
        let mut graph = Graph::new();
        graph.add_relationship(Relationship::new(
            resource("web"),
            resource("api"),
            RelationshipKind::CALLS,
        ));
        graph.add_relationship(Relationship::new(
            resource("api"),
            resource("upgraded"),
            RelationshipKind::CALLS,
        ));

        let report = render(&records, Some(&graph));
        records.reverse();
        assert_eq!(report, render(&records, Some(&graph)));
        assert!(report.contains("Current version: 1.0 (KNOWN)"));
        assert!(report.contains("Target version: 2.0 (KNOWN)"));
        assert!(report.contains("Compatibility confidence: CONFLICTING"));
        assert!(report.contains("Severity: unknown"));
        assert!(report.contains("https://example.test/a"));
        assert!(report.find("Behavior from a").unwrap() < report.find("Behavior from z").unwrap());
        assert!(report.contains("fixture:workload:web (2 hops)"));
        assert!(report
            .contains("fixture:workload:web -> fixture:workload:api -> fixture:workload:upgraded"));
        assert!(report.contains("Compare the conflicting sources"));
    }

    #[test]
    fn separates_absent_claims_from_unavailable_or_incomplete_topology() {
        let no_claims = render(&[], Some(&Graph::new()));
        assert!(no_claims.contains("Compatibility confidence: UNKNOWN"));
        assert!(no_claims.contains("Overall upgrade safety remains uncertain"));

        let records = [claim("a", ClaimEffect::Breaking)];
        let unavailable = render(&records, None);
        assert!(unavailable.contains("Dependency impact is unavailable"));

        let partial = render(&records, Some(&Graph::new()));
        assert!(partial.contains("Topology gap:"));
        assert!(partial.contains("Validate which dependents"));
    }
}
