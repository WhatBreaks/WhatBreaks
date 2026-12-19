use std::fmt;

use serde::{Deserialize, Serialize};

use crate::Evidence;

pub const FINGERPRINT_ALGORITHM_HMAC_SHA256: &str = "hmac-sha256";
pub const FINGERPRINTS_EVIDENCE_FIELD: &str = "fingerprints";
pub const FINGERPRINT_INVALID_MALFORMED: &str = "malformed_evidence";

#[derive(Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct ValueFingerprint {
    pub key_name: String,
    pub scope: String,
    pub generation: String,
    pub algorithm: String,
    pub token: String,
    pub valid: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub invalid_reason: Option<String>,
}

impl ValueFingerprint {
    pub fn is_comparable_with(&self, other: &Self) -> bool {
        compare_fingerprints(self, other).is_comparable()
    }
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub enum NotComparableReason {
    InvalidFingerprint,
    DifferentAlgorithm,
    DifferentScope,
    DifferentGeneration,
}

impl NotComparableReason {
    pub fn as_str(self) -> &'static str {
        match self {
            Self::InvalidFingerprint => "invalid_fingerprint",
            Self::DifferentAlgorithm => "different_algorithm",
            Self::DifferentScope => "different_scope",
            Self::DifferentGeneration => "different_generation",
        }
    }

    pub fn explanation(self) -> &'static str {
        match self {
            Self::InvalidFingerprint => "At least one fingerprint is invalid.",
            Self::DifferentAlgorithm => "The fingerprints use different algorithms.",
            Self::DifferentScope => "The fingerprints belong to different scopes.",
            Self::DifferentGeneration => "The fingerprints use different key generations.",
        }
    }
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub enum ComparisonOutcome {
    SameValueObserved,
    ValueChanged,
    NotComparable(NotComparableReason),
}

impl ComparisonOutcome {
    pub fn as_str(self) -> &'static str {
        match self {
            Self::SameValueObserved => "same value observed",
            Self::ValueChanged => "value changed",
            Self::NotComparable(_) => "not comparable",
        }
    }

    pub fn is_comparable(self) -> bool {
        self.reason().is_none()
    }

    pub fn reason(self) -> Option<NotComparableReason> {
        match self {
            Self::NotComparable(reason) => Some(reason),
            _ => None,
        }
    }
}

impl fmt::Display for ComparisonOutcome {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(self.as_str())?;
        if let Some(reason) = self.reason() {
            write!(f, ": {}", reason.explanation())?;
        }
        Ok(())
    }
}

pub fn compare_fingerprints(a: &ValueFingerprint, b: &ValueFingerprint) -> ComparisonOutcome {
    use ComparisonOutcome::{NotComparable, SameValueObserved, ValueChanged};
    use NotComparableReason::*;

    if !a.valid || !b.valid {
        NotComparable(InvalidFingerprint)
    } else if a.algorithm != b.algorithm {
        NotComparable(DifferentAlgorithm)
    } else if a.scope != b.scope {
        NotComparable(DifferentScope)
    } else if a.generation != b.generation {
        NotComparable(DifferentGeneration)
    } else if a.token == b.token {
        SameValueObserved
    } else {
        ValueChanged
    }
}

