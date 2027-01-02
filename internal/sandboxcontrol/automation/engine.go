package automation

import (
	"context"
	"errors"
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

// DefaultRunRetention is the default TTL for completed/terminal runs in automation.db.
const DefaultRunRetention = 30 * 24 * time.Hour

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
	Owner             string
	ApprovalAuthToken string
	ReadyTimeout      time.Duration
	PollInterval time.Duration
	RunRetention time.Duration // Default 30d; negative disables automatic pruning.
	SyncDispatch bool          // When true, executeRun runs synchronously (useful in unit tests).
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
	owner             string
	approvalAuthToken string
	readyTimeout      time.Duration
	pollInterval time.Duration
	runRetention time.Duration
	syncDispatch bool
	logger       *slog.Logger
	now          func() time.Time

	mu    sync.RWMutex
	rules map[string]TriggerRule

	mcpOnce sync.Once
	mcpHTTP http.Handler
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
	runRetention := opts.RunRetention
	if runRetention == 0 {
		runRetention = DefaultRunRetention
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
		owner:             opts.Owner,
		approvalAuthToken: strings.TrimSpace(opts.ApprovalAuthToken),
		readyTimeout:      opts.ReadyTimeout,
		pollInterval: opts.PollInterval,
		runRetention: runRetention,
		syncDispatch: opts.SyncDispatch,
		logger:       opts.Logger,
		now:          opts.Now,
		rules:        make(map[string]TriggerRule, len(opts.Rules)),
	}
	e.SetRules(opts.Rules)
	return e, nil
}

// SetRules replaces the active trigger rules.
func (e *Engine) SetRules(rules []TriggerRule) {
	m := make(map[string]TriggerRule, len(rules))
	for _, r := range rules {
		m[r.Name] = r
	}
	e.mu.Lock()
	e.rules = m
	e.mu.Unlock()
}

// GetRule returns a trigger rule by name.
func (e *Engine) GetRule(name string) (TriggerRule, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	r, ok := e.rules[name]
	if !ok && name == ManualChatRuleName {
		return e.manualChatRuleLocked("all-readonly"), true
	}
	return r, ok
}

// ruleForRun resolves the TriggerRule for a Run, preserving the preset stored
// in run.Scope["preset"] for manual-chat durable sessions.
func (e *Engine) ruleForRun(run Run) (TriggerRule, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if r, ok := e.rules[run.RuleName]; ok {
		return r, true
	}
	if run.RuleName == ManualChatRuleName {
		return e.manualChatRuleLocked(run.Scope["preset"]), true
	}
	return TriggerRule{}, false
}

// ListPendingApprovals returns all pending Mode B approval requests.
func (e *Engine) ListPendingApprovals(ctx context.Context) ([]Approval, error) {
	return e.store.ListPendingApprovals(ctx)
}

// Rules returns a snapshot of all registered trigger rules.
func (e *Engine) Rules() []TriggerRule {
	e.mu.RLock()
	defer e.mu.RUnlock()
	out := make([]TriggerRule, 0, len(e.rules))
	for _, r := range e.rules {
		out = append(out, r)
	}
	return out
}

// LatestRunByDedupeKey returns the most recent run for a rule and dedupe key.
func (e *Engine) LatestRunByDedupeKey(ctx context.Context, ruleName, dedupeKey string) (*Run, error) {
	return e.store.LatestRunByDedupeKey(ctx, ruleName, dedupeKey)
}

func (e *Engine) isDurableRule(rule TriggerRule) bool {
	return rule.IsDurableRunner() && e.durable != nil
}

// ListRuns returns recent runs.
func (e *Engine) ListRuns(ctx context.Context, limit int) ([]Run, error) {
	return e.store.ListRuns(ctx, limit)
}

// GetRun returns a single run by ID.
func (e *Engine) GetRun(ctx context.Context, id string) (*Run, error) {
	return e.store.GetRun(ctx, id)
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

// Sweep executes one maintenance pass: prune expired/orphaned hooks, expire approvals, prune old terminal runs, and update active runs.
func (e *Engine) Sweep(ctx context.Context) {
	e.pruneOrphanedHooks(ctx)
	e.sweepExpiredApprovals(ctx)
	e.pruneExpiredRuns(ctx)
	e.pollRunningRuns(ctx)
}

func (e *Engine) pruneExpiredRuns(ctx context.Context) {
	if e.runRetention <= 0 {
		return
	}
	cutoff := e.now().UTC().Add(-e.runRetention)
	n, err := e.store.DeleteExpiredTerminalRuns(ctx, cutoff)
	if err != nil {
		e.logger.Warn("prune expired automation runs failed", "error", err)
		return
	}
	if n > 0 {
		e.logger.Info("pruned expired automation runs", "count", n, "retention", e.runRetention.String())
	}
}
