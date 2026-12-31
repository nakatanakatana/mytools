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
	suspended     []string
	deleted       []string
	shutdownTimes map[string]*time.Time
	prompts       []string
	promptUIDs    []string
	statusBySB    map[string]*ptysupervisor.StatusSnapshot
	pushMsgs      []pushnotify.Notification
}

func newFakeEnv() *fakeSandboxManager {
	return &fakeSandboxManager{
		grants:        map[string]brokerclient.GrantRequest{},
		sandboxes:     map[string]*k8s.SandboxInfo{},
		shutdownTimes: map[string]*time.Time{},
		statusBySB:    map[string]*ptysupervisor.StatusSnapshot{},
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
		return nil, service.ErrSandboxNotFound
	}
	sb.Suspended = false
	sb.Ready = true
	return sb, nil
}

func (f *fakeSandboxManager) Suspend(_ context.Context, _, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	sb, ok := f.sandboxes[name]
	if !ok {
		return service.ErrSandboxNotFound
	}
	sb.Suspended = true
	sb.Ready = false
	f.suspended = append(f.suspended, name)
	// Real Service.Suspend revokes all grants for the sandbox.
	for k := range f.grants {
		if len(k) > len(name)+1 && k[:len(name)+1] == name+"/" {
			delete(f.grants, k)
		}
	}
	return nil
}

func (f *fakeSandboxManager) Delete(_ context.Context, _, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.sandboxes, name)
	f.deleted = append(f.deleted, name)
	return nil
}

