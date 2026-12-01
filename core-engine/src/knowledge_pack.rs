//! Parse reviewed compatibility claims from repository-embedded JSON.
//!
//! Loading is atomic and does not fetch or inspect any external resource.

use std::cmp::Ordering;
use std::collections::HashSet;
use std::fmt;

use chrono::NaiveDate;
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};

use crate::compat_evidence::{
    ClaimEffect, KnowledgeEvidence, KnowledgeEvidenceId, SourceRef, VersionRange,
};
use crate::version::{DottedNumericOrdering, VersionOrdering};

/// Reviewed PostgreSQL server compatibility evidence.
pub const POSTGRESQL_PACK: &[u8] = include_bytes!("../knowledge-packs/postgresql.json");

/// Reviewed compatibility evidence for Kubernetes APIs read by the collector.
pub const KUBERNETES_PACK: &[u8] = include_bytes!("../knowledge-packs/kubernetes.json");

const SCHEMA_VERSION: u32 = 1;

#[derive(Debug, Deserialize)]
#[serde(deny_unknown_fields)]
struct Pack {
    schema_version: u32,
    component: String,
    claims: Vec<Claim>,
}

#[derive(Debug, Deserialize, Serialize)]
#[serde(deny_unknown_fields)]
struct Claim {
    applies_from: VersionRange,
    applies_to: VersionRange,
    effect: ClaimEffect,
    claim: String,
    source: SourceRef,
}

/// A pack could not be parsed or failed validation.
#[derive(Debug)]
pub enum KnowledgePackError {
    Json(serde_json::Error),
    UnsupportedSchema(u32),
    InvalidPack(&'static str),
    InvalidClaim { index: usize, reason: &'static str },
    DuplicateClaim { index: usize },
}

impl fmt::Display for KnowledgePackError {
    fn fmt(&self, out: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Json(error) => write!(out, "invalid knowledge pack JSON: {error}"),
            Self::UnsupportedSchema(version) => {
                write!(out, "unsupported knowledge pack schema {version}")
            }
            Self::InvalidPack(reason) => write!(out, "invalid knowledge pack: {reason}"),
            Self::InvalidClaim { index, reason } => write!(out, "invalid claim {index}: {reason}"),
            Self::DuplicateClaim { index } => write!(out, "duplicate claim {index}"),
        }
    }
}

impl std::error::Error for KnowledgePackError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::Json(error) => Some(error),
            _ => None,
        }
    }
}

/// Validate JSON bytes and return claims ordered by their stable evidence IDs.
///
/// IDs include the component and canonical claim fields. JSON formatting and
/// input ordering do not affect the output. A rejected pack yields no records.
pub fn load_knowledge_pack(bytes: &[u8]) -> Result<Vec<KnowledgeEvidence>, KnowledgePackError> {
    use KnowledgePackError::{DuplicateClaim, InvalidClaim, InvalidPack, Json, UnsupportedSchema};

    let pack: Pack = serde_json::from_slice(bytes).map_err(Json)?;
    if pack.schema_version != SCHEMA_VERSION {
        return Err(UnsupportedSchema(pack.schema_version));
    }
    if pack.component.trim().is_empty() || pack.component.trim() != pack.component {
        return Err(InvalidPack(
            "component must be a nonempty, trimmed identifier",
        ));
    }
    if pack.claims.is_empty() {
        return Err(InvalidPack("at least one claim is required"));
    }

    let mut ids = HashSet::with_capacity(pack.claims.len());
    let mut evidence = Vec::with_capacity(pack.claims.len());
    for (index, claim) in pack.claims.into_iter().enumerate() {
        validate_claim(&claim).map_err(|reason| InvalidClaim { index, reason })?;
        let canonical = serde_json::to_vec(&(pack.component.as_str(), &claim)).map_err(Json)?;
        let id = KnowledgeEvidenceId::new(format!("sha256:{:x}", Sha256::digest(canonical)));
        if !ids.insert(id.clone()) {
            return Err(DuplicateClaim { index });
        }
        evidence.push(KnowledgeEvidence {
            id,
            component: pack.component.clone(),
            applies_from: claim.applies_from,
            applies_to: claim.applies_to,
            effect: claim.effect,
            claim: claim.claim,
            source: claim.source,
        });
    }
    evidence.sort_by(|left, right| left.id.cmp(&right.id));
    Ok(evidence)
}

fn validate_claim(claim: &Claim) -> Result<(), &'static str> {
    if claim.claim.trim().is_empty() || claim.source.title.trim().is_empty() {
        return Err("claim and source title must be nonempty");
    }

    let authority = claim
        .source
        .url
        .strip_prefix("https://")
        .and_then(|url| url.split(['/', '?', '#']).next());
    if !authority.is_some_and(|host| !host.is_empty() && !host.contains('@'))
        || claim.source.url.contains(char::is_whitespace)
        || claim.source.url.contains(char::is_control)
        || claim.source.url.contains('\\')
    {
        return Err("source URL must be an absolute HTTPS URL without credentials");
    }
    if !NaiveDate::parse_from_str(&claim.source.reviewed_on, "%Y-%m-%d")
        .is_ok_and(|date| date.format("%Y-%m-%d").to_string() == claim.source.reviewed_on)
    {
        return Err("source review date must be YYYY-MM-DD");
    }
    if !claim
        .source
        .content_hash
        .strip_prefix("sha256:")
        .is_some_and(|hash| {
            hash.len() == 64
                && hash
                    .bytes()
                    .all(|b| b.is_ascii_digit() || (b'a'..=b'f').contains(&b))
        })
    {
        return Err("source content hash must be a lowercase SHA-256 digest");
    }

    let from = &claim.applies_from;
    let to = &claim.applies_to;
    if from.scheme != to.scheme || !DottedNumericOrdering::supports_scheme(&from.scheme) {
        return Err("version ranges must use the same supported scheme");
    }
    validate_range(from)?;
    validate_range(to)?;
    if let (Some(current), Some(target)) = (&from.lower, &to.upper) {
        if DottedNumericOrdering.compare(&from.scheme, current, target) != Some(Ordering::Less) {
            return Err("version ranges do not permit an upgrade");
        }
    }
    Ok(())
}

fn validate_range(range: &VersionRange) -> Result<(), &'static str> {
    let ordering = DottedNumericOrdering;
    for bound in [&range.lower, &range.upper].into_iter().flatten() {
        if ordering.compare(&range.scheme, bound, bound) != Some(Ordering::Equal) {
            return Err("version range has an invalid bound");
        }
    }
    if let (Some(lower), Some(upper)) = (&range.lower, &range.upper) {
        match ordering.compare(&range.scheme, lower, upper) {
            Some(Ordering::Less) => {}
            Some(Ordering::Equal) if range.lower_inclusive && range.upper_inclusive => {}
            _ => return Err("version range is empty or reversed"),
        }
    }
    Ok(())
}
