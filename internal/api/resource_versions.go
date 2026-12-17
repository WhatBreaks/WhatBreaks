package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/aaradhychinche-alt/WhatBreaks/internal/state"
)

type resourceVersions struct {
	Current    string     `json:"current,omitempty"`
	Observed   []string   `json:"observed"`
	Reason     string     `json:"reason,omitempty"`
	Catalog    tagCatalog `json:"catalog"`
	repository string
}

func (s *Server) handleResourceVersions() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.Store == nil {
			writeErrorResponse(w, http.StatusServiceUnavailable, "State persistence store is not configured", "STORE_UNAVAILABLE")
			return
		}
		wsID, err := extractAndAuthorizeWorkspace(r, s.cfg.WorkspaceAuthorizer, s.cfg.ConfiguredWorkspaceID)
		if err != nil {
			handleWorkspaceAuthError(w, err)
			return
		}
		query := r.URL.Query()
		subject := state.ResourceIdentity{
			Provider: query.Get("provider"), ResourceType: query.Get("resource_type"), ProviderID: query.Get("provider_id"),
		}
		if subject.Provider != "kubernetes" || subject.ResourceType != state.TypeDeployment {
			writeErrorResponse(w, http.StatusBadRequest, "Select a Kubernetes Deployment", "VALIDATION_ERROR")
			return
		}
		class, err := state.ClassifyKubernetesProviderID(subject.ResourceType, subject.ProviderID)
		if err != nil || !class.IsCanonical {
			writeErrorResponse(w, http.StatusBadRequest, "Select a Deployment with a canonical identity", "VALIDATION_ERROR")
			return
		}
		evidence, err := s.cfg.Store.RecentConfigurations(r.Context(), wsID, subject)
		if errors.Is(err, state.ErrResourceNotFound) {
			writeErrorResponse(w, http.StatusNotFound, "Deployment not found in workspace inventory", "RESOURCE_NOT_FOUND")
			return
		}
		if err != nil {
			s.logger.Error("Failed to load version evidence", "workspace_id", wsID, "error", err)
			writeErrorResponse(w, http.StatusInternalServerError, "Failed to load version evidence", "INTERNAL_ERROR")
			return
		}
		versions := observedResourceVersions(evidence)
		if versions.Current != "" {
			authority, err := s.cfg.Store.GetWorkspaceAuthority(r.Context(), wsID, class.Cluster)
			if err != nil && !errors.Is(err, state.ErrAuthorityNotFound) {
				s.logger.Error("Failed to load discovery authority for version evidence", "workspace_id", wsID, "error", err)
				writeErrorResponse(w, http.StatusInternalServerError, "Failed to load version evidence", "INTERNAL_ERROR")
				return
			}
			// Inventory entries can outlive their latest discovery observation.
			if authority != nil && evidence[0].ObservedAt.Before(authority.AuthoritativeSamplingStartedAt) {
				versions.Observed = append([]string{versions.Current}, versions.Observed...)
				versions.Current = ""
				versions.Reason = "The latest declared tag predates the most recent cluster sampling."
				// A whole-second timestamp can represent any instant within that second.
				// If sampling started within the same second, the record cannot establish freshness.
				if evidence[0].ObservedAt.Equal(authority.AuthoritativeSamplingStartedAt.Truncate(time.Second)) {
					versions.Reason = "A whole-second observation overlaps the latest cluster sampling start."
				}
			}
		}

		versions.Catalog = s.loadTagCatalog(r.Context(), wsID, subject, versions)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(versions)
	}
}

var imageRepository = regexp.MustCompile(`^[a-z0-9]+(?:[._-]+[a-z0-9]+)*(?::[0-9]+)?(?:/[a-z0-9]+(?:[._-]+[a-z0-9]+)*)*$`)
var dottedImageTag = regexp.MustCompile(`^[vV]?[0-9]+(?:\.[0-9]+)*$`)

func declaredImageVersion(data []byte) (repository, tag, reason string) {
	var config struct {
		Images []string `json:"images"`
	}
	if json.Unmarshal(data, &config) != nil || len(config.Images) == 0 {
		return "", "", "The latest configuration has no recorded images."
	}
	ref := config.Images[0]
	for _, image := range config.Images[1:] {
		if image != ref {
			return "", "", "The latest configuration declares multiple distinct images."
		}
	}
	name, _, hasDigest := strings.Cut(ref, "@")
	repository = name
	separator := strings.LastIndexByte(name, ':')
	if separator > strings.LastIndexByte(name, '/') && separator > 0 {
		repository, tag = name[:separator], name[separator+1:]
	}
	if !imageRepository.MatchString(repository) {
		return "", "", "The latest image repository could not be identified."
	}
	if hasDigest {
		return repository, "", "The latest image reference includes a digest."
	}
	if tag == "" {
		return repository, "", "The latest image has no explicit tag."
	}
	if len(tag) > 128 || !dottedImageTag.MatchString(tag) {
		return repository, "", "The latest image has no explicit dotted version tag."
	}
	for _, part := range strings.Split(strings.TrimLeft(tag, "vV"), ".") {
		if _, err := strconv.ParseUint(part, 10, 64); err != nil {
			return repository, "", "The latest image tag exceeds the supported version range."
		}
	}
	return repository, tag, ""
}

// Evidence is ordered newest first by the store. Tied latest observations must agree.
func observedResourceVersions(evidence []state.Evidence) resourceVersions {
	result := resourceVersions{Observed: []string{}}
	if len(evidence) == 0 {
		result.Reason = "No Deployment configuration was recorded."
		return result
	}
	repository, current, reason := declaredImageVersion(evidence[0].Data)
	for _, observation := range evidence[1:] {
		if !observation.ObservedAt.Equal(evidence[0].ObservedAt) {
			break
		}
		repo, tag, why := declaredImageVersion(observation.Data)
		if repo != repository || tag != current || why != reason {
			result.Reason = "The latest configurations disagree about the image version."
			return result
		}
	}
	if len(evidence) == state.ConfigurationHistoryLimit && evidence[len(evidence)-1].ObservedAt.Equal(evidence[0].ObservedAt) {
		result.Reason = "Too many configurations share the latest observation time."
		return result
	}
	result.Current, result.Reason, result.repository = current, reason, repository
	if repository == "" {
		return result
	}
	seen := map[string]bool{current: true}
	for _, observation := range evidence[1:] {
		repo, tag, _ := declaredImageVersion(observation.Data)
		if repo == repository && tag != "" && !seen[tag] {
			result.Observed = append(result.Observed, tag)
			seen[tag] = true
		}
	}
	return result
}
