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
