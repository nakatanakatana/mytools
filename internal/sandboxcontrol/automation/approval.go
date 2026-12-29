package automation

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/brokerclient"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/pushnotify"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/service"
)

const (
	defaultApprovalGrantTTL     = 10 * time.Minute
	defaultApprovalWaitTTL      = 72 * time.Hour
	defaultActiveSandboxTTL     = 30 * time.Minute
	approvalSuspendGracePeriod  = 3 * time.Second
)

// RequestApprovalInput is the payload passed by an agent via sandbox_request_approval.
type RequestApprovalInput struct {
	RootCause       string              `json:"root_cause"`
	Plan            string              `json:"plan"`
	Rollback        string              `json:"rollback"`
	RequestedGrants map[string][]string `json:"requested_grants"`
}

// SubmitReportInput is the payload passed by an agent via sandbox_submit_report.
type SubmitReportInput struct {
	Summary string `json:"summary"`
	Status  string `json:"status,omitempty"`
}

// SubmitReport saves a final investigation/remediation report to the Run bound to
// sandboxID, revokes any active escalated approvals, updates the Run status
// (defaulting to completed), and dispatches a Web Push notification.
func (e *Engine) SubmitReport(ctx context.Context, sandboxID string, in SubmitReportInput) (*Run, error) {
	sandboxID = strings.TrimSpace(sandboxID)
	if sandboxID == "" {
		return nil, errors.New("sandbox_id is required")
	}
	summary := strings.TrimSpace(in.Summary)
	if summary == "" {
		return nil, errors.New("summary is required")
	}
	finalStatus := strings.TrimSpace(in.Status)
	switch finalStatus {
	case "", RunStatusCompleted:
		finalStatus = RunStatusCompleted
	case RunStatusFailed:
		finalStatus = RunStatusFailed
	default:
		return nil, fmt.Errorf("invalid status %q: must be %q or %q", finalStatus, RunStatusCompleted, RunStatusFailed)
	}

	run, err := e.store.FindLatestRunBySandbox(ctx, sandboxID)
	if err != nil {
		return nil, fmt.Errorf("resolve run for sandbox %q: %w", sandboxID, err)
	}

	activeApprovals := e.activeApprovedForRun(ctx, run.ID)
	e.revokeRunApprovals(ctx, *run, activeApprovals, false)

	run.SummaryMD = summary
	run.Status = finalStatus
	if err := e.store.UpdateRun(ctx, *run); err != nil {
		return nil, err
	}

	e.logger.Info("run report submitted",
		"run_id", run.ID,
		"sandbox", sandboxID,
		"status", run.Status,
	)

	if e.push != nil {
		prefix := "[Completed]"
		if run.Status == RunStatusFailed {
			prefix = "[Failed]"
		}
		body := summary
		if runes := []rune(body); len(runes) > 200 {
			body = string(runes[:200]) + "..."
		}
		_ = e.push.NotifyAll(ctx, pushnotify.Notification{
			Title:   fmt.Sprintf("%s %s", prefix, run.Title),
			Body:    body,
			URL:     "/runs/" + run.ID,
			Sandbox: run.SandboxName,
			State:   run.Status,
			Tag:     "run-" + run.ID,
		})
	}
	return run, nil
}

// ListApprovalsByRun returns all approval requests associated with runID.
func (e *Engine) ListApprovalsByRun(ctx context.Context, runID string) ([]Approval, error) {
	return e.store.ListApprovalsByRun(ctx, runID)
}

// GetApproval fetches a single approval request by ID.
func (e *Engine) GetApproval(ctx context.Context, id string) (*Approval, error) {
	return e.store.GetApproval(ctx, id)
}

