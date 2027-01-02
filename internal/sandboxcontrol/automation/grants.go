package automation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/brokerclient"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/config"
)

// buildGrantRequest constructs a credential-broker GrantRequest from a rule's
// GrantPolicy, optional escalated tools/permissions, Run namespace scope, and TTL.
func buildGrantRequest(
	owner string,
	policy GrantPolicy,
	run Run,
	providerName string,
	escalatedTools []string,
	escalatedPerms map[string]string,
	allowedEscalation []string,
	ttl time.Duration,
) brokerclient.GrantRequest {
	tools := policy.AllowedTools
	if len(escalatedTools) > 0 {
		tools = mergeUnique(policy.AllowedTools, escalatedTools)
	}
	var allowedNS []string
	if providerName == "k8s" {
		allowedNS = mergeUnique(policy.AllowedNamespaces, nil)
		if ns := strings.TrimSpace(run.Scope["namespace"]); ns != "" && config.IsValidDNS1123Label(ns) {
			if len(allowedNS) == 0 {
				allowedNS = []string{ns}
			}
		}
	}
	perms := policy.Permissions
	if len(escalatedTools) > 0 && hasEscalatedTool(escalatedTools, allowedEscalation) {
		perms = mergePermissions(policy.Permissions, escalatedPerms)
	}
	req := brokerclient.GrantRequest{
		Owner:             owner,
		Profile:           policy.Profile,
		Repositories:      policy.Repositories,
		Permissions:       perms,
		AllowedTools:      tools,
		AllowedNamespaces: allowedNS,
	}
	if ttl > 0 {
		req.TTLSeconds = int64(ttl.Seconds())
	}
	return req
}

func (e *Engine) applyInitialGrants(
	ctx context.Context,
	durable bool,
	targetID string,
	run Run,
	rule TriggerRule,
	skipProviders map[string][]string,
	ttl time.Duration,
) {
	for providerName, policy := range rule.InitialGrants {
		if _, skipped := skipProviders[providerName]; skipped {
			continue
		}
		grantReq := buildGrantRequest(e.owner, policy, run, providerName, nil, nil, nil, ttl)
		if err := e.putGrant(ctx, durable, targetID, providerName, grantReq); err != nil {
			e.logger.Warn("initial grant failed", "run_id", run.ID, "sandbox", targetID, "provider", providerName, "error", err)
		}
	}
}

func (e *Engine) applyEscalatedGrants(
	ctx context.Context,
	durable bool,
	targetID string,
	run Run,
	rule TriggerRule,
	grantsToApply map[string][]string,
	ttl time.Duration,
) error {
	for providerName, escalatedTools := range grantsToApply {
		policy := rule.InitialGrants[providerName]
		grantReq := buildGrantRequest(
			e.owner,
			policy,
			run,
			providerName,
			escalatedTools,
			rule.ApprovalPolicy.EscalatedPermissions[providerName],
			rule.ApprovalPolicy.AllowedEscalation[providerName],
			ttl,
		)
		if err := e.putGrant(ctx, durable, targetID, providerName, grantReq); err != nil {
			return fmt.Errorf("escalate %s grant for %s: %w", providerName, targetID, err)
		}
	}
	return nil
}

// RevokeEscalatedGrants restores initial_grants (or revokes grants not in initial_grants)
// for every provider escalated by approval.
func (e *Engine) RevokeEscalatedGrants(ctx context.Context, run Run, approval Approval) {
	rule, hasRule := e.ruleForRun(run)
	isDurable := hasRule && e.isDurableRule(rule)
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
				grantReq := buildGrantRequest(e.owner, initPolicy, run, providerName, nil, nil, nil, rule.Sandbox.TTL.Duration())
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
		out[k] = v
	}
	for k, v := range escalated {
		out[k] = v
	}
	return out
}

func mergeUnique(a, b []string) []string {
	seen := make(map[string]struct{}, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, list := range [][]string{a, b} {
		for _, s := range list {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			if _, ok := seen[s]; ok {
				continue
			}
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	return out
}
