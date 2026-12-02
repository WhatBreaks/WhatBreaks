use std::net::SocketAddr;
use tonic::{Code, Request};
use wb_core_engine::evidence::{CollectorId, Evidence, EvidenceSource, ObservationType};
use wb_core_engine::relationship::{Relationship, RelationshipKind};
use wb_core_engine::resource::{Provider, ResourceIdentity, ResourceKind};
use wb_core_engine::{Graph, ProvenanceStore};
use wb_core_proto::core_v1::answer_service_client::AnswerServiceClient;
use wb_core_proto::core_v1::answer_service_server::AnswerService;
use wb_core_proto::core_v1::{self as proto, AnalyzeImpactRequest};
use wb_core_server::{create_answer_service, AnswerServiceImpl};

fn proto_identity(provider: &str, kind: &str, id: &str) -> proto::ResourceIdentity {
    proto::ResourceIdentity {
        provider: provider.to_string(),
        resource_type: kind.to_string(),
        provider_id: id.to_string(),
    }
}

fn domain_identity(provider: &str, kind: &str, id: &str) -> ResourceIdentity {
    ResourceIdentity::new(
        Provider::new(provider),
        ResourceKind::new(kind),
        id.to_string(),
    )
}

fn make_evidence(provider: &str, collector: &str, subject: &ResourceIdentity) -> Evidence {
    Evidence::new(
        EvidenceSource::new(Provider::new(provider), CollectorId::new(collector)),
        chrono::Utc::now(),
        ObservationType::RUNTIME_CONNECTION,
        subject.clone(),
        serde_json::json!({ "active": true }),
    )
}

#[tokio::test]
async fn test_rpc_empty_target() {
    let svc = AnswerServiceImpl::default();
    let req = Request::new(AnalyzeImpactRequest {
        target: None,
        direction: "incoming".to_string(),
        max_depth: 3,
        workspace_id: "".to_string(),
        version_transition: None,
        proposed_change: None,
    });
    let err = svc.analyze_impact(req).await.unwrap_err();
    assert_eq!(err.code(), Code::InvalidArgument);
    assert!(err.message().contains("missing required field: target"));
}

#[tokio::test]
async fn test_rpc_empty_resource_identity_field() {
    let svc = AnswerServiceImpl::default();
    let req = Request::new(AnalyzeImpactRequest {
        target: Some(proto::ResourceIdentity {
            provider: "".to_string(),
            resource_type: "pod".to_string(),
            provider_id: "pod-1".to_string(),
        }),
        direction: "incoming".to_string(),
        max_depth: 3,
        workspace_id: "".to_string(),
        version_transition: None,
        proposed_change: None,
    });
    let err = svc.analyze_impact(req).await.unwrap_err();
    assert_eq!(err.code(), Code::InvalidArgument);
    assert!(err.message().contains("provider cannot be empty"));
}

#[tokio::test]
async fn test_rpc_invalid_direction() {
    let svc = AnswerServiceImpl::default();
    let req = Request::new(AnalyzeImpactRequest {
        target: Some(proto_identity("kubernetes", "service", "api")),
        direction: "sideways".to_string(),
        max_depth: 3,
        workspace_id: "".to_string(),
        version_transition: None,
        proposed_change: None,
    });
    let err = svc.analyze_impact(req).await.unwrap_err();
    assert_eq!(err.code(), Code::InvalidArgument);
    assert!(err.message().contains("invalid traversal direction"));
}

#[tokio::test]
async fn test_rpc_zero_max_depth() {
    let svc = AnswerServiceImpl::default();
    let req = Request::new(AnalyzeImpactRequest {
        target: Some(proto_identity("kubernetes", "service", "api")),
        direction: "incoming".to_string(),
        max_depth: 0,
        workspace_id: "".to_string(),
        version_transition: None,
        proposed_change: None,
    });
    let err = svc.analyze_impact(req).await.unwrap_err();
    assert_eq!(err.code(), Code::InvalidArgument);
    assert!(err.message().contains("max_depth must be greater than 0"));
}