// RequestApproval creates a pending Approval for the Run bound to sandboxID,
// transitions the Run to waiting_approval, and dispatches a Web Push notification.
func (e *Engine) RequestApproval(ctx context.Context, sandboxID string, in RequestApprovalInput) (*Approval, error) {
	sandboxID = strings.TrimSpace(sandboxID)
	if sandboxID == "" {
		return nil, errors.New("sandbox_id is required")
	}
	in.RootCause = strings.TrimSpace(in.RootCause)
	in.Plan = strings.TrimSpace(in.Plan)
	in.Rollback = strings.TrimSpace(in.Rollback)
	if in.RootCause == "" || in.Plan == "" {
		return nil, errors.New("root_cause and plan are required")
	}
	cleanedGrants := cleanGrantsMap(in.RequestedGrants)
	if len(cleanedGrants) == 0 {
		return nil, errors.New("requested_grants must include at least one provider and tool")
	}

	run, err := e.store.FindLatestRunBySandbox(ctx, sandboxID)
	if err != nil {
		return nil, fmt.Errorf("resolve run for sandbox %q: %w", sandboxID, err)
	}

	if rule, hasRule := e.GetRule(run.RuleName); hasRule {
		if err := validateEscalationGrants(rule.ApprovalPolicy.AllowedEscalation, rule.InitialGrants, cleanedGrants); err != nil {
			return nil, err
		}
	}

	id, err := newApprovalID(e.now().UTC())
	if err != nil {
		return nil, err
	}
	now := e.now().UTC()
	approval := Approval{
		ID:              id,
		RunID:           run.ID,
		Status:          ApprovalStatusPending,
		RootCauseMD:     in.RootCause,
		PlanMD:          in.Plan,
		RollbackMD:      in.Rollback,
		RequestedGrants: cleanedGrants,
		CreatedAt:       now,
	}
	if err := e.store.CreateApproval(ctx, approval); err != nil {
		return nil, err
	}

	run.Status = RunStatusWaitingApproval
	if err := e.store.UpdateRun(ctx, *run); err != nil {
		return nil, err
	}

	e.logger.Info("approval requested",
		"approval_id", approval.ID,
		"run_id", run.ID,
		"sandbox", sandboxID,
		"requested_grants", cleanedGrants,
	)

	if e.push != nil {
		_ = e.push.NotifyAll(ctx, pushnotify.Notification{
			Title:   fmt.Sprintf("[Approval Required] %s", run.Title),
			Body:    truncateSummary(in.RootCause, 160),
			URL:     "/runs/" + run.ID,
			Sandbox: run.SandboxName,
			State:   RunStatusWaitingApproval,
			Tag:     "approval-" + approval.ID,
		})
	}

	rule, hasRule := e.GetRule(run.RuleName)
	isDurable := hasRule && rule.IsDurableRunner() && e.durable != nil

	if !isDurable && e.sandboxes != nil && run.SandboxName != "" {
		waitTTL := e.approvalWaitTTL(run.RuleName)
		waitDeadline := now.Add(waitTTL)
		if err := e.sandboxes.SetShutdownTime(ctx, e.owner, run.SandboxName, &waitDeadline); err != nil {
			e.logger.Warn("failed to extend sandbox TTL for approval wait", "approval_id", approval.ID, "sandbox", run.SandboxName, "error", err)
		}
		e.scheduleSuspendForApproval(ctx, approval.ID, run.SandboxName)
	}
	return &approval, nil
}

func (e *Engine) approvalWaitTTL(ruleName string) time.Duration {
	if rule, ok := e.GetRule(ruleName); ok && rule.ApprovalPolicy.WaitTTL.Duration() > 0 {
		return rule.ApprovalPolicy.WaitTTL.Duration()
	}
	return defaultApprovalWaitTTL
}

func (e *Engine) scheduleSuspendForApproval(ctx context.Context, approvalID, sandboxName string) {
	if e.syncDispatch {
		if err := e.sandboxes.Suspend(ctx, e.owner, sandboxName); err != nil {
			e.logger.Warn("failed to suspend sandbox for approval wait", "approval_id", approvalID, "sandbox", sandboxName, "error", err)
		}
		return
	}
	go func() {
		timer := time.NewTimer(approvalSuspendGracePeriod)
		defer timer.Stop()
		<-timer.C
		suspendCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cur, err := e.store.GetApproval(suspendCtx, approvalID)
		if err != nil || cur == nil || cur.Status != ApprovalStatusPending {
			return
		}
		if err := e.sandboxes.Suspend(suspendCtx, e.owner, sandboxName); err != nil {
			e.logger.Warn("failed to suspend sandbox for approval wait", "approval_id", approvalID, "sandbox", sandboxName, "error", err)
		}
	}()
}

