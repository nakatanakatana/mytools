package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/automation"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/brokerclient"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/config"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/githubauth"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/k8s"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/owner"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/proxy"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeGHAuth struct {
	enabled       bool
	snap          githubauth.StatusSnapshot
	loginFlow     githubauth.FlowStatus
	loginSandbox  string
	loginOwner    string
	logoutCalled  bool
	logoutSandbox string
}

func (f *fakeGHAuth) Enabled() bool { return f.enabled }
func (f *fakeGHAuth) Status(_ context.Context, _ string) githubauth.StatusSnapshot {
	return f.snap
}
func (f *fakeGHAuth) StartDeviceFlow(_ context.Context, sandboxID, owner string) (githubauth.FlowStatus, <-chan githubauth.FlowStatus, error) {
	f.loginSandbox = sandboxID
	f.loginOwner = owner
	ch := make(chan githubauth.FlowStatus, 1)
	ch <- githubauth.FlowStatus{State: githubauth.FlowStateCompleted, SandboxID: sandboxID}
	close(ch)
	return f.loginFlow, ch, nil
}
func (f *fakeGHAuth) Logout(_ context.Context, sandboxID string) (*githubauth.ProxyStatus, error) {
	f.logoutCalled = true
	f.logoutSandbox = sandboxID
	return &githubauth.ProxyStatus{SandboxID: sandboxID, Mode: "none", AppConfigured: true}, nil
}

type fakeService struct {
	cfg           config.Config
	pingErr       error
	overviewErr   error
	overview      *service.DashboardData
	createdReq    *service.CreateRequest
	suspendedName string
	resumedName   string
	deletedName   string
	cpSandbox     string
	deletedCP     string
	logs          string
	lastOwner     string
	actionErr     error
	grantErr      error
	grantList     []brokerclient.Grant
	grantReq      *brokerclient.GrantRequest
	grantSandbox  string
	grantProvider string
	deletedGrant  string
	accessFn      func(requester, name string) (*k8s.SandboxInfo, error)
}

func (f *fakeService) Config() config.Config      { return f.cfg }
func (f *fakeService) Ping(context.Context) error { return f.pingErr }
func (f *fakeService) Overview(context.Context) (*service.DashboardData, error) {
	return f.overview, f.overviewErr
}
func (f *fakeService) OverviewFor(_ context.Context, requester string) (*service.DashboardData, error) {
	f.lastOwner = requester
	return f.overview, f.overviewErr
}
func (f *fakeService) Create(_ context.Context, req service.CreateRequest) (*service.CreateResult, error) {
	f.createdReq = &req
	f.lastOwner = req.Owner
	return &service.CreateResult{Name: req.Name, Kind: "SandboxClaim", Template: req.Template}, nil
}
func (f *fakeService) Suspend(_ context.Context, requester, name string) error {
	f.suspendedName = name
	f.lastOwner = requester
	return f.actionErr
}
func (f *fakeService) Resume(_ context.Context, requester, name string) error {
	f.resumedName = name
	f.lastOwner = requester
	return f.actionErr
}
func (f *fakeService) Delete(_ context.Context, requester, name string) error {
	f.deletedName = name
	f.lastOwner = requester
	return f.actionErr
}
func (f *fakeService) CreateCheckpoint(_ context.Context, requester, sb, cp string) (string, error) {
	f.cpSandbox = sb
	f.lastOwner = requester
	if f.actionErr != nil {
		return "", f.actionErr
	}
	if cp == "" {
		return sb + "-cp", nil
	}
	return cp, nil
}
func (f *fakeService) DeleteCheckpoint(_ context.Context, requester, name string) error {
	f.deletedCP = name
	f.lastOwner = requester
	return f.actionErr
}
func (f *fakeService) GetLogs(_ context.Context, requester, name string, _ int64) (string, error) {
	f.lastOwner = requester
	if f.actionErr != nil {
		return "", f.actionErr
	}
	return f.logs, nil
}
func (f *fakeService) EnsureRunningAndReady(_ context.Context, requester, name string) (*k8s.SandboxInfo, error) {
	f.lastOwner = requester
	if f.actionErr != nil {
		return nil, f.actionErr
	}
	return &k8s.SandboxInfo{Name: name, UID: "uid-" + name, Ready: true}, nil
}
func (f *fakeService) ListGrants(_ context.Context, requester, sandboxName string) ([]brokerclient.Grant, error) {
	f.lastOwner = requester
	f.grantSandbox = sandboxName
	return f.grantList, f.grantErr
}
func (f *fakeService) PutGrant(_ context.Context, requester, sandboxName, providerName string, req brokerclient.GrantRequest) (*brokerclient.Grant, error) {
	f.lastOwner = requester
	f.grantSandbox = sandboxName
	f.grantProvider = providerName
	f.grantReq = &req
	if f.grantErr != nil {
		return nil, f.grantErr
	}
	return &brokerclient.Grant{SandboxID: sandboxName, Provider: providerName, Owner: req.Owner, Profile: req.Profile}, nil
}
func (f *fakeService) DeleteGrant(_ context.Context, requester, sandboxName, providerName string) error {
	f.lastOwner = requester
	f.grantSandbox = sandboxName
	f.grantProvider = providerName
	f.deletedGrant = providerName
	return f.grantErr
}
func (f *fakeService) SyncSandboxMCP(context.Context, string) {}
func (f *fakeService) VerifySandboxAccess(_ context.Context, requester, name string) (*k8s.SandboxInfo, error) {
	f.lastOwner = requester
	if f.accessFn != nil {
		return f.accessFn(requester, name)
	}
	return &k8s.SandboxInfo{Name: name, UID: "uid-" + name, Owner: requester, Ready: true}, nil
}

