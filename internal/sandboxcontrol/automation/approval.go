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
)

const defaultApprovalGrantTTL = 10 * time.Minute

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
	return &approval, nil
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
	now := e.now().UTC()
	expiresAt := now.Add(ttl)

	if e.sandboxes != nil && run.SandboxName != "" {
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

	if e.prompts != nil && run.SandboxName != "" {
		resumePrompt := fmt.Sprintf(
			"Approval %s GRANTED by %s (TTL: %s, expires: %s).\nApproved tools: %v\nProceed with executing the approved plan, verify recovery, and submit the final report via sandbox_submit_report.",
			approval.ID, approvedBy, ttl, expiresAt.Format(time.RFC3339), grantsToApply,
		)
		if err := e.prompts.SendPrompt(ctx, run.SandboxName, run.SandboxUID, resumePrompt); err != nil {
			e.logger.Warn("failed to send approval resume prompt", "approval_id", approval.ID, "sandbox", run.SandboxName, "error", err)
		}
	}
	return approval, nil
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

	if e.prompts != nil && run.SandboxName != "" {
		msg := fmt.Sprintf("Approval %s REJECTED by %s. Do NOT execute the proposed Tier 2 action.", approval.ID, decidedBy)
		if approval.Feedback != "" {
			msg += "\nOperator feedback: " + approval.Feedback
		}
		if err := e.prompts.SendPrompt(ctx, run.SandboxName, run.SandboxUID, msg); err != nil {
			e.logger.Warn("failed to send approval rejection prompt", "approval_id", approval.ID, "sandbox", run.SandboxName, "error", err)
		}
	}
	return approval, nil
}

// RevokeEscalatedGrants restores initial_grants (or revokes grants not in initial_grants)
// for every provider escalated by approval.
func (e *Engine) RevokeEscalatedGrants(ctx context.Context, run Run, approval Approval) {
	if e.sandboxes == nil || run.SandboxName == "" {
		return
	}
	rule, hasRule := e.GetRule(run.RuleName)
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
				if _, err := e.sandboxes.PutGrant(ctx, e.owner, run.SandboxName, providerName, grantReq); err != nil {
					e.logger.Warn("restore initial grant failed", "run_id", run.ID, "sandbox", run.SandboxName, "provider", providerName, "error", err)
				}
				continue
			}
		}
		if err := e.sandboxes.DeleteGrant(ctx, e.owner, run.SandboxName, providerName); err != nil {
			e.logger.Warn("revoke escalated grant failed", "run_id", run.ID, "sandbox", run.SandboxName, "provider", providerName, "error", err)
		}
	}
	e.sandboxes.SyncSandboxMCP(ctx, run.SandboxName)
	e.logger.Info("revoked escalated grants", "approval_id", approval.ID, "run_id", run.ID, "sandbox", run.SandboxName)
}

func (e *Engine) sweepExpiredApprovals(ctx context.Context) {
	active, err := e.store.ListActiveApprovedApprovals(ctx)
	if err != nil {
		return
	}
	now := e.now().UTC()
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
