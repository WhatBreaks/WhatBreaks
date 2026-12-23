package api

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/aaradhychinche-alt/WhatBreaks/internal/state"
)

type tagSourceFixture struct {
	tags    map[TagQuery][]string
	err     error
	queries []TagQuery
}

func (f *tagSourceFixture) ListTags(_ context.Context, query TagQuery) ([]string, error) {
	f.queries = append(f.queries, query)
	return f.tags[query], f.err
}

type tagSourceFunc func(context.Context, TagQuery) ([]string, error)

func (f tagSourceFunc) ListTags(ctx context.Context, query TagQuery) ([]string, error) {
	return f(ctx, query)
}

func TestTagCatalogBounds(t *testing.T) {
	tags := []string{"1.2", "1.2", "release-1", "bad/tag", strings.Repeat("x", 129)}
	for len(tags) < tagSourceLimit {
		tags = append(tags, fmt.Sprintf("v%d", len(tags)))
	}
	tags = append(tags, "beyond-limit")
	expected := append([]string{"1.2", "release-1"}, tags[5:tagSourceLimit]...)
	cfg := DefaultConfig()
	cfg.TagSource = tagSourceFunc(func(_ context.Context, query TagQuery) ([]string, error) {
		if query.Limit != tagSourceLimit {
			t.Fatalf("unexpected query limit: %d", query.Limit)
		}
		return tags, nil
	})
	server := Server{cfg: cfg}
	versions := resourceVersions{Current: "1.0", repository: "registry.example:5000/app"}
	got := server.loadTagCatalog(context.Background(), "workspace", state.ResourceIdentity{}, versions)
	if got.Status != tagCatalogAvailable || !reflect.DeepEqual(got.Tags, expected) {
		t.Fatalf("unexpected bounded metadata: %+v", got)
	}

	server.cfg.TagSource = tagSourceFunc(func(context.Context, TagQuery) ([]string, error) {
		t.Fatal("an invalid repository must never reach the source")
		return nil, nil
	})
	for _, repository := range []string{"", strings.Repeat("x", repositoryLimit+1)} {
		versions.repository = repository
		if got := server.loadTagCatalog(context.Background(), "workspace", state.ResourceIdentity{}, versions); got.Status != tagCatalogUnavailable {
			t.Fatalf("unexpected status for invalid repository: %+v", got)
		}
	}
}

func TestTagCatalogDeadlineAndCancellation(t *testing.T) {
	for _, tc := range []struct {
		name        string
		cancelAfter time.Duration
		wantErr     error
	}{
		{"deadline", 0, context.DeadlineExceeded},
		{"request cancellation", 100 * time.Millisecond, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				start := time.Now()
				if tc.cancelAfter != 0 {
					time.AfterFunc(tc.cancelAfter, cancel)
				}
				cfg := DefaultConfig()
				cfg.TagSource = tagSourceFunc(func(ctx context.Context, _ TagQuery) ([]string, error) {
					deadline, ok := ctx.Deadline()
					if !ok || !deadline.Equal(start.Add(tagSourceTimeout)) {
						t.Fatalf("unexpected source deadline: %v", deadline)
					}
					<-ctx.Done()
					if !errors.Is(ctx.Err(), tc.wantErr) {
						t.Fatalf("source context ended with %v, want %v", ctx.Err(), tc.wantErr)
					}
					// Tags returned after cancellation must be discarded even if the source reports success.
					return []string{"late"}, nil
				})
				server := Server{cfg: cfg}
				got := server.loadTagCatalog(ctx, "workspace", state.ResourceIdentity{}, resourceVersions{Current: "1.0", repository: "app"})
				if got.Status != tagCatalogUnavailable || len(got.Tags) != 0 {
					t.Fatalf("unexpected result after cancellation: %+v", got)
				}
			})
		})
	}
}