func withOwner(req *http.Request) *http.Request {
	req.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	return req
}

func TestServer_HealthDashboardAndActions(t *testing.T) {
	cfg := config.Default()
	cfg.InsecureAllowAnySSHKey = true
	fs := &fakeService{
		cfg: cfg,
		overview: &service.DashboardData{
			Namespace:   "sandbox",
			WarmPools:   []k8s.WarmPoolInfo{{Name: "opencode-ephemeral-pool", TemplateName: "opencode-ephemeral", DesiredReplicas: 1, ReadyReplicas: 1}},
			Sandboxes:   []k8s.SandboxInfo{{Name: "dev-1", Phase: "Running", Ready: true, Persistent: true, TemplateName: "opencode-persistent"}},
			Checkpoints: []k8s.CheckpointInfo{{Name: "cp-1", SourcePVC: "workspace-dev-1", SandboxName: "dev-1", ReadyToUse: true}},
		},
		logs: "line1\nline2\n",
	}

	exp := int64(1763810000)
	gh := &fakeGHAuth{
		enabled: true,
		snap: githubauth.StatusSnapshot{
			DeviceFlowEnabled: true,
			Proxy: &githubauth.ProxyStatus{
				Mode:               "user_oauth",
				UserTokenExpiresAt: &exp,
				AppConfigured:      true,
			},
			Flow: githubauth.FlowStatus{State: githubauth.FlowStateIdle},
		},
		loginFlow: githubauth.FlowStatus{
			State:           githubauth.FlowStatePending,
			UserCode:        "WXYZ-9999",
			VerificationURI: "https://github.com/login/device",
		},
	}

	srv, err := NewServer(fs, gh, nil)
	require.NoError(t, err)

	// /healthz
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	assert.Equal(t, http.StatusOK, rec.Code)

	// /readyz ok and failure
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	assert.Equal(t, http.StatusOK, rec.Code)

	fs.pingErr = errors.New("apiserver down")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	fs.pingErr = nil

	// Dashboard SPA shell at /_control
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, withOwner(httptest.NewRequest(http.MethodGet, "/_control", nil)))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `<div id="root"></div>`)

	// Dashboard JSON API at /_control/api/dashboard
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, withOwner(httptest.NewRequest(http.MethodGet, "/_control/api/dashboard", nil)))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "opencode-ephemeral-pool")
	assert.Contains(t, rec.Body.String(), "dev-1")
	assert.Contains(t, rec.Body.String(), `"opencode_port":4096`)
	assert.Contains(t, rec.Body.String(), "cp-1")
	assert.Equal(t, "alice@example.com", fs.lastOwner)

	// GET / without preview cookie redirects to /_control
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	assert.Equal(t, http.StatusFound, rec.Code)
	assert.Equal(t, proxy.ControlBasePath, rec.Header().Get("Location"))

	// Create form POST
	form := url.Values{
		"name":     {"my-sb"},
		"template": {"opencode-ephemeral"},
		"ttl":      {"2h"},
	}
	req := httptest.NewRequest(http.MethodPost, "/_control/sandboxes", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = withOwner(req)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusSeeOther, rec.Code)
	require.NotNil(t, fs.createdReq)
	assert.Equal(t, "my-sb", fs.createdReq.Name)
	assert.Equal(t, "alice@example.com", fs.createdReq.Owner)

	// Suspend / Resume / Checkpoint / Delete
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, withOwner(httptest.NewRequest(http.MethodPost, "/_control/sandboxes/dev-1/suspend", nil)))
	assert.Equal(t, http.StatusSeeOther, rec.Code)
	assert.Equal(t, "dev-1", fs.suspendedName)

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, withOwner(httptest.NewRequest(http.MethodPost, "/_control/sandboxes/dev-1/resume", nil)))
	assert.Equal(t, http.StatusSeeOther, rec.Code)
	assert.Equal(t, "dev-1", fs.resumedName)

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, withOwner(httptest.NewRequest(http.MethodPost, "/_control/sandboxes/dev-1/checkpoint", nil)))
	assert.Equal(t, http.StatusSeeOther, rec.Code)
	assert.Equal(t, "dev-1", fs.cpSandbox)

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, withOwner(httptest.NewRequest(http.MethodPost, "/_control/sandboxes/dev-1/delete", nil)))
	assert.Equal(t, http.StatusSeeOther, rec.Code)
	assert.Equal(t, "dev-1", fs.deletedName)

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, withOwner(httptest.NewRequest(http.MethodPost, "/_control/checkpoints/cp-1/delete", nil)))
	assert.Equal(t, http.StatusSeeOther, rec.Code)
	assert.Equal(t, "cp-1", fs.deletedCP)

	// Clear preview cookie
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/_control/preview/clear", nil))
	assert.Equal(t, http.StatusSeeOther, rec.Code)
	require.Len(t, rec.Result().Cookies(), 1)
	assert.Equal(t, -1, rec.Result().Cookies()[0].MaxAge)

	// Logs raw text
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, withOwner(httptest.NewRequest(http.MethodGet, "/_control/sandboxes/dev-1/logs?format=text", nil)))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "line1\nline2\n", rec.Body.String())
	assert.Equal(t, "alice@example.com", fs.lastOwner)

	// GitHub Auth status JSON, Device Flow login JSON, and logout
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, withOwner(httptest.NewRequest(http.MethodGet, "/_control/api/github/status?sandbox=dev-1", nil)))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"user_oauth"`)

	loginReq := withOwner(httptest.NewRequest(http.MethodPost, "/_control/github/login?sandbox=dev-1", nil))
	loginReq.Header.Set("Accept", "application/json")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, loginReq)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"WXYZ-9999"`)
	assert.Equal(t, "dev-1", gh.loginSandbox)
	assert.Equal(t, "alice@example.com", gh.loginOwner)

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, withOwner(httptest.NewRequest(http.MethodPost, "/_control/github/logout?sandbox=dev-1", nil)))
	assert.Equal(t, http.StatusSeeOther, rec.Code)
	assert.True(t, gh.logoutCalled)
	assert.Equal(t, "dev-1", gh.logoutSandbox)
}