// Approve validates selectedGrants against the TriggerRule's allowed_escalation policy,
// temporarily escalates grants in credential-broker with TTL + namespace scope,
// resumes the agent via POST /prompt, and returns the updated Approval.
func (e *Engine) Approve(ctx context.Context, approvalID, approvedBy string, selectedGrants map[string][]string) (*Approval, error) {
	approvedBy = strings.TrimSpace(approvedBy)
	if approvedBy == "" {
		return nil, errors.New("approved_by is required")
	}
	approval, err := e.store.GetApproval(ctx, approvalID)
	if err != nil {
		return nil, err
	}
	if approval.Status != ApprovalStatusPending {
		return nil, fmt.Errorf("approval %q is %s, not pending", approvalID, approval.Status)
	}
	run, err := e.store.GetRun(ctx, approval.RunID)
	if err != nil {
		return nil, fmt.Errorf("load run %q: %w", approval.RunID, err)
	}

	grantsToApply := cleanGrantsMap(selectedGrants)
	if len(grantsToApply) == 0 {
		grantsToApply = cleanGrantsMap(approval.RequestedGrants)
	}
	if len(grantsToApply) == 0 {
		return nil, errors.New("at least one tool must be selected to approve")
	}

	rule, hasRule := e.GetRule(run.RuleName)
	if hasRule {
		if err := validateEscalationGrants(rule.ApprovalPolicy.AllowedEscalation, rule.InitialGrants, grantsToApply); err != nil {
			return nil, err
		}
	}

	ttl := defaultApprovalGrantTTL
	if hasRule && rule.ApprovalPolicy.GrantTTL.Duration() > 0 {
		ttl = rule.ApprovalPolicy.GrantTTL.Duration()
	}
	activeTTL := defaultActiveSandboxTTL
	if hasRule && rule.Sandbox.TTL.Duration() > 0 {
		activeTTL = rule.Sandbox.TTL.Duration()
	}
	if minTTL := ttl + 10*time.Minute; minTTL > activeTTL {
		activeTTL = minTTL
	}
	now := e.now().UTC()
	expiresAt := now.Add(ttl)
	isDurable := hasRule && rule.IsDurableRunner() && e.durable != nil

	if isDurable {
		for providerName, escalatedTools := range grantsToApply {
			policy := rule.InitialGrants[providerName]
			mergedTools := mergeUnique(policy.AllowedTools, escalatedTools)
			var allowedNS []string
			if providerName == "k8s" {
				allowedNS = mergeUnique(policy.AllowedNamespaces, nil)
				if ns := strings.TrimSpace(run.Scope["namespace"]); ns != "" {
					allowedNS = mergeUnique(allowedNS, []string{ns})
				}
			}
			perms := policy.Permissions
			if hasEscalatedTool(escalatedTools, rule.ApprovalPolicy.AllowedEscalation[providerName]) {
				perms = mergePermissions(policy.Permissions, rule.ApprovalPolicy.EscalatedPermissions[providerName])
			}
			grantReq := brokerclient.GrantRequest{
				Owner:             e.owner,
				Profile:           policy.Profile,
				Repositories:      policy.Repositories,
				Permissions:       perms,
				AllowedTools:      mergedTools,
				AllowedNamespaces: allowedNS,
				TTLSeconds:        int64(ttl.Seconds()),
			}
			if err := e.putGrant(ctx, true, run.ID, providerName, grantReq); err != nil {
				return nil, fmt.Errorf("escalate %s grant for durable run %s: %w", providerName, run.ID, err)
			}
		}
	} else if e.sandboxes != nil && run.SandboxName != "" {
		if err := e.resumeOrRecreateSandbox(ctx, run, rule, hasRule, activeTTL); err != nil {
			return nil, fmt.Errorf("resume sandbox %q: %w", run.SandboxName, err)
		}
		// Re-apply initial_grants for providers not in grantsToApply, since Suspend revokes all grants.
		if hasRule {
			e.reapplyInitialGrants(ctx, *run, rule, grantsToApply, activeTTL)
		}
		for providerName, escalatedTools := range grantsToApply {
			policy := rule.InitialGrants[providerName]
			mergedTools := mergeUnique(policy.AllowedTools, escalatedTools)
			var allowedNS []string
			if providerName == "k8s" {
				allowedNS = mergeUnique(policy.AllowedNamespaces, nil)
				if ns := strings.TrimSpace(run.Scope["namespace"]); ns != "" {
					allowedNS = mergeUnique(allowedNS, []string{ns})
				}
			}
			perms := policy.Permissions
			if hasEscalatedTool(escalatedTools, rule.ApprovalPolicy.AllowedEscalation[providerName]) {
				perms = mergePermissions(policy.Permissions, rule.ApprovalPolicy.EscalatedPermissions[providerName])
			}
			grantReq := brokerclient.GrantRequest{
				Owner:             e.owner,
				Profile:           policy.Profile,
				Repositories:      policy.Repositories,
				Permissions:       perms,
				AllowedTools:      mergedTools,
				AllowedNamespaces: allowedNS,
				TTLSeconds:        int64(ttl.Seconds()),
			}
			if _, err := e.sandboxes.PutGrant(ctx, e.owner, run.SandboxName, providerName, grantReq); err != nil {
				return nil, fmt.Errorf("escalate %s grant for %s: %w", providerName, run.SandboxName, err)
			}
		}
		e.sandboxes.SyncSandboxMCP(ctx, run.SandboxName)
	}

	approval.Status = ApprovalStatusApproved
	approval.ApprovedGrants = grantsToApply
	approval.ApprovedBy = approvedBy
	approval.GrantExpiresAt = &expiresAt
	approval.DecidedAt = &now
	if err := e.store.UpdateApproval(ctx, *approval); err != nil {
		return nil, err
	}

	run.Status = RunStatusRunning
	if err := e.store.UpdateRun(ctx, *run); err != nil {
		return nil, err
	}

	e.logger.Info("approval granted and escalated",
		"approval_id", approval.ID,
		"run_id", run.ID,
		"sandbox", run.SandboxName,
		"approved_by", approvedBy,
		"approved_grants", grantsToApply,
		"grant_expires_at", expiresAt.Format(time.RFC3339),
	)

	if isDurable {
		resumePrompt := buildApprovalResumePrompt(*run, *approval, approvedBy, ttl, expiresAt, grantsToApply)
		if err := e.durable.SubmitInput(ctx, run.ID, resumePrompt, "followUp", approvedBy); err != nil {
			e.logger.Warn("failed to deliver approval resume to pi-durable-runner", "approval_id", approval.ID, "run_id", run.ID, "error", err)
		}
	} else if e.prompts != nil && run.SandboxName != "" {
		resumePrompt := buildApprovalResumePrompt(*run, *approval, approvedBy, ttl, expiresAt, grantsToApply)
		if err := e.prompts.SendPrompt(ctx, run.SandboxName, run.SandboxUID, resumePrompt); err != nil {
			e.logger.Warn("failed to send approval resume prompt", "approval_id", approval.ID, "sandbox", run.SandboxName, "error", err)
		}
	}
	return approval, nil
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

func (e *Engine) reapplyInitialGrants(ctx context.Context, run Run, rule TriggerRule, skipProviders map[string][]string, activeTTL time.Duration) {
	for providerName, policy := range rule.InitialGrants {
		if _, skipped := skipProviders[providerName]; skipped {
			continue
		}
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
			TTLSeconds:        int64(activeTTL.Seconds()),
		}
		if _, err := e.sandboxes.PutGrant(ctx, e.owner, run.SandboxName, providerName, grantReq); err != nil {
			e.logger.Warn("failed to reapply initial grant after resume", "run_id", run.ID, "sandbox", run.SandboxName, "provider", providerName, "error", err)
		}
	}
}

