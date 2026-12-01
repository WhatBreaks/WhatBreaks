use serde_json::{json, Value};
use wb_core_engine::knowledge_pack::{
    load_knowledge_pack, KnowledgePackError, KUBERNETES_PACK, POSTGRESQL_PACK,
};
use wb_core_engine::{
    analyze_version_compatibility, DottedNumericOrdering, FindingStatus, VersionRef,
    VersionTransition,
};

fn transition(component: &str, from: &str, to: &str) -> VersionTransition {
    VersionTransition::new(
        component,
        VersionRef::known("dotted", from),
        VersionRef::known("dotted", to),
    )
}

fn postgres_pack() -> Value {
    serde_json::from_slice(POSTGRESQL_PACK).unwrap()
}

fn encode(pack: &Value) -> Vec<u8> {
    serde_json::to_vec(pack).unwrap()
}

#[test]
fn bundled_claims_support_expected_versions_and_sources() {
    let postgres = load_knowledge_pack(POSTGRESQL_PACK).unwrap();
    let upgrade = transition("postgresql", "15.8", "17.1");
    let assessment = analyze_version_compatibility(&upgrade, &postgres, &DottedNumericOrdering);
    assert_eq!(assessment.status, FindingStatus::Verified);
    assert_eq!(assessment.breaking_claims.len(), 2);
    assert!(assessment
        .breaking_claims
        .iter()
        .any(|e| e.source.url.contains("/docs/16/") && e.claim.contains("promote_trigger_file")));

    let kubernetes = load_knowledge_pack(KUBERNETES_PACK).unwrap();
    let upgrade = transition("kubernetes", "1.24.3", "1.25.0");
    let assessment = analyze_version_compatibility(&upgrade, &kubernetes, &DottedNumericOrdering);
    assert_eq!(assessment.status, FindingStatus::Verified);
    assert_eq!(assessment.breaking_claims.len(), 1);
    assert!(assessment.breaking_claims[0]
        .claim
        .contains("EndpointSlices"));
    assert!(assessment.breaking_claims[0].source.url.ends_with("#v1-25"));

    let downgrade = transition("kubernetes", "1.25.0", "1.24.3");
    let assessment = analyze_version_compatibility(&downgrade, &kubernetes, &DottedNumericOrdering);
    assert_eq!(assessment.status, FindingStatus::Unknown);
    assert!(assessment.breaking_claims.is_empty());
}

#[test]
fn formatting_and_claim_order_do_not_change_loaded_records() {
    let original = load_knowledge_pack(POSTGRESQL_PACK).unwrap();
    let mut reordered = postgres_pack();
    reordered["claims"].as_array_mut().unwrap().reverse();
    let actual = load_knowledge_pack(&encode(&reordered)).unwrap();
    assert_eq!(actual, original);
    assert!(actual[0].id < actual[1].id);

    reordered["claims"][0]["claim"] = json!("Changed documented claim");
    let edited = load_knowledge_pack(&encode(&reordered)).unwrap();
    assert!(edited
        .iter()
        .any(|claim| original.iter().all(|old| old.id != claim.id)));
    assert!(edited.iter().any(|claim| original.contains(claim)));
}

#[test]
fn invalid_schemas_and_duplicate_claims_fail_as_a_unit() {
    let mut pack = postgres_pack();
    pack["schema_version"] = json!(2);
    assert!(matches!(
        load_knowledge_pack(&encode(&pack)),
        Err(KnowledgePackError::UnsupportedSchema(2))
    ));
    assert!(matches!(
        load_knowledge_pack(b"{"),
        Err(KnowledgePackError::Json(_))
    ));

    pack["schema_version"] = json!(1);
    let existing = pack["claims"][0].clone();
    pack["claims"].as_array_mut().unwrap().push(existing);
    assert!(matches!(
        load_knowledge_pack(&encode(&pack)),
        Err(KnowledgePackError::DuplicateClaim { index: 2 })
    ));
}

#[test]
fn rejects_inconsistent_ranges_and_source_metadata() {
    let cases = [
        ("/claims/0/applies_from/upper", json!("invalid")),
        ("/claims/0/applies_to/scheme", json!("unknown")),
        ("/claims/0/applies_to/upper", json!("15")),
        ("/claims/0/source/url", json!("https://user@example.com/")),
        ("/claims/0/source/reviewed_on", json!("2026-02-30")),
        ("/claims/0/source/content_hash", json!("missing")),
        ("/claims/0/claim", json!(" ")),
    ];
    for (path, bad_value) in cases {
        let mut pack = postgres_pack();
        *pack.pointer_mut(path).unwrap() = bad_value;
        assert!(
            matches!(
                load_knowledge_pack(&encode(&pack)),
                Err(KnowledgePackError::InvalidClaim { index: 0, .. })
            ),
            "accepted {path}"
        );
    }
}
