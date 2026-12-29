package automation

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/nakatanakatana/mytools/internal/ptysupervisor"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/brokerclient"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/k8s"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/pushnotify"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/service"
)

// SandboxManager is the subset of service.Service needed by the automation engine.
type SandboxManager interface {
	Create(ctx context.Context, req service.CreateRequest) (*service.CreateResult, error)
	EnsureRunningAndReady(ctx context.Context, requester, name string) (*k8s.SandboxInfo, error)
	Suspend(ctx context.Context, requester, name string) error
	Delete(ctx context.Context, requester, name string) error
	SetShutdownTime(ctx context.Context, requester, name string, shutdownTime *time.Time) error
	PutGrant(ctx context.Context, requester, sandboxName, provider string, req brokerclient.GrantRequest) (*brokerclient.Grant, error)
	DeleteGrant(ctx context.Context, requester, sandboxName, provider string) error
	SyncSandboxMCP(ctx context.Context, sandboxName string)
}

// SandboxLookup resolves sandboxes and claims for hook validation and run startup.
type SandboxLookup interface {
	GetSandbox(ctx context.Context, name string) (*k8s.SandboxInfo, error)
	ListClaims(ctx context.Context) ([]k8s.ClaimInfo, error)
}

// PromptClient delivers prompts and queries OSC 7501 status via sandbox-router.
type PromptClient interface {
	SendPrompt(ctx context.Context, sandboxName, sandboxUID, prompt string) error
	GetStatus(ctx context.Context, sandboxName, sandboxUID string) (*ptysupervisor.StatusSnapshot, error)
}

// PushBroadcaster delivers Web Push notifications to subscribed operators.
type PushBroadcaster interface {
	NotifyAll(ctx context.Context, msg pushnotify.Notification) error
}

// BrokerGrantClient directly manages grants in credential-broker without
// requiring a physical Kubernetes Sandbox CR (used for pi-durable runs).
type BrokerGrantClient interface {
	PutGrant(ctx context.Context, sandboxID, provider string, req brokerclient.GrantRequest) (*brokerclient.Grant, error)
	DeleteGrant(ctx context.Context, sandboxID, provider string) error
}

// EngineOptions configures the automation engine.
type EngineOptions struct {
	Store        *Store
	Rules        []TriggerRule
	Sandboxes    SandboxManager
	Broker       BrokerGrantClient
	Durable      DurableRunnerClient
	Lookup       SandboxLookup
	Prompts      PromptClient
	Push         PushBroadcaster
	Owner        string
	ReadyTimeout time.Duration
	PollInterval time.Duration
	SyncDispatch bool // When true, executeRun runs synchronously (useful in unit tests).
	Logger       *slog.Logger
	Now          func() time.Time
}

// Engine manages dynamic hooks, trigger rule matching, deduplication, and Run lifecycles.
type Engine struct {
	store        *Store
	sandboxes    SandboxManager
	broker       BrokerGrantClient
	durable      DurableRunnerClient
	lookup       SandboxLookup
	prompts      PromptClient
	push         PushBroadcaster
	owner        string
	readyTimeout time.Duration
	pollInterval time.Duration
	syncDispatch bool
	logger       *slog.Logger
	now          func() time.Time

	mu    sync.RWMutex
	rules map[string]TriggerRule
}