func TestServer_RejectsMissingIdentityAndForbiddenActions(t *testing.T) {
	cfg := config.Default()
	cfg.InsecureAllowAnySSHKey = true
	fs := &fakeService{cfg: cfg, overview: &service.DashboardData{Namespace: "sandbox"}}
	srv, err := NewServer(fs, nil, nil)
	require.NoError(t, err)

	// Missing identity is rejected before touching the service.
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_control", nil))
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/_control/sandboxes/dev-1/suspend", nil))
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Empty(t, fs.suspendedName)

	// Owner mismatch from the service is surfaced as 403, not redirected.
	fs.actionErr = fmt.Errorf("%w: belongs to another user", owner.ErrForbidden)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, withOwner(httptest.NewRequest(http.MethodPost, "/_control/sandboxes/dev-1/delete", nil)))
	assert.Equal(t, http.StatusForbidden, rec.Code)
}

func TestServer_GrantAPI(t *testing.T) {
	cfg := config.Default()
	cfg.InsecureAllowAnySSHKey = true
	fs := &fakeService{
		cfg:       cfg,
		overview:  &service.DashboardData{Namespace: "sandbox"},
		grantList: []brokerclient.Grant{{Provider: "github", Profile: "dev-coder"}},
	}
	srv, err := NewServer(fs, nil, nil)
	require.NoError(t, err)

	// Missing identity is rejected.
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_control/api/sandboxes/dev-1/grants", nil))
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	// List
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, withOwner(httptest.NewRequest(http.MethodGet, "/_control/api/sandboxes/dev-1/grants", nil)))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"github"`)
	assert.Equal(t, "dev-1", fs.grantSandbox)
	assert.Equal(t, "alice@example.com", fs.lastOwner)

	// Put
	body := `{"profile":"dev-coder","ttl_seconds":600,"gcp_sa":"agent@example.iam.gserviceaccount.com"}`
	req := withOwner(httptest.NewRequest(http.MethodPut, "/_control/api/sandboxes/dev-1/grants/gcp", strings.NewReader(body)))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)
	require.NotNil(t, fs.grantReq)
	assert.Equal(t, "gcp", fs.grantProvider)
	assert.Equal(t, "dev-coder", fs.grantReq.Profile)
	assert.Equal(t, int64(600), fs.grantReq.TTLSeconds)
	assert.Equal(t, "agent@example.iam.gserviceaccount.com", fs.grantReq.GCPSA)

	// Slack provider is accepted.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, withOwner(httptest.NewRequest(http.MethodPut, "/_control/api/sandboxes/dev-1/grants/slack", strings.NewReader(`{"profile":"slack-user"}`))))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "slack", fs.grantProvider)

	// Invalid provider and body
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, withOwner(httptest.NewRequest(http.MethodPut, "/_control/api/sandboxes/dev-1/grants/other", strings.NewReader(`{}`))))
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, withOwner(httptest.NewRequest(http.MethodPut, "/_control/api/sandboxes/dev-1/grants/github", strings.NewReader(`{"unknown":true}`))))
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	// Delete
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, withOwner(httptest.NewRequest(http.MethodDelete, "/_control/api/sandboxes/dev-1/grants/github", nil)))
	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.Equal(t, "github", fs.deletedGrant)

	// Owner mismatch from the service.
	fs.grantErr = fmt.Errorf("%w: belongs to another user", owner.ErrForbidden)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, withOwner(httptest.NewRequest(http.MethodGet, "/_control/api/sandboxes/dev-1/grants", nil)))
	assert.Equal(t, http.StatusForbidden, rec.Code)

	// Broker client error is surfaced.
	fs.grantErr = &brokerclient.HTTPError{StatusCode: http.StatusNotFound, Message: "sandbox not found"}
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, withOwner(httptest.NewRequest(http.MethodGet, "/_control/api/sandboxes/dev-1/grants", nil)))
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestServer_PreviewCookieFallbackDoesNotHijackManagementRoutes(t *testing.T) {
	var proxiedPaths []string
	router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxiedPaths = append(proxiedPaths, r.URL.Path)
		assert.Equal(t, "dev-1", r.Header.Get(proxy.HeaderSandboxID))
		assert.Equal(t, "4096", r.Header.Get(proxy.HeaderSandboxPort))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("from-router:" + r.URL.Path))
	}))
	defer router.Close()

	cfg := config.Default()
	cfg.InsecureAllowAnySSHKey = true
	cfg.RouterURL = router.URL
	fs := &fakeService{
		cfg: cfg,
		overview: &service.DashboardData{
			Namespace: "sandbox",
		},
	}
	gh := &fakeGHAuth{
		enabled: true,
		snap:    githubauth.StatusSnapshot{DeviceFlowEnabled: true},
	}
	srv, err := NewServer(fs, gh, nil)
	require.NoError(t, err)

	previewCookie := &http.Cookie{Name: proxy.PreviewTargetCookieName, Value: "dev-1:4096"}

	// Management routes under /_control and health probes must NOT be hijacked even when preview cookie is present.
	for _, tc := range []struct {
		method string
		path   string
		status int
	}{
		{http.MethodGet, "/_control", http.StatusOK},
		{http.MethodGet, "/_control/", http.StatusOK},
		{http.MethodGet, "/_control/api/overview", http.StatusOK},
		{http.MethodGet, "/_control/api/github/status", http.StatusOK},
		{http.MethodGet, "/healthz", http.StatusOK},
		{http.MethodGet, "/readyz", http.StatusOK},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
		req.AddCookie(previewCookie)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		assert.Equal(t, tc.status, rec.Code, "route %s %s", tc.method, tc.path)
		if tc.path == "/_control/api/overview" {
			assert.Equal(t, "alice@example.com", fs.lastOwner)
		}
	}

	form := url.Values{"name": {"sb-test"}, "template": {"opencode-ephemeral"}}
	postReq := httptest.NewRequest(http.MethodPost, "/_control/sandboxes", strings.NewReader(form.Encode()))
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postReq.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	postReq.AddCookie(previewCookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, postReq)
	assert.Equal(t, http.StatusSeeOther, rec.Code)
	assert.Empty(t, proxiedPaths)

	// /preview/dev-1/4096/ proxies directly under the path prefix without setting preview cookie.
	req := httptest.NewRequest(http.MethodGet, "/preview/dev-1/4096/", nil)
	req.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "from-router:/", rec.Body.String())
	assert.Empty(t, rec.Result().Cookies())

	// Subpaths under /preview/dev-1/4096/... proxy directly to the sandbox.
	for _, subPath := range []string{"/static/xterm.js", "/status"} {
		req = httptest.NewRequest(http.MethodGet, "/preview/dev-1/4096"+subPath, nil)
		req.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
		rec = httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "from-router:"+subPath, rec.Body.String())
	}

	// Unknown root path -> 404 even with legacy preview cookie; GET / -> 302 /_control.
	req = httptest.NewRequest(http.MethodGet, "/_assets/app.js", nil)
	req.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	req.AddCookie(previewCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusNotFound, rec.Code)

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	req.AddCookie(previewCookie)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusFound, rec.Code)
	assert.Equal(t, proxy.ControlBasePath, rec.Header().Get("Location"))
}

func TestDynamicHooksAndRunsUI(t *testing.T) {
	fs := &fakeService{cfg: config.Default()}
	srv, err := NewServer(fs, &fakeGHAuth{}, nil)
	require.NoError(t, err)

	// Without automation configured, POST /hooks/<id> returns 404.
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/hooks/nonexistent", strings.NewReader(`{}`)))
	assert.Equal(t, http.StatusNotFound, rec.Code)

	store, err := automation.OpenStore(t.Context(), filepath.Join(t.TempDir(), "automation.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	rules, err := automation.ParseRulesYAML([]byte(`
