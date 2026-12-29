package automation

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/pushnotify"
)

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

// ProcessRuleEvent dispatches a pre-normalized event directly to a named trigger rule
// (used by Kubernetes CronJobs and internal pollers). When skipIfSeen is true, any
// previously recorded run with the same (ruleName, dedupeKey) suppresses re-triggering.
func (e *Engine) ProcessRuleEvent(ctx context.Context, ruleName string, ev NormalizedEvent, skipIfSeen bool) (WebhookResult, int, error) {
	rule, ok := e.GetRule(ruleName)
	if !ok || !rule.IsEnabled() {
		return WebhookResult{}, http.StatusNotFound, ErrNotFound
	}
	if skipIfSeen && ev.DedupeKey != "" && (rule.CloseOn.EventType == "" || ev.EventType != rule.CloseOn.EventType) {
		if existing, err := e.store.LatestRunByDedupeKey(ctx, rule.Name, ev.DedupeKey); err == nil && existing != nil {
			return WebhookResult{Status: "already_seen", RunID: existing.ID}, http.StatusOK, nil
		}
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

func (e *Engine) pruneOrphanedHooks(ctx context.Context) {
	if n, err := e.store.DeleteExpiredHooks(ctx); err == nil && n > 0 {
		e.logger.Info("pruned expired dynamic hooks", "count", n)
	}
	if e.lookup == nil {
		return
	}
	hooks, err := e.store.ListHooks(ctx)
	if err != nil {
		return
	}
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
