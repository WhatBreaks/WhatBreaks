package api

import (
	"context"
	"regexp"
	"time"

	"github.com/aaradhychinche-alt/WhatBreaks/internal/state"
)

const (
	tagSourceTimeout = time.Second
	tagSourceLimit   = 100
	repositoryLimit  = 255
)

// TagQuery identifies a discovered repository in the authorized Deployment scope.
type TagQuery struct {
	WorkspaceID string
	Deployment  state.ResourceIdentity
	Repository  string
	Limit       int
}

// TagSource supplies tag metadata only. Implementations must honor the context
// deadline and cancellation and return at most query.Limit tags.
type TagSource interface {
	ListTags(ctx context.Context, query TagQuery) ([]string, error)
}

type tagCatalogStatus string

const (
	tagCatalogNotConfigured tagCatalogStatus = "not_configured"
	tagCatalogAvailable     tagCatalogStatus = "available"
	tagCatalogUnavailable   tagCatalogStatus = "unavailable"
)

type tagCatalog struct {
	Status tagCatalogStatus `json:"status"`
	Tags   []string         `json:"tags"`
}

var tagName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

func (s *Server) loadTagCatalog(ctx context.Context, workspaceID string, deployment state.ResourceIdentity, versions resourceVersions) tagCatalog {
	result := tagCatalog{Status: tagCatalogNotConfigured, Tags: []string{}}
	if s.cfg.TagSource == nil {
		return result
	}

	result.Status = tagCatalogUnavailable
	if ctx.Err() != nil || versions.Current == "" || versions.repository == "" || len(versions.repository) > repositoryLimit {
		return result
	}

	ctx, cancel := context.WithTimeout(ctx, tagSourceTimeout)
	defer cancel()
	tags, err := s.cfg.TagSource.ListTags(ctx, TagQuery{
		WorkspaceID: workspaceID,
		Deployment:  deployment,
		Repository:  versions.repository,
		Limit:       tagSourceLimit,
	})
	if err != nil || ctx.Err() != nil {
		return result
	}

	result.Status = tagCatalogAvailable
	seen := make(map[string]struct{})
	for _, tag := range tags[:min(len(tags), tagSourceLimit)] {
		if len(tag) > 128 || !tagName.MatchString(tag) {
			continue
		}
		if _, duplicate := seen[tag]; duplicate {
			continue
		}
		seen[tag] = struct{}{}
		result.Tags = append(result.Tags, tag)
	}
	return result
}