rules:
  - name: mimir-alerts
    enabled: true
    match:
      source: alertmanager
      event_type: alert.firing
    close_on:
      event_type: alert.resolved
`))
	require.NoError(t, err)

	engine, err := automation.NewEngine(automation.EngineOptions{
		Store:        store,
		Rules:        rules,
		SyncDispatch: true,
	})
	require.NoError(t, err)
	require.NoError(t, engine.EnsureInitialAlertmanagerHook(t.Context(), "am-test-hook", "top-secret"))
	srv.SetAutomation(engine)

	// Unused hook returns 404.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/hooks/unknown-id", strings.NewReader(`{}`)))
	assert.Equal(t, http.StatusNotFound, rec.Code)

	// Invalid token returns 401.
	badReq := httptest.NewRequest(http.MethodPost, "/hooks/am-test-hook", strings.NewReader(`{"status":"firing","groupKey":"g1"}`))
	badReq.Header.Set("Authorization", "Bearer wrong")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, badReq)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	// Valid Alertmanager firing payload creates a Run.
	amBody := `{"status":"firing","groupKey":"g1","commonLabels":{"alertname":"FluxReconcileFailure","namespace":"flux-system","severity":"critical"}}`
	okReq := httptest.NewRequest(http.MethodPost, "/hooks/am-test-hook", strings.NewReader(amBody))
	okReq.Header.Set("Authorization", "Bearer top-secret")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, okReq)
	assert.Equal(t, http.StatusAccepted, rec.Code)

	var hookRes automation.WebhookResult
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &hookRes))
	require.NotEmpty(t, hookRes.RunID)

	// /runs without Tailscale header -> 401.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/runs", nil))
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	// /runs and /runs/<id> with Tailscale header -> 200 SPA shell, and JSON APIs contain alert title.
	runsReq := httptest.NewRequest(http.MethodGet, "/runs", nil)
	runsReq.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, runsReq)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `<div id="root"></div>`)

	runsAPIReq := httptest.NewRequest(http.MethodGet, "/_control/api/runs", nil)
	runsAPIReq.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, runsAPIReq)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "FluxReconcileFailure (flux-system)")
	assert.Contains(t, rec.Body.String(), hookRes.RunID)

	detailReq := httptest.NewRequest(http.MethodGet, "/runs/"+hookRes.RunID, nil)
	detailReq.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, detailReq)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `<div id="root"></div>`)

	detailAPIReq := httptest.NewRequest(http.MethodGet, "/_control/api/runs/"+hookRes.RunID+"/detail", nil)
	detailAPIReq.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, detailAPIReq)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "FluxReconcileFailure (flux-system)")

	// Deleting the hook via API causes subsequent POST /hooks/<id> to return 404.
	delReq := httptest.NewRequest(http.MethodDelete, "/_control/api/hooks/am-test-hook", nil)
	delReq.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, delReq)
	assert.Equal(t, http.StatusNoContent, rec.Code)

	afterDelReq := httptest.NewRequest(http.MethodPost, "/hooks/am-test-hook", strings.NewReader(amBody))
	afterDelReq.Header.Set("Authorization", "Bearer top-secret")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, afterDelReq)
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

func TestHookAPISandboxOwnershipAuthorization(t *testing.T) {
	sandboxes := map[string]*k8s.SandboxInfo{
		"alice-sb": {Name: "alice-sb", UID: "uid-alice", Owner: "alice@example.com", Ready: true},
		"bob-sb":   {Name: "bob-sb", UID: "uid-bob", Owner: "bob@example.com", Ready: true},
	}
	fs := &fakeService{
		cfg: config.Default(),
		accessFn: func(requester, name string) (*k8s.SandboxInfo, error) {
			sb, ok := sandboxes[name]
			if !ok {
				return nil, service.ErrSandboxNotFound
			}
			if err := owner.Check(sb.Owner, requester); err != nil {
				return nil, err
			}
			return sb, nil
		},
	}
	srv, err := NewServer(fs, &fakeGHAuth{}, nil)
	require.NoError(t, err)

	store, err := automation.OpenStore(t.Context(), filepath.Join(t.TempDir(), "automation.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	engine, err := automation.NewEngine(automation.EngineOptions{Store: store})
	require.NoError(t, err)
	srv.SetAutomation(engine)

	// Alice cannot create a sandbox hook targeting Bob's sandbox -> 403 Forbidden.
	createBobReq := httptest.NewRequest(http.MethodPost, "/_control/api/hooks", strings.NewReader(`{"target_type":"sandbox","target_name":"bob-sb","sandbox_uid":"uid-bob"}`))
	createBobReq.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, createBobReq)
	assert.Equal(t, http.StatusForbidden, rec.Code)

	// Bob creates a hook targeting his own sandbox -> 201 Created.
	createBobOwnReq := httptest.NewRequest(http.MethodPost, "/_control/api/hooks", strings.NewReader(`{"target_type":"sandbox","target_name":"bob-sb"}`))
	createBobOwnReq.Header.Set(proxy.HeaderTailscaleUserLogin, "bob@example.com")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, createBobOwnReq)
	require.Equal(t, http.StatusCreated, rec.Code)
	var bobHook automation.CreateHookResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &bobHook))
	assert.Equal(t, "uid-bob", bobHook.Hook.SandboxUID)

	// Alice cannot delete Bob's sandbox hook -> 403 Forbidden.
	delBobByAlice := httptest.NewRequest(http.MethodDelete, "/_control/api/hooks/"+bobHook.Hook.ID, nil)
	delBobByAlice.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, delBobByAlice)
	assert.Equal(t, http.StatusForbidden, rec.Code)

	// Once Bob's sandbox no longer exists (orphaned hook), deletion is permitted -> 204 No Content.
	delete(sandboxes, "bob-sb")
	delOrphan := httptest.NewRequest(http.MethodDelete, "/_control/api/hooks/"+bobHook.Hook.ID, nil)
	delOrphan.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, delOrphan)
	assert.Equal(t, http.StatusNoContent, rec.Code)
}

func TestApprovalMCPAndApproveRejectWebFlow(t *testing.T) {
	fs := &fakeService{cfg: config.Default()}
	srv, err := NewServer(fs, &fakeGHAuth{}, nil)
	require.NoError(t, err)

	store, err := automation.OpenStore(t.Context(), filepath.Join(t.TempDir(), "automation.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	rules, err := automation.ParseRulesYAML([]byte(`
