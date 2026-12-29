package automation

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/nakatanakatana/mytools/internal/ptysupervisor"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/brokerclient"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/k8s"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/pushnotify"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeSandboxManager struct {
	mu            sync.Mutex
	created       []service.CreateRequest
	grants        map[string]brokerclient.GrantRequest
	deletedGrants []string
	syncedMCP     []string
	sandboxes     map[string]*k8s.SandboxInfo
	claims        []k8s.ClaimInfo
	prompts       []string
	promptUIDs    []string
	statusBySB    map[string]*ptysupervisor.StatusSnapshot
	pushMsgs      []pushnotify.Notification
}

func newFakeEnv() *fakeSandboxManager {
	return &fakeSandboxManager{
		grants:     map[string]brokerclient.GrantRequest{},
		sandboxes:  map[string]*k8s.SandboxInfo{},
		statusBySB: map[string]*ptysupervisor.StatusSnapshot{},
	}
}

func (f *fakeSandboxManager) Create(_ context.Context, req service.CreateRequest) (*service.CreateResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.created = append(f.created, req)
	f.sandboxes[req.Name] = &k8s.SandboxInfo{
		Name:  req.Name,
		UID:   "uid-" + req.Name,
		Owner: req.Owner,
		Ready: true,
	}
	return &service.CreateResult{Name: req.Name, Kind: "SandboxClaim", Template: req.Template}, nil
}

func (f *fakeSandboxManager) EnsureRunningAndReady(_ context.Context, _, name string) (*k8s.SandboxInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sb, ok := f.sandboxes[name]
	if !ok {
		return nil, ErrNotFound
	}
	return sb, nil
}

func (f *fakeSandboxManager) PutGrant(_ context.Context, _, sandboxName, provider string, req brokerclient.GrantRequest) (*brokerclient.Grant, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.grants[sandboxName+"/"+provider] = req
	return &brokerclient.Grant{SandboxID: sandboxName, Provider: provider, AllowedTools: req.AllowedTools}, nil
}

func (f *fakeSandboxManager) DeleteGrant(_ context.Context, _, sandboxName, provider string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.grants, sandboxName+"/"+provider)
	f.deletedGrants = append(f.deletedGrants, sandboxName+"/"+provider)
	return nil
}

func (f *fakeSandboxManager) SyncSandboxMCP(_ context.Context, sandboxName string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.syncedMCP = append(f.syncedMCP, sandboxName)
}

func (f *fakeSandboxManager) GetSandbox(_ context.Context, name string) (*k8s.SandboxInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sb, ok := f.sandboxes[name]
	if !ok {
		return nil, ErrNotFound
	}
	return sb, nil
}

func (f *fakeSandboxManager) ListClaims(_ context.Context) ([]k8s.ClaimInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.claims, nil
}

func (f *fakeSandboxManager) SendPrompt(_ context.Context, _, sandboxUID, prompt string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prompts = append(f.prompts, prompt)
	f.promptUIDs = append(f.promptUIDs, sandboxUID)
	return nil
}

func (f *fakeSandboxManager) GetStatus(_ context.Context, sandboxName, _ string) (*ptysupervisor.StatusSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.statusBySB[sandboxName], nil
}

func (f *fakeSandboxManager) NotifyAll(_ context.Context, msg pushnotify.Notification) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pushMsgs = append(f.pushMsgs, msg)
	return nil
}

const sampleRulesYAML = `
rules:
  - name: mimir-alerts
    enabled: true
    match:
      source: alertmanager
      event_type: alert.firing
    close_on:
      event_type: alert.resolved
    dedupe:
      window: 30m
      coalesce_window: 30s
      max_concurrent: 2
    sandbox:
      template: pi-ephemeral
      preset: infra-ops
      skills:
        - k8s-debug
      ttl: 30m
    initial_grants:
      grafana:
        allowed_tools: ["*"]
      k8s:
        allowed_tools:
          - "k8s_get_*"
          - "k8s_logs"
    approval_policy:
      allowed_escalation:
        k8s:
          - "k8s_rollout_restart"
          - "ceph_ops_*"
        github:
          - "create_pull_request"
      grant_ttl: 10m
    prompt_template: |
      Alert: {{ .title }} ({{ .severity }}) scope={{ .scope }} key={{ .dedupe_key }}
`

