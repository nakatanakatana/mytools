package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestCleanupPackageProtectsTaggedMultiArchAndRecentVersions(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	oldTime := now.Add(-10 * 24 * time.Hour)
	recentTime := now.Add(-2 * 24 * time.Hour)

	var deletedIDs []string
	var apiServer *httptest.Server
	apiServer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/users/alice/packages/container/mytools/versions":
			page := r.URL.Query().Get("page")
			if page == "" || page == "1" {
				w.Header().Set("Link", `<`+apiServer.URL+`/users/alice/packages/container/mytools/versions?per_page=100&page=2>; rel="next"`)
				_ = json.NewEncoder(w).Encode([]packageVersion{
					{
						ID:        1,
						Name:      "sha256:tagged-index",
						UpdatedAt: oldTime,
						Metadata:  packageMetadata{Container: containerMetadata{Tags: []string{"latest"}}},
					},
					{
						ID:        2,
						Name:      "sha256:child-amd64",
						UpdatedAt: oldTime,
					},
					{
						ID:        3,
						Name:      "sha256:nested-index",
						UpdatedAt: oldTime,
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode([]packageVersion{
				{
					ID:        4,
					Name:      "sha256:nested-leaf",
					UpdatedAt: oldTime,
				},
				{
					ID:        5,
					Name:      "sha256:recent-untagged",
					UpdatedAt: recentTime,
				},
				{
					ID:        6,
					Name:      "sha256:old-orphan",
					UpdatedAt: oldTime,
				},
			})
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/users/alice/packages/container/mytools/versions/"):
			id := strings.TrimPrefix(r.URL.Path, "/users/alice/packages/container/mytools/versions/")
			deletedIDs = append(deletedIDs, id)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiServer.Close()

	registryServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_ = json.NewEncoder(w).Encode(map[string]string{"token": "registry-jwt"})
		case "/v2/alice/mytools/manifests/sha256:tagged-index":
			if r.Header.Get("Authorization") != "Bearer registry-jwt" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			_ = json.NewEncoder(w).Encode(manifestIndex{
				Manifests: []manifestDescriptor{
					{Digest: "sha256:child-amd64"},
					{Digest: "sha256:nested-index"},
				},
			})
		case "/v2/alice/mytools/manifests/sha256:child-amd64":
			_ = json.NewEncoder(w).Encode(manifestIndex{})
		case "/v2/alice/mytools/manifests/sha256:nested-index":
			_ = json.NewEncoder(w).Encode(manifestIndex{
				Manifests: []manifestDescriptor{
					{Digest: "sha256:nested-leaf"},
				},
			})
		case "/v2/alice/mytools/manifests/sha256:nested-leaf":
			_ = json.NewEncoder(w).Encode(manifestIndex{})
		default:
			http.NotFound(w, r)
		}
	}))
	defer registryServer.Close()

	c := &cleaner{
		httpClient:  apiServer.Client(),
		apiBaseURL:  apiServer.URL,
		registryURL: registryServer.URL,
		owner:       "alice",
		accountType: "user",
		token:       "test-token",
		now:         func() time.Time { return now },
	}

	deleted, err := c.cleanupPackage(t.Context(), "mytools", 7*24*time.Hour, false)
	if err != nil {
		t.Fatalf("cleanupPackage() error = %v", err)
	}
	if deleted != 1 {
		t.Fatalf("deleted = %d, want 1", deleted)
	}
	if !slices.Equal(deletedIDs, []string{"6"}) {
		t.Fatalf("deletedIDs = %v, want [6]", deletedIDs)
	}
}

