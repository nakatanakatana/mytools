package proxy

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/k8s"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/owner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeEnsurer struct {
	calledWith string
	calledBy   string
	sandbox    *k8s.SandboxInfo
	err        error
}

func (f *fakeEnsurer) EnsureRunningAndReady(_ context.Context, requester, name string) (*k8s.SandboxInfo, error) {
	f.calledWith = name
	f.calledBy = requester
	if f.err != nil {
		return nil, f.err
	}
	if f.sandbox != nil {
		return f.sandbox, nil
	}
	return &k8s.SandboxInfo{Name: name, UID: "uid-" + name, Ready: true}, nil
}

type mintedToken struct {
	namespace string
	sandbox   string
	uid       string
	port      int
	method    string
	path      string
}

type fakeMinter struct {
	token string
	err   error
	got   *mintedToken
}

func (f *fakeMinter) MintScopedToken(namespace, sandbox, uid string, port int, method, path string) (string, error) {
	f.got = &mintedToken{namespace: namespace, sandbox: sandbox, uid: uid, port: port, method: method, path: path}
	if f.err != nil {
		return "", f.err
	}
	return f.token, nil
}

func TestPreviewHandler_HTTPAndHeaders(t *testing.T) {
	var (
		gotPath      string
		gotQuery     string
		gotID        string
		gotUID       string
		gotNamespace string
		gotPort      string
		gotEmail     string
		gotAuth      string
	)
	router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		gotID = r.Header.Get(HeaderSandboxID)
		gotUID = r.Header.Get(HeaderSandboxUID)
		gotNamespace = r.Header.Get(HeaderSandboxNamespace)
		gotPort = r.Header.Get(HeaderSandboxPort)
		gotEmail = r.Header.Get(HeaderSandboxUserEmail)
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("proxied-ok"))
	}))
	defer router.Close()

	ensurer := &fakeEnsurer{sandbox: &k8s.SandboxInfo{Name: "dev-1", UID: "uid-dev-1", Owner: "alice", Ready: true}}
	minter := &fakeMinter{token: "scoped-token"}
	h, err := NewPreviewHandler(router.URL, "sandbox", false, ensurer, minter)
	require.NoError(t, err)

	// Missing Tailscale-User-Login -> 401
	req := httptest.NewRequest(http.MethodGet, "/preview/dev-1/3000/hello?x=1", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	// Valid GET request -> sets cookie and redirects to root-relative path with query
	req = httptest.NewRequest(http.MethodGet, "/preview/dev-1/3000/hello?x=1", nil)
	req.Header.Set(HeaderTailscaleUserLogin, "alice@example.com")
	req.Header.Set("X-Forwarded-Proto", "https")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusFound, rec.Code)
	assert.Equal(t, "/hello?x=1", rec.Header().Get("Location"))
	assert.Equal(t, "dev-1", ensurer.calledWith)

	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.Equal(t, PreviewTargetCookieName, cookies[0].Name)
	assert.Equal(t, "dev-1:3000", cookies[0].Value)
	assert.Equal(t, "/", cookies[0].Path)
	assert.True(t, cookies[0].HttpOnly)
	assert.True(t, cookies[0].Secure)
	assert.Equal(t, http.SameSiteLaxMode, cookies[0].SameSite)

	// Valid POST request -> proxies directly with headers and Set-Cookie
	req = httptest.NewRequest(http.MethodPost, "/preview/dev-1/3000/hello?x=1", nil)
	req.Header.Set(HeaderTailscaleUserLogin, "alice@example.com")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "proxied-ok", rec.Body.String())
	assert.Equal(t, "/hello", gotPath)
	assert.Equal(t, "x=1", gotQuery)
	assert.Equal(t, "dev-1", gotID)
	assert.Equal(t, "uid-dev-1", gotUID)
	assert.Equal(t, "sandbox", gotNamespace)
	assert.Equal(t, "3000", gotPort)
	assert.Equal(t, "alice@example.com", gotEmail)
	assert.Equal(t, "Bearer scoped-token", gotAuth)
	require.NotNil(t, minter.got)
	assert.Equal(t, mintedToken{
		namespace: "sandbox", sandbox: "dev-1", uid: "uid-dev-1", port: 3000, method: http.MethodPost, path: "/hello",
	}, *minter.got)
	assert.Equal(t, "alice@example.com", ensurer.calledBy)

	// Out-of-range port -> 400
	req = httptest.NewRequest(http.MethodGet, "/preview/dev-1/80/", nil)
	req.Header.Set(HeaderTailscaleUserLogin, "alice@example.com")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestPreviewHandler_FallbackCookieAndSSE(t *testing.T) {
	var (
		proxiedCount int
		gotPath      string
		gotID        string
		gotUID       string
		gotNamespace string
		gotPort      string
		gotEmail     string
		gotAuth      string
	)
	router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxiedCount++
		gotPath = r.URL.Path
		gotID = r.Header.Get(HeaderSandboxID)
		gotUID = r.Header.Get(HeaderSandboxUID)
		gotNamespace = r.Header.Get(HeaderSandboxNamespace)
		gotPort = r.Header.Get(HeaderSandboxPort)
		gotEmail = r.Header.Get(HeaderSandboxUserEmail)
		gotAuth = r.Header.Get("Authorization")
		if r.URL.Path == "/global/event" {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("data: hello\n\n"))
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("asset-ok"))
	}))
	defer router.Close()

	ensurer := &fakeEnsurer{sandbox: &k8s.SandboxInfo{Name: "dev-1", UID: "uid-dev-1", Owner: "alice", Ready: true}}
	minter := &fakeMinter{token: "scoped-token"}
	h, err := NewPreviewHandler(router.URL, "sandbox", false, ensurer, minter)
	require.NoError(t, err)

	// Missing cookie on GET / -> 302 redirect to /_control
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(HeaderTailscaleUserLogin, "alice@example.com")
	rec := httptest.NewRecorder()
	h.ServeFallback(rec, req)
	assert.Equal(t, http.StatusFound, rec.Code)
	assert.Equal(t, ControlBasePath, rec.Header().Get("Location"))
	assert.Equal(t, 0, proxiedCount)

	// Missing cookie on non-root path -> 404
	req = httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	req.Header.Set(HeaderTailscaleUserLogin, "alice@example.com")
	rec = httptest.NewRecorder()
	h.ServeFallback(rec, req)
	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Equal(t, 0, proxiedCount)

	// Invalid cookie values -> 400
	for _, badCookie := range []string{"../bad:80", "dev-1:80", "dev-1:10000", "not-a-pair", "BAD_NAME:4096"} {
		req = httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
		req.Header.Set(HeaderTailscaleUserLogin, "alice@example.com")
		req.AddCookie(&http.Cookie{Name: PreviewTargetCookieName, Value: badCookie})
		rec = httptest.NewRecorder()
		h.ServeFallback(rec, req)
		assert.Equal(t, http.StatusBadRequest, rec.Code, "cookie=%s", badCookie)
	}
	assert.Equal(t, 0, proxiedCount)

	// Missing Tailscale-User-Login -> 401
	req = httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	req.AddCookie(&http.Cookie{Name: PreviewTargetCookieName, Value: "dev-1:4096"})
	rec = httptest.NewRecorder()
	h.ServeFallback(rec, req)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Equal(t, 0, proxiedCount)

	// Valid cookie + auth -> proxied with original path
	req = httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	req.Header.Set(HeaderTailscaleUserLogin, "alice@example.com")
	req.AddCookie(&http.Cookie{Name: PreviewTargetCookieName, Value: "dev-1:4096"})
	rec = httptest.NewRecorder()
	h.ServeFallback(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "asset-ok", rec.Body.String())
	assert.Equal(t, "/assets/app.js", gotPath)
	assert.Equal(t, "dev-1", gotID)
	assert.Equal(t, "uid-dev-1", gotUID)
	assert.Equal(t, "sandbox", gotNamespace)
	assert.Equal(t, "4096", gotPort)
	assert.Equal(t, "alice@example.com", gotEmail)
	assert.Equal(t, "Bearer scoped-token", gotAuth)

	// SSE endpoint -> proxied cleanly
	req = httptest.NewRequest(http.MethodGet, "/global/event", nil)
	req.Header.Set(HeaderTailscaleUserLogin, "alice@example.com")
	req.AddCookie(&http.Cookie{Name: PreviewTargetCookieName, Value: "dev-1:4096"})
	rec = httptest.NewRecorder()
	h.ServeFallback(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "/global/event", gotPath)
	assert.Contains(t, rec.Body.String(), "data: hello")
}

