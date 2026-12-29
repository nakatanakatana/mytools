package web

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/nakatanakatana/mytools/internal/ptysupervisor"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/automation"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/brokerclient"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/config"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/githubauth"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/k8s"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/owner"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/proxy"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/service"
	"github.com/nakatanakatana/mytools/internal/webpush"
)

//go:embed templates/index.html templates/runs.html templates/run_detail.html templates/sw.js templates/manifest.json
var templateFS embed.FS

// ControlService is the subset of service.Service needed by the HTTP layer.
type ControlService interface {
	proxy.SandboxEnsurer
	Config() config.Config
	Ping(ctx context.Context) error
	Overview(ctx context.Context) (*service.DashboardData, error)
	OverviewFor(ctx context.Context, requester string) (*service.DashboardData, error)
	Create(ctx context.Context, req service.CreateRequest) (*service.CreateResult, error)
	Suspend(ctx context.Context, requester, name string) error
	Resume(ctx context.Context, requester, name string) error
	Delete(ctx context.Context, requester, name string) error
	CreateCheckpoint(ctx context.Context, requester, sandboxName, checkpointName string) (string, error)
	DeleteCheckpoint(ctx context.Context, requester, name string) error
	GetLogs(ctx context.Context, requester, sandboxName string, tailLines int64) (string, error)
	ListGrants(ctx context.Context, requester, sandboxName string) ([]brokerclient.Grant, error)
	PutGrant(ctx context.Context, requester, sandboxName, provider string, req brokerclient.GrantRequest) (*brokerclient.Grant, error)
	DeleteGrant(ctx context.Context, requester, sandboxName, provider string) error
	SyncSandboxMCP(ctx context.Context, sandboxName string)
	VerifySandboxAccess(ctx context.Context, requester, name string) (*k8s.SandboxInfo, error)
}

// GitHubAuthService abstracts GitHub App Device Flow and credential-broker GitHub grant operations.
type GitHubAuthService interface {
	Enabled() bool
	Status(ctx context.Context, sandboxID string) githubauth.StatusSnapshot
	StartDeviceFlow(ctx context.Context, sandboxID, owner string) (githubauth.FlowStatus, <-chan githubauth.FlowStatus, error)
	Logout(ctx context.Context, sandboxID string) (*githubauth.ProxyStatus, error)
}

// StatusFetcher queries a sandbox's OSC 7501 status from pty-supervisor.
type StatusFetcher interface {
	GetStatus(ctx context.Context, sandboxName, sandboxUID string) (*ptysupervisor.StatusSnapshot, error)
}

// PushService manages Web Push VAPID keys and per-owner subscriptions.
type PushService interface {
	PublicKey() string
	Subscribe(userOwner string, sub webpush.Subscription) error
	Unsubscribe(userOwner, endpoint string) error
}

// SlackAuthService handles Slack OAuth v2 login and callback token exchange.
type SlackAuthService interface {
	Enabled() bool
	StartAuth(sandboxID, userOwner, profile, redirectURI string) (state, authorizeURL string, err error)
	CompleteAuth(ctx context.Context, code, state, cookieState, userOwner string) (sandboxID string, err error)
}

// AutomationService handles dynamic webhooks, trigger rules, and automation Runs.
type AutomationService interface {
	HandleWebhook(ctx context.Context, hookID, authHeader, sigHeader string, body []byte) (automation.WebhookResult, int, error)
	ServeMCPApproval(w http.ResponseWriter, r *http.Request)
	CreateHook(ctx context.Context, req automation.CreateHookRequest) (*automation.CreateHookResponse, error)
	GetHook(ctx context.Context, id string) (*automation.Hook, error)
	ListHooks(ctx context.Context) ([]automation.Hook, error)
	DeleteHook(ctx context.Context, id string) error
	ListRuns(ctx context.Context, limit int) ([]automation.Run, error)
	GetRun(ctx context.Context, id string) (*automation.Run, error)
	ListApprovalsByRun(ctx context.Context, runID string) ([]automation.Approval, error)
	Approve(ctx context.Context, approvalID, approvedBy string, selectedGrants map[string][]string) (*automation.Approval, error)
	Reject(ctx context.Context, approvalID, decidedBy, feedback string) (*automation.Approval, error)
	SteerRun(ctx context.Context, runID, actor, content, whenBusy string) error
	ListRunEvents(ctx context.Context, runID string, afterID int64) ([]automation.DurableEvent, error)
	HasDurableRunner() bool
	EnsureRunSandbox(ctx context.Context, runID string) (*k8s.SandboxInfo, error)
}

// SandboxHTTPProxy forwards internal JSON POST requests to a sandbox via sandbox-router.
type SandboxHTTPProxy interface {
	ProxyJSON(ctx context.Context, sandboxName, sandboxUID, path string, body []byte) (int, []byte, error)
}

const slackOAuthStateCookie = "sandbox_slack_oauth_state"

// Server serves the Web UI, health probes, JSON API, and preview reverse proxy.
type Server struct {
	svc           ControlService
	ghAuth        GitHubAuthService
	slackAuth     SlackAuthService
	statusFetcher StatusFetcher
	pushSvc       PushService
	automation    AutomationService
	sandboxProxy  SandboxHTTPProxy
	preview       *proxy.PreviewHandler
	tmpl          *template.Template
	runsTmpl      *template.Template
	runDetailTmpl *template.Template
	mux           *http.ServeMux
}