#[tokio::test]
async fn test_rpc_unmaterialized_workspace_returns_failed_precondition() {
    let svc = AnswerServiceImpl::default();
    let req = Request::new(AnalyzeImpactRequest {
        target: Some(proto_identity("kubernetes", "service", "api")),
        direction: "incoming".to_string(),
        max_depth: 3,
        workspace_id: "".to_string(),
        version_transition: None,
        proposed_change: None,
    });
    let err = svc.analyze_impact(req).await.unwrap_err();
    assert_eq!(err.code(), Code::FailedPrecondition);
    assert!(err.message().contains("workspace state not materialized"));
}

#[tokio::test]
async fn test_rpc_materialized_empty_workspace_returns_empty_answer() {
    let svc = AnswerServiceImpl::default();
    let load_req = Request::new(proto::LoadStateRequest {
        workspace_id: "empty-ws".to_string(),
        relationships: vec![],
        associations: vec![],
        evidence: vec![],
        observed_resources: vec![],
        diagnostics: vec![],
    });
    svc.load_state(load_req).await.unwrap();

    let req = Request::new(AnalyzeImpactRequest {
        target: Some(proto_identity("kubernetes", "service", "api")),
        direction: "incoming".to_string(),
        max_depth: 3,
        workspace_id: "empty-ws".to_string(),
        version_transition: None,
        proposed_change: None,
    });
    let resp = svc.analyze_impact(req).await.unwrap().into_inner();
    assert_eq!(resp.target.unwrap().provider_id, "api");
    assert_eq!(resp.summary.unwrap().impacted_count, 0);
    assert!(resp.impacted_resources.is_empty());
    assert!(resp.relationships.is_empty());
    assert!(resp.paths.is_empty());
    assert!(resp.evidence.is_empty());
    assert!(resp.explanation_facts.is_empty());
    assert!(resp.compatibility.is_none());
}

#[tokio::test]
async fn test_rpc_assesses_version_evidence_separately_from_resource_impact() {
    let svc = AnswerServiceImpl::default();
    svc.load_state(Request::new(proto::LoadStateRequest {
        workspace_id: "compatibility".into(),
        ..Default::default()
    }))
    .await
    .unwrap();
    let legacy = AnalyzeImpactRequest {
        target: Some(proto_identity("kubernetes", "service", "api")),
        direction: "incoming".into(),
        max_depth: 3,
        workspace_id: "compatibility".into(),
        ..Default::default()
    };
    let original = svc
        .analyze_impact(Request::new(legacy.clone()))
        .await
        .unwrap()
        .into_inner();
    let mut upgraded = svc
        .analyze_impact(Request::new(AnalyzeImpactRequest {
            version_transition: Some(proto::VersionTransition {
                component: "postgresql".into(),
                scheme: "dotted".into(),
                from_version: "15.8".into(),
                to_version: "17.1".into(),
            }),
            ..legacy.clone()
        }))
        .await
        .unwrap()
        .into_inner();
    let compatibility = upgraded.compatibility.take().unwrap();
    assert_eq!(original, upgraded);
    assert_eq!(
        compatibility.status(),
        proto::CompatibilityStatus::FindingsFound
    );
    assert!(compatibility.reasons.is_empty());
    assert!(compatibility
        .upgrade_risk_report
        .contains("promote_trigger_file"));
    assert!(compatibility.upgrade_risk_report.contains("Topology gap"));
    let risk = compatibility.upgrade_risk.as_ref().unwrap();
    assert_eq!(risk.severity(), proto::UpgradeRiskSeverity::Unknown);
    assert_eq!(risk.confidence(), proto::UpgradeRiskConfidence::Verified);
    assert!(risk.affected_resource_paths.is_empty());
    assert!(!risk.dependency_completeness.as_ref().unwrap().is_complete);
    let breaking = compatibility
        .findings
        .iter()
        .find(|entry| entry.claim.contains("promote_trigger_file"))
        .unwrap();
    assert_eq!(breaking.component, "postgresql");
    assert_eq!(breaking.effect(), proto::CompatibilityEffect::Breaking);
    let source = breaking.source.as_ref().unwrap();
    assert_eq!(
        source.authority(),
        proto::CompatibilitySourceAuthority::Official
    );
    assert!(source.url.contains("/docs/16/"));
    assert!(!source.title.is_empty());
    assert!(!source.reviewed_on.is_empty());
    assert!(source.content_hash.starts_with("sha256:"));

    for (component, from_version, to_version, status, reason) in [
        (
            "unlisted-component",
            "1",
            "2",
            proto::CompatibilityStatus::NoPackForComponent,
            "NO_PACK_FOR_COMPONENT",
        ),
        (
            "postgresql",
            "15.8",
            "15.8",
            proto::CompatibilityStatus::NoFindings,
            "NOT_AN_UPGRADE",
        ),
        (
            "kubernetes",
            "",
            "1.25.0",
            proto::CompatibilityStatus::NoFindings,
            "UNKNOWN_VERSION",
        ),
    ] {
        let response = svc
            .analyze_impact(Request::new(AnalyzeImpactRequest {
                version_transition: Some(proto::VersionTransition {
                    component: component.into(),
                    scheme: "dotted".into(),
                    from_version: from_version.into(),
                    to_version: to_version.into(),
                }),
                ..legacy.clone()
            }))
            .await
            .unwrap()
            .into_inner()
            .compatibility
            .unwrap();
        assert_eq!(response.status(), status);
        assert!(response.findings.is_empty());
        assert_eq!(response.reasons, [reason]);
        if status == proto::CompatibilityStatus::NoPackForComponent {
            assert!(response.upgrade_risk_report.is_empty());
            assert!(response.upgrade_risk.is_none());
        } else {
            assert!(response
                .upgrade_risk_report
                .contains("Overall upgrade safety remains uncertain"));
            let risk = response.upgrade_risk.unwrap();
            assert_eq!(risk.severity(), proto::UpgradeRiskSeverity::Unknown);
            assert_eq!(risk.confidence(), proto::UpgradeRiskConfidence::Unknown);
            assert!(risk.affected_resource_paths.is_empty());
            assert!(risk.dependency_completeness.is_none());
        }
    }
}