func buildApprovalResumePrompt(run Run, approval Approval, approvedBy string, ttl time.Duration, expiresAt time.Time, grants map[string][]string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Approval %s GRANTED by %s (TTL: %s, expires: %s).\n", approval.ID, approvedBy, ttl, expiresAt.Format(time.RFC3339))
	fmt.Fprintf(&b, "Approved tools: %v\n\n", grants)
	fmt.Fprintf(&b, "## Context\n- Run: %s (%s)\n- Severity: %s\n- Scope: %v\n\n", run.ID, run.Title, run.Severity, run.Scope)
	fmt.Fprintf(&b, "## Approved Root Cause\n%s\n\n", approval.RootCauseMD)
	fmt.Fprintf(&b, "## Approved Remediation Plan\n%s\n", approval.PlanMD)
	if approval.RollbackMD != "" {
		fmt.Fprintf(&b, "\n## Rollback Plan\n%s\n", approval.RollbackMD)
	}
	b.WriteString("\nProceed with executing the approved plan, verify recovery, and submit the final report via `sandbox_submit_report`.")
	return b.String()
}

func randomHex4() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Reject marks a pending Approval as rejected and sends the operator's feedback
// back to the sandbox via POST /prompt.
func (e *Engine) Reject(ctx context.Context, approvalID, decidedBy, feedback string) (*Approval, error) {
	decidedBy = strings.TrimSpace(decidedBy)
	if decidedBy == "" {
		return nil, errors.New("decided_by is required")
	}
	approval, err := e.store.GetApproval(ctx, approvalID)
	if err != nil {
		return nil, err
	}
	if approval.Status != ApprovalStatusPending {
		return nil, fmt.Errorf("approval %q is %s, not pending", approvalID, approval.Status)
	}
	run, err := e.store.GetRun(ctx, approval.RunID)
	if err != nil {
		return nil, fmt.Errorf("load run %q: %w", approval.RunID, err)
	}

	now := e.now().UTC()
	approval.Status = ApprovalStatusRejected
	approval.ApprovedBy = decidedBy
	approval.Feedback = strings.TrimSpace(feedback)
	approval.DecidedAt = &now
	if err := e.store.UpdateApproval(ctx, *approval); err != nil {
		return nil, err
	}

	rule, hasRule := e.GetRule(run.RuleName)
	isDurable := hasRule && rule.IsDurableRunner() && e.durable != nil

	// Plain rejection with no feedback: close the run and clean up the suspended sandbox.
	if approval.Feedback == "" {
		run.Status = RunStatusCancelled
		if run.SummaryMD == "" {
			run.SummaryMD = fmt.Sprintf("Approval %s rejected by %s.", approval.ID, decidedBy)
		}
		if err := e.store.UpdateRun(ctx, *run); err != nil {
			return nil, err
		}
		if isDurable {
			_ = e.durable.AbortRun(ctx, run.ID)
		}
		if e.sandboxes != nil && run.SandboxName != "" && run.SandboxName != run.ID {
			if err := e.sandboxes.Delete(ctx, e.owner, run.SandboxName); err != nil && !errors.Is(err, service.ErrSandboxNotFound) && !errors.Is(err, ErrNotFound) {
				e.logger.Warn("failed to delete rejected sandbox", "approval_id", approval.ID, "sandbox", run.SandboxName, "error", err)
			}
		}
		e.logger.Info("approval rejected and sandbox cleaned up",
			"approval_id", approval.ID,
			"run_id", run.ID,
			"sandbox", run.SandboxName,
			"decided_by", decidedBy,
		)
		return approval, nil
	}

	// Rejection with feedback: resume sandbox (or steer durable run) and pass feedback to agent.
	activeTTL := defaultActiveSandboxTTL
	if hasRule && rule.Sandbox.TTL.Duration() > 0 {
		activeTTL = rule.Sandbox.TTL.Duration()
	}
	if !isDurable && e.sandboxes != nil && run.SandboxName != "" {
		if err := e.resumeOrRecreateSandbox(ctx, run, rule, hasRule, activeTTL); err != nil {
			e.logger.Warn("failed to resume sandbox on rejection with feedback", "approval_id", approval.ID, "sandbox", run.SandboxName, "error", err)
		} else if hasRule {
			e.reapplyInitialGrants(ctx, *run, rule, nil, activeTTL)
			e.sandboxes.SyncSandboxMCP(ctx, run.SandboxName)
		}
	}

	run.Status = RunStatusRunning
	if err := e.store.UpdateRun(ctx, *run); err != nil {
		return nil, err
	}

	e.logger.Info("approval rejected",
		"approval_id", approval.ID,
		"run_id", run.ID,
		"sandbox", run.SandboxName,
		"decided_by", decidedBy,
	)

	msg := fmt.Sprintf(
		"Approval %s REJECTED by %s. Do NOT execute the proposed Tier 2 action.\nOperator feedback: %s\n\n## Previous Context\n- Run: %s (%s)\n- Root Cause:\n%s\n- Proposed Plan:\n%s",
		approval.ID, decidedBy, approval.Feedback, run.ID, run.Title, approval.RootCauseMD, approval.PlanMD,
	)
	if isDurable {
		if err := e.durable.SubmitInput(ctx, run.ID, msg, "steer", decidedBy); err != nil {
			e.logger.Warn("failed to send rejection feedback to pi-durable-runner", "approval_id", approval.ID, "run_id", run.ID, "error", err)
		}
	} else if e.prompts != nil && run.SandboxName != "" {
		if err := e.prompts.SendPrompt(ctx, run.SandboxName, run.SandboxUID, msg); err != nil {
			e.logger.Warn("failed to send approval rejection prompt", "approval_id", approval.ID, "sandbox", run.SandboxName, "error", err)
		}
	}
	return approval, nil
}