func TestAlertmanagerNormalizationAndRuleExecution(t *testing.T) {
	rules, err := ParseRulesYAML([]byte(sampleRulesYAML))
	require.NoError(t, err)
	require.Len(t, rules, 1)

	store, err := OpenStore(t.Context(), filepath.Join(t.TempDir(), "automation.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	now := time.Unix(1760000000, 0).UTC()
	env := newFakeEnv()
	engine, err := NewEngine(EngineOptions{
		Store:        store,
		Rules:        rules,
		Sandboxes:    env,
		Lookup:       env,
		Prompts:      env,
		Push:         env,
		ReadyTimeout: 2 * time.Second,
		PollInterval: 10 * time.Millisecond,
		SyncDispatch: true,
		Now:          func() time.Time { return now },
	})
	require.NoError(t, err)

	require.NoError(t, engine.EnsureInitialAlertmanagerHook(t.Context(), "am-hook-1", "secret-token-123"))

	// Unknown hook -> 404
	_, code, _ := engine.HandleWebhook(t.Context(), "unknown-hook", "Bearer secret-token-123", "", []byte(`{}`))
	assert.Equal(t, http.StatusNotFound, code)

	// Invalid auth -> 401
	_, code, _ = engine.HandleWebhook(t.Context(), "am-hook-1", "Bearer wrong", "", []byte(`{}`))
	assert.Equal(t, http.StatusUnauthorized, code)

	firingPayload := []byte(`{
		"version": "4",
		"groupKey": "{}:{alertname=\"CephOSDDown\", namespace=\"rook-ceph\"}",
		"status": "firing",
		"commonLabels": {"alertname": "CephOSDDown", "namespace": "rook-ceph", "severity": "critical"},
		"alerts": [{"status": "firing", "labels": {"alertname": "CephOSDDown", "namespace": "rook-ceph", "severity": "critical"}}]
	}`)

	// First firing -> accepted, sandbox created, grants applied, prompt sent, web push sent
	res, code, err := engine.HandleWebhook(t.Context(), "am-hook-1", "Bearer secret-token-123", "", firingPayload)
	require.NoError(t, err)
	assert.Equal(t, http.StatusAccepted, code)
	assert.Equal(t, "accepted", res.Status)
	assert.NotEmpty(t, res.RunID)

	require.Len(t, env.created, 1)
	assert.Equal(t, "pi-ephemeral", env.created[0].Template)
	assert.Equal(t, "infra-ops", env.created[0].PiPreset)
	assert.Equal(t, []string{"k8s-debug"}, env.created[0].PiSkills)
	require.Len(t, env.prompts, 1)
	assert.Contains(t, env.prompts[0], "CephOSDDown (rook-ceph)")
	assert.Contains(t, env.prompts[0], "critical")
	require.Len(t, env.pushMsgs, 1)
	assert.Equal(t, "/runs/"+res.RunID, env.pushMsgs[0].URL)

	// Duplicate firing while active -> deduplicated
	dupRes, code, err := engine.HandleWebhook(t.Context(), "am-hook-1", "Bearer secret-token-123", "", firingPayload)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "deduplicated", dupRes.Status)
	assert.Equal(t, res.RunID, dupRes.RunID)

	// Resolved event closes active run
	resolvedPayload := []byte(`{
		"version": "4",
		"groupKey": "{}:{alertname=\"CephOSDDown\", namespace=\"rook-ceph\"}",
		"status": "resolved",
		"commonLabels": {"alertname": "CephOSDDown", "namespace": "rook-ceph", "severity": "critical"}
	}`)
	resClosed, code, err := engine.HandleWebhook(t.Context(), "am-hook-1", "Bearer secret-token-123", "", resolvedPayload)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "resolved", resClosed.Status)
	assert.Equal(t, int64(1), resClosed.Resolved)

	storedRun, err := engine.GetRun(t.Context(), res.RunID)
	require.NoError(t, err)
	assert.Equal(t, RunStatusResolved, storedRun.Status)

	// Re-firing within cooldown window (30m) is suppressed
	coolRes, code, err := engine.HandleWebhook(t.Context(), "am-hook-1", "Bearer secret-token-123", "", firingPayload)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "cooldown", coolRes.Status)
}