#[tokio::test]
async fn test_in_process_grpc_server_and_client_roundtrip() {
    let mut graph = Graph::new();
    let mut prov = ProvenanceStore::new();

    let target = domain_identity("kubernetes", "service", "payments-api");
    let checkout = domain_identity("kubernetes", "service", "checkout-service");
    let frontend = domain_identity("kubernetes", "service", "frontend");

    let rel1 = Relationship::new(
        checkout.clone(),
        target.clone(),
        RelationshipKind::DEPENDS_ON,
    );
    let rel2 = Relationship::new(
        frontend.clone(),
        checkout.clone(),
        RelationshipKind::DEPENDS_ON,
    );

    graph.add_relationship(rel1.clone());
    graph.add_relationship(rel2.clone());
    prov.add_relationship(rel1.clone());
    prov.add_relationship(rel2.clone());

    let ev1 = make_evidence("kubernetes", "k8s-runtime", &checkout);
    let ev2 = make_evidence("kubernetes", "k8s-runtime", &frontend);
    prov.add_evidence(&rel1, ev1.id);
    prov.add_evidence(&rel2, ev2.id);

    let evidence_catalog = vec![ev1.clone(), ev2.clone()];

    let answer_svc = AnswerServiceImpl::with_state(graph, prov, evidence_catalog);

    // Bind to OS-assigned port
    let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
    let addr: SocketAddr = listener.local_addr().unwrap();

    let server_handle = tokio::spawn(async move {
        tonic::transport::Server::builder()
            .add_service(create_answer_service(answer_svc))
            .serve_with_incoming(tokio_stream::wrappers::TcpListenerStream::new(listener))
            .await
            .unwrap();
    });

    let channel = tonic::transport::Channel::from_shared(format!("http://{}", addr))
        .unwrap()
        .connect()
        .await
        .unwrap();

    let mut client = AnswerServiceClient::new(channel);

    let req = AnalyzeImpactRequest {
        target: Some(proto_identity("kubernetes", "service", "payments-api")),
        direction: "incoming".to_string(),
        max_depth: 2,
        workspace_id: "".to_string(),
        version_transition: None,
        proposed_change: None,
    };

    let resp = client.analyze_impact(req).await.unwrap().into_inner();

    assert!(resp.compatibility.is_none());
    assert_eq!(resp.target.unwrap().provider_id, "payments-api");
    let summary = resp.summary.unwrap();
    assert_eq!(summary.impacted_count, 2);
    assert_eq!(summary.direct_count, 1);
    assert_eq!(summary.indirect_count, 1);
    assert_eq!(summary.max_depth, 2);

    assert_eq!(resp.impacted_resources.len(), 2);
    assert_eq!(resp.relationships.len(), 2);
    assert_eq!(resp.paths.len(), 2);
    assert_eq!(resp.evidence.len(), 2);
    assert_eq!(resp.explanation_facts.len(), 2);

    // Verify Supported state survived boundary
    for rel in &resp.relationships {
        assert_eq!(rel.state, "Supported");
    }

    server_handle.abort();
}

