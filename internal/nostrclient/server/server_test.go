package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/nakatanakatana/mytools/internal/nostrclient/config"
)

func TestNewHandler(t *testing.T) {
	dist := fstest.MapFS{
		"index.html":          {Data: []byte("<!doctype html><div id='root'></div>")},
		"assets/app-1234.js":  {Data: []byte("console.log('ok');")},
		"manifest.webmanifest": {Data: []byte(`{"name":"Nostr Client"}`)},
	}

	cfg := config.Config{
		AppName:         "Test Nostr",
		BootstrapRelays: []string{"wss://purplepag.es"},
		DefaultRelays:   []string{"wss://relay.damus.io"},
		Nip46Relays:     []string{"wss://relay.nsec.app"},
		BlossomServers:  []string{"https://blossom.primal.net"},
		DefaultNip96URL: "https://nostr.build/api/v2/nip96/upload",
		MaxOutboxRelays: 12,
	}

	h, err := NewHandler(Options{
		Config:     cfg,
		FrontendFS: dist,
	})
	if err != nil {
		t.Fatalf("NewHandler() error = %v", err)
	}

	t.Run("healthz", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
	})

	t.Run("api config", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/config", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		var got config.PublicConfig
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal config: %v", err)
		}
		if got.AppName != "Test Nostr" || got.MaxOutboxRelays != 12 {
			t.Fatalf("unexpected config: %+v", got)
		}
	})

	t.Run("immutable cache for hashed assets", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/app-1234.js", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
			t.Fatalf("Cache-Control = %q", cc)
		}
	})

	t.Run("no-cache for index and manifest", func(t *testing.T) {
		for _, p := range []string{"/", "/manifest.webmanifest"} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("path %s status = %d, want 200", p, rec.Code)
			}
			if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
				t.Fatalf("path %s Cache-Control = %q, want no-cache", p, cc)
			}
		}
	})

	t.Run("spa fallback for client routes", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/notifications", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if rec.Body.String() != "<!doctype html><div id='root'></div>" {
			t.Fatalf("unexpected body: %q", rec.Body.String())
		}
	})

	t.Run("404 for unknown api and missing static asset", func(t *testing.T) {
		for _, p := range []string{"/api/unknown", "/assets/missing.js"} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
			if rec.Code != http.StatusNotFound {
				t.Fatalf("path %s status = %d, want 404", p, rec.Code)
			}
		}
	})
}
