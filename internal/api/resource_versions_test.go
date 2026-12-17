package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aaradhychinche-alt/WhatBreaks/internal/state"
)

func TestDeclaredImageVersion(t *testing.T) {
	for _, tc := range []struct{ data, tag string }{
		{`{"images":["registry.example:5000/team/app:v1.2"]}`, "v1.2"},
		{`{"images":["registry.example:5000/team/app"]}`, ""},
		{`{"images":["app:1.2","app:1.2"]}`, "1.2"},
		{`{"images":["app:1.2","sidecar:1.2"]}`, ""},
		{`{"images":["app:1.2@sha256:abcd"]}`, ""},
		{`{"images":["app@sha256:abcd"]}`, ""},
		{`{"images":["app:latest"]}`, ""},
		{`{"images":["app:1.2-alpine"]}`, ""},
		{`{}`, ""},
	} {
		_, tag, reason := declaredImageVersion([]byte(tc.data))
		if tag != tc.tag || (tag == "") != (reason != "") {
			t.Errorf("%s: tag=%q reason=%q, want tag=%q", tc.data, tag, reason, tc.tag)
		}
	}
}

func TestResourceVersionsScopeAndHistory(t *testing.T) {
	const workspace = "00000000-0000-0000-0000-000000000001"
	const otherWorkspace = "00000000-0000-0000-0000-000000000002"
	subject := state.ResourceIdentity{Provider: "kubernetes", ResourceType: "deployment", ProviderID: "cluster/default/app"}
	otherSubject := subject
	otherSubject.ResourceType = "pod"
	ctx := context.Background()
	store := state.NewMemoryStore()
	now := time.Now()
	empty := subject
	empty.ProviderID = "cluster/default/empty"
	if err := store.SaveResources(ctx, workspace, []state.Resource{
		{Identity: subject, FirstObservedAt: now, LastObservedAt: now},
		{Identity: empty, FirstObservedAt: now, LastObservedAt: now},
	}); err != nil {
		t.Fatal(err)
	}
	add := func(ws, id string, identity state.ResourceIdentity, seconds int, image string) {
		t.Helper()
		data, _ := json.Marshal(map[string][]string{"images": {image}})
		err := store.SaveEvidence(ctx, ws, []state.Evidence{{
			ID: id, Subject: identity, Source: state.EvidenceSource{Provider: "kubernetes"},
			ObservationType: "CONFIGURATION", ObservedAt: now.Add(time.Duration(seconds) * time.Second), Data: data,
		}})
		if err != nil {
			t.Fatal(err)
		}
	}
	add(workspace, "oldest", subject, 1, "registry:5000/app:2.0")
	add(workspace, "elsewhere", subject, 2, "registry:5001/app:9.0")
	add(workspace, "duplicate", subject, 3, "registry:5000/app:2.0")
	add(workspace, "older", subject, 4, "registry:5000/app:1.8")
	add(workspace, "current", subject, 5, "registry:5000/app:1.9")
	add(workspace, "pod", otherSubject, 6, "registry:5000/app:8.0")
	add(otherWorkspace, "elsewhere-workspace", subject, 6, "registry:5000/app:7.0")
	absent := subject
	absent.ProviderID = "cluster/default/deleted"
	add(workspace, "deleted", absent, 6, "registry:5000/app:8.0")
	otherNamespace := subject
	otherNamespace.ProviderID = "cluster/other/app"
	add(workspace, "namespace", otherNamespace, 6, "registry:5000/app:8.0")

	cfg := DefaultConfig()
	cfg.IsTest, cfg.Store, cfg.ConfiguredWorkspaceID = true, store, workspace
	url := "/api/v1/resources/versions?provider=kubernetes&resource_type=deployment&provider_id=cluster/default/app"
	handler := NewServer(cfg).Handler()
	get := func(path, ws string, status int) resourceVersions {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("X-Workspace-ID", ws)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
		var result resourceVersions
		if status == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}

	get(url, otherWorkspace, http.StatusForbidden)
	get(strings.Replace(url, "cluster/default/app", absent.ProviderID, 1), workspace, http.StatusNotFound)
	get(strings.Replace(url, "cluster/default/app", "default/app", 1), workspace, http.StatusBadRequest)
	get(strings.Replace(url, "resource_type=deployment", "resource_type=pod", 1), workspace, http.StatusBadRequest)
	get(strings.Replace(url, "provider=kubernetes", "provider=unknown", 1), workspace, http.StatusBadRequest)
	result := get(strings.Replace(url, "cluster/default/app", empty.ProviderID, 1), workspace, http.StatusOK)
	if result.Current != "" || result.Reason == "" || result.Observed == nil || len(result.Observed) != 0 {
		t.Fatalf("unexpected empty history: %+v", result)
	}
	result = get(url, workspace, http.StatusOK)
	if result.Current != "1.9" || !reflect.DeepEqual(result.Observed, []string{"1.8", "2.0"}) {
		t.Fatalf("unexpected version history: %+v", result)
	}

	if cfg.TagSource != nil || result.Catalog.Status != tagCatalogNotConfigured ||
		result.Catalog.Tags == nil || len(result.Catalog.Tags) != 0 {
		t.Fatalf("default server should have no source and report an unconfigured catalog: %+v", result.Catalog)
	}

	wantQuery := TagQuery{
		WorkspaceID: workspace, Deployment: subject, Repository: "registry:5000/app", Limit: tagSourceLimit,
	}
	fixture := &tagSourceFixture{tags: map[TagQuery][]string{wantQuery: {"2.1", "latest"}}}
	cfg.TagSource = fixture
	handler = NewServer(cfg).Handler()
	get(url, otherWorkspace, http.StatusForbidden)
	get(strings.Replace(url, "cluster/default/app", absent.ProviderID, 1), workspace, http.StatusNotFound)
	get(strings.Replace(url, "cluster/default/app", otherNamespace.ProviderID, 1), workspace, http.StatusNotFound)
	get(strings.Replace(url, "resource_type=deployment", "resource_type=pod", 1), workspace, http.StatusBadRequest)
	emptyResult := get(strings.Replace(url, "cluster/default/app", empty.ProviderID, 1), workspace, http.StatusOK)
	if emptyResult.Catalog.Status != tagCatalogUnavailable || len(fixture.queries) != 0 {
		t.Fatalf("invalid scope or missing declaration reached the source: %+v, queries: %+v", emptyResult, fixture.queries)
	}
	withTags := get(url+"&repository="+neturl.QueryEscape("https://outside.example/app"), workspace, http.StatusOK)
	if !reflect.DeepEqual(fixture.queries, []TagQuery{wantQuery}) {
		t.Fatalf("unexpected metadata query: %+v", fixture.queries)
	}
	if withTags.Catalog.Status != tagCatalogAvailable || !reflect.DeepEqual(withTags.Catalog.Tags, []string{"2.1", "latest"}) ||
		withTags.Current != result.Current || !reflect.DeepEqual(withTags.Observed, result.Observed) {
		t.Fatalf("catalog metadata must be separate from declaration history: %+v", withTags)
	}

	fixture.tags = nil
	withEmptyCatalog := get(url, workspace, http.StatusOK)
	if withEmptyCatalog.Catalog.Status != tagCatalogAvailable || withEmptyCatalog.Catalog.Tags == nil || len(withEmptyCatalog.Catalog.Tags) != 0 {
		t.Fatalf("empty successful lookup must return available with an empty array: %+v", withEmptyCatalog)
	}

	fixture.err = errors.New("fixture unavailable")
	withUnavailableCatalog := get(url, workspace, http.StatusOK)
	if withUnavailableCatalog.Catalog.Status != tagCatalogUnavailable || len(withUnavailableCatalog.Catalog.Tags) != 0 ||
		withUnavailableCatalog.Current != result.Current || !reflect.DeepEqual(withUnavailableCatalog.Observed, result.Observed) {
		t.Fatalf("source failure must preserve history: %+v", withUnavailableCatalog)
	}
	queryCount := len(fixture.queries)

	// An authoritative run can omit a Deployment that remains in the inventory.
	if _, err := store.ReconcileAuthoritativeBatch(ctx, state.AuthoritativeBatchParams{
		WorkspaceID: workspace, ClusterID: "cluster", RunID: "later-sample",
		SamplingStartedAt: now.Add(6 * time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	result = get(url, workspace, http.StatusOK)
	if result.Current != "" || !strings.Contains(result.Reason, "predates") ||
		!reflect.DeepEqual(result.Observed, []string{"1.9", "1.8", "2.0"}) {
		t.Fatalf("retained inventory must not promote stale evidence: %+v", result)
	}

	add(workspace, "digest", subject, 7, "registry:5000/app@sha256:abcd")
	result = get(url, workspace, http.StatusOK)
	if result.Current != "" || result.Reason == "" || !reflect.DeepEqual(result.Observed, []string{"1.9", "1.8", "2.0"}) {
		t.Fatalf("digest must keep current unknown while preserving matching history: %+v", result)
	}
	add(workspace, "tied", subject, 7, "registry:5000/app:3.0")
	result = get(url, workspace, http.StatusOK)
	if result.Current != "" || len(result.Observed) != 0 || result.Reason == "" {
		t.Fatalf("conflicting latest observations must be unknown: %+v", result)
	}
	if len(fixture.queries) != queryCount {
		t.Fatalf("stale, digest-only, or conflicting declarations reached the source: %+v", fixture.queries)
	}
}
