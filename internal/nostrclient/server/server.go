package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strings"

	"github.com/nakatanakatana/mytools/internal/nostrclient/config"
	"github.com/nakatanakatana/mytools/internal/nostrclient/ogp"
)

// Options configures the nostr-client HTTP handler.
type Options struct {
	Config      config.Config
	FrontendFS  fs.FS
	DevProxyURL string
}

// NewHandler builds an http.Handler that serves /healthz, /api/config,
// and the embedded SolidJS SPA (or proxies to a Vite dev server when DevProxyURL is set).
func NewHandler(opts Options) (http.Handler, error) {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	pubCfg := opts.Config.Public()
	cfgBytes, err := json.Marshal(pubCfg)
	if err != nil {
		return nil, fmt.Errorf("marshal public config: %w", err)
	}
	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(cfgBytes)
	})

	ogpFetcher := ogp.NewFetcher()
	mux.HandleFunc("GET /api/ogp", func(w http.ResponseWriter, r *http.Request) {
		rawURL := r.URL.Query().Get("url")
		if rawURL == "" {
			http.Error(w, "missing url parameter", http.StatusBadRequest)
			return
		}
		meta, fetchErr := ogpFetcher.Fetch(r.Context(), rawURL)
		if fetchErr != nil {
			switch {
			case errors.Is(fetchErr, ogp.ErrInvalidURL):
				http.Error(w, "invalid url", http.StatusBadRequest)
			case errors.Is(fetchErr, ogp.ErrBlockedHost):
				http.Error(w, "blocked host", http.StatusForbidden)
			default:
				http.Error(w, "failed to fetch ogp", http.StatusBadGateway)
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-cache")
		_ = json.NewEncoder(w).Encode(meta)
	})

	if opts.DevProxyURL != "" {
		target, err := url.Parse(opts.DevProxyURL)
		if err != nil {
			return nil, fmt.Errorf("parse dev proxy url: %w", err)
		}
		proxy := httputil.NewSingleHostReverseProxy(target)
		mux.Handle("/", proxy)
		return mux, nil
	}

	mux.Handle("/", newSPAHandler(opts.FrontendFS))
	return mux, nil
}

func newSPAHandler(dist fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}

		// Do not SPA-fallback API paths.
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}

		cleanPath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if cleanPath == "" {
			cleanPath = "index.html"
		}

		if serveStaticFile(w, r, dist, cleanPath) {
			return
		}

		// If the path looks like a missing static asset (has an extension), return 404 instead of index.html.
		if strings.Contains(path.Base(cleanPath), ".") && cleanPath != "index.html" {
			http.NotFound(w, r)
			return
		}

		// SPA fallback to index.html.
		if !serveStaticFile(w, r, dist, "index.html") {
			http.Error(w, "frontend assets not built (run frontend build first)", http.StatusServiceUnavailable)
		}
	})
}

func serveStaticFile(w http.ResponseWriter, r *http.Request, dist fs.FS, name string) bool {
	if dist == nil {
		return false
	}
	f, err := dist.Open(name)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()

	stat, err := f.Stat()
	if err != nil || stat.IsDir() {
		return false
	}

	setCacheHeader(w, name)

	if ctype := mime.TypeByExtension(path.Ext(name)); ctype != "" {
		w.Header().Set("Content-Type", ctype)
	}

	if rs, ok := f.(io.ReadSeeker); ok {
		http.ServeContent(w, r, stat.Name(), stat.ModTime(), rs)
		return true
	}

	data, err := io.ReadAll(f)
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return true
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
	return true
}

func setCacheHeader(w http.ResponseWriter, name string) {
	switch {
	case strings.HasPrefix(name, "assets/"):
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	case name == "index.html" || name == "sw.js" || name == "registerSW.js" || strings.HasSuffix(name, ".webmanifest"):
		w.Header().Set("Cache-Control", "no-cache")
	default:
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}
}
