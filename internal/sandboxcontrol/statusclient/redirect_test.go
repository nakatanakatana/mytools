package statusclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestClientDoesNotFollowRedirects(t *testing.T) {
	var targetHits atomic.Int32
	internalTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		targetHits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"secret":"leaked"}`))
	}))
	defer internalTarget.Close()

	redirectRouter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internalTarget.URL, http.StatusFound)
	}))
	defer redirectRouter.Close()

	cli := New(redirectRouter.URL, "sandbox", 4096, nil, nil)

	if _, err := cli.GetStatus(context.Background(), "sb-1", "uid-1"); err == nil {
		t.Fatalf("expected GetStatus to fail on 302 redirect")
	}
	if targetHits.Load() != 0 {
		t.Fatalf("GetStatus followed redirect to internal target")
	}

	status, _, err := cli.ProxyJSON(context.Background(), "sb-1", "uid-1", "/exec", []byte(`{"command":"id"}`))
	if err != nil {
		t.Fatalf("ProxyJSON returned unexpected error: %v", err)
	}
	if status != http.StatusFound {
		t.Fatalf("expected ProxyJSON to return 302 without following, got %d", status)
	}
	if targetHits.Load() != 0 {
		t.Fatalf("ProxyJSON followed redirect to internal target")
	}
}
