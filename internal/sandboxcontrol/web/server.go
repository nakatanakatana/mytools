package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"path"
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
	ProcessRuleEvent(ctx context.Context, ruleName string, ev automation.NormalizedEvent, skipIfSeen bool) (automation.WebhookResult, int, error)
	ServeMCPApproval(w http.ResponseWriter, r *http.Request)
	CreateHook(ctx context.Context, req automation.CreateHookRequest) (*automation.CreateHookResponse, error)
	GetHook(ctx context.Context, id string) (*automation.Hook, error)
	ListHooks(ctx context.Context) ([]automation.Hook, error)
	DeleteHook(ctx context.Context, id string) error
	ListRuns(ctx context.Context, limit int) ([]automation.Run, error)
	GetRun(ctx context.Context, id string) (*automation.Run, error)
	ListApprovalsByRun(ctx context.Context, runID string) ([]automation.Approval, error)
	ListPendingApprovals(ctx context.Context) ([]automation.Approval, error)
	Approve(ctx context.Context, approvalID, approvedBy string, selectedGrants map[string][]string) (*automation.Approval, error)
	Reject(ctx context.Context, approvalID, decidedBy, feedback string) (*automation.Approval, error)
	StartManualDurableRun(ctx context.Context, req automation.ManualDurableRunRequest) (*automation.Run, error)
	SteerRun(ctx context.Context, runID, actor, content, whenBusy string) error
	HandleTurnSettled(ctx context.Context, runID, turnStatus, summary string) (*automation.Run, error)
	ListRunEvents(ctx context.Context, runID string, afterID int64) ([]automation.DurableEvent, error)
	QueryRunEvents(ctx context.Context, runID string, q automation.ListEventsQuery) (automation.DurableEventPage, error)
	HasDurableRunner() bool
	EnsureRunSandbox(ctx context.Context, runID string) (*k8s.SandboxInfo, error)
}

// SandboxHTTPProxy forwards internal JSON POST requests to a sandbox via sandbox-router.
type SandboxHTTPProxy interface {
	ProxyJSON(ctx context.Context, sandboxName, sandboxUID, path string, body []byte) (int, []byte, error)
}

// CronJobManager lists and manually triggers labeled Kubernetes CronJobs.
type CronJobManager interface {
	ListTriggerableCronJobs(ctx context.Context, namespace string) ([]k8s.CronJobInfo, error)
	TriggerCronJob(ctx context.Context, namespace, name string) (string, error)
}

const slackOAuthStateCookie = "sandbox_slack_oauth_state"

const fallbackIndexHTML = `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>sandbox-control</title></head><body><div id="root"></div></body></html>`