pub fn fingerprints_from_evidence(evidence: &Evidence) -> Vec<ValueFingerprint> {
    let Some(entries) = evidence.data[FINGERPRINTS_EVIDENCE_FIELD].as_array() else {
        return Vec::new();
    };

    entries
        .iter()
        .map(|entry| {
            let mut fingerprint = if entry.is_object() {
                serde_json::from_value::<ValueFingerprint>(entry.clone()).ok()
            } else {
                None
            }
            .unwrap_or_else(|| ValueFingerprint {
                key_name: entry["key_name"].as_str().unwrap_or_default().into(),
                ..ValueFingerprint::default()
            });
            if !fingerprint.valid && fingerprint.invalid_reason.is_none() {
                fingerprint.invalid_reason = Some(FINGERPRINT_INVALID_MALFORMED.into());
            }
            fingerprint
        })
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{
        CollectorId, EvidenceSource, ObservationType, Provider, ResourceIdentity, ResourceKind,
    };
    use chrono::Utc;
    use serde_json::{json, Value};

    fn fingerprint() -> ValueFingerprint {
        ValueFingerprint {
            key_name: "fixture-key".into(),
            scope: "fixture-scope".into(),
            generation: "fixture-generation".into(),
            algorithm: FINGERPRINT_ALGORITHM_HMAC_SHA256.into(),
            token: "0123456789abcdef0123456789abcdef".into(),
            valid: true,
            invalid_reason: None,
        }
    }

    fn evidence(data: Value) -> Evidence {
        Evidence::new(
            EvidenceSource::new(
                Provider::new("kubernetes"),
                CollectorId::from_static("fixture"),
            ),
            Utc::now(),
            ObservationType::CONFIGURATION,
            ResourceIdentity::new(
                Provider::new("kubernetes"),
                ResourceKind::new("secret"),
                "fixture/default/example",
            ),
            data,
        )
    }

    #[test]
    fn fingerprint_comparison_reports_equal_and_changed() {
        let original = fingerprint();
        let changed = ValueFingerprint {
            token: "fedcba9876543210fedcba9876543210".into(),
            ..original.clone()
        };
        assert_eq!(
            compare_fingerprints(&original, &original),
            ComparisonOutcome::SameValueObserved
        );
        assert_eq!(
            compare_fingerprints(&original, &changed),
            ComparisonOutcome::ValueChanged
        );
        assert!(original.is_comparable_with(&changed));
    }

    #[test]
    fn fingerprint_comparison_checks_validity_algorithm_scope_and_generation_in_order() {
        let original = fingerprint();
        let mut other = original.clone();
        other.valid = false;
        other.algorithm = "different".into();
        other.scope = "different".into();
        other.generation = "different".into();
        assert_eq!(
            compare_fingerprints(&other, &other).reason(),
            Some(NotComparableReason::InvalidFingerprint)
        );
        assert_eq!(
            compare_fingerprints(&original, &other).reason(),
            Some(NotComparableReason::InvalidFingerprint)
        );
        other.valid = true;
        assert_eq!(
            compare_fingerprints(&original, &other).reason(),
            Some(NotComparableReason::DifferentAlgorithm)
        );
        other.algorithm = original.algorithm.clone();
        assert_eq!(
            compare_fingerprints(&original, &other).reason(),
            Some(NotComparableReason::DifferentScope)
        );
        other.scope = original.scope.clone();
        assert_eq!(
            compare_fingerprints(&original, &other).reason(),
            Some(NotComparableReason::DifferentGeneration)
        );
        assert!(!original.is_comparable_with(&other));
    }

    #[test]
    fn fingerprint_evidence_without_an_array_is_empty() {
        for data in [json!({}), json!({"fingerprints": {}})] {
            assert!(fingerprints_from_evidence(&evidence(data)).is_empty());
        }
    }

    #[test]
    fn fingerprint_evidence_round_trips() {
        let original = fingerprint();
        let serialized = serde_json::to_value(&original).unwrap();
        assert!(serialized.get("invalid_reason").is_none());
        let loaded = fingerprints_from_evidence(&evidence(json!({"fingerprints": [serialized]})));
        assert_eq!(loaded.len(), 1);
        assert_eq!(loaded[0].key_name, original.key_name);
        assert_eq!(
            compare_fingerprints(&loaded[0], &original),
            ComparisonOutcome::SameValueObserved
        );
    }

    #[test]
    fn fingerprint_evidence_marks_malformed_entries_and_preserves_existing_reasons() {
        let loaded = fingerprints_from_evidence(&evidence(json!({
            "fingerprints": [
                {"key_name": "wrong-type", "valid": "yes"},
                null,
                {"key_name": "missing-reason", "valid": false},
                {"key_name": "invalid", "valid": false, "invalid_reason": "unknown_key"}
            ]
        })));
        assert_eq!(loaded.len(), 4);
        for (entry, expected_key) in loaded[..3].iter().zip(["wrong-type", "", "missing-reason"]) {
            assert!(!entry.valid);
            assert_eq!(entry.key_name, expected_key);
            assert_eq!(entry.invalid_reason.as_deref(), Some("malformed_evidence"));
        }
        assert_eq!(loaded[3].invalid_reason.as_deref(), Some("unknown_key"));
    }

    #[test]
    fn fingerprint_comparison_wording_is_stable() {
        for (outcome, wording) in [
            (ComparisonOutcome::SameValueObserved, "same value observed"),
            (ComparisonOutcome::ValueChanged, "value changed"),
        ] {
            assert_eq!(outcome.as_str(), wording);
            assert_eq!(outcome.to_string(), wording);
            assert!(outcome.is_comparable());
            assert_eq!(outcome.reason(), None);
        }
        for (reason, code, explanation) in [
            (
                NotComparableReason::InvalidFingerprint,
                "invalid_fingerprint",
                "At least one fingerprint is invalid.",
            ),
            (
                NotComparableReason::DifferentAlgorithm,
                "different_algorithm",
                "The fingerprints use different algorithms.",
            ),
            (
                NotComparableReason::DifferentScope,
                "different_scope",
                "The fingerprints belong to different scopes.",
            ),
            (
                NotComparableReason::DifferentGeneration,
                "different_generation",
                "The fingerprints use different key generations.",
            ),
        ] {
            let outcome = ComparisonOutcome::NotComparable(reason);
            assert_eq!(reason.as_str(), code);
            assert_eq!(reason.explanation(), explanation);
            assert_eq!(outcome.as_str(), "not comparable");
            assert_eq!(
                outcome.to_string(),
                format!("not comparable: {explanation}")
            );
            assert!(!outcome.is_comparable());
            assert_eq!(outcome.reason(), Some(reason));
        }
    }
}