// RevokeEscalatedGrants restores initial_grants (or revokes grants not in initial_grants)
// for every provider escalated by approval.
func (e *Engine) RevokeEscalatedGrants(ctx context.Context, run Run, approval Approval) {
	rule, hasRule := e.GetRule(run.RuleName)
	isDurable := hasRule && rule.IsDurableRunner() && e.durable != nil
	targetID := run.SandboxName
	if isDurable {
		targetID = run.ID
	}
	if targetID == "" || (!isDurable && e.sandboxes == nil) {
		return
	}
	for providerName := range approval.ApprovedGrants {
		if hasRule {
			if initPolicy, ok := rule.InitialGrants[providerName]; ok {
				grantReq := brokerclient.GrantRequest{
					Owner:             e.owner,
					Profile:           initPolicy.Profile,
					Repositories:      initPolicy.Repositories,
					Permissions:       initPolicy.Permissions,
					AllowedTools:      initPolicy.AllowedTools,
					AllowedNamespaces: initPolicy.AllowedNamespaces,
				}
				if rule.Sandbox.TTL.Duration() > 0 {
					grantReq.TTLSeconds = int64(rule.Sandbox.TTL.Duration().Seconds())
				}
				if err := e.putGrant(ctx, isDurable, targetID, providerName, grantReq); err != nil {
					e.logger.Warn("restore initial grant failed", "run_id", run.ID, "sandbox", targetID, "provider", providerName, "error", err)
				}
				continue
			}
		}
		if err := e.deleteGrant(ctx, isDurable, targetID, providerName); err != nil {
			e.logger.Warn("revoke escalated grant failed", "run_id", run.ID, "sandbox", targetID, "provider", providerName, "error", err)
		}
	}
	if !isDurable && e.sandboxes != nil {
		e.sandboxes.SyncSandboxMCP(ctx, targetID)
	}
	e.logger.Info("revoked escalated grants", "approval_id", approval.ID, "run_id", run.ID, "sandbox", targetID)
}