// SetStatusFetcher configures optional OSC 7501 status fetching for dashboard badges.
func (s *Server) SetStatusFetcher(f StatusFetcher) {
	s.statusFetcher = f
}

// SetPushService configures optional Web Push subscription endpoints.
func (s *Server) SetPushService(p PushService) {
	s.pushSvc = p
}

// SetSandboxProxy configures the router-backed HTTP proxy for pi-durable sandbox delegation.
func (s *Server) SetSandboxProxy(p SandboxHTTPProxy) {
	s.sandboxProxy = p
}

// SetSlackAuth configures optional Slack OAuth v2 login endpoints.
func (s *Server) SetSlackAuth(sa SlackAuthService) {
	s.slackAuth = sa
}

// SetAutomation configures dynamic webhook endpoints and Run management UI/API.
func (s *Server) SetAutomation(a AutomationService) {
	s.automation = a
}

type dashboardView struct {
	Data               *service.DashboardData
	AgentStatuses      map[string]*ptysupervisor.StatusSnapshot
	SandboxGrants      map[string][]brokerclient.Grant
	PushEnabled        bool
	SlackAuthEnabled   bool
	GitHubAuth         *githubauth.StatusSnapshot
	GitHubTokenExpires string
	ActivePreview      string
	UserLogin          string
	EphemeralTemplate  string
	PersistentTemplate string
	OpenCodePort       int
	Message            string
	Error              string
}