// Server serves the Web UI (embedded SolidJS SPA), health probes, JSON API, and preview reverse proxy.
type Server struct {
	svc             ControlService
	ghAuth          GitHubAuthService
	slackAuth       SlackAuthService
	statusFetcher   StatusFetcher
	pushSvc         PushService
	automation      AutomationService
	cronJobs        CronJobManager
	sandboxProxy    SandboxHTTPProxy
	preview         *proxy.PreviewHandler
	distFS          fs.FS
	csrf            *http.CrossOriginProtection
	mux             *http.ServeMux
	internalMux     *http.ServeMux
	separateIntern  bool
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

// SetCronJobManager configures manual CronJob listing and triggering in the Runs UI/API.
func (s *Server) SetCronJobManager(c CronJobManager) {
	s.cronJobs = c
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

	s := &Server{
		svc:         svc,
		ghAuth:      ghAuth,
		preview:     previewHandler,
		distFS:      DistFS(),
		csrf:        http.NewCrossOriginProtection(),
		mux:         http.NewServeMux(),
		internalMux: http.NewServeMux(),
	}
	s.routes()
	return s, nil
}

// SetSeparateInternalListener disables /internal/* and /mcp/approval on the
// primary user-facing ServeHTTP handler so they are served exclusively via InternalHandler().
func (s *Server) SetSeparateInternalListener(separate bool) {
	s.separateIntern = separate
}

// InternalHandler returns an http.Handler serving only cluster-internal endpoints
// (/healthz, /readyz, /mcp/approval, /internal/*, /hooks/*).
func (s *Server) InternalHandler() http.Handler {
	return s.internalMux
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /readyz", s.handleReadyz)
	s.mux.HandleFunc("GET /sw.js", s.handleServiceWorker)
	s.mux.HandleFunc("GET /manifest.json", s.handleManifest)
	s.mux.HandleFunc("GET /_control/assets/{path...}", s.handleSPAAsset)
	s.mux.HandleFunc("GET /_control", s.handleSPAIndex)
	s.mux.HandleFunc("GET /_control/{$}", s.handleSPAIndex)
	s.mux.HandleFunc("GET /_control/api/dashboard", s.handleDashboardAPI)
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
	s.mux.HandleFunc("GET /runs", s.handleSPAIndex)
	s.mux.HandleFunc("GET /runs/{$}", s.handleSPAIndex)
	s.mux.HandleFunc("GET /runs/{id}", s.handleRunDetailSPA)
	s.mux.HandleFunc("GET /_control/runs", s.handleSPAIndex)
	s.mux.HandleFunc("GET /_control/runs/{id}", s.handleRunDetailSPA)
	s.mux.HandleFunc("GET /_control/api/runs", s.handleListRunsAPI)
	s.mux.HandleFunc("GET /_control/api/runs/{id}", s.handleGetRunAPI)
	s.mux.HandleFunc("GET /_control/api/runs/{id}/detail", s.handleRunDetailAPI)
	s.mux.HandleFunc("GET /_control/api/runs/{id}/events", s.handleRunEventsAPI)
	s.mux.HandleFunc("POST /_control/api/runs/{id}/steer", s.handleSteerRunAPI)
	s.mux.HandleFunc("POST /_control/durable/sessions", s.handleStartDurableSession)
	s.mux.HandleFunc("POST /_control/api/approvals/{id}/approve", s.handleApproveAPI)
	s.mux.HandleFunc("POST /_control/api/approvals/{id}/reject", s.handleRejectAPI)
	s.mux.HandleFunc("POST /internal/runs/{id}/sandbox/exec", s.handleInternalSandboxProxy("/exec"))
	s.mux.HandleFunc("POST /internal/runs/{id}/sandbox/fs/read", s.handleInternalSandboxProxy("/fs/read"))
	s.mux.HandleFunc("POST /internal/runs/{id}/sandbox/fs/write", s.handleInternalSandboxProxy("/fs/write"))
	s.mux.HandleFunc("POST /internal/runs/{id}/turn-settled", s.handleInternalTurnSettled)
	s.mux.HandleFunc("POST /internal/rules/{rule}/events", s.handleInternalRuleEvent)
	s.mux.HandleFunc("GET /_control/api/hooks", s.handleListHooksAPI)
	s.mux.HandleFunc("POST /_control/api/hooks", s.handleCreateHookAPI)
	s.mux.HandleFunc("DELETE /_control/api/hooks/{id}", s.handleDeleteHookAPI)
	s.mux.HandleFunc("GET /_control/api/cronjobs", s.handleListCronJobsAPI)
	s.mux.HandleFunc("POST /_control/cronjobs/{name}/trigger", s.handleTriggerCronJob)
	s.mux.HandleFunc("POST /_control/preview/clear", s.handleClearPreview)
	s.mux.Handle("/preview/", s.preview)
	s.mux.HandleFunc("/", s.preview.ServeFallback)

	s.internalMux.HandleFunc("GET /healthz", s.handleHealthz)
	s.internalMux.HandleFunc("GET /readyz", s.handleReadyz)
	s.internalMux.HandleFunc("POST /hooks/{hook_id}", s.handleDynamicHook)
	s.internalMux.HandleFunc("POST /mcp/approval", s.handleMCPApproval)
	s.internalMux.HandleFunc("POST /internal/runs/{id}/sandbox/exec", s.handleInternalSandboxProxy("/exec"))
	s.internalMux.HandleFunc("POST /internal/runs/{id}/sandbox/fs/read", s.handleInternalSandboxProxy("/fs/read"))
	s.internalMux.HandleFunc("POST /internal/runs/{id}/sandbox/fs/write", s.handleInternalSandboxProxy("/fs/write"))
	s.internalMux.HandleFunc("POST /internal/runs/{id}/turn-settled", s.handleInternalTurnSettled)
	s.internalMux.HandleFunc("POST /internal/rules/{rule}/events", s.handleInternalRuleEvent)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if s.separateIntern && (strings.HasPrefix(p, "/internal/") || p == "/mcp/approval") {
		http.NotFound(w, r)
		return
	}
	if strings.HasPrefix(p, "/_control") || strings.HasPrefix(p, "/preview/") {
		if err := s.csrf.Check(r); err != nil {
			http.Error(w, "forbidden: cross-origin request rejected", http.StatusForbidden)
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) handleSPAIndex(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireOwner(w, r); !ok {
		return
	}
	s.serveIndexHTML(w, r)
}

func (s *Server) handleRunDetailSPA(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireOwner(w, r); !ok {
		return
	}
	if s.automation == nil {
		http.NotFound(w, r)
		return
	}
	if _, err := s.automation.GetRun(r.Context(), r.PathValue("id")); err != nil {
		if errors.Is(err, automation.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, fmt.Sprintf("failed to get run: %v", err), http.StatusInternalServerError)
		return
	}
	s.serveIndexHTML(w, r)
}

func (s *Server) serveIndexHTML(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	if serveEmbeddedFile(w, r, s.distFS, "index.html") {
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(fallbackIndexHTML))
}

func (s *Server) handleSPAAsset(w http.ResponseWriter, r *http.Request) {
	rel := path.Clean("/" + r.PathValue("path"))
	rel = strings.TrimPrefix(rel, "/")
	if rel == "" || rel == "." {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	if !serveEmbeddedFile(w, r, s.distFS, path.Join("assets", rel)) {
		http.NotFound(w, r)
	}
}

func serveEmbeddedFile(w http.ResponseWriter, r *http.Request, fsys fs.FS, name string) bool {
	if fsys == nil {
		return false
	}
	f, err := fsys.Open(name)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()

	stat, err := f.Stat()
	if err != nil || stat.IsDir() {
		return false
	}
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

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handleClearPreview(w http.ResponseWriter, r *http.Request) {
	proxy.ClearPreviewCookie(w, r)
	if wantsJSON(r) {
		writeJSON(w, http.StatusOK, map[string]string{"message": "Cleared active preview target"})
		return
	}
	redirectWithMessage(w, r, "Cleared active preview target")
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
	if wantsJSON(r) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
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