func TestPreviewHandler_OwnerMismatchReturnsForbidden(t *testing.T) {
	proxied := false
	router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		proxied = true
		w.WriteHeader(http.StatusOK)
	}))
	defer router.Close()

	ensurer := &fakeEnsurer{err: fmt.Errorf("%w: belongs to another user", owner.ErrForbidden)}
	h, err := NewPreviewHandler(router.URL, "sandbox", false, ensurer, &fakeMinter{token: "scoped-token"})
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/preview/dev-1/3000/hello", nil)
	req.Header.Set(HeaderTailscaleUserLogin, "bob@example.com")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.False(t, proxied)
}

func TestPreviewHandler_TokenMintFailureReturnsBadGateway(t *testing.T) {
	router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer router.Close()

	ensurer := &fakeEnsurer{sandbox: &k8s.SandboxInfo{Name: "dev-1", UID: "uid-dev-1", Owner: "alice", Ready: true}}
	h, err := NewPreviewHandler(router.URL, "sandbox", false, ensurer, &fakeMinter{err: fmt.Errorf("key unavailable")})
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/preview/dev-1/3000/hello", nil)
	req.Header.Set(HeaderTailscaleUserLogin, "alice@example.com")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusBadGateway, rec.Code)
}

func TestPreviewHandler_WebSocket(t *testing.T) {
	router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "dev-ws", r.Header.Get(HeaderSandboxID))
		assert.Equal(t, "uid-dev-ws", r.Header.Get(HeaderSandboxUID))
		assert.Equal(t, "Bearer scoped-token", r.Header.Get("Authorization"))
		assert.Equal(t, "4096", r.Header.Get(HeaderSandboxPort))
		assert.Equal(t, "alice@example.com", r.Header.Get(HeaderSandboxUserEmail))

		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = c.CloseNow() }()

		typ, reader, err := c.Reader(r.Context())
		if err != nil {
			return
		}
		msg, err := io.ReadAll(reader)
		if err != nil {
			return
		}
		_ = c.Write(r.Context(), typ, append([]byte("echo:"), msg...))
	}))
	defer router.Close()

	ensurer := &fakeEnsurer{sandbox: &k8s.SandboxInfo{Name: "dev-ws", UID: "uid-dev-ws", Owner: "alice", Ready: true}}
	h, err := NewPreviewHandler(router.URL, "sandbox", false, ensurer, &fakeMinter{token: "scoped-token"})
	require.NoError(t, err)

	front := httptest.NewServer(h)
	defer front.Close()

	wsURL := "ws" + strings.TrimPrefix(front.URL, "http") + "/preview/dev-ws/4096/ws"
	conn, _, err := websocket.Dial(t.Context(), wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			HeaderTailscaleUserLogin: []string{"alice@example.com"},
		},
	})
	require.NoError(t, err)
	defer func() { _ = conn.CloseNow() }()

	require.NoError(t, conn.Write(t.Context(), websocket.MessageText, []byte("ping")))
	_, data, err := conn.Read(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "echo:ping", string(data))
}
