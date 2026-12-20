package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	corev1 "github.com/aaradhychinche-alt/WhatBreaks/gen/go/wb/core/v1"
	"github.com/aaradhychinche-alt/WhatBreaks/internal/collector/k8s"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func TestNormalizedDeploymentReferences(t *testing.T) {
	client, _ := spawnServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	const workspace = "deployment-reference-test"
	const cluster = "fixture-cluster"
	normalizer := k8s.NewNormalizer(cluster, workspace, "fixture-collector")
	evidence := normalizer.NormalizeDeployment(&k8s.Deployment{
		ObjectMeta: k8s.ObjectMeta{Name: "web", Namespace: "production"},
		Spec: k8s.DeploymentSpec{Template: k8s.PodTemplateSpec{Spec: k8s.PodSpec{
			ServiceAccountName: "web-account",
			Volumes: []k8s.Volume{{
				Name:      "settings",
				ConfigMap: &k8s.ConfigMapVolumeSource{Name: "web-config"},
			}},
		}}},
	})

	var references []*corev1.Evidence
	for _, ev := range evidence {
		if ev.GetObservationType() == "RESOURCE_REFERENCE" {
			references = append(references, ev)
		}
	}
	if len(references) != 2 {
		t.Fatalf("expected ConfigMap and ServiceAccount references, got %d", len(references))
	}
	configRef, accountRef := references[0], references[1]
	duplicate := proto.CloneOf(configRef)
	malformed := proto.CloneOf(configRef)
	malformed.Data = []byte(`{"reference_type":"config_map_ref","target":false}`)
	missing := proto.CloneOf(configRef)
	missing.Data = []byte(`{"reference_type":"config_map_ref","target":null}`)
	evidence = append(evidence, duplicate, malformed, missing)
	for i, ev := range evidence {
		ev.Id = fmt.Sprintf("550e8400-e29b-41d4-a716-%012d", i+1)
		ev.ObservedAt = "2026-01-02T03:04:05Z"
	}
	// Feed the two observations for the same edge out of evidence-ID order.
	slices.Reverse(evidence)

	discovery, err := client.RunDiscoveryWithEvidence(ctx, evidence)
	if err != nil {
		t.Fatal(err)
	}
	results := discovery.GetResults()
	if len(results) != 4 || results[0].GetInsufficient() == nil ||
		!strings.Contains(results[1].GetInvalid().GetDescription(), malformed.Id+" has malformed 'target'") {
		t.Fatalf("unexpected discovery outcomes: %v", results)
	}

	deployment := k8s.BuildIdentity(cluster, k8s.TypeDeployment, "production", "web")
	config := k8s.BuildIdentity(cluster, k8s.TypeConfigMap, "production", "web-config")
	account := k8s.BuildIdentity(cluster, k8s.TypeServiceAccount, "production", "web-account")
	expected := []struct {
		target *corev1.ResourceIdentity
		ids    []string
	}{
		{config, []string{configRef.Id, duplicate.Id}},
		{account, []string{accountRef.Id}},
	}
	load := &corev1.LoadStateRequest{WorkspaceId: workspace, Evidence: evidence}
	for i, want := range expected {
		discovered := results[i+2].GetDiscovered()
		rel := discovered.GetRelationship()
		ids := discovered.GetSupportingEvidenceIds()
		if !proto.Equal(rel.GetSource(), deployment) || !proto.Equal(rel.GetTarget(), want.target) ||
			rel.GetKind() != "DEPENDS_ON" || rel.GetCategory() != "Dependency" {
			t.Fatalf("unexpected edge %d: %v", i, discovered)
		}
		if !slices.Equal(ids, want.ids) {
			t.Fatalf("edge %d evidence IDs = %v, want %v", i, ids, want.ids)
		}
		load.Relationships = append(load.Relationships, rel)
		load.Associations = append(load.Associations, &corev1.RelationshipEvidence{Relationship: rel, EvidenceIds: ids})
	}

	loaded, err := client.LoadState(ctx, load)
	if err != nil {
		t.Fatal(err)
	}
	impact, err := client.AnalyzeImpact(ctx, &corev1.AnalyzeImpactRequest{
		WorkspaceId: workspace, Target: config, Direction: "incoming", MaxDepth: 3,
		ProposedChange: &corev1.ProposedChange{ChangeType: corev1.ChangeType_CHANGE_TYPE_UPDATE},
	})
	if err != nil {
		t.Fatal(err)
	}
	impacted := impact.GetImpactedResources()
	if len(impacted) != 1 || !proto.Equal(impacted[0].GetResource(), deployment) {
		t.Fatalf("ConfigMap update should reach the Deployment: %v", impact)
	}
	graph, err := client.AnalyzeImpact(ctx, &corev1.AnalyzeImpactRequest{
		WorkspaceId: workspace, Target: deployment, Direction: "outgoing", MaxDepth: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if loaded.GetRelationshipsLoaded() != 2 || loaded.GetProvenanceLinksLoaded() != 3 ||
		len(graph.GetRelationships()) != 2 {
		t.Fatalf("expected both edges and all provenance links in the loaded graph: %v / %v", loaded, graph)
	}
	for _, snapshot := range []struct {
		name    string
		message proto.Message
	}{
		{"discovery", discovery},
		{"load", loaded},
		{"graph", graph},
		{"impact", impact},
	} {
		data, err := protojson.Marshal(snapshot.message)
		if err != nil {
			t.Fatal(err)
		}
		compact, err := json.Marshal(json.RawMessage(data))
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("parity %s %s", snapshot.name, compact)
	}
}