#[tokio::test]
async fn test_rpc_load_state_and_workspace_isolation() {
    let answer_svc = AnswerServiceImpl::default();

    let ev_id_str = "550e8400-e29b-41d4-a716-446655440099";
    let ev = proto::Evidence {
        id: ev_id_str.to_string(),
        source: Some(proto::EvidenceSource {
            provider: "kubernetes".to_string(),
            collector: "k8s-runtime".to_string(),
        }),
        observed_at: "2026-10-06T12:00:00Z".to_string(),
        observation_type: "RUNTIME_CONNECTION".to_string(),
        subject: Some(proto_identity("kubernetes", "service", "orders")),
        data: serde_json::to_vec(&serde_json::json!({"dest": "db"})).unwrap(),
    };

    let rel = proto::Relationship {
        source: Some(proto_identity("kubernetes", "service", "orders")),
        target: Some(proto_identity("kubernetes", "service", "catalog")),
        kind: "DEPENDS_ON".to_string(),
        category: "Dependency".to_string(),
    };

    let assoc = proto::RelationshipEvidence {
        relationship: Some(rel.clone()),
        evidence_ids: vec![ev_id_str.to_string()],
    };

    // Load state into workspace-A
    let load_req = Request::new(proto::LoadStateRequest {
        workspace_id: "workspace-A".to_string(),
        relationships: vec![rel],
        associations: vec![assoc],
        evidence: vec![ev],
        observed_resources: vec![
            proto_identity("kubernetes", "service", "orders"),
            proto_identity("kubernetes", "service", "catalog"),
        ],
        diagnostics: vec![],
    });

    let load_resp = answer_svc.load_state(load_req).await.unwrap().into_inner();
    assert_eq!(load_resp.workspace_id, "workspace-A");
    assert_eq!(load_resp.relationships_loaded, 1);
    assert_eq!(load_resp.evidence_loaded, 1);
    assert_eq!(load_resp.provenance_links_loaded, 1);

    // Query impact for workspace-A -> should find orders impacted
    let req_a = Request::new(AnalyzeImpactRequest {
        target: Some(proto_identity("kubernetes", "service", "catalog")),
        direction: "incoming".to_string(),
        max_depth: 3,
        workspace_id: "workspace-A".to_string(),
        version_transition: None,
        proposed_change: None,
    });
    let resp_a = answer_svc.analyze_impact(req_a).await.unwrap().into_inner();
    assert_eq!(resp_a.summary.unwrap().impacted_count, 1);
    assert_eq!(resp_a.relationships.len(), 1);
    assert_eq!(resp_a.relationships[0].state, "Supported");

    // Query impact for unmaterialized workspace-B -> MUST FAIL with FailedPrecondition
    let req_b = Request::new(AnalyzeImpactRequest {
        target: Some(proto_identity("kubernetes", "service", "catalog")),
        direction: "incoming".to_string(),
        max_depth: 3,
        workspace_id: "workspace-B".to_string(),
        version_transition: None,
        proposed_change: None,
    });
    let err_b = answer_svc.analyze_impact(req_b).await.unwrap_err();
    assert_eq!(err_b.code(), Code::FailedPrecondition);

    // Materialize empty state into workspace-B
    let load_req_b = Request::new(proto::LoadStateRequest {
        workspace_id: "workspace-B".to_string(),
        relationships: vec![],
        associations: vec![],
        evidence: vec![],
        observed_resources: vec![],
        diagnostics: vec![],
    });
    answer_svc.load_state(load_req_b).await.unwrap();

    // Query impact for materialized empty workspace-B -> MUST BE ISOLATED (0 impacted)
    let req_b2 = Request::new(AnalyzeImpactRequest {
        target: Some(proto_identity("kubernetes", "service", "catalog")),
        direction: "incoming".to_string(),
        max_depth: 3,
        workspace_id: "workspace-B".to_string(),
        version_transition: None,
        proposed_change: None,
    });
    let resp_b = answer_svc
        .analyze_impact(req_b2)
        .await
        .unwrap()
        .into_inner();
    assert_eq!(resp_b.summary.unwrap().impacted_count, 0);
    assert!(resp_b.impacted_resources.is_empty());
    assert!(resp_b.relationships.is_empty());

    // Workspace-A remains intact (1 impacted)
    let req_a2 = Request::new(AnalyzeImpactRequest {
        target: Some(proto_identity("kubernetes", "service", "catalog")),
        direction: "incoming".to_string(),
        max_depth: 3,
        workspace_id: "workspace-A".to_string(),
        version_transition: None,
        proposed_change: None,
    });
    let resp_a2 = answer_svc
        .analyze_impact(req_a2)
        .await
        .unwrap()
        .into_inner();
    assert_eq!(resp_a2.summary.unwrap().impacted_count, 1);
}

