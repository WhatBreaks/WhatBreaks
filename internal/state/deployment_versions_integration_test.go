package state_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	corev1 "github.com/aaradhychinche-alt/WhatBreaks/gen/go/wb/core/v1"
	"github.com/aaradhychinche-alt/WhatBreaks/internal/api"
	"github.com/aaradhychinche-alt/WhatBreaks/internal/collector/k8s"
	"github.com/aaradhychinche-alt/WhatBreaks/internal/state"
)

func TestDeploymentVersionsThroughPostgresReconciliation(t *testing.T) {
	store, _, closeStore := initTestPostgresStore(t)
	defer closeStore()
	ctx := context.Background()
	const workspace = "00000000-0000-0000-0000-000000000017"
	const cluster = "version-regression"
	if err := store.DeleteWorkspaceState(ctx, workspace); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := store.DeleteWorkspaceState(ctx, workspace); err != nil {
			t.Error(err)
		}
	}()

	var evidence, laterEvidence []*corev1.Evidence
	var samplingAt, configAt, referenceAt time.Time
	synctest.Test(t, func(t *testing.T) {
		normalizer := k8s.NewNormalizer(cluster, workspace, "fixture")
		deployment := func(name string) []*corev1.Evidence {
			return normalizer.NormalizeDeployment(&k8s.Deployment{
				ObjectMeta: k8s.ObjectMeta{Name: name, Namespace: "default"},
				Spec: k8s.DeploymentSpec{Template: k8s.PodTemplateSpec{Spec: k8s.PodSpec{
					ServiceAccountName: "app-sa",
					Containers:         []k8s.Container{{Name: "app", Image: "registry.example:5000/app:1.2"}},
				}}},
			})
		}

		time.Sleep(100 * time.Millisecond)
		earlier := deployment("earlier")[0]
		time.Sleep(100 * time.Millisecond)
		samplingAt = time.Now().UTC()
		time.Sleep(150 * time.Millisecond)
		configAt = time.Now().UTC()
		fresh := deployment("fresh")[0]
		configOnly := deployment("config-only")[0]
		legacy := deployment("legacy")[0]
		legacy.ObservedAt = configAt.Format(time.RFC3339)
		time.Sleep(time.Second)
		referenceAt = time.Now().UTC()
		reference := deployment("fresh")[1]
		if fresh.ObservationType != k8s.ObservationConfiguration ||
			reference.ObservationType != k8s.ObservationResourceReference ||
			fresh.Subject.ProviderId != reference.Subject.ProviderId {
			t.Fatal("expected a normalized configuration and a later service-account reference for the same Deployment")
		}
		// Pass the reference first so the bounds also work for out-of-order batches.
		evidence = []*corev1.Evidence{reference, fresh, configOnly, legacy, earlier}
		time.Sleep(time.Second)
		laterEvidence = deployment("unrelated")
	})

	reconciler := state.NewReconciler(store, nil, nil, nil)
	reconcile := func(run string, started time.Time, observations []*corev1.Evidence) {
		t.Helper()
		_, err := reconciler.Reconcile(ctx, state.ObservationBatch{
			WorkspaceID: workspace, ClusterID: cluster, RunID: run,
			SamplingStartedAt: started, Evidence: observations,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	reconcile("initial", samplingAt, evidence)

	identity := state.ResourceIdentity{Provider: "kubernetes", ResourceType: "deployment", ProviderID: cluster + "/default/fresh"}
	resource, err := store.GetResource(ctx, workspace, identity)
	if err != nil {
		t.Fatal(err)
	}
	if !resource.FirstObservedAt.Equal(configAt) || !resource.LastObservedAt.Equal(referenceAt) {
		t.Errorf("inventory bounds = [%s, %s], want [%s, %s]", resource.FirstObservedAt, resource.LastObservedAt, configAt, referenceAt)
	}
	configurations, err := store.RecentConfigurations(ctx, workspace, identity)
	if err != nil {
		t.Fatal(err)
	}
	if len(configurations) != 1 || configurations[0].ID != evidence[1].Id || !configurations[0].ObservedAt.Equal(configAt) {
		t.Errorf("configuration query did not retain initial configuration at %s: %+v", configAt, configurations)
	}

	cfg := api.DefaultConfig()
	cfg.IsTest, cfg.Store, cfg.ConfiguredWorkspaceID = true, store, workspace
	handler := api.NewServer(cfg).Handler()
	versions := func(name string) (result struct {
		Current  string   `json:"current"`
		Observed []string `json:"observed"`
		Reason   string   `json:"reason"`
	}) {
		t.Helper()
		query := url.Values{"provider": {"kubernetes"}, "resource_type": {"deployment"}, "provider_id": {cluster + "/default/" + name}}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/resources/versions?"+query.Encode(), nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("version lookup for %s: %d %s", name, rec.Code, rec.Body.String())
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	for _, name := range []string{"fresh", "config-only"} {
		if result := versions(name); result.Current != "1.2" {
			t.Errorf("%s: want current 1.2 from configuration within the first sampling second, got %+v", name, result)
		}
	}
	if result := versions("legacy"); result.Current != "" || len(result.Observed) != 1 ||
		result.Observed[0] != "1.2" || !strings.Contains(result.Reason, "whole-second") {
		t.Errorf("legacy observation overlapping a fractional sampling start must remain history: %+v", result)
	}

	if result := versions("earlier"); result.Current != "" || len(result.Observed) != 1 ||
		result.Observed[0] != "1.2" || !strings.Contains(result.Reason, "predates") {
		t.Errorf("precise evidence captured before sampling in the same second must remain history: %+v", result)
	}

	// A later authoritative run leaves the Deployment in inventory but makes its earlier configuration stale.
	reconcile("later", referenceAt.Add(500*time.Millisecond), laterEvidence)
	if result := versions("fresh"); result.Current != "" || len(result.Observed) != 1 ||
		result.Observed[0] != "1.2" || !strings.Contains(result.Reason, "predates") {
		t.Errorf("older precise evidence must remain history after the authority advances: %+v", result)
	}
}