func (f *fakeSandboxManager) SetShutdownTime(_ context.Context, _, name string, shutdownTime *time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	sb, ok := f.sandboxes[name]
	if !ok {
		return service.ErrSandboxNotFound
	}
	sb.ShutdownTime = shutdownTime
	f.shutdownTimes[name] = shutdownTime
	return nil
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
	assert.NotContains(t, rec.Body.String(), `"isError":true`)
	assert.Contains(t, rec.Body.String(), `approval_id`)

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
	env.sandboxes["sb-init-tools"] = &k8s.SandboxInfo{Name: "sb-init-tools", UID: "uid-init-tools", Ready: true}
	engine, err := NewEngine(EngineOptions{
		Store:        store,
		Rules:        rules,
		Sandboxes:    env,
		Prompts:      env,
		Owner:        "automation",
		SyncDispatch: true,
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

func TestApprovalSuspendResumeRecreateAndWaitTTLExpiry(t *testing.T) {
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
    sandbox:
      template: pi-ephemeral
      preset: infra-ops
      ttl: 30m
    initial_grants:
      grafana:
        allowed_tools: []
      k8s:
        allowed_tools: ["k8s_get_*", "flux_reconcile"]
      github:
        repositories: ["nakatanakatana/x"]
        permissions:
          contents: read
          pull_requests: read
        allowed_tools: ["get_*"]
    approval_policy:
      allowed_escalation:
        k8s: ["k8s_rollout_restart"]
        github: ["create_pull_request"]
      escalated_permissions:
        github:
          contents: write
          pull_requests: write
      grant_ttl: 10m
`))
	require.NoError(t, err)

	now := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	env := newFakeEnv()
	env.sandboxes["sb-wait-1"] = &k8s.SandboxInfo{Name: "sb-wait-1", UID: "uid-wait-1", Ready: true}
	engine, err := NewEngine(EngineOptions{
		Store:        store,
		Rules:        rules,
		Sandboxes:    env,
		Lookup:       env,
		Prompts:      env,
		SyncDispatch: true,
		Now:          func() time.Time { return now },
	})
	require.NoError(t, err)

	require.NoError(t, store.CreateRun(t.Context(), Run{
		ID:          "run-wait-1",
		Source:      "alertmanager",
		RuleName:    "mimir-alerts",
		DedupeKey:   "alertmanager:wait-1",
		Title:       "AlertA",
		Severity:    "warning",
		Scope:       map[string]string{"namespace": "monitoring"},
		SandboxName: "sb-wait-1",
		SandboxUID:  "uid-wait-1",
		Status:      RunStatusRunning,
	}))

	// RequestApproval extends TTL to 72h default and suspends the sandbox.
	apr, err := engine.RequestApproval(t.Context(), "sb-wait-1", RequestApprovalInput{
		RootCause:       "broken deployment",
		Plan:            "open PR to fix deployment",
		Rollback:        "revert PR",
		RequestedGrants: map[string][]string{"github": {"create_pull_request"}},
	})
	require.NoError(t, err)
	require.True(t, env.sandboxes["sb-wait-1"].Suspended)
	require.NotNil(t, env.shutdownTimes["sb-wait-1"])
	assert.Equal(t, now.Add(72*time.Hour), *env.shutdownTimes["sb-wait-1"])

	// Approve resumes the sandbox, resets TTL, reapplies k8s/grafana initial grants, escalates github, and includes context in resume prompt.
	now = now.Add(5 * time.Hour)
	_, err = engine.Approve(t.Context(), apr.ID, "alice@example.com", nil)
	require.NoError(t, err)
	assert.False(t, env.sandboxes["sb-wait-1"].Suspended)
	assert.Equal(t, now.Add(30*time.Minute), *env.shutdownTimes["sb-wait-1"])
	assert.Contains(t, env.grants["sb-wait-1/k8s"].AllowedTools, "flux_reconcile")
	assert.Contains(t, env.grants["sb-wait-1/github"].AllowedTools, "create_pull_request")
	assert.Equal(t, map[string]string{"contents": "write", "pull_requests": "write"}, env.grants["sb-wait-1/github"].Permissions)
	lastPrompt := env.prompts[len(env.prompts)-1]
	assert.Contains(t, lastPrompt, "broken deployment")
	assert.Contains(t, lastPrompt, "open PR to fix deployment")
	assert.Contains(t, lastPrompt, "revert PR")
	assert.Contains(t, lastPrompt, "sandbox_submit_report")

	// If sandbox disappeared before Approve, Approve recreates it automatically.
	aprGone, err := engine.RequestApproval(t.Context(), "sb-wait-1", RequestApprovalInput{
		RootCause:       "pod crash",
		Plan:            "rollout restart",
		RequestedGrants: map[string][]string{"k8s": {"k8s_rollout_restart"}},
	})
	require.NoError(t, err)
	delete(env.sandboxes, "sb-wait-1")
	_, err = engine.Approve(t.Context(), aprGone.ID, "alice@example.com", nil)
	require.NoError(t, err)
	updatedRun, err := engine.GetRun(t.Context(), "run-wait-1")
	require.NoError(t, err)
	assert.NotEqual(t, "sb-wait-1", updatedRun.SandboxName)
	assert.Contains(t, env.grants[updatedRun.SandboxName+"/k8s"].AllowedTools, "k8s_rollout_restart")

	// Plain Reject (empty feedback) cancels the run and deletes the suspended sandbox.
	aprReject, err := engine.RequestApproval(t.Context(), updatedRun.SandboxName, RequestApprovalInput{
		RootCause:       "false positive",
		Plan:            "restart",
		RequestedGrants: map[string][]string{"k8s": {"k8s_rollout_restart"}},
	})
	require.NoError(t, err)
	recreatedSB := updatedRun.SandboxName
	_, err = engine.Reject(t.Context(), aprReject.ID, "alice@example.com", "")
	require.NoError(t, err)
	cancelledRun, err := engine.GetRun(t.Context(), "run-wait-1")
	require.NoError(t, err)
	assert.Equal(t, RunStatusCancelled, cancelledRun.Status)
	assert.Contains(t, env.deleted, recreatedSB)

	// Sweep expires pending approvals older than 72h and deletes their sandbox.
	env.sandboxes["sb-expire"] = &k8s.SandboxInfo{Name: "sb-expire", UID: "uid-expire", Ready: true}
	require.NoError(t, store.CreateRun(t.Context(), Run{
		ID:          "run-expire",
		Source:      "alertmanager",
		RuleName:    "mimir-alerts",
		DedupeKey:   "alertmanager:expire",
		Title:       "StaleAlert",
		SandboxName: "sb-expire",
		SandboxUID:  "uid-expire",
		Status:      RunStatusRunning,
	}))
	aprExpire, err := engine.RequestApproval(t.Context(), "sb-expire", RequestApprovalInput{
		RootCause:       "stale",
		Plan:            "restart",
		RequestedGrants: map[string][]string{"k8s": {"k8s_rollout_restart"}},
	})
	require.NoError(t, err)
	now = now.Add(73 * time.Hour)
	engine.Sweep(t.Context())
	expiredApr, err := engine.GetApproval(t.Context(), aprExpire.ID)
	require.NoError(t, err)
	assert.Equal(t, ApprovalStatusExpired, expiredApr.Status)
	assert.Contains(t, env.deleted, "sb-expire")
}

type fakeDurableRunner struct {
	mu      sync.Mutex
	started []string
	inputs  []string
	aborted []string
	events  []DurableEvent
}

func (f *fakeDurableRunner) StartRun(_ context.Context, runID, prompt, _, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started = append(f.started, runID+":"+prompt)
	return nil
}

func (f *fakeDurableRunner) SubmitInput(_ context.Context, runID, content, whenBusy, actor string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inputs = append(f.inputs, runID+":"+whenBusy+":"+actor+":"+content)
	return nil
}

func (f *fakeDurableRunner) AbortRun(_ context.Context, runID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.aborted = append(f.aborted, runID)
	return nil
}

func (f *fakeDurableRunner) ListEvents(_ context.Context, _ string, _ int64) ([]DurableEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]DurableEvent(nil), f.events...), nil
}

type fakeBrokerGrants struct {
	mu      sync.Mutex
	grants  map[string]brokerclient.GrantRequest
	deleted []string
}

func (f *fakeBrokerGrants) PutGrant(_ context.Context, sandboxID, provider string, req brokerclient.GrantRequest) (*brokerclient.Grant, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.grants == nil {
		f.grants = map[string]brokerclient.GrantRequest{}
	}
	f.grants[sandboxID+"/"+provider] = req
	return &brokerclient.Grant{SandboxID: sandboxID, Provider: provider, AllowedTools: req.AllowedTools}, nil
}

func (f *fakeBrokerGrants) DeleteGrant(_ context.Context, sandboxID, provider string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.grants, sandboxID+"/"+provider)
	f.deleted = append(f.deleted, sandboxID+"/"+provider)
	return nil
}

func TestDurableRunnerLifecycleSteerAndLazySandbox(t *testing.T) {
	store, err := OpenStore(t.Context(), filepath.Join(t.TempDir(), "automation.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	rules, err := ParseRulesYAML([]byte(`
rules:
  - name: mimir-durable
    enabled: true
    runner: pi-durable
    match:
      source: alertmanager
      event_type: alert.firing
    sandbox:
      template: pi-ephemeral
      ttl: 30m
    initial_grants:
      k8s:
        allowed_tools: ["k8s_get_*", "flux_reconcile"]
    approval_policy:
      allowed_escalation:
        k8s: ["k8s_rollout_restart"]
      grant_ttl: 10m
      wait_ttl: 72h
    prompt_template: "Investigate {{ .title }}"
`))
	require.NoError(t, err)

	env := newFakeEnv()
	durable := &fakeDurableRunner{
		events: []DurableEvent{{ID: 1, Kind: "tool_call", Title: "/mcp/k8s:k8s_get_pods"}},
	}
	broker := &fakeBrokerGrants{}
	engine, err := NewEngine(EngineOptions{
		Store:        store,
		Rules:        rules,
		Sandboxes:    env,
		Broker:       broker,
		Durable:      durable,
		Lookup:       env,
		SyncDispatch: true,
	})
	require.NoError(t, err)
	require.NoError(t, engine.EnsureInitialAlertmanagerHook(t.Context(), "hook-dur", "secret-dur"))

	// Trigger run: starts in pi-durable-runner with ZERO sandbox created.
	amPayload := []byte(`{"status":"firing","groupKey":"dur-1","commonLabels":{"alertname":"PodCrash","namespace":"app","severity":"warning"}}`)
	res, status, err := engine.HandleWebhook(t.Context(), "hook-dur", "Bearer secret-dur", "", amPayload)
	require.NoError(t, err)
	require.Equal(t, http.StatusAccepted, status)
	assert.Empty(t, env.created, "durable run should not eagerly create a sandbox pod")
	require.Len(t, durable.started, 1)
	assert.Contains(t, broker.grants[res.RunID+"/k8s"].AllowedTools, "flux_reconcile")

	// Operator steering forwards to pi-durable-runner.
	require.NoError(t, engine.SteerRun(t.Context(), res.RunID, "alice@example.com", "check logs first", "steer"))
	require.Len(t, durable.inputs, 1)
	assert.Contains(t, durable.inputs[0], ":steer:alice@example.com:check logs first")

	// Approval escalates grant in broker and sends followUp to pi-durable-runner without touching K8s sandboxes.
	apr, err := engine.RequestApproval(t.Context(), res.RunID, RequestApprovalInput{
		RootCause:       "stuck pod",
		Plan:            "restart deployment",
		RequestedGrants: map[string][]string{"k8s": {"k8s_rollout_restart"}},
	})
	require.NoError(t, err)
	_, err = engine.Approve(t.Context(), apr.ID, "alice@example.com", nil)
	require.NoError(t, err)
	assert.Contains(t, broker.grants[res.RunID+"/k8s"].AllowedTools, "k8s_rollout_restart")
	assert.Empty(t, env.created)

	// Lazy sandbox creation happens ONLY when EnsureRunSandbox is called (e.g. bash/file edit).
	sb, err := engine.EnsureRunSandbox(t.Context(), res.RunID)
	require.NoError(t, err)
	assert.NotEmpty(t, sb.Name)
	require.Len(t, env.created, 1)
	assert.Equal(t, "pi-ephemeral", env.created[0].Template)

	// After lazy sandbox creation overwrites run.SandboxName, durable runner
	// can still call SubmitReport (and RequestApproval) using run.ID as callerID.
	reported, err := engine.SubmitReport(t.Context(), res.RunID, SubmitReportInput{
		Summary: "Verified pod recovery after restart.",
		Status:  RunStatusFailed,
	})
	require.NoError(t, err)
	assert.Equal(t, res.RunID, reported.ID)
	assert.Equal(t, RunStatusFailed, reported.Status)
	assert.Equal(t, "Verified pod recovery after restart.", reported.SummaryMD)

	// Sending a follow-up to a failed run resumes it to running and re-applies initial grants.
	delete(broker.grants, res.RunID+"/k8s")
	require.NoError(t, engine.SteerRun(t.Context(), res.RunID, "alice@example.com", "retry now", "followUp"))
	resumed, err := engine.GetRun(t.Context(), res.RunID)
	require.NoError(t, err)
	assert.Equal(t, RunStatusRunning, resumed.Status)
	assert.Contains(t, broker.grants, res.RunID+"/k8s")

	// Events list delegates to pi-durable-runner.
	events, err := engine.ListRunEvents(t.Context(), res.RunID, 0)
	require.NoError(t, err)
	require.Len(t, events, 1)
}

func TestStartManualDurableRunAndApprovalEscalation(t *testing.T) {
	store, err := OpenStore(t.Context(), filepath.Join(t.TempDir(), "automation.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	durable := &fakeDurableRunner{}
	broker := &fakeBrokerGrants{}
	engine, err := NewEngine(EngineOptions{
		Store: store,
		Rules: []TriggerRule{{
			Name: "renovate-review",
			InitialGrants: map[string]GrantPolicy{
				"github": {Repositories: []string{"nakatanakatana/x", "nakatanakatana/mytools"}},
			},
		}},
		Broker:  broker,
		Durable: durable,
	})
	require.NoError(t, err)

	run, err := engine.StartManualDurableRun(t.Context(), ManualDurableRunRequest{
		Actor:  "alice@example.com",
		Prompt: "Check why pods in monitoring are restarting\nInclude recent events.",
		Preset: "all-readonly",
	})
	require.NoError(t, err)
	assert.Equal(t, "manual", run.Source)
	assert.Equal(t, ManualChatRuleName, run.RuleName)
	assert.Equal(t, "Check why pods in monitoring are restarting", run.Title)
	assert.Equal(t, RunStatusRunning, run.Status)
	require.Len(t, durable.started, 1)
	assert.Contains(t, broker.grants, run.ID+"/k8s")
	assert.Contains(t, broker.grants, run.ID+"/grafana")
	assert.Contains(t, broker.grants, run.ID+"/github")
	assert.ElementsMatch(t, []string{"nakatanakatana/x", "nakatanakatana/mytools"}, broker.grants[run.ID+"/github"].Repositories)

	// Mode B approval works out of the box on manual-chat sessions.
	apr, err := engine.RequestApproval(t.Context(), run.ID, RequestApprovalInput{
		RootCause:       "Stuck rollout",
		Plan:            "Restart deployment",
		RequestedGrants: map[string][]string{"k8s": {"k8s_rollout_restart"}},
	})
	require.NoError(t, err)
	pending, err := engine.ListPendingApprovals(t.Context())
	require.NoError(t, err)
	require.Len(t, pending, 1)
	assert.Equal(t, apr.ID, pending[0].ID)

	// Preset "none" grants no external MCP providers.
	chatOnly, err := engine.StartManualDurableRun(t.Context(), ManualDurableRunRequest{
		Actor:  "alice@example.com",
		Title:  "Quick Question",
		Prompt: "Explain Raft consensus.",
		Preset: "none",
	})
	require.NoError(t, err)
	assert.Equal(t, "Quick Question", chatOnly.Title)
	assert.NotContains(t, broker.grants, chatOnly.ID+"/k8s")
	assert.NotContains(t, broker.grants, chatOnly.ID+"/github")

	// Preset "dev-superpowers" grants read-only github + k8s and enables Mode B write escalation.
	spRun, err := engine.StartManualDurableRun(t.Context(), ManualDurableRunRequest{
		Actor:  "alice@example.com",
		Title:  "Add feature X",
		Prompt: "Design and implement feature X.",
		Preset: "dev-superpowers",
	})
	require.NoError(t, err)
	assert.Equal(t, "dev-superpowers", spRun.Scope["preset"])
	assert.Contains(t, broker.grants, spRun.ID+"/github")
	assert.Contains(t, broker.grants, spRun.ID+"/k8s")
	assert.NotContains(t, broker.grants, spRun.ID+"/grafana")
}

func TestSweepPrunesExpiredTerminalRuns(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	store, err := OpenStore(t.Context(), filepath.Join(t.TempDir(), "automation.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	// Seed runs at T-31d and T-5d.
	store.now = func() time.Time { return now.Add(-31 * 24 * time.Hour) }
	require.NoError(t, store.CreateRun(t.Context(), Run{
		ID: "run-old-done", Source: "manual", RuleName: ManualChatRuleName, DedupeKey: "k1",
		Title: "Old completed", Status: RunStatusCompleted,
	}))
	require.NoError(t, store.CreateApproval(t.Context(), Approval{
		ID: "apr-old-done", RunID: "run-old-done", Status: ApprovalStatusApproved,
		RootCauseMD: "rc", PlanMD: "plan",
	}))
	require.NoError(t, store.CreateRun(t.Context(), Run{
		ID: "run-old-active", Source: "manual", RuleName: ManualChatRuleName, DedupeKey: "k2",
		Title: "Old still running", Status: RunStatusRunning,
	}))

	store.now = func() time.Time { return now.Add(-5 * 24 * time.Hour) }
	require.NoError(t, store.CreateRun(t.Context(), Run{
		ID: "run-recent-done", Source: "manual", RuleName: ManualChatRuleName, DedupeKey: "k3",
		Title: "Recent completed", Status: RunStatusCompleted,
	}))

	engine, err := NewEngine(EngineOptions{
		Store: store,
		Now:   func() time.Time { return now },
	})
	require.NoError(t, err)

	engine.Sweep(t.Context())

	// Terminal run older than 30d (and its cascaded approval) is deleted.
	_, err = store.GetRun(t.Context(), "run-old-done")
	assert.ErrorIs(t, err, ErrNotFound)
	_, err = store.GetApproval(t.Context(), "apr-old-done")
	assert.ErrorIs(t, err, ErrNotFound)

	// Active run older than 30d and recent completed run are preserved.
	_, err = store.GetRun(t.Context(), "run-old-active")
	assert.NoError(t, err)
	_, err = store.GetRun(t.Context(), "run-recent-done")
	assert.NoError(t, err)
}

func TestDevSuperpowersApprovalUsesPresetGrantTTLAndWaitingInputLifecycle(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	store, err := OpenStore(t.Context(), filepath.Join(t.TempDir(), "automation.db"))
	require.NoError(t, err)
	defer func() { _ = store.Close() }()

	fake := &fakeSandboxManager{}
	durable := &fakeDurableRunner{}
	broker := &fakeBrokerGrants{grants: map[string]brokerclient.GrantRequest{}}

	engine, err := NewEngine(EngineOptions{
		Store:   store,
		Broker:  broker,
		Durable: durable,
		Push:    fake,
		Now:     func() time.Time { return now },
	})
	require.NoError(t, err)

	run, err := engine.StartManualDurableRun(t.Context(), ManualDurableRunRequest{
		Actor:  "alice@example.com",
		Title:  "Superpowers Feature",
		Prompt: "Design and implement feature Y.",
		Preset: "dev-superpowers",
	})
	require.NoError(t, err)
	assert.Equal(t, RunStatusRunning, run.Status)

	// Turn settles after presenting spec -> transitions to waiting_input and notifies operator.
	settled, err := engine.HandleTurnSettled(t.Context(), run.ID, "answered", "Here is the proposed spec. Please review.")
	require.NoError(t, err)
	assert.Equal(t, RunStatusWaitingInput, settled.Status)
	require.Len(t, fake.pushMsgs, 1)
	assert.Contains(t, fake.pushMsgs[0].Title, "[Input Needed]")
	assert.Equal(t, RunStatusWaitingInput, fake.pushMsgs[0].State)

	// Operator replies via SteerRun -> transitions back to running.
	require.NoError(t, engine.SteerRun(t.Context(), run.ID, "alice@example.com", "Looks good, proceed.", "followUp"))
	resumed, err := store.GetRun(t.Context(), run.ID)
	require.NoError(t, err)
	assert.Equal(t, RunStatusRunning, resumed.Status)

	// Mode B approval for dev-superpowers must honor the preset's 30m grant TTL (not 10m default).
	apr, err := engine.RequestApproval(t.Context(), run.ID, RequestApprovalInput{
		RootCause:       "Ready to push tested changes",
		Plan:            "Create branch, push files, open PR",
		RequestedGrants: map[string][]string{"github": {"create_branch", "push_files", "create_pull_request", "update_pull_request"}},
	})
	require.NoError(t, err)

	// A turn_settled callback arriving while waiting_approval must NOT overwrite waiting_approval.
	stillWaiting, err := engine.HandleTurnSettled(t.Context(), run.ID, "answered", "Waiting for approval")
	require.NoError(t, err)
	assert.Equal(t, RunStatusWaitingApproval, stillWaiting.Status)

	approved, err := engine.Approve(t.Context(), apr.ID, "alice@example.com", nil)
	require.NoError(t, err)
	require.NotNil(t, approved.GrantExpiresAt)
	assert.Equal(t, now.Add(30*time.Minute), *approved.GrantExpiresAt)
	assert.Equal(t, int64((30 * time.Minute).Seconds()), broker.grants[run.ID+"/github"].TTLSeconds)
}