// NewEngine constructs an automation Engine.
func NewEngine(opts EngineOptions) (*Engine, error) {
	if opts.Store == nil {
		return nil, errors.New("automation: store is required")
	}
	if opts.Owner == "" {
		opts.Owner = "automation"
	}
	if opts.ReadyTimeout <= 0 {
		opts.ReadyTimeout = 2 * time.Minute
	}
	if opts.PollInterval <= 0 {
		opts.PollInterval = time.Second
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	e := &Engine{
		store:        opts.Store,
		sandboxes:    opts.Sandboxes,
		broker:       opts.Broker,
		durable:      opts.Durable,
		lookup:       opts.Lookup,
		prompts:      opts.Prompts,
		push:         opts.Push,
		owner:        opts.Owner,
		readyTimeout: opts.ReadyTimeout,
		pollInterval: opts.PollInterval,
		syncDispatch: opts.SyncDispatch,
		logger:       opts.Logger,
		now:          opts.Now,
		rules:        make(map[string]TriggerRule, len(opts.Rules)),
	}
	e.SetRules(opts.Rules)
	return e, nil
}

// SetRules replaces the active trigger rule set.
func (e *Engine) SetRules(rules []TriggerRule) {
	e.mu.Lock()
	defer e.mu.Unlock()
	next := make(map[string]TriggerRule, len(rules))
	for _, r := range rules {
		next[r.Name] = r
	}
	e.rules = next
}

// GetRule returns a configured trigger rule by name.
func (e *Engine) GetRule(name string) (TriggerRule, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	r, ok := e.rules[name]
	return r, ok
}

// EnsureInitialAlertmanagerHook registers the bootstrap Alertmanager webhook if ID and token are configured.
func (e *Engine) EnsureInitialAlertmanagerHook(ctx context.Context, hookID, token string) error {
	hookID = strings.TrimSpace(hookID)
	token = strings.TrimSpace(token)
	if hookID == "" || token == "" {
		return nil
	}
	targetRule := "mimir-alerts"
	e.mu.RLock()
	if _, ok := e.rules[targetRule]; !ok {
		for _, r := range e.rules {
			if r.IsEnabled() && r.Match.Source == "alertmanager" {
				targetRule = r.Name
				break
			}
		}
	}
	e.mu.RUnlock()

	return e.store.PutHook(ctx, Hook{
		ID:            hookID,
		TargetType:    TargetTypeTriggerRule,
		TargetName:    targetRule,
		AllowedSource: "alertmanager",
		AuthType:      AuthTypeBearer,
		Secret:        token,
		Enabled:       true,
	})
}

// CreateHookRequest creates a dynamic webhook endpoint.
type CreateHookRequest struct {
	TargetType    string `json:"target_type"`
	TargetName    string `json:"target_name"`
	SandboxUID    string `json:"sandbox_uid,omitempty"`
	AllowedSource string `json:"allowed_source,omitempty"`
	AuthType      string `json:"auth_type,omitempty"`
	TTLSeconds    int64  `json:"ttl_seconds,omitempty"`
}

// CreateHookResponse returns the created Hook metadata plus the one-time secret and path.
type CreateHookResponse struct {
	Hook   Hook   `json:"hook"`
	Secret string `json:"secret"`
	Path   string `json:"path"`
}

// CreateHook validates the target, generates cryptographic credentials, and persists a new Hook.
func (e *Engine) CreateHook(ctx context.Context, req CreateHookRequest) (*CreateHookResponse, error) {
	req.TargetType = strings.TrimSpace(req.TargetType)
	req.TargetName = strings.TrimSpace(req.TargetName)
	req.SandboxUID = strings.TrimSpace(req.SandboxUID)
	req.AllowedSource = strings.TrimSpace(req.AllowedSource)
	req.AuthType = strings.TrimSpace(req.AuthType)
	if req.AuthType == "" {
		req.AuthType = AuthTypeBearer
	}
	if req.AuthType != AuthTypeBearer && req.AuthType != AuthTypeHMACSHA256 {
		return nil, fmt.Errorf("unsupported auth_type %q", req.AuthType)
	}
	switch req.TargetType {
	case TargetTypeTriggerRule:
		r, ok := e.GetRule(req.TargetName)
		if !ok || !r.IsEnabled() {
			return nil, fmt.Errorf("trigger rule %q not found or disabled", req.TargetName)
		}
	case TargetTypeSandbox:
		if req.TargetName == "" {
			return nil, errors.New("target_name is required for sandbox hook")
		}
		if req.SandboxUID == "" && e.lookup != nil {
			sb, err := e.lookup.GetSandbox(ctx, req.TargetName)
			if err != nil {
				return nil, fmt.Errorf("resolve sandbox %q: %w", req.TargetName, err)
			}
			req.SandboxUID = sb.UID
		}
		if req.SandboxUID == "" {
			return nil, errors.New("sandbox_uid is required for sandbox hook")
		}
	default:
		return nil, fmt.Errorf("unsupported target_type %q", req.TargetType)
	}

	hookID, err := randomBase64URL(16) // 128-bit random ID
	if err != nil {
		return nil, err
	}
	secret, err := randomBase64URL(32) // 256-bit secret
	if err != nil {
		return nil, err
	}
	var expiresAt *time.Time
	if req.TTLSeconds > 0 {
		t := e.now().UTC().Add(time.Duration(req.TTLSeconds) * time.Second)
		expiresAt = &t
	}

	h := Hook{
		ID:            hookID,
		TargetType:    req.TargetType,
		TargetName:    req.TargetName,
		SandboxUID:    req.SandboxUID,
		AllowedSource: req.AllowedSource,
		AuthType:      req.AuthType,
		Secret:        secret,
		Enabled:       true,
		ExpiresAt:     expiresAt,
	}
	if err := e.store.PutHook(ctx, h); err != nil {
		return nil, err
	}
	stored, err := e.store.GetHook(ctx, hookID)
	if err != nil {
		return nil, err
	}
	return &CreateHookResponse{
		Hook:   *stored,
		Secret: secret,
		Path:   "/hooks/" + hookID,
	}, nil
}

// GetHook returns a single persisted hook by ID.
func (e *Engine) GetHook(ctx context.Context, id string) (*Hook, error) {
	return e.store.GetHook(ctx, id)
}

// ListHooks returns all persisted hooks (secrets are omitted by JSON struct tag).
func (e *Engine) ListHooks(ctx context.Context) ([]Hook, error) {
	return e.store.ListHooks(ctx)
}

// DeleteHook removes a dynamic hook so subsequent calls return 404.
func (e *Engine) DeleteHook(ctx context.Context, id string) error {
	return e.store.DeleteHook(ctx, id)
}

// ListRuns returns recent runs.
func (e *Engine) ListRuns(ctx context.Context, limit int) ([]Run, error) {
	return e.store.ListRuns(ctx, limit)
}

// GetRun returns a single run by ID.
func (e *Engine) GetRun(ctx context.Context, id string) (*Run, error) {
	return e.store.GetRun(ctx, id)
}

// WebhookResult is returned as JSON by POST /hooks/{hook_id}.
type WebhookResult struct {
	Status      string `json:"status"`
	RunID       string `json:"run_id,omitempty"`
	SandboxName string `json:"sandbox_name,omitempty"`
	Resolved    int64  `json:"resolved,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

// HandleWebhook validates, authenticates, normalizes, and dispatches a dynamic webhook call.
// Returns (result, httpStatusCode, error).
func (e *Engine) HandleWebhook(ctx context.Context, hookID, authHeader, sigHeader string, body []byte) (WebhookResult, int, error) {
	h, err := e.store.GetHook(ctx, hookID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return WebhookResult{}, http.StatusNotFound, ErrNotFound
		}
		return WebhookResult{}, http.StatusInternalServerError, err
	}
	now := e.now().UTC()
	if !h.Enabled || (h.ExpiresAt != nil && !h.ExpiresAt.IsZero() && !h.ExpiresAt.After(now)) {
		return WebhookResult{}, http.StatusNotFound, ErrNotFound
	}

	// Verify target still exists before accepting the request.
	var rule TriggerRule
	switch h.TargetType {
	case TargetTypeTriggerRule:
		r, ok := e.GetRule(h.TargetName)
		if !ok || !r.IsEnabled() {
			return WebhookResult{}, http.StatusNotFound, ErrNotFound
		}
		rule = r
	case TargetTypeSandbox:
		if e.lookup != nil {
			sb, err := e.lookup.GetSandbox(ctx, h.TargetName)
			if err != nil || sb == nil || (h.SandboxUID != "" && sb.UID != h.SandboxUID) {
				_ = e.store.DeleteHook(ctx, h.ID)
				return WebhookResult{}, http.StatusNotFound, ErrNotFound
			}
		}
	default:
		return WebhookResult{}, http.StatusNotFound, ErrNotFound
	}

	if !verifyHookAuth(h, authHeader, sigHeader, body) {
		e.logger.Warn("webhook authentication failed", "hook_id", hookID, "target_type", h.TargetType, "target_name", h.TargetName)
		return WebhookResult{}, http.StatusUnauthorized, errors.New("unauthorized")
	}

	ev, err := NormalizeEvent(h.AllowedSource, body)
	if err != nil {
		return WebhookResult{}, http.StatusBadRequest, err
	}
	if h.AllowedSource != "" && !strings.EqualFold(ev.Source, h.AllowedSource) {
		return WebhookResult{}, http.StatusBadRequest, fmt.Errorf("source %q is not allowed for this hook", ev.Source)
	}

	if h.TargetType == TargetTypeSandbox {
		return e.dispatchSandboxHook(ctx, h, ev)
	}
	return e.dispatchTriggerRule(ctx, rule, ev)
}

func (e *Engine) dispatchSandboxHook(ctx context.Context, h *Hook, ev NormalizedEvent) (WebhookResult, int, error) {
	if e.prompts == nil {
		return WebhookResult{}, http.StatusServiceUnavailable, errors.New("prompt delivery is not configured")
	}
	sbName := h.TargetName
	sbUID := h.SandboxUID
	if e.sandboxes != nil {
		sb, err := e.sandboxes.EnsureRunningAndReady(ctx, e.owner, sbName)
		if err != nil {
			return WebhookResult{}, http.StatusBadGateway, fmt.Errorf("ensure sandbox ready: %w", err)
		}
		if sbUID != "" && sb.UID != sbUID {
			_ = e.store.DeleteHook(ctx, h.ID)
			return WebhookResult{}, http.StatusNotFound, ErrNotFound
		}
		sbUID = sb.UID
	}
	prompt, err := RenderPrompt(TriggerRule{Name: "sandbox-hook"}, ev)
	if err != nil {
		return WebhookResult{}, http.StatusInternalServerError, err
	}
	if err := e.prompts.SendPrompt(ctx, sbName, sbUID, prompt); err != nil {
		return WebhookResult{}, http.StatusBadGateway, fmt.Errorf("deliver prompt to sandbox: %w", err)
	}
	e.logger.Info("delivered sandbox webhook", "hook_id", h.ID, "sandbox", sbName, "source", ev.Source, "event_type", ev.EventType)
	return WebhookResult{Status: "delivered", SandboxName: sbName}, http.StatusOK, nil
}

func (e *Engine) dispatchTriggerRule(ctx context.Context, rule TriggerRule, ev NormalizedEvent) (WebhookResult, int, error) {
	// Closing event (e.g. alert.resolved) resolves active/waiting_approval runs for dedupe_key.
	if rule.CloseOn.EventType != "" && ev.EventType == rule.CloseOn.EventType {
		n, err := e.store.ResolveRunsByDedupeKey(ctx, rule.Name, ev.DedupeKey, fmt.Sprintf("Resolved by %s event.", ev.EventType))
		if err != nil {
			return WebhookResult{}, http.StatusInternalServerError, err
		}
		e.logger.Info("resolved runs by closing event", "rule", rule.Name, "dedupe_key", ev.DedupeKey, "resolved_count", n)
		if n > 0 && e.push != nil {
			_ = e.push.NotifyAll(ctx, pushnotify.Notification{
				Title: fmt.Sprintf("[Resolved] %s", ev.Title),
				Body:  fmt.Sprintf("Event %s resolved (%d run(s) closed).", ev.EventType, n),
				URL:   "/runs",
				Tag:   "run-resolved-" + ev.DedupeKey,
			})
		}
		return WebhookResult{Status: "resolved", Resolved: n}, http.StatusOK, nil
	}

	if (rule.Match.Source != "" && ev.Source != rule.Match.Source) ||
		(rule.Match.EventType != "" && ev.EventType != rule.Match.EventType) {
		return WebhookResult{Status: "ignored", Reason: "event did not match rule"}, http.StatusAccepted, nil
	}

	// Deduplication: if an active run exists for dedupe_key, coalesce into it.
	if active, err := e.store.FindActiveRunByDedupeKey(ctx, rule.Name, ev.DedupeKey); err == nil && active != nil {
		e.logger.Info("deduplicated active run", "rule", rule.Name, "dedupe_key", ev.DedupeKey, "run_id", active.ID)
		return WebhookResult{Status: "deduplicated", RunID: active.ID}, http.StatusOK, nil
	}

	// Cooldown / coalesce window check against most recent run.
	cooldown := max(rule.Dedupe.Window.Duration(), rule.Dedupe.CoalesceWindow.Duration())
	if cooldown > 0 {
		if latest, err := e.store.LatestRunByDedupeKey(ctx, rule.Name, ev.DedupeKey); err == nil && latest != nil {
			if e.now().UTC().Sub(latest.CreatedAt) < cooldown {
				e.logger.Info("event suppressed by cooldown window", "rule", rule.Name, "dedupe_key", ev.DedupeKey, "run_id", latest.ID)
				return WebhookResult{Status: "cooldown", RunID: latest.ID}, http.StatusOK, nil
			}
		}
	}

	// Concurrency cap.
	if rule.Dedupe.MaxConcurrent > 0 {
		activeCount, err := e.store.CountActiveRunsByRule(ctx, rule.Name)
		if err != nil {
			return WebhookResult{}, http.StatusInternalServerError, err
		}
		if activeCount >= rule.Dedupe.MaxConcurrent {
			e.logger.Warn("trigger rule concurrency limit reached", "rule", rule.Name, "active", activeCount, "max", rule.Dedupe.MaxConcurrent)
			return WebhookResult{Status: "throttled", Reason: "max_concurrent reached"}, http.StatusTooManyRequests, nil
		}
	}

	runID, err := newRunID(e.now().UTC())
	if err != nil {
		return WebhookResult{}, http.StatusInternalServerError, err
	}
	run := Run{
		ID:          runID,
		Source:      ev.Source,
		RuleName:    rule.Name,
		DedupeKey:   ev.DedupeKey,
		Title:       ev.Title,
		Severity:    ev.Severity,
		Scope:       ev.Scope,
		PayloadJSON: string(ev.Payload),
		Status:      RunStatusQueued,
		CreatedAt:   e.now().UTC(),
	}
	if err := e.store.CreateRun(ctx, run); err != nil {
		return WebhookResult{}, http.StatusInternalServerError, err
	}
	e.logger.Info("created automation run", "run_id", run.ID, "rule", rule.Name, "title", run.Title, "severity", run.Severity, "dedupe_key", run.DedupeKey)

	if e.syncDispatch {
		e.executeRun(context.WithoutCancel(ctx), rule, ev, run)
	} else {
		go e.executeRun(context.WithoutCancel(ctx), rule, ev, run)
	}
	return WebhookResult{Status: "accepted", RunID: run.ID}, http.StatusAccepted, nil
}

func (e *Engine) executeRun(ctx context.Context, rule TriggerRule, ev NormalizedEvent, run Run) {
	failRun := func(format string, args ...any) {
		msg := fmt.Sprintf(format, args...)
		run.Status = RunStatusFailed
		run.SummaryMD = msg
		_ = e.store.UpdateRun(ctx, run)
		e.logger.Warn("automation run failed", "run_id", run.ID, "error", msg)
		if e.push != nil {
			_ = e.push.NotifyAll(ctx, pushnotify.Notification{
				Title: fmt.Sprintf("[Run Failed] %s", run.Title),
				Body:  msg,
				URL:   "/runs/" + run.ID,
				State: RunStatusFailed,
				Tag:   "run-" + run.ID,
			})
		}
	}

	if rule.IsDurableRunner() && e.durable != nil {
		e.executeDurableRun(ctx, run, rule, ev, failRun)
		return
	}

	if e.sandboxes == nil {
		failRun("sandbox manager is not configured")
		return
	}

	sbName := "run-" + strings.TrimPrefix(run.ID, "run-")
	if len(sbName) > 48 {
		sbName = sbName[:48]
	}
	res, err := e.sandboxes.Create(ctx, service.CreateRequest{
		Name:     sbName,
		Owner:    e.owner,
		Template: rule.Sandbox.Template,
		TTL:      rule.Sandbox.TTL.Duration(),
		PiPreset: rule.Sandbox.Preset,
		PiSkills: append([]string(nil), rule.Sandbox.Skills...),
	})
	if err != nil {
		failRun("create sandbox: %v", err)
		return
	}

	sb, err := e.waitForSandboxReady(ctx, res.Name)
	if err != nil {
		failRun("wait for sandbox %q ready: %v", res.Name, err)
		return
	}
	run.SandboxName = sb.Name
	run.SandboxUID = sb.UID
	run.Status = RunStatusRunning
	_ = e.store.UpdateRun(ctx, run)

	// Apply initial credential-broker grants.
	for providerName, policy := range rule.InitialGrants {
		grantReq := brokerclient.GrantRequest{
			Owner:             e.owner,
			Profile:           policy.Profile,
			Repositories:      policy.Repositories,
			Permissions:       policy.Permissions,
			AllowedTools:      policy.AllowedTools,
			AllowedNamespaces: policy.AllowedNamespaces,
		}
		if rule.Sandbox.TTL.Duration() > 0 {
			grantReq.TTLSeconds = int64(rule.Sandbox.TTL.Duration().Seconds())
		}
		if _, err := e.sandboxes.PutGrant(ctx, e.owner, sb.Name, providerName, grantReq); err != nil {
			e.logger.Warn("initial grant failed", "run_id", run.ID, "sandbox", sb.Name, "provider", providerName, "error", err)
		}
	}
	e.sandboxes.SyncSandboxMCP(ctx, sb.Name)

	prompt, err := RenderPrompt(rule, ev)
	if err != nil {
		failRun("render prompt: %v", err)
		return
	}
	if e.prompts != nil {
		if err := e.prompts.SendPrompt(ctx, sb.Name, sb.UID, prompt); err != nil {
			failRun("send initial prompt to %q: %v", sb.Name, err)
			return
		}
	}

	if e.push != nil {
		_ = e.push.NotifyAll(ctx, pushnotify.Notification{
			Title:   fmt.Sprintf("[%s] %s", strings.ToUpper(run.Severity), run.Title),
			Body:    fmt.Sprintf("Automated investigation started in sandbox %s.", sb.Name),
			URL:     "/runs/" + run.ID,
			Sandbox: sb.Name,
			State:   RunStatusRunning,
			Tag:     "run-" + run.ID,
		})
	}
}

func (e *Engine) executeDurableRun(ctx context.Context, run Run, rule TriggerRule, ev NormalizedEvent, failRun func(string, ...any)) {
	run.SandboxName = run.ID
	run.Status = RunStatusRunning
	_ = e.store.UpdateRun(ctx, run)

	// Apply initial grants directly to credential-broker keyed by run.ID.
	grantTTL := defaultApprovalWaitTTL
	if rule.ApprovalPolicy.WaitTTL.Duration() > 0 {
		grantTTL = rule.ApprovalPolicy.WaitTTL.Duration()
	}
	for providerName, policy := range rule.InitialGrants {
		var allowedNS []string
		if providerName == "k8s" {
			allowedNS = mergeUnique(policy.AllowedNamespaces, nil)
			if ns := strings.TrimSpace(run.Scope["namespace"]); ns != "" {
				allowedNS = mergeUnique(allowedNS, []string{ns})
			}
		}
		grantReq := brokerclient.GrantRequest{
			Owner:             e.owner,
			Profile:           policy.Profile,
			Repositories:      policy.Repositories,
			Permissions:       policy.Permissions,
			AllowedTools:      policy.AllowedTools,
			AllowedNamespaces: allowedNS,
			TTLSeconds:        int64(grantTTL.Seconds()),
		}
		if err := e.putGrant(ctx, true, run.ID, providerName, grantReq); err != nil {
			e.logger.Warn("durable initial grant failed", "run_id", run.ID, "provider", providerName, "error", err)
		}
	}

	prompt, err := RenderPrompt(rule, ev)
	if err != nil {
		failRun("render prompt: %v", err)
		return
	}
	if err := e.durable.StartRun(ctx, run.ID, prompt, "", ""); err != nil {
		failRun("start durable run: %v", err)
		return
	}

	if e.push != nil {
		_ = e.push.NotifyAll(ctx, pushnotify.Notification{
			Title:   fmt.Sprintf("[%s] %s", strings.ToUpper(run.Severity), run.Title),
			Body:    fmt.Sprintf("Durable investigation started (run %s).", run.ID),
			URL:     "/runs/" + run.ID,
			Sandbox: run.SandboxName,
			State:   RunStatusRunning,
			Tag:     "run-" + run.ID,
		})
	}
}

// SteerRun injects mid-flight steering or follow-up input into a pi-durable run.
func (e *Engine) SteerRun(ctx context.Context, runID, actor, content, whenBusy string) error {
	if e.durable == nil {
		return errors.New("pi-durable-runner is not configured")
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return errors.New("content is required")
	}
	if whenBusy != "followUp" {
		whenBusy = "steer"
	}
	if _, err := e.store.GetRun(ctx, runID); err != nil {
		return err
	}
	return e.durable.SubmitInput(ctx, runID, content, whenBusy, actor)
}

// ListRunEvents returns persisted timeline events for a pi-durable run.
func (e *Engine) ListRunEvents(ctx context.Context, runID string, afterID int64) ([]DurableEvent, error) {
	if e.durable == nil {
		return nil, nil
	}
	return e.durable.ListEvents(ctx, runID, afterID)
}

// HasDurableRunner reports whether pi-durable-runner is configured.
func (e *Engine) HasDurableRunner() bool {
	return e.durable != nil
}

// EnsureRunSandbox lazily provisions (or resumes) a pi-ephemeral sandbox for a
// durable run when shell or workspace file operations are needed.
func (e *Engine) EnsureRunSandbox(ctx context.Context, runID string) (*k8s.SandboxInfo, error) {
	if e.sandboxes == nil {
		return nil, errors.New("sandbox manager is not configured")
	}
	run, err := e.store.GetRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	rule, hasRule := e.GetRule(run.RuleName)
	activeTTL := defaultActiveSandboxTTL
	if hasRule && rule.Sandbox.TTL.Duration() > 0 {
		activeTTL = rule.Sandbox.TTL.Duration()
	}
	// If the run already has a physical sandbox (distinct from run.ID), try to resume it.
	if run.SandboxName != "" && run.SandboxName != run.ID {
		if sb, err := e.sandboxes.EnsureRunningAndReady(ctx, e.owner, run.SandboxName); err == nil {
			return sb, nil
		}
	}
	sbName := "run-" + strings.TrimPrefix(run.ID, "run-")
	if len(sbName) > 48 {
		sbName = sbName[:48]
	}
	res, err := e.sandboxes.Create(ctx, service.CreateRequest{
		Name:     sbName,
		Owner:    e.owner,
		Template: rule.Sandbox.Template,
		TTL:      activeTTL,
		PiPreset: rule.Sandbox.Preset,
		PiSkills: append([]string(nil), rule.Sandbox.Skills...),
	})
	if err != nil {
		return nil, fmt.Errorf("create lazy sandbox for run %q: %w", runID, err)
	}
	sb, err := e.waitForSandboxReady(ctx, res.Name)
	if err != nil {
		return nil, fmt.Errorf("wait for lazy sandbox %q: %w", res.Name, err)
	}
	run.SandboxName = sb.Name
	run.SandboxUID = sb.UID
	_ = e.store.UpdateRun(ctx, *run)
	return sb, nil
}

func (e *Engine) putGrant(ctx context.Context, durable bool, sandboxID, providerName string, req brokerclient.GrantRequest) error {
	if durable && e.broker != nil {
		_, err := e.broker.PutGrant(ctx, sandboxID, providerName, req)
		return err
	}
	if e.sandboxes == nil {
		return errors.New("sandbox manager is not configured")
	}
	_, err := e.sandboxes.PutGrant(ctx, e.owner, sandboxID, providerName, req)
	return err
}

func (e *Engine) deleteGrant(ctx context.Context, durable bool, sandboxID, providerName string) error {
	if durable && e.broker != nil {
		return e.broker.DeleteGrant(ctx, sandboxID, providerName)
	}
	if e.sandboxes == nil {
		return nil
	}
	return e.sandboxes.DeleteGrant(ctx, e.owner, sandboxID, providerName)
}

func (e *Engine) waitForSandboxReady(ctx context.Context, nameOrClaim string) (*k8s.SandboxInfo, error) {
	waitCtx, cancel := context.WithTimeout(ctx, e.readyTimeout)
	defer cancel()
	ticker := time.NewTicker(e.pollInterval)
	defer ticker.Stop()

	for {
		if sb := e.tryResolveReadySandbox(waitCtx, nameOrClaim); sb != nil {
			return sb, nil
		}
		select {
		case <-waitCtx.Done():
			return nil, waitCtx.Err()
		case <-ticker.C:
		}
	}
}

func (e *Engine) tryResolveReadySandbox(ctx context.Context, nameOrClaim string) *k8s.SandboxInfo {
	if e.lookup == nil {
		return nil
	}
	if sb, err := e.lookup.GetSandbox(ctx, nameOrClaim); err == nil && sb != nil && sb.Ready && !sb.Suspended {
		return sb
	}
	claims, err := e.lookup.ListClaims(ctx)
	if err != nil {
		return nil
	}
	for _, c := range claims {
		if c.Name == nameOrClaim && c.SandboxName != "" {
			if sb, err := e.lookup.GetSandbox(ctx, c.SandboxName); err == nil && sb != nil && sb.Ready && !sb.Suspended {
				return sb
			}
		}
	}
	return nil
}

// RunMonitor periodically cleans up stale/expired hooks and syncs running Run states.
func (e *Engine) RunMonitor(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		e.Sweep(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Sweep executes one maintenance pass: prune expired/orphaned hooks and update active runs.
func (e *Engine) Sweep(ctx context.Context) {
	if n, err := e.store.DeleteExpiredHooks(ctx); err == nil && n > 0 {
		e.logger.Info("pruned expired dynamic hooks", "count", n)
	}

	if e.lookup != nil {
		if hooks, err := e.store.ListHooks(ctx); err == nil {
			for _, h := range hooks {
				if h.TargetType != TargetTypeSandbox {
					continue
				}
				sb, err := e.lookup.GetSandbox(ctx, h.TargetName)
				if err != nil || sb == nil || (h.SandboxUID != "" && sb.UID != h.SandboxUID) {
					_ = e.store.DeleteHook(ctx, h.ID)
					e.logger.Info("pruned orphaned sandbox hook", "hook_id", h.ID, "sandbox", h.TargetName)
				}
			}
		}
	}

	if e.prompts == nil {
		e.sweepExpiredApprovals(ctx)
		return
	}
	e.sweepExpiredApprovals(ctx)

	runs, err := e.store.ListRunningRuns(ctx)
	if err != nil {
		return
	}
	for _, r := range runs {
		if r.Status != RunStatusRunning || r.SandboxName == "" {
			continue
		}
		snap, err := e.prompts.GetStatus(ctx, r.SandboxName, r.SandboxUID)
		if err != nil || snap == nil {
			continue
		}
		activeApprovals := e.activeApprovedForRun(ctx, r.ID)
		switch snap.State {
		case ptysupervisor.StateDone:
			e.revokeRunApprovals(ctx, r, activeApprovals, false)
			r.Status = RunStatusCompleted
			if r.SummaryMD == "" && snap.Msg != "" {
				r.SummaryMD = snap.Msg
			}
			_ = e.store.UpdateRun(ctx, r)
			if e.push != nil {
				_ = e.push.NotifyAll(ctx, pushnotify.Notification{
					Title:   fmt.Sprintf("[Completed] %s", r.Title),
					Body:    firstNonEmpty(r.SummaryMD, "Investigation completed."),
					URL:     "/runs/" + r.ID,
					Sandbox: r.SandboxName,
					State:   r.Status,
					Tag:     "run-" + r.ID,
				})
			}
		case ptysupervisor.StateIdle:
			// If an approved Mode B grant is active and the agent transitioned to idle
			// after approval was decided, revoke escalated grants immediately and finish.
			if len(activeApprovals) > 0 && transitionedAfterApproval(snap.UpdatedAt, activeApprovals) {
				e.revokeRunApprovals(ctx, r, activeApprovals, false)
				r.Status = RunStatusCompleted
				if r.SummaryMD == "" && snap.Msg != "" {
					r.SummaryMD = snap.Msg
				}
				_ = e.store.UpdateRun(ctx, r)
				if e.push != nil {
					_ = e.push.NotifyAll(ctx, pushnotify.Notification{
						Title:   fmt.Sprintf("[Completed] %s", r.Title),
						Body:    firstNonEmpty(r.SummaryMD, "Approved action completed and escalated grants revoked."),
						URL:     "/runs/" + r.ID,
						Sandbox: r.SandboxName,
						State:   r.Status,
						Tag:     "run-" + r.ID,
					})
				}
			}
		case ptysupervisor.StateError:
			e.revokeRunApprovals(ctx, r, activeApprovals, false)
			r.Status = RunStatusFailed
			if r.SummaryMD == "" && snap.Msg != "" {
				r.SummaryMD = snap.Msg
			}
			_ = e.store.UpdateRun(ctx, r)
			if e.push != nil {
				_ = e.push.NotifyAll(ctx, pushnotify.Notification{
					Title:   fmt.Sprintf("[Failed] %s", r.Title),
					Body:    firstNonEmpty(r.SummaryMD, "Agent reported an error."),
					URL:     "/runs/" + r.ID,
					Sandbox: r.SandboxName,
					State:   r.Status,
					Tag:     "run-" + r.ID,
				})
			}
		}
	}
}

func verifyHookAuth(h *Hook, authHeader, sigHeader string, body []byte) bool {
	switch h.AuthType {
	case AuthTypeHMACSHA256:
		sig := strings.TrimSpace(sigHeader)
		sig = strings.TrimPrefix(sig, "sha256=")
		if sig == "" {
			return false
		}
		mac := hmac.New(sha256.New, []byte(h.Secret))
		mac.Write(body)
		expected := hex.EncodeToString(mac.Sum(nil))
		return subtle.ConstantTimeCompare([]byte(strings.ToLower(sig)), []byte(expected)) == 1
	default:
		const prefix = "Bearer "
		if !strings.HasPrefix(authHeader, prefix) {
			return false
		}
		token := strings.TrimSpace(strings.TrimPrefix(authHeader, prefix))
		return subtle.ConstantTimeCompare([]byte(token), []byte(h.Secret)) == 1
	}
}

func randomBase64URL(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func newRunID(now time.Time) (string, error) {
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return fmt.Sprintf("run-%s-%s", now.Format("20060102-150405"), hex.EncodeToString(buf)), nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// MarshalScopeJSON formats a run's scope map as compact JSON for display.
func MarshalScopeJSON(scope map[string]string) string {
	if len(scope) == 0 {
		return "{}"
	}
	raw, err := json.Marshal(scope)
	if err != nil {
		return "{}"
	}
	return string(raw)
}