func TestCleanupPackageDryRunDoesNotDelete(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	oldTime := now.Add(-10 * 24 * time.Hour)

	deleteCalled := false
	apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode([]packageVersion{
				{ID: 10, Name: "sha256:old-orphan", UpdatedAt: oldTime},
			})
		case http.MethodDelete:
			deleteCalled = true
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer apiServer.Close()

	registryServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"token": "registry-jwt"})
	}))
	defer registryServer.Close()

	c := &cleaner{
		httpClient:  apiServer.Client(),
		apiBaseURL:  apiServer.URL,
		registryURL: registryServer.URL,
		owner:       "alice",
		accountType: "user",
		token:       "test-token",
		now:         func() time.Time { return now },
	}

	deleted, err := c.cleanupPackage(t.Context(), "mytools", 7*24*time.Hour, true)
	if err != nil {
		t.Fatalf("cleanupPackage() error = %v", err)
	}
	if deleted != 1 {
		t.Fatalf("deleted (would delete) = %d, want 1", deleted)
	}
	if deleteCalled {
		t.Fatal("DELETE was called during dry-run")
	}
}

func TestCleanupPackageAbortsOnManifestFetchFailure(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	oldTime := now.Add(-10 * 24 * time.Hour)

	deleteCalled := false
	apiServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode([]packageVersion{
				{
					ID:        1,
					Name:      "sha256:tagged-index",
					UpdatedAt: oldTime,
					Metadata:  packageMetadata{Container: containerMetadata{Tags: []string{"latest"}}},
				},
				{
					ID:        2,
					Name:      "sha256:child-amd64",
					UpdatedAt: oldTime,
				},
			})
		case http.MethodDelete:
			deleteCalled = true
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer apiServer.Close()

	registryServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			_ = json.NewEncoder(w).Encode(map[string]string{"token": "registry-jwt"})
			return
		}
		http.Error(w, "internal error", http.StatusInternalServerError)
	}))
	defer registryServer.Close()

	c := &cleaner{
		httpClient:  apiServer.Client(),
		apiBaseURL:  apiServer.URL,
		registryURL: registryServer.URL,
		owner:       "alice",
		accountType: "user",
		token:       "test-token",
		now:         func() time.Time { return now },
	}

	if _, err := c.cleanupPackage(t.Context(), "mytools", 7*24*time.Hour, false); err == nil {
		t.Fatal("cleanupPackage() error = nil, want an error when manifest fetch fails")
	}
	if deleteCalled {
		t.Fatal("DELETE was called despite manifest fetch failure")
	}
}

func TestCleanupWorkflowCoversAllPublishedImagesWithoutThirdPartyActions(t *testing.T) {
	t.Parallel()

	type publishWorkflow struct {
		Jobs struct {
			Merge struct {
				Strategy struct {
					Matrix struct {
						Image []string `yaml:"image"`
					} `yaml:"matrix"`
				} `yaml:"strategy"`
			} `yaml:"merge"`
		} `yaml:"jobs"`
	}
	type cleanupWorkflow struct {
		Jobs map[string]struct {
			Steps []struct {
				Uses string `yaml:"uses"`
				Run  string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}

	publishData, err := os.ReadFile("../../.github/workflows/publish-docker-image.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var pub publishWorkflow
	if err := yaml.Unmarshal(publishData, &pub); err != nil {
		t.Fatalf("parse publish workflow: %v", err)
	}

	cleanupData, err := os.ReadFile("../../.github/workflows/cleanup-docker-images.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var clean cleanupWorkflow
	if err := yaml.Unmarshal(cleanupData, &clean); err != nil {
		t.Fatalf("parse cleanup workflow: %v", err)
	}

	var foundScriptRun bool
	var runCmd string
	for _, job := range clean.Jobs {
		for _, step := range job.Steps {
			if step.Uses != "" && !strings.HasPrefix(step.Uses, "actions/checkout@") {
				t.Errorf("unexpected external action %q in cleanup workflow", step.Uses)
			}
			if strings.Contains(step.Run, "./scripts/cleanup-ghcr-packages") {
				foundScriptRun = true
				runCmd = step.Run
			}
		}
	}
	if !foundScriptRun {
		t.Fatal("cleanup workflow does not run ./scripts/cleanup-ghcr-packages")
	}
	for _, img := range pub.Jobs.Merge.Strategy.Matrix.Image {
		if !strings.Contains(runCmd, img) {
			t.Errorf("cleanup workflow command does not include published image %q", img)
		}
	}
}
