package automation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nakatanakatana/mytools/internal/ptysupervisor"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/k8s"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/pushnotify"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/service"
)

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

	if e.isDurableRule(rule) {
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

	e.applyInitialGrants(ctx, false, sb.Name, run, rule, nil, rule.Sandbox.TTL.Duration())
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

	grantTTL := e.approvalWaitTTL(rule.Name)
	e.applyInitialGrants(ctx, true, run.ID, run, rule, nil, grantTTL)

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

// ManualDurableRunRequest configures an interactive ad-hoc pi-durable chat session.
type ManualDurableRunRequest struct {
	Actor  string `json:"-"`
	Title  string `json:"title"`
	Prompt string `json:"prompt"`
	Preset string `json:"preset,omitempty"` // all-readonly (default), infra-readonly, repo-readonly, none
	Model  string `json:"model,omitempty"`
}

const ManualChatRuleName = "manual-chat"

// StartManualDurableRun creates and launches an interactive pi-durable Run directly
// from the Web UI or API without requiring an external webhook or CronJob.
func (e *Engine) StartManualDurableRun(ctx context.Context, req ManualDurableRunRequest) (*Run, error) {
	if e.durable == nil {
		return nil, errors.New("pi-durable-runner is not configured")
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return nil, errors.New("prompt is required")
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		firstLine, _, _ := strings.Cut(prompt, "\n")
		title = strings.TrimSpace(firstLine)
		if title == "" {
			title = "Durable Chat"
		} else {
			// Truncate on rune boundaries so multibyte prompts never persist
			// invalid UTF-8 as the auto-generated run title.
			title = truncateSummary(title, 72)
		}
	}
	preset := strings.TrimSpace(req.Preset)
	if preset == "" {
		preset = "all-readonly"
	}

	now := e.now().UTC()
	runID, err := newRunID(now)
	if err != nil {
		return nil, err
	}
	payloadRaw, _ := json.Marshal(map[string]any{
		"actor":  strings.TrimSpace(req.Actor),
		"preset": preset,
		"prompt": prompt,
	})
	run := Run{
		ID:          runID,
		Source:      "manual",
		RuleName:    ManualChatRuleName,
		DedupeKey:   "manual:" + runID,
		Title:       title,
		Severity:    "info",
		Scope:       map[string]string{"actor": strings.TrimSpace(req.Actor), "preset": preset},
		PayloadJSON: string(payloadRaw),
		SandboxName: runID,
		Status:      RunStatusRunning,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := e.store.CreateRun(ctx, run); err != nil {
		return nil, fmt.Errorf("create manual durable run: %w", err)
	}

	rule := e.manualChatRule(preset)
	grantTTL := e.approvalWaitTTL(ManualChatRuleName)
	e.applyInitialGrants(ctx, true, run.ID, run, rule, nil, grantTTL)

	systemPrompt := manualChatSystemPrompt(preset)
	if err := e.durable.StartRun(ctx, run.ID, prompt, systemPrompt, strings.TrimSpace(req.Model)); err != nil {
		run.Status = RunStatusFailed
		run.SummaryMD = "start durable run: " + err.Error()
		_ = e.store.UpdateRun(ctx, run)
		return nil, fmt.Errorf("start durable run: %w", err)
	}
	e.logger.Info("started manual durable session", "run_id", run.ID, "actor", req.Actor, "preset", preset)
	return &run, nil
}

func (e *Engine) manualChatRule(preset string) TriggerRule {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.manualChatRuleLocked(preset)
}

func (e *Engine) manualChatRuleLocked(preset string) TriggerRule {
	// If a custom manual-chat rule is configured in trigger-rules.yaml, use it as base.
	if configured, ok := e.rules[ManualChatRuleName]; ok {
		return configured
	}

	// Collect any repositories already configured across trigger rules for repo-readonly convenience.
	var repos []string
	seenRepo := map[string]struct{}{}
	for _, r := range e.rules {
		if gh, ok := r.InitialGrants["github"]; ok {
			for _, repo := range gh.Repositories {
				if _, dup := seenRepo[repo]; !dup && strings.TrimSpace(repo) != "" {
					seenRepo[repo] = struct{}{}
					repos = append(repos, strings.TrimSpace(repo))
				}
			}
		}
	}

	grants := map[string]GrantPolicy{}
	k8sReadOnly := GrantPolicy{
		AllowedTools: []string{
			"k8s_get_pods", "k8s_get_workloads", "k8s_get_nodes",
			"k8s_get_services", "k8s_get_storage", "k8s_get_certificates",
			"k8s_get_external_secrets", "k8s_logs", "k8s_events",
			"flux_status", "ceph_status_readonly",
		},
	}
	ghReadOnly := GrantPolicy{
		Repositories: repos,
		Permissions: map[string]string{
			"contents":      "read",
			"pull_requests": "read",
			"checks":        "read",
			"actions":       "read",
		},
		AllowedTools: []string{"get_*", "list_*"},
	}

	grantTTL := 10 * time.Minute
	switch preset {
	case "none":
		// No external MCP grants.
	case "infra-readonly":
		grants["k8s"] = k8sReadOnly
		grants["grafana"] = GrantPolicy{}
	case "repo-readonly":
		grants["github"] = ghReadOnly
	case "dev-superpowers":
		grants["github"] = ghReadOnly
		grants["k8s"] = k8sReadOnly
		grantTTL = 30 * time.Minute
	default: // "all-readonly"
		grants["k8s"] = k8sReadOnly
		grants["grafana"] = GrantPolicy{}
		grants["github"] = ghReadOnly
	}

	return TriggerRule{
		Name:          ManualChatRuleName,
		Runner:        "pi-durable",
		InitialGrants: grants,
		ApprovalPolicy: ApprovalPolicy{
			AllowedEscalation: map[string][]string{
				"k8s":    {"flux_reconcile", "eso_force_sync", "k8s_rollout_restart", "k8s_delete_pod", "k8s_scale", "cert_force_reissue", "ceph_ops_restart_mgr"},
				"github": {"push_files", "create_or_update_file", "create_branch", "create_pull_request", "update_pull_request", "add_issue_comment", "create_pull_request_review"},
			},
			EscalatedPermissions: map[string]map[string]string{
				"github": {"contents": "write", "pull_requests": "write"},
			},
			GrantTTL: Duration(grantTTL),
			WaitTTL:  Duration(defaultApprovalWaitTTL),
		},
	}
}

func manualChatSystemPrompt(preset string) string {
	if preset != "dev-superpowers" {
		return ""
	}
	return strings.Join([]string{
		"You are operating in Superpowers development mode (Design -> Plan -> Implement & Verify -> Approval -> Push/PR).",
		"1. Start by calling `skill_read` for `brainstorming`. Explore the repository read-only first, clarify requirements/design decisions with the user in chat, and wait for user agreement before writing any code.",
		"2. Once the design is agreed, call `skill_read` for `writing-plans` and present a concrete step-by-step plan (2-5 min tasks with exact file paths and verification commands) directly in chat. Do NOT commit Superpowers spec or plan documents (e.g. `docs/superpowers/**`) to the repository or include them in PRs.",
		"3. After the plan is agreed, call `skill_read` for `executing-plans`, `test-driven-development`, and `verification-before-completion`. Using read-only GitHub access, clone/edit/build/test locally in `/workspace` via `sandbox_bash` / `sandbox_read_file` / `sandbox_write_file` and verify all tests pass BEFORE requesting remote write approval.",
		"4. Only when local implementation and verification are complete and you are ready to push or open a PR, submit a Mode B approval request via `mcp_call_tool` (`/mcp/approval:sandbox_request_approval`) with a summary of changes, exact verification results, and rollback plan, requesting only the minimal GitHub write tools needed (e.g. `create_branch`, `push_files`, `create_pull_request`, `update_pull_request`).",
		"5. After approval, push the changes, open or update the PR (write commit messages, PR titles, PR descriptions, and PR comments in English), and finish with `sandbox_submit_report`. If a GitHub write tool fails due to authorization/TTL expiration, do NOT abandon the run—re-request approval via `sandbox_request_approval` with the current progress and remaining steps.",
	}, "\n")
}

// SteerRun injects mid-flight steering or follow-up input into a pi-durable run.
// If the run is currently in a terminal state (e.g. failed or completed), it is
// resumed back to running and its rule's initial MCP grants are re-applied.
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
	run, err := e.store.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	isTerminal := run.Status != RunStatusQueued &&
		run.Status != RunStatusRunning &&
		run.Status != RunStatusWaitingInput &&
		run.Status != RunStatusWaitingApproval
	if isTerminal {
		rule, hasRule := e.ruleForRun(*run)
		if hasRule {
			e.applyInitialGrants(ctx, true, run.ID, *run, rule, nil, e.approvalWaitTTL(rule.Name))
		}
		run.Status = RunStatusRunning
		if err := e.store.UpdateRun(ctx, *run); err != nil {
			return fmt.Errorf("resume run status: %w", err)
		}
	} else if run.Status == RunStatusWaitingInput {
		run.Status = RunStatusRunning
		if err := e.store.UpdateRun(ctx, *run); err != nil {
			return fmt.Errorf("update run status to running: %w", err)
		}
	}
	return e.durable.SubmitInput(ctx, runID, content, whenBusy, actor)
}

// HandleTurnSettled is called by pi-durable-runner when a conversation turn
// settles without terminating the run (e.g. after presenting a spec or asking
// clarifying questions). If the run is still in running state, it transitions
// to waiting_input and dispatches a Web Push notification so the operator knows
// the agent is waiting for input.
func (e *Engine) HandleTurnSettled(ctx context.Context, runID, turnStatus, summary string) (*Run, error) {
	run, err := e.store.GetRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	if run.Status != RunStatusRunning {
		return run, nil
	}
	run.Status = RunStatusWaitingInput
	if err := e.store.UpdateRun(ctx, *run); err != nil {
		return nil, fmt.Errorf("update run status to waiting_input: %w", err)
	}
	e.logger.Info("durable turn settled; waiting for user input",
		"run_id", run.ID,
		"turn_status", strings.TrimSpace(turnStatus),
	)
	if e.push != nil {
		body := strings.TrimSpace(summary)
		if body == "" {
			body = "Agent finished its turn and is waiting for your reply."
		}
		_ = e.push.NotifyAll(ctx, pushnotify.Notification{
			Title:   fmt.Sprintf("[Input Needed] %s", run.Title),
			Body:    truncateSummary(body, 160),
			URL:     "/runs/" + run.ID,
			Sandbox: run.SandboxName,
			State:   RunStatusWaitingInput,
			Tag:     "input-" + run.ID,
		})
	}
	return run, nil
}

// ListRunEvents returns persisted timeline events for a pi-durable run.
func (e *Engine) ListRunEvents(ctx context.Context, runID string, afterID int64) ([]DurableEvent, error) {
	if e.durable == nil {
		return nil, nil
	}
	return e.durable.ListEvents(ctx, runID, afterID)
}

// QueryRunEvents fetches paginated durable timeline events (tail, before, or after).
func (e *Engine) QueryRunEvents(ctx context.Context, runID string, q ListEventsQuery) (DurableEventPage, error) {
	if e.durable == nil {
		return DurableEventPage{}, nil
	}
	if querier, ok := e.durable.(DurableRunnerEventQuerier); ok {
		return querier.QueryEvents(ctx, runID, q)
	}
	all, err := e.durable.ListEvents(ctx, runID, 0)
	if err != nil {
		return DurableEventPage{}, err
	}
	total := len(all)
	if q.Tail > 0 {
		if len(all) > q.Tail {
			all = all[len(all)-q.Tail:]
		}
		return DurableEventPage{Events: all, Total: total}, nil
	}
	if q.BeforeID > 0 {
		var out []DurableEvent
		for _, ev := range all {
			if ev.ID < q.BeforeID {
				out = append(out, ev)
			}
		}
		return DurableEventPage{Events: out, Total: total}, nil
	}
	if q.AfterID > 0 {
		var out []DurableEvent
		for _, ev := range all {
			if ev.ID > q.AfterID {
				out = append(out, ev)
			}
		}
		return DurableEventPage{Events: out, Total: total}, nil
	}
	return DurableEventPage{Events: all, Total: total}, nil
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
	rule, hasRule := e.ruleForRun(*run)
	activeTTL := defaultActiveSandboxTTL
	if hasRule && rule.Sandbox.TTL.Duration() > 0 {
		activeTTL = rule.Sandbox.TTL.Duration()
	}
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

func (e *Engine) resumeOrRecreateSandbox(ctx context.Context, run *Run, rule TriggerRule, hasRule bool, activeTTL time.Duration) error {
	sb, err := e.sandboxes.EnsureRunningAndReady(ctx, e.owner, run.SandboxName)
	if err != nil {
		if !hasRule || (!errors.Is(err, service.ErrSandboxNotFound) && !errors.Is(err, ErrNotFound)) {
			return err
		}
		// Sandbox disappeared while waiting for approval: create a fresh replacement.
		newName := fmt.Sprintf("run-%s-%s", e.now().UTC().Format("20060102-150405"), randomHex4())
		createReq := service.CreateRequest{
			Name:     newName,
			Template: rule.Sandbox.Template,
			Owner:    e.owner,
			TTL:      activeTTL,
			PiPreset: rule.Sandbox.Preset,
			PiSkills: rule.Sandbox.Skills,
		}
		created, createErr := e.sandboxes.Create(ctx, createReq)
		if createErr != nil {
			return fmt.Errorf("recreate sandbox after missing %q: %w", run.SandboxName, createErr)
		}
		targetName := created.Name
		if targetName == "" {
			targetName = newName
		}
		sb, err = e.sandboxes.EnsureRunningAndReady(ctx, e.owner, targetName)
		if err != nil {
			return fmt.Errorf("wait for recreated sandbox %q: %w", targetName, err)
		}
		run.SandboxName = sb.Name
		run.SandboxUID = sb.UID
		return nil
	}
	run.SandboxName = sb.Name
	if sb.UID != "" {
		run.SandboxUID = sb.UID
	}
	deadline := e.now().UTC().Add(activeTTL)
	if err := e.sandboxes.SetShutdownTime(ctx, e.owner, run.SandboxName, &deadline); err != nil {
		e.logger.Warn("failed to reset sandbox TTL after resume", "run_id", run.ID, "sandbox", run.SandboxName, "error", err)
	}
	return nil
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

func (e *Engine) pollRunningRuns(ctx context.Context) {
	if e.prompts == nil {
		return
	}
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
			e.finishPolledRun(ctx, r, activeApprovals, RunStatusCompleted, snap.Msg, "[Completed]", "Investigation completed.")
		case ptysupervisor.StateIdle:
			if len(activeApprovals) > 0 && transitionedAfterApproval(snap.UpdatedAt, activeApprovals) {
				e.finishPolledRun(ctx, r, activeApprovals, RunStatusCompleted, snap.Msg, "[Completed]", "Approved action completed and escalated grants revoked.")
			}
		case ptysupervisor.StateError:
			e.finishPolledRun(ctx, r, activeApprovals, RunStatusFailed, snap.Msg, "[Failed]", "Agent reported an error.")
		}
	}
}

func (e *Engine) finishPolledRun(ctx context.Context, r Run, activeApprovals []Approval, finalStatus, snapMsg, titlePrefix, fallbackBody string) {
	e.revokeRunApprovals(ctx, r, activeApprovals, false)
	r.Status = finalStatus
	if r.SummaryMD == "" && snapMsg != "" {
		r.SummaryMD = snapMsg
	}
	_ = e.store.UpdateRun(ctx, r)
	if e.push != nil {
		_ = e.push.NotifyAll(ctx, pushnotify.Notification{
			Title:   fmt.Sprintf("%s %s", titlePrefix, r.Title),
			Body:    firstNonEmpty(r.SummaryMD, fallbackBody),
			URL:     "/runs/" + r.ID,
			Sandbox: r.SandboxName,
			State:   r.Status,
			Tag:     "run-" + r.ID,
		})
	}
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
