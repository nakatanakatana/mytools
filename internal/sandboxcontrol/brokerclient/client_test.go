package brokerclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClientGrantOperations(t *testing.T) {
	var seen []string
	var putBody GrantRequest
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/v1/sandboxes/sb-1/grants/github":
			if err := json.NewDecoder(r.Body).Decode(&putBody); err != nil {
				t.Error(err)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sandbox_id": "sb-1", "owner": "alice", "provider": "github",
				"profile": "dev-coder", "gcp_sa": "agent@example.iam.gserviceaccount.com",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/sandboxes/sb-1/grants":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sandbox_id": "sb-1",
				"grants":     []map[string]any{{"provider": "github", "profile": "dev-coder"}},
			})
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	c, err := New(ts.URL, ts.Client())
	if err != nil {
		t.Fatal(err)
	}
	grant, err := c.PutGrant(t.Context(), "sb-1", "github", GrantRequest{
		Owner: "alice", Profile: "dev-coder", TTLSeconds: 3600,
		Repositories: []string{"o/r"},
	})
	if err != nil {
		t.Fatalf("put: %v", err)
	}
	if grant.SandboxID != "sb-1" || grant.GCPSA == "" {
		t.Fatalf("grant = %+v", grant)
	}
	if putBody.Owner != "alice" || putBody.TTLSeconds != 3600 || putBody.Repositories[0] != "o/r" {
		t.Fatalf("put body = %+v", putBody)
	}

	list, err := c.ListGrants(t.Context(), "sb-1")
	if err != nil || len(list) != 1 || list[0].Provider != "github" {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if err := c.DeleteGrant(t.Context(), "sb-1", "github"); err != nil {
		t.Fatalf("delete grant: %v", err)
	}
	if err := c.DeleteSandbox(t.Context(), "sb-1"); err != nil {
		t.Fatalf("delete sandbox: %v", err)
	}
	want := []string{
		"PUT /v1/sandboxes/sb-1/grants/github",
		"GET /v1/sandboxes/sb-1/grants",
		"DELETE /v1/sandboxes/sb-1/grants/github",
		"DELETE /v1/sandboxes/sb-1",
	}
	if strings.Join(seen, "|") != strings.Join(want, "|") {
		t.Fatalf("requests = %v, want %v", seen, want)
	}
}

func TestClientHTTPErrorsAndEscaping(t *testing.T) {
	var path string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.EscapedPath()
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "not found"})
	}))
	defer ts.Close()
	c, err := New(ts.URL+"/base", ts.Client())
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.ListGrants(t.Context(), "sb 1")
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusNotFound {
		t.Fatalf("error = %v", err)
	}
	if path != "/base/v1/sandboxes/sb%201/grants" {
		t.Fatalf("path = %q", path)
	}

	if _, err := New("ftp://bad", nil); err == nil {
		t.Fatal("accepted non-http base URL")
	}
	if _, err := New("", nil); err == nil {
		t.Fatal("accepted empty base URL")
	}
}

func TestClientTimeout(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(50 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()
	c, err := New(ts.URL, &http.Client{Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Nanosecond)
	defer cancel()
	if _, err := c.ListGrants(ctx, "sb-1"); err == nil {
		t.Fatal("expected context timeout")
	}
}

var _ = Grant{}