rules:
  - name: mimir-alerts
    enabled: true
    match:
      source: alertmanager
      event_type: alert.firing
    approval_policy:
      allowed_escalation:
        k8s: ["k8s_rollout_restart", "ceph_ops_*"]
      grant_ttl: 10m
`))
	require.NoError(t, err)

	engine, err := automation.NewEngine(automation.EngineOptions{
		Store: store,
		Rules: rules,
	})
	require.NoError(t, err)
	srv.SetAutomation(engine)

	// Seed a running Run bound to sandbox sb-run-1.
	require.NoError(t, store.CreateRun(t.Context(), automation.Run{
		ID:          "run-test-1",
		Source:      "alertmanager",
		RuleName:    "mimir-alerts",
		DedupeKey:   "alertmanager:k1",
		Title:       "CephMgrDown (rook-ceph)",
		Severity:    "critical",
		Scope:       map[string]string{"namespace": "rook-ceph"},
		SandboxName: "sb-run-1",
		SandboxUID:  "uid-1",
		Status:      automation.RunStatusRunning,
	}))

	// Sandbox requests approval via POST /mcp/approval with X-Sandbox-ID.
	mcpPayload := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"sandbox_request_approval","arguments":{"root_cause":"mgr stalled","plan":"restart mgr","rollback":"none","requested_grants":{"k8s":["ceph_ops_restart_mgr"]}}}}`
	mcpReq := httptest.NewRequest(http.MethodPost, "/mcp/approval", strings.NewReader(mcpPayload))
	mcpReq.Header.Set("X-Sandbox-ID", "sb-run-1")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, mcpReq)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), `"isError":true`)
	assert.Contains(t, rec.Body.String(), `approval_id`)

	approvals, err := engine.ListApprovalsByRun(t.Context(), "run-test-1")
	require.NoError(t, err)
	require.Len(t, approvals, 1)
	aprID := approvals[0].ID

	// GET /runs/run-test-1 serves the SPA shell and /_control/api/runs/run-test-1/detail returns approval details.
	detailReq := httptest.NewRequest(http.MethodGet, "/runs/run-test-1", nil)
	detailReq.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, detailReq)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `<div id="root"></div>`)

	detailAPIReq := httptest.NewRequest(http.MethodGet, "/_control/api/runs/run-test-1/detail", nil)
	detailAPIReq.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, detailAPIReq)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "ceph_ops_restart_mgr")
	assert.Contains(t, rec.Body.String(), aprID)
	assert.Contains(t, rec.Body.String(), "mgr stalled")
	assert.Contains(t, rec.Body.String(), "restart mgr")

	// Events API returns active status while run is waiting_approval.
	evReq := httptest.NewRequest(http.MethodGet, "/_control/api/runs/run-test-1/events?after=0", nil)
	evReq.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, evReq)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"is_active":true`)
	assert.Contains(t, rec.Body.String(), `"run_status":"waiting_approval"`)

	// Approve without Tailscale header -> 401.
	unauthReq := httptest.NewRequest(http.MethodPost, "/_control/api/approvals/"+aprID+"/approve", strings.NewReader(`{}`))
	unauthReq.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, unauthReq)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	// Approve via form submission redirects back to /runs/run-test-1 and marks approved.
	form := url.Values{"grant": {"k8s:ceph_ops_restart_mgr"}}
	approveReq := httptest.NewRequest(http.MethodPost, "/_control/api/approvals/"+aprID+"/approve", strings.NewReader(form.Encode()))
	approveReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	approveReq.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, approveReq)
	assert.Equal(t, http.StatusSeeOther, rec.Code)
	assert.Equal(t, "/runs/run-test-1", rec.Header().Get("Location"))

	updated, err := engine.GetApproval(t.Context(), aprID)
	require.NoError(t, err)
	assert.Equal(t, automation.ApprovalStatusApproved, updated.Status)
	assert.Equal(t, "alice@example.com", updated.ApprovedBy)

	// Sandbox submits a post-remediation report via sandbox_submit_report.
	reportPayload := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"sandbox_submit_report","arguments":{"summary":"Root cause: Ceph mgr stalled.\nAction: restarted mgr.\nVerification: HEALTH_OK."}}}`
	reportReq := httptest.NewRequest(http.MethodPost, "/mcp/approval", strings.NewReader(reportPayload))
	reportReq.Header.Set("X-Sandbox-ID", "sb-run-1")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, reportReq)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), `"isError":true`)
	assert.Contains(t, rec.Body.String(), `Report saved to Run summary.`)

	run, err := engine.GetRun(t.Context(), "run-test-1")
	require.NoError(t, err)
	assert.Equal(t, automation.RunStatusCompleted, run.Status)
	assert.Contains(t, run.SummaryMD, "Verification: HEALTH_OK.")

	// Detail API includes the saved SummaryMD and inactive status.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, detailAPIReq)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "Root cause: Ceph mgr stalled.")
	assert.Contains(t, rec.Body.String(), `"is_run_active":false`)

	// Events API reports is_active=false once run is completed so the SPA stops polling.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, evReq)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"is_active":false`)
	assert.Contains(t, rec.Body.String(), `"run_status":"completed"`)
}