func (e *Engine) sweepExpiredApprovals(ctx context.Context) {
	now := e.now().UTC()

	active, err := e.store.ListActiveApprovedApprovals(ctx)
	if err == nil {
		for _, a := range active {
			if a.GrantExpiresAt == nil || a.GrantExpiresAt.After(now) {
				continue
			}
			run, err := e.store.GetRun(ctx, a.RunID)
			if err == nil && run != nil {
				e.RevokeEscalatedGrants(ctx, *run, a)
			}
			a.Status = ApprovalStatusExpired
			a.GrantExpiresAt = nil
			_ = e.store.UpdateApproval(ctx, a)
		}
	}

	pending, err := e.store.ListPendingApprovals(ctx)
	if err == nil {
		for _, a := range pending {
			run, err := e.store.GetRun(ctx, a.RunID)
			if err != nil || run == nil {
				continue
			}
			waitTTL := e.approvalWaitTTL(run.RuleName)
			if a.CreatedAt.Add(waitTTL).After(now) {
				continue
			}
			a.Status = ApprovalStatusExpired
			a.DecidedAt = &now
			_ = e.store.UpdateApproval(ctx, a)
			if run.Status == RunStatusWaitingApproval {
				run.Status = RunStatusCancelled
				if run.SummaryMD == "" {
					run.SummaryMD = fmt.Sprintf("Approval %s expired after %s without operator decision.", a.ID, waitTTL)
				}
				_ = e.store.UpdateRun(ctx, *run)
			}
			if e.sandboxes != nil && run.SandboxName != "" {
				_ = e.sandboxes.Delete(ctx, e.owner, run.SandboxName)
			}
		}
	}
}