#[tokio::test]
async fn test_rpc_change_aware_delete_vs_update() {
    let answer_svc = AnswerServiceImpl::default();

    // Setup graph: frontend -> api -> db
    let rel1 = proto::Relationship {
        source: Some(proto_identity("kubernetes", "service", "api")),
        target: Some(proto_identity("kubernetes", "service", "db")),
        kind: "DEPENDS_ON".to_string(),
        category: "Dependency".to_string(),
    };
    let rel2 = proto::Relationship {
        source: Some(proto_identity("kubernetes", "service", "frontend")),
        target: Some(proto_identity("kubernetes", "service", "api")),
        kind: "DEPENDS_ON".to_string(),
        category: "Dependency".to_string(),
    };

    let load_req = Request::new(proto::LoadStateRequest {
        workspace_id: "test-ws".to_string(),
        relationships: vec![rel1, rel2],
        associations: vec![],
        evidence: vec![],
        observed_resources: vec![
            proto_identity("kubernetes", "service", "frontend"),
            proto_identity("kubernetes", "service", "api"),
            proto_identity("kubernetes", "service", "db"),
        ],
        diagnostics: vec![],
    });
    answer_svc.load_state(load_req).await.unwrap();

    // 1. DELETE on db -> should reach api (depth 1) and frontend (depth 2)
    let req_delete = Request::new(AnalyzeImpactRequest {
        target: Some(proto_identity("kubernetes", "service", "db")),
        direction: "incoming".to_string(),
        max_depth: 3,
        workspace_id: "test-ws".to_string(),
        version_transition: None,
        proposed_change: Some(proto::ProposedChange {
            change_type: proto::ChangeType::Delete as i32,
            details: "deleting db instance".to_string(),
        }),
    });
    let resp_delete = answer_svc
        .analyze_impact(req_delete)
        .await
        .unwrap()
        .into_inner();
    assert_eq!(resp_delete.summary.unwrap().impacted_count, 2);
    let assessment = resp_delete.change_assessment.unwrap();
    assert_eq!(assessment.change_type, proto::ChangeType::Delete as i32);
    assert_eq!(assessment.impact_nature, "POTENTIAL_IMPACT");
    assert!(!assessment.assumptions.is_empty());
    assert!(!assessment.limitations.is_empty());

    // Check impacted resources have impact_type and impact_reason
    assert_eq!(resp_delete.impacted_resources[0].impact_type, "DIRECT");
    assert!(!resp_delete.impacted_resources[0].impact_reason.is_empty());
    assert_eq!(resp_delete.impacted_resources[1].impact_type, "INDIRECT");

    // 2. UPDATE on db -> should reach ONLY api (depth 1), frontend suppressed in v1
    let req_update = Request::new(AnalyzeImpactRequest {
        target: Some(proto_identity("kubernetes", "service", "db")),
        direction: "incoming".to_string(),
        max_depth: 3,
        workspace_id: "test-ws".to_string(),
        version_transition: None,
        proposed_change: Some(proto::ProposedChange {
            change_type: proto::ChangeType::Update as i32,
            details: "updating connection pool".to_string(),
        }),
    });
    let resp_update = answer_svc
        .analyze_impact(req_update)
        .await
        .unwrap()
        .into_inner();
    assert_eq!(resp_update.summary.unwrap().impacted_count, 1);
    assert_eq!(
        resp_update.impacted_resources[0]
            .resource
            .as_ref()
            .unwrap()
            .provider_id,
        "api"
    );
    assert_eq!(resp_update.impacted_resources[0].impact_type, "DIRECT");

    // 3. SCALE on db -> db only has DEPENDS_ON incoming, SCALE requires CALLS => 0 impacted
    let req_scale = Request::new(AnalyzeImpactRequest {
        target: Some(proto_identity("kubernetes", "service", "db")),
        direction: "incoming".to_string(),
        max_depth: 3,
        workspace_id: "test-ws".to_string(),
        version_transition: None,
        proposed_change: Some(proto::ProposedChange {
            change_type: proto::ChangeType::Scale as i32,
            details: "scaling replicas".to_string(),
        }),
    });
    let resp_scale = answer_svc
        .analyze_impact(req_scale)
        .await
        .unwrap()
        .into_inner();
    assert_eq!(resp_scale.summary.unwrap().impacted_count, 0);
    let scale_assessment = resp_scale.change_assessment.unwrap();
    assert_eq!(
        scale_assessment.change_type,
        proto::ChangeType::Scale as i32
    );
    assert_eq!(scale_assessment.impact_nature, "POTENTIAL_IMPACT");
    let has_dep_explanation = scale_assessment.limitations.iter().any(|l| {
        l.contains("declarative dependencies (e.g. DEPENDS_ON)")
            && l.contains("no runtime CALLS relationships were observed")
    });
    assert!(
        has_dep_explanation,
        "limitations: {:?}",
        scale_assessment.limitations
    );

    // 3b. REPLACE on db -> reaches api (depth 1) only, frontend (depth 2) suppressed
    let req_replace = Request::new(AnalyzeImpactRequest {
        target: Some(proto_identity("kubernetes", "service", "db")),
        direction: "incoming".to_string(),
        max_depth: 3,
        workspace_id: "test-ws".to_string(),
        version_transition: None,
        proposed_change: Some(proto::ProposedChange {
            change_type: proto::ChangeType::Replace as i32,
            details: "replacing db instance".to_string(),
        }),
    });
    let resp_replace = answer_svc
        .analyze_impact(req_replace)
        .await
        .unwrap()
        .into_inner();
    assert_eq!(resp_replace.summary.unwrap().impacted_count, 1);
    assert_eq!(
        resp_replace.impacted_resources[0]
            .resource
            .as_ref()
            .unwrap()
            .provider_id,
        "api"
    );
    assert_eq!(resp_replace.impacted_resources[0].depth, 1);
    assert_eq!(resp_replace.impacted_resources[0].impact_type, "DIRECT");
    assert!(resp_replace.impacted_resources[0]
        .impact_reason
        .contains("transient rollover"));
    let replace_assessment = resp_replace.change_assessment.unwrap();
    assert_eq!(
        replace_assessment.change_type,
        proto::ChangeType::Replace as i32
    );

    // 3c. Legacy request without proposed_change -> change_assessment is None, impact_type is empty
    let req_legacy = Request::new(AnalyzeImpactRequest {
        target: Some(proto_identity("kubernetes", "service", "db")),
        direction: "incoming".to_string(),
        max_depth: 3,
        workspace_id: "test-ws".to_string(),
        version_transition: None,
        proposed_change: None,
    });
    let resp_legacy = answer_svc
        .analyze_impact(req_legacy)
        .await
        .unwrap()
        .into_inner();
    assert_eq!(resp_legacy.summary.unwrap().impacted_count, 2);
    assert!(resp_legacy.change_assessment.is_none());
    assert_eq!(resp_legacy.impacted_resources[0].impact_type, "");
    assert_eq!(resp_legacy.impacted_resources[0].impact_reason, "");

    // 4. Unspecified change_type -> must return InvalidArgument
    let req_unspecified = Request::new(AnalyzeImpactRequest {
        target: Some(proto_identity("kubernetes", "service", "db")),
        direction: "incoming".to_string(),
        max_depth: 3,
        workspace_id: "test-ws".to_string(),
        version_transition: None,
        proposed_change: Some(proto::ProposedChange {
            change_type: proto::ChangeType::Unspecified as i32,
            details: "".to_string(),
        }),
    });
    let err = answer_svc
        .analyze_impact(req_unspecified)
        .await
        .unwrap_err();
    assert_eq!(err.code(), Code::InvalidArgument);
    assert!(err.message().contains("cannot be unspecified"));

    // 5. Unsupported change_type integer -> must return InvalidArgument
    let req_invalid = Request::new(AnalyzeImpactRequest {
        target: Some(proto_identity("kubernetes", "service", "db")),
        direction: "incoming".to_string(),
        max_depth: 3,
        workspace_id: "test-ws".to_string(),
        version_transition: None,
        proposed_change: Some(proto::ProposedChange {
            change_type: 999,
            details: "".to_string(),
        }),
    });
    let err_invalid = answer_svc.analyze_impact(req_invalid).await.unwrap_err();
    assert_eq!(err_invalid.code(), Code::InvalidArgument);
    assert!(err_invalid.message().contains("unsupported change_type"));
}

