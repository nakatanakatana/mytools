package proxy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/k8s"
)

type stubEnsurer struct{}

func (stubEnsurer) EnsureRunningAndReady(_ context.Context, _, name string) (*k8s.SandboxInfo, error) {
	return &k8s.SandboxInfo{Name: name, UID: "uid-1"}, nil
}

func TestPreviewHandlerStripsCookiesAndBlocksCrossOriginWS(t *testing.T) {
	var seenCookie string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenCookie = r.Header.Get("Cookie")
		w.Header().Add("Set-Cookie", "sandbox_evil=1; Path=/")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer upstream.Close()

	h, err := NewPreviewHandler(upstream.URL, "sandbox", false, stubEnsurer{}, nil)
	if err != nil {
		t.Fatalf("NewPreviewHandler: %v", err)
	}

	// Inbound Cookie must be stripped and outbound Set-Cookie must be stripped.
	req := httptest.NewRequest(http.MethodGet, "/preview/sb-1/4096/", nil)
	req.Header.Set(HeaderTailscaleUserLogin, "alice@example.com")
	req.Header.Set("Cookie", "sandbox_slack_oauth_state=secret; session=abc")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if seenCookie != "" {
		t.Fatalf("expected inbound Cookie header to be stripped, got %q", seenCookie)
	}
	if got := rec.Header().Get("Set-Cookie"); got != "" {
		t.Fatalf("expected outbound Set-Cookie header to be stripped, got %q", got)
	}

	// Cross-origin WebSocket upgrade must be rejected.
	wsReq := httptest.NewRequest(http.MethodGet, "/preview/sb-1/4096/ws/pty", nil)
	wsReq.Host = "control.ts.net"
	wsReq.Header.Set(HeaderTailscaleUserLogin, "alice@example.com")
	wsReq.Header.Set("Upgrade", "websocket")
	wsReq.Header.Set("Origin", "https://evil.example")
	wsRec := httptest.NewRecorder()
	h.ServeHTTP(wsRec, wsReq)
	if wsRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-origin websocket upgrade, got %d", wsRec.Code)
	}
}
