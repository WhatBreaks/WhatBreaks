//! WhatBreaks Core Engine
//!
//! This is the root of the WB Core Engine crate.
//! The Core Engine is provider-agnostic: it does not import Kubernetes,
//! AWS, GCP, or any other provider SDK.
//!
//! # Modules
//!
//! - [`resource`]: The foundational Entity / Resource model.
//! - [`relationship`]: Directional relationship model between resource identities.
//! - [`evidence`]: Point-in-time observation model (factual foundation for discovery).
//! - [`discovery`]: Deterministic, evidence-backed relationship discovery engine.
//! - [`graph`]: In-memory directional graph layer for resource relationships.
//! - [`traversal`]: Deterministic, in-memory graph traversal layer.
//! - [`impact`]: Deterministic, in-memory candidate blast radius / impact analysis engine.
//! - [`provenance`]: In-memory relationship provenance / evidence association store.
//! - [`history`]: Relationship observation history and current-state derivation.
//! - [`answer`]: Deterministic, explainable product-level answer engine.
//! - [`diagnostic`]: Diagnostics and analysis completeness model.
//! - [`version`]: Version knowledge, ordering schemes, and transition models.
//! - [`compat_assessment`]: Analysis of a version transition against compatibility claims.
//! - [`compat_evidence`]: Compatibility knowledge evidence and finding status derivation.
//! - [`knowledge_pack`]: Validated, versioned JSON compatibility evidence.
//! - [`candidate_dependency_impact`]: Possible dependent resources for breaking claims.
//! - [`UpgradeRiskReport`]: Human-readable compatibility and topology findings.

pub mod answer;
pub mod compat_assessment;
pub mod compat_evidence;
mod compat_impact;
pub mod diagnostic;
pub mod discovery;
pub mod evidence;
pub mod fingerprint;
pub mod graph;
pub mod history;
pub mod impact;
pub mod knowledge_pack;
pub mod provenance;
pub mod relationship;
pub mod resource;
pub mod traversal;
mod upgrade_report;
pub mod version;

pub use answer::{
    AnswerEngine, AnswerEvidence, AnswerRelationship, AnswerRequest, ExplanationFact, ImpactAnswer,
    ImpactPath, ImpactSummary,
};
pub use compat_assessment::{
    analyze_version_compatibility, CompatibilityAssessmentReason, VersionCompatibilityAssessment,
};
pub use compat_evidence::{
    derive_finding_status, ClaimEffect, FindingEvidenceStore, FindingId, FindingStatus,
    KnowledgeEvidence, KnowledgeEvidenceId, SourceAuthority, SourceRef, VersionRange,
};
pub use compat_impact::candidate_dependency_impact;
pub use diagnostic::{
    diagnostic_code, AnalysisCompleteness, CompletenessStatus, Diagnostic, DiagnosticRelevance,
    DiagnosticSeverity,
};
pub use discovery::{
    DiscoveredRelationship, DiscoveryEngine, DiscoveryResult, DiscoveryRule, OwnershipRule,
    ResourceReferenceRule, RuntimeConnectionRule,
};
pub use evidence::{CollectorId, Evidence, EvidenceId, EvidenceSource, ObservationType};
pub use fingerprint::{
    compare_fingerprints, fingerprints_from_evidence, ComparisonOutcome, NotComparableReason,
    ValueFingerprint, FINGERPRINTS_EVIDENCE_FIELD, FINGERPRINT_ALGORITHM_HMAC_SHA256,
    FINGERPRINT_INVALID_MALFORMED,
};
pub use graph::Graph;
pub use history::{
    RelationshipHistory, RelationshipObservation, RelationshipState, RelationshipStateDerivation,
};
pub use impact::{
    propagates_impact, ChangeAssessment, ChangeType, ImpactEngine, ImpactRequest, ImpactResult,
    ImpactedResource, ProposedChange,
};
pub use provenance::{ProvenanceStore, RelationshipEvidence};
pub use relationship::{Relationship, RelationshipCategory, RelationshipKind};
pub use resource::{
    Attributes, Provider, Resource, ResourceId, ResourceIdentity, ResourceKind, ResourceMetadata,
};
pub use traversal::{Traversal, TraversalDirection, TraversalNode, TraversalResult};
pub use upgrade_report::{UpgradeRiskReport, UpgradeRiskSeverity};
pub use version::{
    DottedNumericOrdering, VersionKnowledge, VersionOrdering, VersionRef, VersionTransition,
};