func (e *Engine) activeApprovedForRun(ctx context.Context, runID string) []Approval {
	approvals, err := e.store.ListApprovalsByRun(ctx, runID)
	if err != nil {
		return nil
	}
	var out []Approval
	for _, a := range approvals {
		if a.Status == ApprovalStatusApproved && a.GrantExpiresAt != nil {
			out = append(out, a)
		}
	}
	return out
}

func (e *Engine) revokeRunApprovals(ctx context.Context, run Run, approvals []Approval, markExpired bool) {
	for _, a := range approvals {
		e.RevokeEscalatedGrants(ctx, run, a)
		if markExpired {
			a.Status = ApprovalStatusExpired
		}
		a.GrantExpiresAt = nil
		_ = e.store.UpdateApproval(ctx, a)
	}
}

func transitionedAfterApproval(statusUpdatedAt time.Time, approvals []Approval) bool {
	for _, a := range approvals {
		if a.DecidedAt != nil && statusUpdatedAt.After(*a.DecidedAt) {
			return true
		}
	}
	return false
}

func validateEscalationGrants(allowed map[string][]string, initialGrants map[string]GrantPolicy, requested map[string][]string) error {
	for providerName, tools := range requested {
		escalationPatterns := allowed[providerName]
		initialPatterns := initialGrants[providerName].AllowedTools
		if len(escalationPatterns) == 0 && len(initialPatterns) == 0 {
			return fmt.Errorf("provider %q is not permitted for approval escalation", providerName)
		}
		for _, tool := range tools {
			if !matchesAnyToolPattern(tool, escalationPatterns) && !matchesAnyToolPattern(tool, initialPatterns) {
				return fmt.Errorf("tool %q for provider %q is not permitted by approval_policy.allowed_escalation", tool, providerName)
			}
		}
	}
	return nil
}

func hasEscalatedTool(tools []string, escalationPatterns []string) bool {
	if len(escalationPatterns) == 0 {
		return false
	}
	for _, tool := range tools {
		if matchesAnyToolPattern(tool, escalationPatterns) {
			return true
		}
	}
	return false
}

func matchesAnyToolPattern(tool string, patterns []string) bool {
	for _, p := range patterns {
		if p == "*" || p == tool {
			return true
		}
		if strings.HasSuffix(p, "*") && strings.HasPrefix(tool, strings.TrimSuffix(p, "*")) {
			return true
		}
	}
	return false
}

func cleanGrantsMap(in map[string][]string) map[string][]string {
	out := make(map[string][]string, len(in))
	for prov, tools := range in {
		prov = strings.TrimSpace(prov)
		if prov == "" {
			continue
		}
		cleaned := mergeUnique(nil, tools)
		if len(cleaned) > 0 {
			out[prov] = cleaned
		}
	}
	return out
}

func mergePermissions(base, escalated map[string]string) map[string]string {
	if len(base) == 0 && len(escalated) == 0 {
		return nil
	}
	out := make(map[string]string, len(base)+len(escalated))
	for k, v := range base {
		if key, val := strings.TrimSpace(k), strings.TrimSpace(v); key != "" && val != "" {
			out[key] = val
		}
	}
	for k, v := range escalated {
		if key, val := strings.TrimSpace(k), strings.TrimSpace(v); key != "" && val != "" {
			out[key] = val
		}
	}
	return out
}

func mergeUnique(a, b []string) []string {
	seen := make(map[string]struct{}, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, list := range [][]string{a, b} {
		for _, item := range list {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			if _, ok := seen[item]; ok {
				continue
			}
			seen[item] = struct{}{}
			out = append(out, item)
		}
	}
	return out
}

func newApprovalID(now time.Time) (string, error) {
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return fmt.Sprintf("apr-%s-%s", now.Format("20060102-150405"), hex.EncodeToString(buf)), nil
}

func truncateSummary(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}