func TestInternalRuleEventsForCronJobs(t *testing.T) {
	store, err := automation.OpenStore(t.Context(), ":memory:")
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	engine, err := automation.NewEngine(automation.EngineOptions{
		Store: store,
		Rules: []automation.TriggerRule{{
			Name:  "daily-check",
			Match: automation.MatchSpec{Source: "cron", EventType: "schedule.tick"},
		}},
		SyncDispatch: true,
	})
	require.NoError(t, err)

	fakeSvc := &fakeService{cfg: config.Default()}
	fakeSvc.cfg.RunnerAuthToken = "cron-secret-token"
	srv, err := NewServer(fakeSvc, &fakeGHAuth{}, nil)
	require.NoError(t, err)
	srv.SetAutomation(engine)

	payload := `{"source":"cron","event_type":"schedule.tick","dedupe_key":"cron:daily:2026-12-29","title":"Daily Health Check"}`

	// Missing X-Runner-Token -> 401.
	req := httptest.NewRequest(http.MethodPost, "/internal/rules/daily-check/events?skip_if_seen=true", strings.NewReader(payload))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	// Valid X-Runner-Token -> 202 Accepted.
	req = httptest.NewRequest(http.MethodPost, "/internal/rules/daily-check/events?skip_if_seen=true", strings.NewReader(payload))
	req.Header.Set("X-Runner-Token", "cron-secret-token")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusAccepted, rec.Code)
	assert.Contains(t, rec.Body.String(), `"status":"accepted"`)

	// Second call with same dedupe_key and skip_if_seen=true -> 200 already_seen.
	req = httptest.NewRequest(http.MethodPost, "/internal/rules/daily-check/events?skip_if_seen=true", strings.NewReader(payload))
	req.Header.Set("X-Runner-Token", "cron-secret-token")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"status":"already_seen"`)
}

type fakeCronJobs struct {
	list      []k8s.CronJobInfo
	triggered []string
}

func (f *fakeCronJobs) ListTriggerableCronJobs(_ context.Context, _ string) ([]k8s.CronJobInfo, error) {
	return f.list, nil
}

func (f *fakeCronJobs) TriggerCronJob(_ context.Context, _, name string) (string, error) {
	f.triggered = append(f.triggered, name)
	return name + "-manual-abc", nil
}

func TestRunsPageAndManualCronJobTrigger(t *testing.T) {
	fakeSvc := &fakeService{cfg: config.Default()}
	srv, err := NewServer(fakeSvc, &fakeGHAuth{}, nil)
	require.NoError(t, err)
	cj := &fakeCronJobs{
		list: []k8s.CronJobInfo{{
			Name:     "renovate-review-poller",
			Schedule: "*/15 * * * *",
			TimeZone: "Asia/Tokyo",
		}},
	}
	srv.SetCronJobManager(cj)

	// GET /runs serves the SPA shell and /_control/api/cronjobs lists triggerable CronJobs.
	req := httptest.NewRequest(http.MethodGet, "/runs", nil)
	req.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `<div id="root"></div>`)

	cjReq := httptest.NewRequest(http.MethodGet, "/_control/api/cronjobs", nil)
	cjReq.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, cjReq)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "renovate-review-poller")

	// POST /_control/cronjobs/{name}/trigger without auth -> 401.
	unauth := httptest.NewRequest(http.MethodPost, "/_control/cronjobs/renovate-review-poller/trigger", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, unauth)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	// POST /_control/cronjobs/{name}/trigger with Tailscale auth -> 303 redirect to /runs?msg=...
	trig := httptest.NewRequest(http.MethodPost, "/_control/cronjobs/renovate-review-poller/trigger", nil)
	trig.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, trig)
	assert.Equal(t, http.StatusSeeOther, rec.Code)
	assert.Contains(t, rec.Header().Get("Location"), "/runs?msg=")
	assert.Equal(t, []string{"renovate-review-poller"}, cj.triggered)
}

type fakeWebDurableClient struct {
	started []string
	events  []automation.DurableEvent
}

func (f *fakeWebDurableClient) StartRun(_ context.Context, runID, _, _, _ string) error {
	f.started = append(f.started, runID)
	return nil
}
func (f *fakeWebDurableClient) SubmitInput(_ context.Context, _, _, _, _ string) error { return nil }
func (f *fakeWebDurableClient) ListEvents(_ context.Context, _ string, afterID int64) ([]automation.DurableEvent, error) {
	var out []automation.DurableEvent
	for _, ev := range f.events {
		if ev.ID > afterID {
			out = append(out, ev)
		}
	}
	return out, nil
}
func (f *fakeWebDurableClient) AbortRun(_ context.Context, _ string) error { return nil }

func TestTabbedDashboardAndManualDurableSession(t *testing.T) {
	store, err := automation.OpenStore(t.Context(), ":memory:")
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	durable := &fakeWebDurableClient{}
	engine, err := automation.NewEngine(automation.EngineOptions{
		Store:   store,
		Durable: durable,
	})
	require.NoError(t, err)

	fakeSvc := &fakeService{cfg: config.Default()}
	srv, err := NewServer(fakeSvc, &fakeGHAuth{}, nil)
	require.NoError(t, err)
	srv.SetAutomation(engine)

	// GET /_control serves the SPA shell and /_control/api/dashboard reports has_durable_runner=true.
	req := httptest.NewRequest(http.MethodGet, "/_control", nil)
	req.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `<div id="root"></div>`)

	dashReq := httptest.NewRequest(http.MethodGet, "/_control/api/dashboard", nil)
	dashReq.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	dashRec := httptest.NewRecorder()
	srv.ServeHTTP(dashRec, dashReq)
	require.Equal(t, http.StatusOK, dashRec.Code)
	assert.Contains(t, dashRec.Body.String(), `"has_durable_runner":true`)

	// POST /_control/durable/sessions starts a manual durable session and redirects to /runs/{id}.
	form := url.Values{"title": {"Check Ceph"}, "prompt": {"Inspect Ceph health"}, "preset": {"infra-readonly"}}
	postReq := httptest.NewRequest(http.MethodPost, "/_control/durable/sessions", strings.NewReader(form.Encode()))
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postReq.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, postReq)
	assert.Equal(t, http.StatusSeeOther, rec.Code)
	assert.Contains(t, rec.Header().Get("Location"), "/runs/run-")
	require.Len(t, durable.started, 1)
}

func TestRunDetailCollapsesOlderTimelineEvents(t *testing.T) {
	store, err := automation.OpenStore(t.Context(), ":memory:")
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	durable := &fakeWebDurableClient{}
	for i := int64(1); i <= 7; i++ {
		durable.events = append(durable.events, automation.DurableEvent{
			ID:        i,
			RunID:     "run-collapse-1",
			Timestamp: "2026-12-30T01:00:00Z",
			Kind:      "status",
			Title:     fmt.Sprintf("event-%d", i),
			Detail:    fmt.Sprintf("detail-%d", i),
		})
	}
	engine, err := automation.NewEngine(automation.EngineOptions{
		Store:   store,
		Durable: durable,
	})
	require.NoError(t, err)
	require.NoError(t, store.CreateRun(t.Context(), automation.Run{
		ID:        "run-collapse-1",
		RuleName:  "manual-chat",
		Source:    "manual",
		DedupeKey: "manual:collapse-1",
		Title:     "Collapse Test",
		Status:    automation.RunStatusRunning,
		Severity:  "info",
	}))

	fakeSvc := &fakeService{cfg: config.Default()}
	srv, err := NewServer(fakeSvc, &fakeGHAuth{}, nil)
	require.NoError(t, err)
	srv.SetAutomation(engine)

	req := httptest.NewRequest(http.MethodGet, "/runs/run-collapse-1", nil)
	req.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()

	// Initial HTML serves the SPA shell immediately (no synchronous runner call).
	assert.Contains(t, body, `<div id="root"></div>`)

	// Async initial tail=5 request returns only the latest 5 events (3..7), total=7, older_count=2.
	tailReq := httptest.NewRequest(http.MethodGet, "/_control/api/runs/run-collapse-1/events?tail=5", nil)
	tailReq.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	tailRec := httptest.NewRecorder()
	srv.ServeHTTP(tailRec, tailReq)
	require.Equal(t, http.StatusOK, tailRec.Code)
	tailBody := tailRec.Body.String()
	assert.Contains(t, tailBody, `"total":7`)
	assert.Contains(t, tailBody, `"older_count":2`)
	assert.Contains(t, tailBody, `event-3`)
	assert.Contains(t, tailBody, `event-7`)
	assert.NotContains(t, tailBody, `event-2`)

	// On-demand before=3 request returns the 2 older events (1..2).
	beforeReq := httptest.NewRequest(http.MethodGet, "/_control/api/runs/run-collapse-1/events?before=3", nil)
	beforeReq.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	beforeRec := httptest.NewRecorder()
	srv.ServeHTTP(beforeRec, beforeReq)
	require.Equal(t, http.StatusOK, beforeRec.Code)
	beforeBody := beforeRec.Body.String()
	assert.Contains(t, beforeBody, `event-1`)
	assert.Contains(t, beforeBody, `event-2`)
	assert.NotContains(t, beforeBody, `event-3`)

	// Steering a failed run via HTMX resumes it to running and returns HX-Redirect.
	require.NoError(t, store.CreateRun(t.Context(), automation.Run{
		ID:        "run-failed-1",
		RuleName:  "manual-chat",
		Source:    "manual",
		DedupeKey: "manual:failed-1",
		Title:     "Failed Run",
		Status:    automation.RunStatusFailed,
		Severity:  "warning",
	}))
	steerForm := url.Values{"content": {"Please retry"}, "when_busy": {"followUp"}}
	steerReq := httptest.NewRequest(http.MethodPost, "/_control/api/runs/run-failed-1/steer", strings.NewReader(steerForm.Encode()))
	steerReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	steerReq.Header.Set("HX-Request", "true")
	steerReq.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	steerRec := httptest.NewRecorder()
	srv.ServeHTTP(steerRec, steerReq)
	require.Equal(t, http.StatusNoContent, steerRec.Code)
	assert.Equal(t, "/runs/run-failed-1", steerRec.Header().Get("HX-Redirect"))
	resumed, err := store.GetRun(t.Context(), "run-failed-1")
	require.NoError(t, err)
	assert.Equal(t, automation.RunStatusRunning, resumed.Status)
}

func TestInternalTurnSettledUpdatesStatusAndHeader(t *testing.T) {
	store, err := automation.OpenStore(t.Context(), ":memory:")
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	durable := &fakeWebDurableClient{}
	engine, err := automation.NewEngine(automation.EngineOptions{
		Store:   store,
		Durable: durable,
	})
	require.NoError(t, err)
	require.NoError(t, store.CreateRun(t.Context(), automation.Run{
		ID:        "run-turn-1",
		RuleName:  "manual-chat",
		Source:    "manual",
		DedupeKey: "manual:turn-1",
		Title:     "Spec Review",
		Status:    automation.RunStatusRunning,
		Severity:  "info",
	}))

	cfg := config.Default()
	cfg.RunnerAuthToken = "secret-runner-token"
	fakeSvc := &fakeService{cfg: cfg}
	srv, err := NewServer(fakeSvc, &fakeGHAuth{}, nil)
	require.NoError(t, err)
	srv.SetAutomation(engine)

	// Missing runner token is rejected.
	unauthReq := httptest.NewRequest(http.MethodPost, "/internal/runs/run-turn-1/turn-settled", strings.NewReader(`{"status":"answered"}`))
	unauthRec := httptest.NewRecorder()
	srv.ServeHTTP(unauthRec, unauthReq)
	assert.Equal(t, http.StatusUnauthorized, unauthRec.Code)

	// Valid runner token transitions running -> waiting_input.
	req := httptest.NewRequest(http.MethodPost, "/internal/runs/run-turn-1/turn-settled", strings.NewReader(`{"status":"answered","summary":"Please review the spec."}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Runner-Token", "secret-runner-token")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	// Events API returns run_status=waiting_input and keeps is_active=true.
	evReq := httptest.NewRequest(http.MethodGet, "/_control/api/runs/run-turn-1/events?after=0", nil)
	evReq.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	evRec := httptest.NewRecorder()
	srv.ServeHTTP(evRec, evReq)
	assert.Equal(t, http.StatusOK, evRec.Code)
	assert.Contains(t, evRec.Body.String(), `"run_status":"waiting_input"`)
	assert.Contains(t, evRec.Body.String(), `"is_active":true`)

	// Detail API returns the waiting_input status and active flag.
	detailReq := httptest.NewRequest(http.MethodGet, "/_control/api/runs/run-turn-1/detail", nil)
	detailReq.Header.Set(proxy.HeaderTailscaleUserLogin, "alice@example.com")
	detailRec := httptest.NewRecorder()
	srv.ServeHTTP(detailRec, detailReq)
	require.Equal(t, http.StatusOK, detailRec.Code)
	assert.Contains(t, detailRec.Body.String(), `"status":"waiting_input"`)
	assert.Contains(t, detailRec.Body.String(), `"is_run_active":true`)
}