#[tokio::test]
async fn test_rpc_invalidate_workspace() {
    let answer_svc = AnswerServiceImpl::default();

    // 1. Populate workspace A
    let load_req_a = Request::new(proto::LoadStateRequest {
        workspace_id: "ws-a".to_string(),
        relationships: vec![proto::Relationship {
            source: Some(proto_identity("kubernetes", "service", "cluster-1/default/frontend")),
            target: Some(proto_identity("kubernetes", "service", "cluster-1/default/backend")),
            kind: "CALLS".to_string(),
            category: "Invocation".to_string(),
        }],
        associations: vec![],
        evidence: vec![],
        observed_resources: vec![],
        diagnostics: vec![],
    });
    answer_svc.load_state(load_req_a).await.unwrap();

    // 2. Populate workspace B
    let load_req_b = Request::new(proto::LoadStateRequest {
        workspace_id: "ws-b".to_string(),
        relationships: vec![proto::Relationship {
            source: Some(proto_identity("kubernetes", "service", "cluster-1/default/auth")),
            target: Some(proto_identity("kubernetes", "service", "cluster-1/default/db")),
            kind: "CALLS".to_string(),
            category: "Invocation".to_string(),
        }],
        associations: vec![],
        evidence: vec![],
        observed_resources: vec![],
        diagnostics: vec![],
    });
    answer_svc.load_state(load_req_b).await.unwrap();

    // 3. Query workspace A -> must succeed
    let query_a = Request::new(AnalyzeImpactRequest {
        target: Some(proto_identity("kubernetes", "service", "cluster-1/default/backend")),
        direction: "incoming".to_string(),
        max_depth: 2,
        workspace_id: "ws-a".to_string(),
        version_transition: None,
        proposed_change: None,
    });
    let res_a = answer_svc.analyze_impact(query_a).await.unwrap().into_inner();
    assert_eq!(res_a.summary.unwrap().impacted_count, 1);

    // 4. Invalidate workspace A
    let inv_req = Request::new(proto::InvalidateWorkspaceRequest {
        workspace_id: "ws-a".to_string(),
    });
    let inv_resp = answer_svc.invalidate_workspace(inv_req).await.unwrap().into_inner();
    assert_eq!(inv_resp.workspace_id, "ws-a");
    assert!(inv_resp.invalidated);

    // 5. Query workspace A again -> must return FailedPrecondition (unmaterialized)
    let query_a2 = Request::new(AnalyzeImpactRequest {
        target: Some(proto_identity("kubernetes", "service", "cluster-1/default/backend")),
        direction: "incoming".to_string(),
        max_depth: 2,
        workspace_id: "ws-a".to_string(),
        version_transition: None,
        proposed_change: None,
    });
    let err_a = answer_svc.analyze_impact(query_a2).await.unwrap_err();
    assert_eq!(err_a.code(), Code::FailedPrecondition);

    // 6. Query workspace B -> must still succeed (tenant isolation preserved!)
    let query_b = Request::new(AnalyzeImpactRequest {
        target: Some(proto_identity("kubernetes", "service", "cluster-1/default/db")),
        direction: "incoming".to_string(),
        max_depth: 2,
        workspace_id: "ws-b".to_string(),
        version_transition: None,
        proposed_change: None,
    });
    let res_b = answer_svc.analyze_impact(query_b).await.unwrap().into_inner();
    assert_eq!(res_b.summary.unwrap().impacted_count, 1);
}
