package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nakatanakatana/mytools/internal/credentialbroker/store"
)

func openStore(t *testing.T) *store.Store {
	t.Helper()
	kek := make([]byte, 32)
	for i := range kek {
		kek[i] = byte(i + 1)
	}
	s, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "broker.db"), kek)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func newTestServer(t *testing.T, s *store.Store) *httptest.Server {
	t.Helper()
	srv, err := New(Options{Store: s})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return ts
}

func doJSON(t *testing.T, method, url string, body any) *http.Response {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestPutListDeleteGrant(t *testing.T) {
	s := openStore(t)
	ts := newTestServer(t, s)

	expires := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	body := map[string]any{
		"owner":               "alice@example.com",
		"profile":             "dev-coder",
		"repositories":        []string{"nakatanakatana/mytools"},
		"permissions":         map[string]string{"contents": "write"},
		"gcp_service_account": "agent-dev@example.iam.gserviceaccount.com",
		"gcp_scopes":          []string{"https://www.googleapis.com/auth/cloud-platform.read-only"},
		"allowed_tools":       []string{"get_file_contents", "create_pull_request"},
		"ttl_seconds":         3600,
		"oauth": map[string]any{
			"refresh_token": "refresh-secret",
			"access_token":  "access-secret",
		},
	}
	resp := doJSON(t, http.MethodPut, ts.URL+"/v1/sandboxes/sb-1/grants/github", body)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT status = %d", resp.StatusCode)
	}
	var putResp map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&putResp)
	if putResp["provider"] != "github" || putResp["owner"] != "alice@example.com" {
		t.Fatalf("PUT response = %v", putResp)
	}
	if strings.Contains(mustJSON(t, putResp), "refresh-secret") || strings.Contains(mustJSON(t, putResp), "access-secret") {
		t.Fatalf("PUT response leaked tokens: %v", putResp)
	}

	grant, err := s.GetGrant(t.Context(), "sb-1", "github")
	if err != nil {
		t.Fatalf("stored grant: %v", err)
	}
	if grant.Profile != "dev-coder" || len(grant.AllowedTools) != 2 || grant.GCPServiceAccount == "" {
		t.Fatalf("grant = %+v", grant)
	}
	if grant.ExpiresAt.Before(expires.Add(-5*time.Second)) || grant.ExpiresAt.After(expires.Add(5*time.Second)) {
		t.Fatalf("expires = %v", grant.ExpiresAt)
	}
	token, err := s.GetOAuthToken(t.Context(), "sb-1", "github")
	if err != nil || token.RefreshToken != "refresh-secret" || token.AccessToken != "access-secret" {
		t.Fatalf("OAuth token = %+v, %v", token, err)
	}

	resp = doJSON(t, http.MethodGet, ts.URL+"/v1/sandboxes/sb-1/grants", nil)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET status = %d", resp.StatusCode)
	}
	raw := new(bytes.Buffer)
	_, _ = raw.ReadFrom(resp.Body)
	for _, secret := range []string{"refresh-secret", "access-secret", "refresh_token", "access_token"} {
		if strings.Contains(raw.String(), secret) {
			t.Fatalf("GET response leaked %q: %s", secret, raw.String())
		}
	}
	if !strings.Contains(raw.String(), "get_file_contents") {
		t.Fatalf("GET response missing metadata: %s", raw.String())
	}

	resp = doJSON(t, http.MethodDelete, ts.URL+"/v1/sandboxes/sb-1/grants/github", nil)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE grant status = %d", resp.StatusCode)
	}
	if _, err := s.GetGrant(t.Context(), "sb-1", "github"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("grant remains: %v", err)
	}
	if _, err := s.GetOAuthToken(t.Context(), "sb-1", "github"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("token remains: %v", err)
	}
}