// NewServer creates the HTTP handler tree for sandbox-control.
func NewServer(svc ControlService, ghAuth GitHubAuthService, tokenMinter proxy.SandboxTokenMinter) (*Server, error) {
	cfg := svc.Config()
	previewHandler, err := proxy.NewPreviewHandler(
		cfg.RouterURL,
		cfg.Namespace,
		cfg.AllowUnauthenticatedPreview,
		svc,
		tokenMinter,
	)
	if err != nil {
		return nil, err
	}
	tmpl, err := template.ParseFS(templateFS, "templates/index.html")
	if err != nil {
		return nil, fmt.Errorf("parse dashboard template: %w", err)
	}
	runsTmpl, err := template.ParseFS(templateFS, "templates/runs.html")
	if err != nil {
		return nil, fmt.Errorf("parse runs template: %w", err)
	}
	runDetailTmpl, err := template.ParseFS(templateFS, "templates/run_detail.html")
	if err != nil {
		return nil, fmt.Errorf("parse run detail template: %w", err)
	}

	s := &Server{
		svc:           svc,
		ghAuth:        ghAuth,
		preview:       previewHandler,
		tmpl:          tmpl,
		runsTmpl:      runsTmpl,
		runDetailTmpl: runDetailTmpl,
		mux:           http.NewServeMux(),
	}
	s.routes()
	return s, nil
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /readyz", s.handleReadyz)
	s.mux.HandleFunc("GET /sw.js", s.handleServiceWorker)
	s.mux.HandleFunc("GET /manifest.json", s.handleManifest)
	s.mux.HandleFunc("GET /_control", s.handleDashboard)
	s.mux.HandleFunc("GET /_control/{$}", s.handleDashboard)
	s.mux.HandleFunc("GET /_control/api/overview", s.handleOverviewJSON)
	s.mux.HandleFunc("GET /_control/api/push/vapid-public-key", s.handleVAPIDPublicKey)
	s.mux.HandleFunc("POST /_control/api/push/subscribe", s.handlePushSubscribe)
	s.mux.HandleFunc("POST /_control/api/push/unsubscribe", s.handlePushUnsubscribe)
	s.mux.HandleFunc("GET /_control/api/github/status", s.handleGitHubStatus)
	s.mux.HandleFunc("POST /_control/github/login", s.handleGitHubLogin)
	s.mux.HandleFunc("POST /_control/github/logout", s.handleGitHubLogout)
	s.mux.HandleFunc("GET /_control/slack/login", s.handleSlackLogin)
	s.mux.HandleFunc("GET /_control/slack/callback", s.handleSlackCallback)
	s.mux.HandleFunc("POST /_control/sandboxes", s.handleCreateSandbox)
	s.mux.HandleFunc("POST /_control/sandboxes/{name}/suspend", s.handleSuspend)
	s.mux.HandleFunc("POST /_control/sandboxes/{name}/resume", s.handleResume)
	s.mux.HandleFunc("POST /_control/sandboxes/{name}/delete", s.handleDeleteSandbox)
	s.mux.HandleFunc("POST /_control/sandboxes/{name}/checkpoint", s.handleCreateCheckpoint)
	s.mux.HandleFunc("GET /_control/sandboxes/{name}/logs", s.handleLogs)
	s.mux.HandleFunc("POST /_control/checkpoints/{name}/delete", s.handleDeleteCheckpoint)
	s.mux.HandleFunc("GET /_control/api/sandboxes/{name}/grants", s.handleListGrants)
	s.mux.HandleFunc("PUT /_control/api/sandboxes/{name}/grants/{provider}", s.handlePutGrant)
	s.mux.HandleFunc("DELETE /_control/api/sandboxes/{name}/grants/{provider}", s.handleDeleteGrant)
	s.mux.HandleFunc("POST /hooks/{hook_id}", s.handleDynamicHook)
	s.mux.HandleFunc("POST /mcp/approval", s.handleMCPApproval)
	s.mux.HandleFunc("GET /runs", s.handleRunsPage)
	s.mux.HandleFunc("GET /runs/{$}", s.handleRunsPage)
	s.mux.HandleFunc("GET /runs/{id}", s.handleRunDetailPage)
	s.mux.HandleFunc("GET /_control/runs", s.handleRunsPage)
	s.mux.HandleFunc("GET /_control/runs/{id}", s.handleRunDetailPage)
	s.mux.HandleFunc("GET /_control/api/runs", s.handleListRunsAPI)
	s.mux.HandleFunc("GET /_control/api/runs/{id}", s.handleGetRunAPI)
	s.mux.HandleFunc("GET /_control/api/runs/{id}/events", s.handleRunEventsAPI)
	s.mux.HandleFunc("POST /_control/api/runs/{id}/steer", s.handleSteerRunAPI)
	s.mux.HandleFunc("POST /_control/api/approvals/{id}/approve", s.handleApproveAPI)
	s.mux.HandleFunc("POST /_control/api/approvals/{id}/reject", s.handleRejectAPI)
	s.mux.HandleFunc("POST /internal/runs/{id}/sandbox/exec", s.handleInternalSandboxProxy("/exec"))
	s.mux.HandleFunc("POST /internal/runs/{id}/sandbox/fs/read", s.handleInternalSandboxProxy("/fs/read"))
	s.mux.HandleFunc("POST /internal/runs/{id}/sandbox/fs/write", s.handleInternalSandboxProxy("/fs/write"))
	s.mux.HandleFunc("GET /_control/api/hooks", s.handleListHooksAPI)
	s.mux.HandleFunc("POST /_control/api/hooks", s.handleCreateHookAPI)
	s.mux.HandleFunc("DELETE /_control/api/hooks/{id}", s.handleDeleteHookAPI)
	s.mux.HandleFunc("POST /_control/preview/clear", s.handleClearPreview)
	s.mux.Handle("/preview/", s.preview)
	s.mux.HandleFunc("/", s.preview.ServeFallback)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := s.svc.Ping(ctx); err != nil {
		http.Error(w, fmt.Sprintf("not ready: %v", err), http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ready"}`))
}

func (s *Server) handleServiceWorker(w http.ResponseWriter, _ *http.Request) {
	data, err := templateFS.ReadFile("templates/sw.js")
	if err != nil {
		http.Error(w, "missing service worker", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Service-Worker-Allowed", "/")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

func (s *Server) handleManifest(w http.ResponseWriter, _ *http.Request) {
	data, err := templateFS.ReadFile("templates/manifest.json")
	if err != nil {
		http.Error(w, "missing manifest", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
	_, _ = w.Write(data)
}

func (s *Server) handleVAPIDPublicKey(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireOwner(w, r); !ok {
		return
	}
	if s.pushSvc == nil {
		http.Error(w, "web push is not enabled", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"public_key": s.pushSvc.PublicKey()})
}

func (s *Server) handlePushSubscribe(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.pushSvc == nil {
		http.Error(w, "web push is not enabled", http.StatusNotFound)
		return
	}
	var sub webpush.Subscription
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&sub); err != nil {
		http.Error(w, "invalid push subscription: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.pushSvc.Subscribe(requester, sub); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write([]byte(`{"status":"subscribed"}`))
}

func (s *Server) handlePushUnsubscribe(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.pushSvc == nil {
		http.Error(w, "web push is not enabled", http.StatusNotFound)
		return
	}
	var body struct {
		Endpoint string `json:"endpoint"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&body); err != nil {
		http.Error(w, "invalid request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.pushSvc.Unsubscribe(requester, body.Endpoint); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"status":"unsubscribed"}`))
}

func (s *Server) handleSlackLogin(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.slackAuth == nil || !s.slackAuth.Enabled() {
		redirectWithError(w, r, "Slack OAuth is not configured")
		return
	}
	sandboxID := strings.TrimSpace(r.URL.Query().Get("sandbox"))
	if sandboxID == "" {
		redirectWithError(w, r, "sandbox is required for Slack login")
		return
	}
	// Verify requester owns the sandbox before starting OAuth.
	if _, err := s.svc.EnsureRunningAndReady(r.Context(), requester, sandboxID); err != nil && errors.Is(err, owner.ErrForbidden) {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	profile := strings.TrimSpace(r.URL.Query().Get("profile"))
	scheme := "https"
	if r.TLS == nil && !strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") && strings.HasPrefix(r.Host, "localhost") {
		scheme = "http"
	}
	redirectURI := fmt.Sprintf("%s://%s/_control/slack/callback", scheme, r.Host)
	state, authURL, err := s.slackAuth.StartAuth(sandboxID, requester, profile, redirectURI)
	if err != nil {
		redirectWithError(w, r, fmt.Sprintf("Slack OAuth start failed: %v", err))
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     slackOAuthStateCookie,
		Value:    state,
		Path:     "/_control/slack/callback",
		MaxAge:   600,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   scheme == "https",
	})
	http.Redirect(w, r, authURL, http.StatusFound)
}

func (s *Server) handleSlackCallback(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.slackAuth == nil || !s.slackAuth.Enabled() {
		redirectWithError(w, r, "Slack OAuth is not configured")
		return
	}
	// Clear one-time state cookie immediately.
	http.SetCookie(w, &http.Cookie{
		Name:     slackOAuthStateCookie,
		Value:    "",
		Path:     "/_control/slack/callback",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	if errParam := strings.TrimSpace(r.URL.Query().Get("error")); errParam != "" {
		redirectWithError(w, r, fmt.Sprintf("Slack authorization declined: %s", errParam))
		return
	}
	cookieVal := ""
	if c, err := r.Cookie(slackOAuthStateCookie); err == nil {
		cookieVal = c.Value
	}
	sandboxID, err := s.slackAuth.CompleteAuth(r.Context(), r.URL.Query().Get("code"), r.URL.Query().Get("state"), cookieVal, requester)
	if err != nil {
		redirectWithError(w, r, fmt.Sprintf("Slack authorization failed: %v", err))
		return
	}
	s.svc.SyncSandboxMCP(r.Context(), sandboxID)
	redirectWithMessage(w, r, fmt.Sprintf("Slack MCP authorized for %s", sandboxID))
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	data, err := s.svc.OverviewFor(r.Context(), requester)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to load overview: %v", err), http.StatusInternalServerError)
		return
	}
	cfg := s.svc.Config()
	view := dashboardView{
		Data:               data,
		AgentStatuses:      s.fetchAgentStatuses(r.Context(), data.Sandboxes),
		SandboxGrants:      s.fetchSandboxGrants(r.Context(), requester, data.Sandboxes),
		PushEnabled:        s.pushSvc != nil,
		SlackAuthEnabled:   s.slackAuth != nil && s.slackAuth.Enabled(),
		UserLogin:          requester,
		EphemeralTemplate:  cfg.EphemeralTemplate,
		PersistentTemplate: cfg.PersistentTemplate,
		OpenCodePort:       cfg.OpenCodePort,
		Message:            r.URL.Query().Get("msg"),
		Error:              r.URL.Query().Get("err"),
	}
	if c, err := r.Cookie(proxy.PreviewTargetCookieName); err == nil {
		if sb, port, parseErr := proxy.ParsePreviewTargetCookie(c.Value); parseErr == nil {
			view.ActivePreview = fmt.Sprintf("%s:%d", sb, port)
		}
	}
	if s.ghAuth != nil {
		snap := s.ghAuth.Status(r.Context(), "")
		view.GitHubAuth = &snap
		if snap.Proxy != nil && snap.Proxy.UserTokenExpiresAt != nil {
			view.GitHubTokenExpires = time.Unix(*snap.Proxy.UserTokenExpiresAt, 0).UTC().Format("2006-01-02 15:04 UTC")
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tmpl.Execute(w, view); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (s *Server) fetchAgentStatuses(ctx context.Context, sandboxes []k8s.SandboxInfo) map[string]*ptysupervisor.StatusSnapshot {
	if s.statusFetcher == nil || len(sandboxes) == 0 {
		return nil
	}
	out := make(map[string]*ptysupervisor.StatusSnapshot, len(sandboxes))
	for _, sb := range sandboxes {
		if sb.Suspended || !sb.Ready {
			continue
		}
		reqCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		st, err := s.statusFetcher.GetStatus(reqCtx, sb.Name, sb.UID)
		cancel()
		if err == nil && st != nil {
			out[sb.Name] = st
		}
	}
	return out
}

func (s *Server) fetchSandboxGrants(ctx context.Context, requester string, sandboxes []k8s.SandboxInfo) map[string][]brokerclient.Grant {
	if len(sandboxes) == 0 {
		return nil
	}
	out := make(map[string][]brokerclient.Grant, len(sandboxes))
	for _, sb := range sandboxes {
		reqCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		grants, err := s.svc.ListGrants(reqCtx, requester, sb.Name)
		cancel()
		if err == nil && len(grants) > 0 {
			out[sb.Name] = grants
		}
	}
	return out
}

func (s *Server) handleOverviewJSON(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	data, err := s.svc.OverviewFor(r.Context(), requester)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(data)
}

func (s *Server) handleGitHubStatus(w http.ResponseWriter, r *http.Request) {
	if s.ghAuth == nil {
		http.Error(w, "github auth not configured", http.StatusNotFound)
		return
	}
	sandboxID := strings.TrimSpace(r.URL.Query().Get("sandbox"))
	if sandboxID != "" {
		requester, ok := requireOwner(w, r)
		if !ok {
			return
		}
		if _, err := s.svc.ListGrants(r.Context(), requester, sandboxID); err != nil {
			writeOwnerOrBadRequestError(w, err)
			return
		}
	}
	snap := s.ghAuth.Status(r.Context(), sandboxID)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(snap)
}

func (s *Server) handleGitHubLogin(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.ghAuth == nil || !s.ghAuth.Enabled() {
		if wantsJSON(r) {
			http.Error(w, "github device flow is disabled", http.StatusBadRequest)
			return
		}
		redirectWithError(w, r, "GitHub Device Flow is disabled (GITHUB_APP_CLIENT_ID is not set)")
		return
	}
	sandboxID := extractGitHubSandboxID(r)
	if sandboxID == "" {
		if wantsJSON(r) {
			http.Error(w, "sandbox is required", http.StatusBadRequest)
			return
		}
		redirectWithError(w, r, "Select a sandbox before starting GitHub Device Flow")
		return
	}
	if _, err := s.svc.ListGrants(r.Context(), requester, sandboxID); err != nil {
		if wantsJSON(r) {
			writeOwnerOrBadRequestError(w, err)
			return
		}
		redirectWithError(w, r, err.Error())
		return
	}
	flow, done, err := s.ghAuth.StartDeviceFlow(r.Context(), sandboxID, requester)
	if err != nil {
		if wantsJSON(r) {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		redirectWithError(w, r, err.Error())
		return
	}
	if done != nil {
		go func(sb string, ch <-chan githubauth.FlowStatus) {
			res, ok := <-ch
			if !ok || res.State != githubauth.FlowStateCompleted {
				return
			}
			syncCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			s.svc.SyncSandboxMCP(syncCtx, sb)
		}(sandboxID, done)
	}
	if wantsJSON(r) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(flow)
		return
	}
	redirectWithMessage(w, r, fmt.Sprintf("GitHub Device Flow started for %s. Enter code %s at %s", sandboxID, flow.UserCode, flow.VerificationURI))
}

func (s *Server) handleGitHubLogout(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.ghAuth == nil {
		if wantsJSON(r) {
			http.Error(w, "github auth not configured", http.StatusNotFound)
			return
		}
		redirectWithError(w, r, "GitHub auth is not configured")
		return
	}
	sandboxID := extractGitHubSandboxID(r)
	if sandboxID == "" {
		if wantsJSON(r) {
			http.Error(w, "sandbox is required", http.StatusBadRequest)
			return
		}
		redirectWithError(w, r, "Select a sandbox before revoking GitHub auth")
		return
	}
	if _, err := s.svc.ListGrants(r.Context(), requester, sandboxID); err != nil {
		if wantsJSON(r) {
			writeOwnerOrBadRequestError(w, err)
			return
		}
		redirectWithError(w, r, err.Error())
		return
	}
	st, err := s.ghAuth.Logout(r.Context(), sandboxID)
	if err != nil {
		if wantsJSON(r) {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		redirectWithError(w, r, err.Error())
		return
	}
	s.svc.SyncSandboxMCP(r.Context(), sandboxID)
	if wantsJSON(r) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(st)
		return
	}
	redirectWithMessage(w, r, fmt.Sprintf("Revoked GitHub grant for %s (mode: %s)", sandboxID, st.Mode))
}

func extractGitHubSandboxID(r *http.Request) string {
	if v := strings.TrimSpace(r.URL.Query().Get("sandbox")); v != "" {
		return v
	}
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		var body struct {
			Sandbox   string `json:"sandbox"`
			SandboxID string `json:"sandbox_id"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<16)).Decode(&body); err == nil {
			if v := strings.TrimSpace(body.SandboxID); v != "" {
				return v
			}
			if v := strings.TrimSpace(body.Sandbox); v != "" {
				return v
			}
		}
		return ""
	}
	_ = r.ParseForm()
	if v := strings.TrimSpace(r.FormValue("sandbox_id")); v != "" {
		return v
	}
	return strings.TrimSpace(r.FormValue("sandbox"))
}

func writeOwnerOrBadRequestError(w http.ResponseWriter, err error) {
	if errors.Is(err, owner.ErrForbidden) {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	http.Error(w, err.Error(), http.StatusBadRequest)
}

func wantsJSON(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "application/json")
}

func (s *Server) handleCreateSandbox(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWithError(w, r, fmt.Sprintf("invalid form: %v", err))
		return
	}
	var ttl time.Duration
	if rawTTL := strings.TrimSpace(r.FormValue("ttl")); rawTTL != "" {
		d, err := time.ParseDuration(rawTTL)
		if err != nil {
			redirectWithError(w, r, fmt.Sprintf("invalid ttl %q: %v", rawTTL, err))
			return
		}
		ttl = d
	}

	var piSkills []string
	for _, rawSkill := range strings.Split(r.FormValue("pi_skills"), ",") {
		if sk := strings.TrimSpace(rawSkill); sk != "" {
			piSkills = append(piSkills, sk)
		}
	}

	res, err := s.svc.Create(r.Context(), service.CreateRequest{
		Name:            r.FormValue("name"),
		Owner:           requester,
		Template:        r.FormValue("template"),
		TTL:             ttl,
		Checkpoint:      r.FormValue("checkpoint"),
		PiPreset:        strings.TrimSpace(r.FormValue("pi_preset")),
		PiSkills:        piSkills,
		PiExtraAgentsMD: strings.TrimSpace(r.FormValue("pi_extra_agents_md")),
	})
	if err != nil {
		redirectWithError(w, r, err.Error())
		return
	}
	redirectWithMessage(w, r, fmt.Sprintf("Created %s %q (%s)", res.Kind, res.Name, res.Template))
}

func (s *Server) handleSuspend(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if err := s.svc.Suspend(r.Context(), requester, name); err != nil {
		handleActionError(w, r, err)
		return
	}
	redirectWithMessage(w, r, fmt.Sprintf("Suspended sandbox %q", name))
}

func (s *Server) handleResume(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if err := s.svc.Resume(r.Context(), requester, name); err != nil {
		handleActionError(w, r, err)
		return
	}
	redirectWithMessage(w, r, fmt.Sprintf("Resuming sandbox %q", name))
}

func (s *Server) handleDeleteSandbox(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if err := s.svc.Delete(r.Context(), requester, name); err != nil {
		handleActionError(w, r, err)
		return
	}
	redirectWithMessage(w, r, fmt.Sprintf("Deleted %q", name))
}

func (s *Server) handleCreateCheckpoint(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	_ = r.ParseForm()
	cpName, err := s.svc.CreateCheckpoint(r.Context(), requester, name, r.FormValue("checkpoint"))
	if err != nil {
		handleActionError(w, r, err)
		return
	}
	redirectWithMessage(w, r, fmt.Sprintf("Created checkpoint %q from %q", cpName, name))
}

func (s *Server) handleDeleteCheckpoint(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if err := s.svc.DeleteCheckpoint(r.Context(), requester, name); err != nil {
		handleActionError(w, r, err)
		return
	}
	redirectWithMessage(w, r, fmt.Sprintf("Deleted checkpoint %q", name))
}

func (s *Server) handleListGrants(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	grants, err := s.svc.ListGrants(r.Context(), requester, name)
	if err != nil {
		handleGrantError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"sandbox": name, "grants": grants})
}

func (s *Server) handlePutGrant(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	providerName := r.PathValue("provider")
	if !validGrantProvider(providerName) {
		http.Error(w, "unsupported provider", http.StatusBadRequest)
		return
	}
	var req brokerclient.GrantRequest
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("invalid grant body: %v", err), http.StatusBadRequest)
		return
	}
	grant, err := s.svc.PutGrant(r.Context(), requester, name, providerName, req)
	if err != nil {
		handleGrantError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(grant)
}

func (s *Server) handleDeleteGrant(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	providerName := r.PathValue("provider")
	if !validGrantProvider(providerName) {
		http.Error(w, "unsupported provider", http.StatusBadRequest)
		return
	}
	if err := s.svc.DeleteGrant(r.Context(), requester, name, providerName); err != nil {
		handleGrantError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func validGrantProvider(providerName string) bool {
	switch providerName {
	case "github", "grafana", "gcp", "slack", "k8s":
		return true
	default:
		return false
	}
}

func handleGrantError(w http.ResponseWriter, err error) {
	status := http.StatusBadGateway
	if owner.IsForbidden(err) {
		status = http.StatusForbidden
	} else {
		var httpErr *brokerclient.HTTPError
		if errors.As(err, &httpErr) {
			switch {
			case httpErr.StatusCode >= 400 && httpErr.StatusCode < 500:
				status = httpErr.StatusCode
			default:
				status = http.StatusBadGateway
			}
		}
	}
	http.Error(w, err.Error(), status)
}

func (s *Server) handleClearPreview(w http.ResponseWriter, r *http.Request) {
	proxy.ClearPreviewCookie(w, r)
	redirectWithMessage(w, r, "Cleared active preview target")
}

func (s *Server) handleDynamicHook(w http.ResponseWriter, r *http.Request) {
	if s.automation == nil {
		http.NotFound(w, r)
		return
	}
	hookID := r.PathValue("hook_id")
	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		http.Error(w, "failed to read request body", http.StatusBadRequest)
		return
	}
	sigHeader := r.Header.Get("X-Webhook-Signature-256")
	if sigHeader == "" {
		sigHeader = r.Header.Get("X-Hub-Signature-256")
	}
	res, statusCode, err := s.automation.HandleWebhook(r.Context(), hookID, r.Header.Get("Authorization"), sigHeader, body)
	if err != nil {
		if statusCode == http.StatusNotFound {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(res)
}

func (s *Server) handleMCPApproval(w http.ResponseWriter, r *http.Request) {
	if s.automation == nil {
		http.NotFound(w, r)
		return
	}
	s.automation.ServeMCPApproval(w, r)
}

func (s *Server) handleApproveAPI(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.automation == nil {
		http.NotFound(w, r)
		return
	}
	approvalID := r.PathValue("id")
	var selectedGrants map[string][]string
	isForm := !strings.Contains(r.Header.Get("Content-Type"), "application/json")
	if !isForm {
		var body struct {
			ApprovedGrants map[string][]string `json:"approved_grants"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			http.Error(w, "invalid approve body: "+err.Error(), http.StatusBadRequest)
			return
		}
		selectedGrants = body.ApprovedGrants
	} else {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form body: "+err.Error(), http.StatusBadRequest)
			return
		}
		if vals := r.Form["grant"]; len(vals) > 0 {
			selectedGrants = map[string][]string{}
			for _, item := range vals {
				prov, tool, ok := strings.Cut(item, ":")
				if ok && strings.TrimSpace(prov) != "" && strings.TrimSpace(tool) != "" {
					selectedGrants[strings.TrimSpace(prov)] = append(selectedGrants[strings.TrimSpace(prov)], strings.TrimSpace(tool))
				}
			}
		}
	}

	approval, err := s.automation.Approve(r.Context(), approvalID, requester, selectedGrants)
	if err != nil {
		if errors.Is(err, automation.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if isForm && !wantsJSON(r) {
		http.Redirect(w, r, "/runs/"+url.PathEscape(approval.RunID), http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(approval)
}

func (s *Server) handleRejectAPI(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.automation == nil {
		http.NotFound(w, r)
		return
	}
	approvalID := r.PathValue("id")
	var feedback string
	isForm := !strings.Contains(r.Header.Get("Content-Type"), "application/json")
	if !isForm {
		var body struct {
			Feedback string `json:"feedback"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			http.Error(w, "invalid reject body: "+err.Error(), http.StatusBadRequest)
			return
		}
		feedback = body.Feedback
	} else {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form body: "+err.Error(), http.StatusBadRequest)
			return
		}
		feedback = r.FormValue("feedback")
	}

	approval, err := s.automation.Reject(r.Context(), approvalID, requester, feedback)
	if err != nil {
		if errors.Is(err, automation.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if isForm && !wantsJSON(r) {
		http.Redirect(w, r, "/runs/"+url.PathEscape(approval.RunID), http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(approval)
}

func (s *Server) handleRunsPage(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	var runs []automation.Run
	if s.automation != nil {
		var err error
		runs, err = s.automation.ListRuns(r.Context(), 100)
		if err != nil {
			http.Error(w, fmt.Sprintf("failed to list runs: %v", err), http.StatusInternalServerError)
			return
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = s.runsTmpl.Execute(w, map[string]any{
		"Runs":         runs,
		"UserLogin":    requester,
		"OpenCodePort": s.svc.Config().OpenCodePort,
	})
}

func (s *Server) handleRunDetailPage(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireOwner(w, r); !ok {
		return
	}
	if s.automation == nil {
		http.NotFound(w, r)
		return
	}
	run, err := s.automation.GetRun(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, automation.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, fmt.Sprintf("failed to get run: %v", err), http.StatusInternalServerError)
		return
	}
	approvals, err := s.automation.ListApprovalsByRun(r.Context(), run.ID)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to list approvals: %v", err), http.StatusInternalServerError)
		return
	}
	var durableEvents []automation.DurableEvent
	if s.automation.HasDurableRunner() {
		durableEvents, _ = s.automation.ListRunEvents(r.Context(), run.ID, 0)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = s.runDetailTmpl.Execute(w, map[string]any{
		"Run":              run,
		"Approvals":        approvals,
		"TargetNamespace":  run.Scope["namespace"],
		"ScopeJSON":        automation.MarshalScopeJSON(run.Scope),
		"OpenCodePort":     s.svc.Config().OpenCodePort,
		"HasDurableRunner": s.automation.HasDurableRunner(),
		"DurableEvents":    durableEvents,
	})
}

func (s *Server) handleRunEventsAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireOwner(w, r); !ok {
		return
	}
	if s.automation == nil {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"events":[]}`))
		return
	}
	afterID, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	events, err := s.automation.ListRunEvents(r.Context(), r.PathValue("id"), afterID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if events == nil {
		events = []automation.DurableEvent{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"events": events})
}

func (s *Server) handleSteerRunAPI(w http.ResponseWriter, r *http.Request) {
	actor, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.automation == nil {
		http.NotFound(w, r)
		return
	}
	runID := r.PathValue("id")
	var content, whenBusy string
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.Contains(ct, "application/json") {
		var body struct {
			Content  string `json:"content"`
			WhenBusy string `json:"when_busy"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
			http.Error(w, "invalid json: "+err.Error(), http.StatusBadRequest)
			return
		}
		content = body.Content
		whenBusy = body.WhenBusy
	} else {
		_ = r.ParseForm()
		content = r.FormValue("content")
		whenBusy = r.FormValue("when_busy")
	}
	if err := s.automation.SteerRun(r.Context(), runID, actor, content, whenBusy); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if strings.Contains(ct, "application/json") {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"accepted"}`))
		return
	}
	http.Redirect(w, r, "/runs/"+url.PathEscape(runID), http.StatusSeeOther)
}

func (s *Server) handleInternalSandboxProxy(targetPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		expectedToken := strings.TrimSpace(s.svc.Config().RunnerAuthToken)
		if expectedToken == "" {
			http.Error(w, "runner delegation not configured", http.StatusServiceUnavailable)
			return
		}
		gotToken := strings.TrimSpace(r.Header.Get("X-Runner-Token"))
		if subtle.ConstantTimeCompare([]byte(gotToken), []byte(expectedToken)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if s.automation == nil || s.sandboxProxy == nil {
			http.Error(w, "sandbox proxy unavailable", http.StatusServiceUnavailable)
			return
		}
		runID := r.PathValue("id")
		sb, err := s.automation.EnsureRunSandbox(r.Context(), runID)
		if err != nil {
			http.Error(w, fmt.Sprintf("ensure sandbox for run %q: %v", runID, err), http.StatusBadGateway)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if err != nil {
			http.Error(w, "read body: "+err.Error(), http.StatusBadRequest)
			return
		}
		statusCode, respBody, err := s.sandboxProxy.ProxyJSON(r.Context(), sb.Name, sb.UID, targetPath, body)
		if err != nil {
			http.Error(w, fmt.Sprintf("proxy sandbox %q %s: %v", sb.Name, targetPath, err), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		_, _ = w.Write(respBody)
	}
}

func (s *Server) handleListRunsAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireOwner(w, r); !ok {
		return
	}
	if s.automation == nil {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"runs":[]}`))
		return
	}
	runs, err := s.automation.ListRuns(r.Context(), 100)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"runs": runs})
}

func (s *Server) handleGetRunAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireOwner(w, r); !ok {
		return
	}
	if s.automation == nil {
		http.NotFound(w, r)
		return
	}
	run, err := s.automation.GetRun(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, automation.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(run)
}

func (s *Server) handleListHooksAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireOwner(w, r); !ok {
		return
	}
	if s.automation == nil {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"hooks":[]}`))
		return
	}
	hooks, err := s.automation.ListHooks(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"hooks": hooks})
}

func (s *Server) handleCreateHookAPI(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.automation == nil {
		http.Error(w, "automation is not enabled", http.StatusServiceUnavailable)
		return
	}
	var req automation.CreateHookRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		http.Error(w, "invalid hook request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.TargetType) == automation.TargetTypeSandbox {
		sb, err := s.svc.VerifySandboxAccess(r.Context(), requester, strings.TrimSpace(req.TargetName))
		if err != nil {
			if owner.IsForbidden(err) {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if sb != nil && sb.UID != "" {
			if req.SandboxUID != "" && req.SandboxUID != sb.UID {
				http.Error(w, "sandbox_uid does not match target sandbox", http.StatusBadRequest)
				return
			}
			req.SandboxUID = sb.UID
		}
	}
	resp, err := s.automation.CreateHook(r.Context(), req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleDeleteHookAPI(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.automation == nil {
		http.NotFound(w, r)
		return
	}
	id := r.PathValue("id")
	h, err := s.automation.GetHook(r.Context(), id)
	if err != nil {
		if errors.Is(err, automation.ErrNotFound) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if h.TargetType == automation.TargetTypeSandbox {
		if _, err := s.svc.VerifySandboxAccess(r.Context(), requester, h.TargetName); err != nil {
			if owner.IsForbidden(err) {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
			// Allow deleting orphaned hooks whose target sandbox no longer exists.
			if !errors.Is(err, service.ErrSandboxNotFound) {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
		}
	}
	if err := s.automation.DeleteHook(r.Context(), id); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	tail := int64(200)
	if rawTail := r.URL.Query().Get("tail"); rawTail != "" {
		if n, err := strconv.ParseInt(rawTail, 10, 64); err == nil && n > 0 {
			tail = n
		}
	}
	logs, err := s.svc.GetLogs(r.Context(), requester, name, tail)
	if err != nil {
		status := http.StatusBadGateway
		if owner.IsForbidden(err) {
			status = http.StatusForbidden
		}
		http.Error(w, fmt.Sprintf("failed to fetch logs: %v", err), status)
		return
	}
	if r.URL.Query().Get("format") == "text" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(logs))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprintf(w, `<!DOCTYPE html><html><head><meta charset="utf-8"><title>Logs: %s</title><style>body{margin:0;padding:1rem;background:#0f172a;color:#e2e8f0;font-family:ui-monospace,monospace}pre{white-space:pre-wrap;word-break:break-word}a{color:#38bdf8}</style></head><body><p><a href="/_control">Back</a> · <a href="/_control/sandboxes/%s/logs?tail=%d">Refresh</a> · <a href="/_control/sandboxes/%s/logs?tail=%d&format=text">Raw</a></p><pre>%s</pre></body></html>`,
		template.HTMLEscapeString(name),
		url.PathEscape(name), tail,
		url.PathEscape(name), tail,
		template.HTMLEscapeString(logs),
	)
}

func requireOwner(w http.ResponseWriter, r *http.Request) (string, bool) {
	requester := owner.FromRequest(r)
	if requester == "" {
		http.Error(w, "unauthorized: missing Tailscale-User-Login header", http.StatusUnauthorized)
		return "", false
	}
	return requester, true
}

func handleActionError(w http.ResponseWriter, r *http.Request, err error) {
	if owner.IsForbidden(err) {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	redirectWithError(w, r, err.Error())
}

func redirectWithMessage(w http.ResponseWriter, r *http.Request, msg string) {
	http.Redirect(w, r, proxy.ControlBasePath+"?msg="+url.QueryEscape(msg), http.StatusSeeOther)
}

func redirectWithError(w http.ResponseWriter, r *http.Request, msg string) {
	http.Redirect(w, r, proxy.ControlBasePath+"?err="+url.QueryEscape(msg), http.StatusSeeOther)
}