func TestSandboxTargetedHookIsolationAndHMAC(t *testing.T) {
	store, err := OpenStore(t.Context(), filepath.Join(t.TempDir(), "automation.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	env := newFakeEnv()
	env.sandboxes["sb-1"] = &k8s.SandboxInfo{Name: "sb-1", UID: "uid-original", Ready: true}

	engine, err := NewEngine(EngineOptions{
		Store:     store,
		Sandboxes: env,
		Lookup:    env,
		Prompts:   env,
	})
	require.NoError(t, err)

	created, err := engine.CreateHook(t.Context(), CreateHookRequest{
		TargetType:    TargetTypeSandbox,
		TargetName:    "sb-1",
		AllowedSource: "ci",
		AuthType:      AuthTypeHMACSHA256,
	})
	require.NoError(t, err)

	payload := []byte(`{"source":"ci","event_type":"build.failed","title":"CI failed"}`)
	mac := hmac.New(sha256.New, []byte(created.Secret))
	mac.Write(payload)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	res, code, err := engine.HandleWebhook(t.Context(), created.Hook.ID, "", sig, payload)
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "delivered", res.Status)
	require.Len(t, env.promptUIDs, 1)
	assert.Equal(t, "uid-original", env.promptUIDs[0])

	// If a new sandbox is created with the same name but different UID, hook is auto-deleted and returns 404.
	env.sandboxes["sb-1"] = &k8s.SandboxInfo{Name: "sb-1", UID: "uid-recreated", Ready: true}
	_, code, _ = engine.HandleWebhook(t.Context(), created.Hook.ID, "", sig, payload)
	assert.Equal(t, http.StatusNotFound, code)

	// Confirm hook was deleted from SQLite.
	_, err = store.GetHook(t.Context(), created.Hook.ID)
	assert.ErrorIs(t, err, ErrNotFound)
}

func TestModeBApprovalMCPApproveAutoRevokeAndReject(t *testing.T) {
	rules, err := ParseRulesYAML([]byte(sampleRulesYAML))
	require.NoError(t, err)

	store, err := OpenStore(t.Context(), filepath.Join(t.TempDir(), "automation.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	now := time.Unix(1760000000, 0).UTC()
	env := newFakeEnv()
	engine, err := NewEngine(EngineOptions{
		Store:        store,
		Rules:        rules,
		Sandboxes:    env,
		Lookup:       env,
		Prompts:      env,
		Push:         env,
		ReadyTimeout: 2 * time.Second,
		PollInterval: 10 * time.Millisecond,
		SyncDispatch: true,
		Now:          func() time.Time { return now },
	})
	require.NoError(t, err)
	require.NoError(t, engine.EnsureInitialAlertmanagerHook(t.Context(), "am-hook", "tok"))

	firingPayload := []byte(`{"status":"firing","groupKey":"ceph-mgr","commonLabels":{"alertname":"CephMgrDown","namespace":"rook-ceph","severity":"critical"}}`)
	res, code, err := engine.HandleWebhook(t.Context(), "am-hook", "Bearer tok", "", firingPayload)
	require.NoError(t, err)
	require.Equal(t, http.StatusAccepted, code)

	run, err := engine.GetRun(t.Context(), res.RunID)
	require.NoError(t, err)
	require.NotEmpty(t, run.SandboxName)

	// Missing X-Sandbox-ID -> 401.
	rec := httptest.NewRecorder()
	engine.ServeMCPApproval(rec, httptest.NewRequest(http.MethodPost, "/mcp/approval", bytes.NewReader([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))))
	assert.Equal(t, http.StatusUnauthorized, rec.Code)

	// tools/call sandbox_request_approval via POST /mcp/approval.
	callBody, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "sandbox_request_approval",
			"arguments": map[string]any{
				"root_cause": "rook-ceph-mgr-a is wedged",
				"plan":       "Restart rook-ceph-mgr-a via ceph_ops_restart_mgr",
				"rollback":   "No rollback needed; Deployment recreates pod",
				"requested_grants": map[string][]string{
					"k8s":    {"ceph_ops_restart_mgr"},
					"github": {"create_pull_request"},
				},
			},
		},
	})
	mcpReq := httptest.NewRequest(http.MethodPost, "/mcp/approval", bytes.NewReader(callBody))
	mcpReq.Header.Set("X-Sandbox-ID", run.SandboxName)
	rec = httptest.NewRecorder()
	engine.ServeMCPApproval(rec, mcpReq)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"isError":false`)

	run, err = engine.GetRun(t.Context(), res.RunID)
	require.NoError(t, err)
	assert.Equal(t, RunStatusWaitingApproval, run.Status)

	approvals, err := engine.ListApprovalsByRun(t.Context(), run.ID)
	require.NoError(t, err)
	require.Len(t, approvals, 1)
	apr := approvals[0]
	assert.Equal(t, ApprovalStatusPending, apr.Status)

	// Escalation outside allowed_escalation is rejected.
	_, err = engine.Approve(t.Context(), apr.ID, "alice@example.com", map[string][]string{"k8s": {"k8s_delete_cluster"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not permitted")

	// Valid Mode B approval escalates k8s grant with namespace scope + TTL and github grant.
	approved, err := engine.Approve(t.Context(), apr.ID, "alice@example.com", map[string][]string{
		"k8s":    {"ceph_ops_restart_mgr"},
		"github": {"create_pull_request"},
	})
	require.NoError(t, err)
	assert.Equal(t, ApprovalStatusApproved, approved.Status)
	assert.Equal(t, "alice@example.com", approved.ApprovedBy)
	require.NotNil(t, approved.GrantExpiresAt)

	k8sGrant := env.grants[run.SandboxName+"/k8s"]
	assert.Contains(t, k8sGrant.AllowedTools, "k8s_get_*")
	assert.Contains(t, k8sGrant.AllowedTools, "ceph_ops_restart_mgr")
	assert.Equal(t, []string{"rook-ceph"}, k8sGrant.AllowedNamespaces)
	assert.Equal(t, int64(600), k8sGrant.TTLSeconds)

	// When sandbox transitions to done, Sweep immediately revokes escalated grants (restoring k8s initial grant, deleting github grant).
	env.statusBySB[run.SandboxName] = &ptysupervisor.StatusSnapshot{
		State:     ptysupervisor.StateDone,
		Msg:       "MGR restarted and Ceph HEALTH_OK",
		UpdatedAt: now.Add(time.Minute),
	}
	engine.Sweep(t.Context())

	restoredK8s := env.grants[run.SandboxName+"/k8s"]
	assert.NotContains(t, restoredK8s.AllowedTools, "ceph_ops_restart_mgr")
	assert.Contains(t, restoredK8s.AllowedTools, "k8s_get_*")
	assert.Contains(t, env.deletedGrants, run.SandboxName+"/github")

	finishedRun, err := engine.GetRun(t.Context(), run.ID)
	require.NoError(t, err)
	assert.Equal(t, RunStatusCompleted, finishedRun.Status)

	// Reject flow sends feedback prompt.
	apr2, err := engine.RequestApproval(t.Context(), run.SandboxName, RequestApprovalInput{
		RootCause:       "high load",
		Plan:            "cordon node",
		RequestedGrants: map[string][]string{"k8s": {"k8s_rollout_restart"}},
	})
	require.NoError(t, err)
	rejected, err := engine.Reject(t.Context(), apr2.ID, "alice@example.com", "Wait for maintenance window")
	require.NoError(t, err)
	assert.Equal(t, ApprovalStatusRejected, rejected.Status)
	assert.Equal(t, "Wait for maintenance window", rejected.Feedback)
	assert.Contains(t, env.prompts[len(env.prompts)-1], "Wait for maintenance window")
}

func TestApprovalEscalatedPermissionsAndRestore(t *testing.T) {
	rules, err := ParseRulesYAML([]byte(`
rules:
  - name: repo-triage
    match:
      source: alertmanager
      event_type: alert.firing
    sandbox:
      template: pi-ephemeral
      ttl: 30m
    initial_grants:
      github:
        repositories: ["nakatanakatana/x", "nakatanakatana/mytools"]
        permissions:
          contents: read
          pull_requests: read
        allowed_tools: ["get_*", "list_*"]
    approval_policy:
      allowed_escalation:
        github: ["create_pull_request", "push_files"]
      escalated_permissions:
        github:
          contents: write
          pull_requests: write
      grant_ttl: 10m
`))
	require.NoError(t, err)

	store, err := OpenStore(t.Context(), filepath.Join(t.TempDir(), "automation.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	now := time.Date(2026, 12, 27, 23, 20, 0, 0, time.UTC)
	env := newFakeEnv()
	engine, err := NewEngine(EngineOptions{
		Store:        store,
		Rules:        rules,
		Sandboxes:    env,
		Lookup:       env,
		Prompts:      env,
		Push:         env,
		ReadyTimeout: 2 * time.Second,
		PollInterval: 10 * time.Millisecond,
		SyncDispatch: true,
		Now:          func() time.Time { return now },
	})
	require.NoError(t, err)
	require.NoError(t, engine.EnsureInitialAlertmanagerHook(t.Context(), "hook-perm", "secret-perm"))

	amPayload := []byte(`{
		"status": "firing",
		"groupKey": "perm-test",
		"commonLabels": {"alertname": "FluxKustomizationNotReady", "namespace": "flux-system", "severity": "warning"}
	}`)
	res, status, err := engine.HandleWebhook(t.Context(), "hook-perm", "Bearer secret-perm", "", amPayload)
	require.NoError(t, err)
	require.Equal(t, http.StatusAccepted, status)

	run, err := engine.GetRun(t.Context(), res.RunID)
	require.NoError(t, err)

	// Initial grant must be read-only for both repositories.
	initGH := env.grants[run.SandboxName+"/github"]
	assert.Equal(t, []string{"nakatanakatana/x", "nakatanakatana/mytools"}, initGH.Repositories)
	assert.Equal(t, map[string]string{"contents": "read", "pull_requests": "read"}, initGH.Permissions)

	apr, err := engine.RequestApproval(t.Context(), run.SandboxName, RequestApprovalInput{
		RootCause:       "broken manifest in x",
		Plan:            "open PR to fix manifest",
		RequestedGrants: map[string][]string{"github": {"create_pull_request", "push_files"}},
	})
	require.NoError(t, err)

	_, err = engine.Approve(t.Context(), apr.ID, "alice@example.com", nil)
	require.NoError(t, err)

	// Escalated grant must temporarily upgrade permissions to write while keeping repo scope.
	escGH := env.grants[run.SandboxName+"/github"]
	assert.Equal(t, []string{"nakatanakatana/x", "nakatanakatana/mytools"}, escGH.Repositories)
	assert.Equal(t, map[string]string{"contents": "write", "pull_requests": "write"}, escGH.Permissions)
	assert.Contains(t, escGH.AllowedTools, "create_pull_request")
	assert.Equal(t, int64(600), escGH.TTLSeconds)

	// On completion, Sweep must downgrade GitHub grant back to read-only.
	env.statusBySB[run.SandboxName] = &ptysupervisor.StatusSnapshot{
		State:     ptysupervisor.StateDone,
		Msg:       "PR opened",
		UpdatedAt: now.Add(time.Minute),
	}
	engine.Sweep(t.Context())

	restoredGH := env.grants[run.SandboxName+"/github"]
	assert.Equal(t, map[string]string{"contents": "read", "pull_requests": "read"}, restoredGH.Permissions)
	assert.NotContains(t, restoredGH.AllowedTools, "create_pull_request")
}

func TestApprovalPermitsInitialGrantToolsWithoutUnnecessaryEscalation(t *testing.T) {
	store, err := OpenStore(t.Context(), filepath.Join(t.TempDir(), "automation.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	rules, err := ParseRulesYAML([]byte(`
rules:
  - name: mimir-alerts
    enabled: true
    match:
      source: alertmanager
      event_type: alert.firing
    initial_grants:
      k8s:
        allowed_tools: ["k8s_get_*", "flux_reconcile"]
      github:
        repositories: ["nakatanakatana/x"]
        permissions:
          contents: read
          pull_requests: read
        allowed_tools: ["get_*", "list_*"]
    approval_policy:
      allowed_escalation:
        k8s: ["k8s_rollout_restart"]
        github: ["create_pull_request", "push_files"]
      escalated_permissions:
        github:
          contents: write
          pull_requests: write
      grant_ttl: 10m
`))
	require.NoError(t, err)

	env := newFakeEnv()
	engine, err := NewEngine(EngineOptions{
		Store:     store,
		Rules:     rules,
		Sandboxes: env,
		Prompts:   env,
		Owner:     "automation",
	})
	require.NoError(t, err)

	require.NoError(t, store.CreateRun(t.Context(), Run{
		ID:          "run-init-tools",
		Source:      "alertmanager",
		RuleName:    "mimir-alerts",
		DedupeKey:   "alertmanager:init-tools",
		Title:       "TestAlert",
		SandboxName: "sb-init-tools",
		SandboxUID:  "uid-init-tools",
		Status:      RunStatusRunning,
	}))

	// 1. Genuinely disallowed tool is rejected immediately at RequestApproval time.
	_, err = engine.RequestApproval(t.Context(), "sb-init-tools", RequestApprovalInput{
		RootCause:       "test",
		Plan:            "test",
		RequestedGrants: map[string][]string{"github": {"delete_repository"}},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not permitted by approval_policy.allowed_escalation")

	// 2. Request containing ONLY initial_grants tools succeeds without escalating github permissions to write.
	aprInitOnly, err := engine.RequestApproval(t.Context(), "sb-init-tools", RequestApprovalInput{
		RootCause:       "check manifest",
		Plan:            "read file and reconcile",
		RequestedGrants: map[string][]string{"k8s": {"flux_reconcile"}, "github": {"get_file_contents"}},
	})
	require.NoError(t, err)
	_, err = engine.Approve(t.Context(), aprInitOnly.ID, "alice@example.com", nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"contents": "read", "pull_requests": "read"}, env.grants["sb-init-tools/github"].Permissions)

	// 3. Request mixing initial_grants tools and escalated tools succeeds and escalates github permissions to write.
	aprMixed, err := engine.RequestApproval(t.Context(), "sb-init-tools", RequestApprovalInput{
		RootCause:       "fix manifest",
		Plan:            "read file, open PR, and reconcile",
		RequestedGrants: map[string][]string{"k8s": {"flux_reconcile", "k8s_rollout_restart"}, "github": {"get_file_contents", "create_pull_request"}},
	})
	require.NoError(t, err)
	_, err = engine.Approve(t.Context(), aprMixed.ID, "alice@example.com", nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"contents": "write", "pull_requests": "write"}, env.grants["sb-init-tools/github"].Permissions)
	assert.Contains(t, env.grants["sb-init-tools/k8s"].AllowedTools, "k8s_rollout_restart")
	assert.Contains(t, env.grants["sb-init-tools/k8s"].AllowedTools, "flux_reconcile")
}