func TestDeleteSandboxAndValidation(t *testing.T) {
	s := openStore(t)
	ts := newTestServer(t, s)

	for _, providerName := range []string{"github", "gcp", "slack"} {
		body := map[string]any{
			"owner":  "alice",
			"gcp_sa": "agent@example.iam.gserviceaccount.com",
		}
		resp := doJSON(t, http.MethodPut, ts.URL+"/v1/sandboxes/sb-1/grants/"+providerName, body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("PUT %s status = %d", providerName, resp.StatusCode)
		}
	}
	resp := doJSON(t, http.MethodDelete, ts.URL+"/v1/sandboxes/sb-1", nil)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE sandbox status = %d", resp.StatusCode)
	}
	list, err := s.ListGrants(t.Context(), "sb-1")
	if err != nil || len(list) != 0 {
		t.Fatalf("grants remain: %+v, %v", list, err)
	}

	for _, tc := range []struct {
		name string
		url  string
		body any
	}{
		{name: "invalid provider", url: ts.URL + "/v1/sandboxes/sb-1/grants/other", body: map[string]any{"owner": "alice"}},
		{name: "missing owner", url: ts.URL + "/v1/sandboxes/sb-1/grants/github", body: map[string]any{}},
		{name: "invalid sandbox", url: ts.URL + "/v1/sandboxes/BAD_NAME/grants/github", body: map[string]any{"owner": "alice"}},
		{name: "gcp missing service account", url: ts.URL + "/v1/sandboxes/sb-1/grants/gcp", body: map[string]any{"owner": "alice"}},
		{name: "negative ttl", url: ts.URL + "/v1/sandboxes/sb-1/grants/github", body: map[string]any{"owner": "alice", "ttl_seconds": -1}},
		{name: "ttl and expires_at", url: ts.URL + "/v1/sandboxes/sb-1/grants/github", body: map[string]any{"owner": "alice", "ttl_seconds": 10, "expires_at": time.Now().Add(time.Hour)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := doJSON(t, http.MethodPut, tc.url, tc.body)
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", resp.StatusCode)
			}
		})
	}

	resp = doJSON(t, http.MethodGet, ts.URL+"/v1/sandboxes/sb-1/grants", nil)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET empty grants status = %d", resp.StatusCode)
	}
}

type failingStore struct {
	*store.Store
}

func (f failingStore) Ping(context.Context) error { return errors.New("database unavailable") }

func TestHealthAndReady(t *testing.T) {
	s := openStore(t)
	srv, err := New(Options{Store: s})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/healthz", "/readyz"} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d", path, rec.Code)
		}
	}

	srv, err = New(Options{Store: failingStore{Store: s}})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz with failing store = %d", rec.Code)
	}

	srv, err = New(Options{Store: s, Ready: func(context.Context) error { return errors.New("informer not synced") }})
	if err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz with failing ready gate = %d", rec.Code)
	}
}

func TestK8sGrantNamespacesAndExplicitRevoke(t *testing.T) {
	s := openStore(t)
	ts := newTestServer(t, s)

	putResp := doJSON(t, http.MethodPut, ts.URL+"/v1/sandboxes/sb-k8s/grants/k8s", map[string]any{
		"owner":              "automation",
		"allowed_tools":      []string{"k8s_get_*", "k8s_logs", "flux_status"},
		"allowed_namespaces": []string{"rook-ceph", "flux-system"},
		"ttl_seconds":        600,
	})
	defer func() { _ = putResp.Body.Close() }()
	if putResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT k8s grant status = %d, want 200", putResp.StatusCode)
	}
	var got grantResponse
	if err := json.NewDecoder(putResp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Provider != "k8s" || len(got.AllowedNamespaces) != 2 || got.AllowedNamespaces[0] != "rook-ceph" {
		t.Fatalf("unexpected k8s grant response: %+v", got)
	}
	if got.ExpiresAt == nil || !got.ExpiresAt.After(time.Now()) {
		t.Fatalf("expected future expires_at, got %v", got.ExpiresAt)
	}

	revokeResp := doJSON(t, http.MethodPost, ts.URL+"/v1/sandboxes/sb-k8s/grants/k8s/revoke", nil)
	_ = revokeResp.Body.Close()
	if revokeResp.StatusCode != http.StatusNoContent {
		t.Fatalf("POST revoke status = %d, want 204", revokeResp.StatusCode)
	}
	if _, err := s.GetGrant(t.Context(), "sb-k8s", "k8s"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expected grant to be revoked, got err=%v", err)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
