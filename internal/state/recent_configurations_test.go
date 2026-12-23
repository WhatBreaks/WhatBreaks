package state_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/aaradhychinche-alt/WhatBreaks/internal/database"
	"github.com/aaradhychinche-alt/WhatBreaks/internal/state"
)

func TestRecentConfigurationsBoundedAndOrdered(t *testing.T) {
	forEachStore(t, func(t *testing.T, store state.Store, _ bool, _ database.DB) {
		ctx := context.Background()
		now := time.Now()
		workspace := fmt.Sprintf("configuration-history-%d", now.UnixNano())
		defer func() {
			if err := store.DeleteWorkspaceState(ctx, workspace); err != nil {
				t.Error(err)
			}
		}()
		subject := state.ResourceIdentity{Provider: "kubernetes", ResourceType: "deployment", ProviderID: "cluster/default/app"}
		var evidence []state.Evidence
		for i := range state.ConfigurationHistoryLimit + 3 {
			evidence = append(evidence, state.Evidence{
				ID: fmt.Sprint(i), Subject: subject, Source: state.EvidenceSource{Provider: subject.Provider},
				ObservedAt: now.Add(time.Duration(i) * time.Second), ObservationType: "CONFIGURATION", Data: []byte("{}"),
			})
		}
		foreign := evidence[len(evidence)-1]
		foreign.ID = "foreign"
		foreign.Subject.ResourceType = "pod"
		evidence = append(evidence, foreign)
		if err := store.SaveEvidence(ctx, workspace, evidence); err != nil {
			t.Fatal(err)
		}
		if _, err := store.RecentConfigurations(ctx, workspace, subject); !errors.Is(err, state.ErrResourceNotFound) {
			t.Fatalf("retained evidence for an absent resource must not be returned: %v", err)
		}
		// The resource is registered in this workspace after an older observation.
		if err := store.SaveResources(ctx, workspace, []state.Resource{
			{Identity: subject, FirstObservedAt: now.Add(time.Second), LastObservedAt: now.Add(30 * time.Second)},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := store.RecentConfigurations(ctx, workspace+"-other", subject); !errors.Is(err, state.ErrResourceNotFound) {
			t.Fatalf("other workspace unexpectedly has the resource: %v", err)
		}
		oldOnly := subject
		oldOnly.ProviderID = "cluster/default/recreated"
		historical := evidence[0]
		historical.ID, historical.Subject = "old-incarnation", oldOnly
		if err := store.SaveEvidence(ctx, workspace, []state.Evidence{historical}); err != nil {
			t.Fatal(err)
		}
		if err := store.SaveResources(ctx, workspace, []state.Resource{
			{Identity: oldOnly, FirstObservedAt: now.Add(time.Minute), LastObservedAt: now.Add(time.Minute)},
		}); err != nil {
			t.Fatal(err)
		}
		if history, err := store.RecentConfigurations(ctx, workspace, oldOnly); err != nil || len(history) != 0 {
			t.Fatalf("recreated resource must exclude pre-inventory evidence: %+v, %v", history, err)
		}
		recent, err := store.RecentConfigurations(ctx, workspace, subject)
		if err != nil {
			t.Fatal(err)
		}
		if len(recent) != state.ConfigurationHistoryLimit {
			t.Fatalf("expected %d observations, got %d", state.ConfigurationHistoryLimit, len(recent))
		}
		for i, row := range recent {
			if row.ID != fmt.Sprint(state.ConfigurationHistoryLimit+2-i) {
				t.Fatalf("unexpected evidence at position %d: %s", i, row.ID)
			}
		}
	})
}
