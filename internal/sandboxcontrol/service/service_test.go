package service

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/brokerclient"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/config"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/k8s"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/owner"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

type fakeClient struct {
	mu          sync.Mutex
	warmPools   []k8s.WarmPoolInfo
	templates   []k8s.TemplateInfo
	claims      map[string]k8s.ClaimInfo
	sandboxes   map[string]k8s.SandboxInfo
	checkpoints map[string]k8s.CheckpointInfo
	execCalled  *k8s.ExecOptions
	readyOnPoll int
	pollCount   int
}

func newFakeClient() *fakeClient {
	return &fakeClient{
		claims:      map[string]k8s.ClaimInfo{},
		sandboxes:   map[string]k8s.SandboxInfo{},
		checkpoints: map[string]k8s.CheckpointInfo{},
	}
}

func (f *fakeClient) Namespace() string          { return "sandbox" }
func (f *fakeClient) Ping(context.Context) error { return nil }
func (f *fakeClient) ListWarmPools(context.Context) ([]k8s.WarmPoolInfo, error) {
	return f.warmPools, nil
}
func (f *fakeClient) ListTemplates(context.Context) ([]k8s.TemplateInfo, error) {
	return f.templates, nil
}
func (f *fakeClient) GetTemplate(_ context.Context, name string) (*k8s.TemplateInfo, error) {
	for _, t := range f.templates {
		if t.Name == name {
			return &t, nil
		}
	}
	return nil, apierrors.NewNotFound(schema.GroupResource{Resource: "sandboxtemplates"}, name)
}
func (f *fakeClient) ListClaims(context.Context) ([]k8s.ClaimInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]k8s.ClaimInfo, 0, len(f.claims))
	for _, c := range f.claims {
		out = append(out, c)
	}
	return out, nil
}
func (f *fakeClient) CreateClaim(_ context.Context, name, warmPoolName, owner string, shutdownTime *time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.claims[name] = k8s.ClaimInfo{Name: name, WarmPoolName: warmPoolName, Owner: owner, ShutdownTime: shutdownTime}
	return nil
}
func (f *fakeClient) DeleteClaim(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.claims, name)
	return nil
}
func (f *fakeClient) ListSandboxes(context.Context) ([]k8s.SandboxInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]k8s.SandboxInfo, 0, len(f.sandboxes))
	for _, s := range f.sandboxes {
		out = append(out, s)
	}
	return out, nil
}
func (f *fakeClient) GetSandbox(_ context.Context, name string) (*k8s.SandboxInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sb, ok := f.sandboxes[name]
	if !ok {
		return nil, apierrors.NewNotFound(schema.GroupResource{Resource: "sandboxes"}, name)
	}
	if sb.OperatingMode == k8s.OperatingModeRunning && !sb.Ready && f.readyOnPoll > 0 {
		f.pollCount++
		if f.pollCount >= f.readyOnPoll {
			sb.Ready = true
			sb.Suspended = false
			sb.Phase = "Running"
			f.sandboxes[name] = sb
		}
	}
	return &sb, nil
}
func (f *fakeClient) CreateSandboxFromTemplate(_ context.Context, opts k8s.CreateSandboxOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sandboxes[opts.Name] = k8s.SandboxInfo{
		Name:                opts.Name,
		Owner:               opts.Owner,
		TemplateName:        opts.TemplateName,
		OperatingMode:       k8s.OperatingModeRunning,
		Phase:               "Running",
		Ready:               true,
		Persistent:          true,
		WorkspaceVolumeName: opts.WorkspaceVolumeName,
		ShutdownTime:        opts.ShutdownTime,
	}
	return nil
}
func (f *fakeClient) SetSandboxOperatingMode(_ context.Context, name, mode string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	sb, ok := f.sandboxes[name]
	if !ok {
		return apierrors.NewNotFound(schema.GroupResource{Resource: "sandboxes"}, name)
	}
	sb.OperatingMode = mode
	if mode == k8s.OperatingModeSuspended {
		sb.Suspended = true
		sb.Ready = false
		sb.Phase = "Suspended"
	} else {
		sb.Suspended = false
		sb.Phase = "Starting"
	}
	f.sandboxes[name] = sb
	return nil
}
func (f *fakeClient) SetSandboxShutdownTime(_ context.Context, name string, shutdownTime *time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	sb, ok := f.sandboxes[name]
	if !ok {
		return apierrors.NewNotFound(schema.GroupResource{Resource: "sandboxes"}, name)
	}
	sb.ShutdownTime = shutdownTime
	f.sandboxes[name] = sb
	return nil
}
func (f *fakeClient) SetClaimShutdownTime(_ context.Context, name string, shutdownTime *time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.claims[name]
	if !ok {
		return apierrors.NewNotFound(schema.GroupResource{Resource: "sandboxclaims"}, name)
	}
	c.ShutdownTime = shutdownTime
	f.claims[name] = c
	return nil
}
func (f *fakeClient) DeleteSandbox(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.sandboxes, name)
	return nil
}
func (f *fakeClient) ListCheckpoints(context.Context) ([]k8s.CheckpointInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]k8s.CheckpointInfo, 0, len(f.checkpoints))
	for _, cp := range f.checkpoints {
		out = append(out, cp)
	}
	return out, nil
}
func (f *fakeClient) CreateCheckpoint(_ context.Context, name, pvcName, snapshotClass, sandboxName, owner string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checkpoints[name] = k8s.CheckpointInfo{
		Name:              name,
		Owner:             owner,
		SourcePVC:         pvcName,
		SandboxName:       sandboxName,
		SnapshotClassName: snapshotClass,
		ReadyToUse:        true,
	}
	return nil
}
func (f *fakeClient) DeleteCheckpoint(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.checkpoints, name)
	return nil
}
func (f *fakeClient) ResolvePodName(_ context.Context, sb *k8s.SandboxInfo) (string, error) {
	return sb.Name, nil
}
func (f *fakeClient) GetPodLogs(context.Context, string, string, int64) (string, error) {
	return "hello log\n", nil
}
func (f *fakeClient) StreamPodLogs(context.Context, string, string, int64, bool) (io.ReadCloser, error) {
	return io.NopCloser(nil), nil
}
func (f *fakeClient) ExecPod(_ context.Context, opts k8s.ExecOptions) error {
	f.execCalled = &opts
	return nil
}

type fakeBroker struct {
	mu             sync.Mutex
	puts           int
	deletes        int
	sandboxDeletes int
	lastSandbox    string
	lastProvider   string
	lastReq        brokerclient.GrantRequest
	grants         []brokerclient.Grant
	err            error
}

func (f *fakeBroker) PutGrant(_ context.Context, sandboxID, provider string, req brokerclient.GrantRequest) (*brokerclient.Grant, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.puts++
	f.lastSandbox = sandboxID
	f.lastProvider = provider
	f.lastReq = req
	if f.err != nil {
		return nil, f.err
	}
	return &brokerclient.Grant{SandboxID: sandboxID, Provider: provider, Owner: req.Owner}, nil
}

func (f *fakeBroker) DeleteGrant(_ context.Context, sandboxID, provider string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletes++
	f.lastSandbox = sandboxID
	f.lastProvider = provider
	return f.err
}

func (f *fakeBroker) DeleteSandbox(_ context.Context, sandboxID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sandboxDeletes++
	f.lastSandbox = sandboxID
	return f.err
}

func (f *fakeBroker) ListGrants(_ context.Context, sandboxID string) ([]brokerclient.Grant, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastSandbox = sandboxID
	return f.grants, f.err
}

func TestService_GrantOperationsResolveSandboxAndRequireOwner(t *testing.T) {
	fc := newFakeClient()
	fc.claims["eph-1"] = k8s.ClaimInfo{Name: "eph-1", Owner: "alice", SandboxName: "pool-sb-1"}
	fc.sandboxes["pool-sb-1"] = k8s.SandboxInfo{Name: "pool-sb-1", Ready: true}
	broker := &fakeBroker{grants: []brokerclient.Grant{{Provider: "github"}}}

	cfg := config.Default()
	cfg.InsecureAllowAnySSHKey = true
	svc := New(cfg, fc, broker)
	ctx := t.Context()

	grant, err := svc.PutGrant(ctx, "alice", "eph-1", "github", brokerclient.GrantRequest{Profile: "dev-coder", TTLSeconds: 600})
	require.NoError(t, err)
	assert.Equal(t, "pool-sb-1", broker.lastSandbox)
	assert.Equal(t, "github", broker.lastProvider)
	assert.Equal(t, "alice", broker.lastReq.Owner)
	assert.Equal(t, "dev-coder", broker.lastReq.Profile)
	assert.Equal(t, "pool-sb-1", grant.SandboxID)

	_, err = svc.PutGrant(ctx, "alice", "eph-1", "slack", brokerclient.GrantRequest{Profile: "slack-user"})
	require.NoError(t, err)
	assert.Equal(t, "slack", broker.lastProvider)

	list, err := svc.ListGrants(ctx, "alice", "pool-sb-1")
	require.NoError(t, err)
	assert.Len(t, list, 1)
	require.NoError(t, svc.DeleteGrant(ctx, "alice", "pool-sb-1", "github"))

	for _, tc := range []struct {
		name string
		call func() error
	}{
		{name: "put", call: func() error {
			_, err := svc.PutGrant(ctx, "bob", "eph-1", "github", brokerclient.GrantRequest{})
			return err
		}},
		{name: "list", call: func() error { _, err := svc.ListGrants(ctx, "bob", "eph-1"); return err }},
		{name: "delete", call: func() error { return svc.DeleteGrant(ctx, "bob", "eph-1", "github") }},
	} {
		t.Run("forbidden_"+tc.name, func(t *testing.T) {
			if err := tc.call(); !owner.IsForbidden(err) {
				t.Fatalf("error = %v, want forbidden", err)
			}
		})
	}

	_, err = svc.PutGrant(ctx, "alice", "eph-1", "unsupported", brokerclient.GrantRequest{})
	require.Error(t, err)
}

func TestService_SuspendAndDeleteRevokeGrantsBestEffort(t *testing.T) {
	fc := newFakeClient()
	fc.sandboxes["dev-1"] = k8s.SandboxInfo{Name: "dev-1", Owner: "alice", Ready: true}
	fc.claims["eph-1"] = k8s.ClaimInfo{Name: "eph-1", Owner: "alice", SandboxName: "pool-sb-1"}
	fc.sandboxes["pool-sb-1"] = k8s.SandboxInfo{Name: "pool-sb-1", Ready: true}
	broker := &fakeBroker{}

	cfg := config.Default()
	cfg.InsecureAllowAnySSHKey = true
	svc := New(cfg, fc, broker)
	ctx := t.Context()

	require.NoError(t, svc.Suspend(ctx, "alice", "dev-1"))
	assert.Equal(t, 1, broker.sandboxDeletes)
	assert.Equal(t, "dev-1", broker.lastSandbox)

	broker.err = context.DeadlineExceeded
	require.NoError(t, svc.Suspend(ctx, "alice", "dev-1"), "broker failure must not fail suspend")
	broker.err = nil

	require.NoError(t, svc.Delete(ctx, "alice", "eph-1"))
	assert.Equal(t, 3, broker.sandboxDeletes)
	assert.Equal(t, "pool-sb-1", broker.lastSandbox)

	require.NoError(t, svc.Delete(ctx, "alice", "dev-1"))
	assert.Equal(t, 4, broker.sandboxDeletes)
	assert.Equal(t, "dev-1", broker.lastSandbox)
}

func TestService_GrantOperationsWithoutBroker(t *testing.T) {
	fc := newFakeClient()
	fc.sandboxes["dev-1"] = k8s.SandboxInfo{Name: "dev-1", Owner: "alice", Ready: true}
	cfg := config.Default()
	cfg.InsecureAllowAnySSHKey = true
	cfg.DisablePodExec = false
	svc := New(cfg, fc)

	_, err := svc.ListGrants(t.Context(), "alice", "dev-1")
	require.Error(t, err)
	require.NoError(t, svc.Suspend(t.Context(), "alice", "dev-1"))
}

func TestService_CreateModesAndCheckpoint(t *testing.T) {
	fc := newFakeClient()
	cfg := config.Default()
	cfg.InsecureAllowAnySSHKey = true
	cfg.DisablePodExec = false
	svc := New(cfg, fc)
	svc.pollInterval = 5 * time.Millisecond

	ctx := t.Context()

	// Ephemeral -> SandboxClaim
	res, err := svc.Create(ctx, CreateRequest{
		Name:     "eph-a",
		Owner:    "alice",
		Template: cfg.EphemeralTemplate,
		TTL:      time.Hour,
	})
	require.NoError(t, err)
	assert.Equal(t, "SandboxClaim", res.Kind)
	assert.Contains(t, fc.claims, "eph-a")
	assert.Equal(t, "alice", fc.claims["eph-a"].Owner)

	// Persistent -> Sandbox
	res, err = svc.Create(ctx, CreateRequest{
		Name:     "pers-a",
		Owner:    "alice",
		Template: cfg.PersistentTemplate,
	})
	require.NoError(t, err)
	assert.Equal(t, "Sandbox", res.Kind)
	assert.Contains(t, fc.sandboxes, "pers-a")

	// Checkpoint from persistent sandbox
	cpName, err := svc.CreateCheckpoint(ctx, "alice", "pers-a", "cp-1")
	require.NoError(t, err)
	assert.Equal(t, "cp-1", cpName)
	assert.Equal(t, "workspace-pers-a", fc.checkpoints["cp-1"].SourcePVC)
	assert.Equal(t, "alice", fc.checkpoints["cp-1"].Owner)

	// Fork from checkpoint even if ephemeral was passed -> switches to persistent
	res, err = svc.Create(ctx, CreateRequest{
		Name:       "fork-a",
		Owner:      "alice",
		Template:   cfg.EphemeralTemplate,
		Checkpoint: "cp-1",
	})
	require.NoError(t, err)
	assert.Equal(t, "Sandbox", res.Kind)
	assert.Equal(t, cfg.PersistentTemplate, res.Template)
}

func TestService_AutoResumeAndExec(t *testing.T) {
	fc := newFakeClient()
	fc.sandboxes["dev-1"] = k8s.SandboxInfo{
		Name:          "dev-1",
		Owner:         "alice",
		OperatingMode: k8s.OperatingModeSuspended,
		Suspended:     true,
		Ready:         false,
		Phase:         "Suspended",
	}
	fc.readyOnPoll = 2

	cfg := config.Default()
	cfg.InsecureAllowAnySSHKey = true
	cfg.DisablePodExec = false
	cfg.ResumeTimeout = 2 * time.Second
	svc := New(cfg, fc)
	svc.pollInterval = 5 * time.Millisecond

	require.NoError(t, svc.Exec(t.Context(), "alice", "dev-1", k8s.ExecOptions{TTY: true}))
	require.NotNil(t, fc.execCalled)
	assert.Equal(t, "dev-1", fc.execCalled.PodName)
	assert.Equal(t, "pi", fc.execCalled.ContainerName)
	assert.Equal(t, []string{"/bin/sh"}, fc.execCalled.Command)
	assert.True(t, fc.sandboxes["dev-1"].Ready)
}

func TestService_DeniesCrossOwnerOperations(t *testing.T) {
	fc := newFakeClient()
	fc.sandboxes["dev-1"] = k8s.SandboxInfo{Name: "dev-1", Owner: "alice", Ready: true, Persistent: true, WorkspaceVolumeName: "workspace"}
	fc.checkpoints["cp-1"] = k8s.CheckpointInfo{Name: "cp-1", Owner: "alice", SourcePVC: "workspace-dev-1"}
	require.NoError(t, fc.CreateSandboxFromTemplate(t.Context(), k8s.CreateSandboxOptions{Name: "unowned", TemplateName: "opencode-persistent"}))

	cfg := config.Default()
	cfg.InsecureAllowAnySSHKey = true
	cfg.DisablePodExec = false
	svc := New(cfg, fc)

	ctx := t.Context()
	for _, tc := range []struct {
		name string
		call func() error
	}{
		{name: "ensure", call: func() error { _, err := svc.EnsureRunningAndReady(ctx, "bob", "dev-1"); return err }},
		{name: "suspend", call: func() error { return svc.Suspend(ctx, "bob", "dev-1") }},
		{name: "resume", call: func() error { return svc.Resume(ctx, "bob", "dev-1") }},
		{name: "delete", call: func() error { return svc.Delete(ctx, "bob", "dev-1") }},
		{name: "checkpoint", call: func() error { _, err := svc.CreateCheckpoint(ctx, "bob", "dev-1", "cp-2"); return err }},
		{name: "delete checkpoint", call: func() error { return svc.DeleteCheckpoint(ctx, "bob", "cp-1") }},
		{name: "logs", call: func() error { _, err := svc.GetLogs(ctx, "bob", "dev-1", 10); return err }},
		{name: "exec", call: func() error { return svc.Exec(ctx, "bob", "dev-1", k8s.ExecOptions{TTY: true}) }},
		{name: "fork", call: func() error {
			_, err := svc.Create(ctx, CreateRequest{Name: "fork-bob", Owner: "bob", Checkpoint: "cp-1"})
			return err
		}},
		{name: "unowned", call: func() error { _, err := svc.EnsureRunningAndReady(ctx, "alice", "unowned"); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call()
			if !owner.IsForbidden(err) {
				t.Fatalf("got %v, want forbidden", err)
			}
		})
	}

	// The owner can still use their sandbox and checkpoint.
	_, err := svc.EnsureRunningAndReady(ctx, "alice", "dev-1")
	require.NoError(t, err)
	require.NoError(t, svc.Suspend(ctx, "alice", "dev-1"))
	require.NoError(t, svc.Resume(ctx, "alice", "dev-1"))
	_, err = svc.CreateCheckpoint(ctx, "alice", "dev-1", "cp-3")
	require.NoError(t, err)
	require.NoError(t, svc.DeleteCheckpoint(ctx, "alice", "cp-1"))
	require.NoError(t, svc.Delete(ctx, "alice", "dev-1"))
}

func TestService_ClaimOwnerAppliesToBoundSandbox(t *testing.T) {
	fc := newFakeClient()
	fc.claims["eph-1"] = k8s.ClaimInfo{Name: "eph-1", Owner: "alice", SandboxName: "pool-sb-1"}
	fc.sandboxes["pool-sb-1"] = k8s.SandboxInfo{Name: "pool-sb-1", Ready: true}

	cfg := config.Default()
	cfg.InsecureAllowAnySSHKey = true
	cfg.DisablePodExec = false
	svc := New(cfg, fc)
	ctx := t.Context()

	_, err := svc.EnsureRunningAndReady(ctx, "bob", "pool-sb-1")
	if !owner.IsForbidden(err) {
		t.Fatalf("cross-owner access error = %v, want forbidden", err)
	}
	_, err = svc.EnsureRunningAndReady(ctx, "alice", "pool-sb-1")
	require.NoError(t, err)
	require.NoError(t, svc.Delete(ctx, "alice", "eph-1"))
}

func TestService_AllowUnauthenticatedPreviewBypass(t *testing.T) {
	fc := newFakeClient()
	fc.sandboxes["dev-1"] = k8s.SandboxInfo{Name: "dev-1", Owner: "alice", Ready: true}

	cfg := config.Default()
	cfg.InsecureAllowAnySSHKey = true
	cfg.DisablePodExec = false
	svc := New(cfg, fc)
	if _, err := svc.EnsureRunningAndReady(t.Context(), "", "dev-1"); !owner.IsForbidden(err) {
		t.Fatalf("unauthenticated access error = %v, want forbidden", err)
	}

	cfg.AllowUnauthenticatedPreview = true
	svc = New(cfg, fc)
	if _, err := svc.EnsureRunningAndReady(t.Context(), "", "dev-1"); err != nil {
		t.Fatalf("anonymous preview with explicit dev flag rejected: %v", err)
	}
}

func TestService_CreateRequiresOwner(t *testing.T) {
	fc := newFakeClient()
	cfg := config.Default()
	cfg.InsecureAllowAnySSHKey = true
	cfg.DisablePodExec = false
	svc := New(cfg, fc)

	_, err := svc.Create(t.Context(), CreateRequest{Name: "sb-a", Template: cfg.EphemeralTemplate})
	if !owner.IsForbidden(err) {
		t.Fatalf("unowned create error = %v, want forbidden", err)
	}
}

func TestService_DisablePodExec(t *testing.T) {
	fc := newFakeClient()
	fc.sandboxes["dev-1"] = k8s.SandboxInfo{Name: "dev-1", Owner: "alice", Ready: true}

	cfg := config.Default()
	cfg.InsecureAllowAnySSHKey = true
	cfg.DisablePodExec = true
	svc := New(cfg, fc)

	err := svc.Exec(t.Context(), "alice", "dev-1", k8s.ExecOptions{TTY: true})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "pods/exec is disabled")
	assert.Nil(t, fc.execCalled)
}

func TestService_OverviewForFiltersByOwner(t *testing.T) {
	fc := newFakeClient()
	fc.claims["eph-a"] = k8s.ClaimInfo{Name: "eph-a", Owner: "alice", SandboxName: "pool-a"}
	fc.claims["eph-b"] = k8s.ClaimInfo{Name: "eph-b", Owner: "bob", SandboxName: "pool-b"}
	fc.claims["eph-unowned"] = k8s.ClaimInfo{Name: "eph-unowned", SandboxName: "pool-unowned"}
	fc.sandboxes["pool-a"] = k8s.SandboxInfo{Name: "pool-a", Ready: true}
	fc.sandboxes["pool-b"] = k8s.SandboxInfo{Name: "pool-b", Ready: true}
	fc.sandboxes["pool-unowned"] = k8s.SandboxInfo{Name: "pool-unowned", Ready: true}
	fc.sandboxes["dev-b"] = k8s.SandboxInfo{Name: "dev-b", Owner: "bob", Ready: true}
	fc.sandboxes["orphan"] = k8s.SandboxInfo{Name: "orphan", Ready: true}
	fc.checkpoints["cp-a"] = k8s.CheckpointInfo{Name: "cp-a", Owner: "alice"}
	fc.checkpoints["cp-b"] = k8s.CheckpointInfo{Name: "cp-b", Owner: "bob"}
	fc.checkpoints["cp-unowned"] = k8s.CheckpointInfo{Name: "cp-unowned"}
	fc.warmPools = []k8s.WarmPoolInfo{{Name: "shared-pool", TemplateName: "opencode-ephemeral"}}
	fc.templates = []k8s.TemplateInfo{{Name: "shared-template"}}

	cfg := config.Default()
	cfg.InsecureAllowAnySSHKey = true
	cfg.DisablePodExec = false
	svc := New(cfg, fc)

	data, err := svc.OverviewFor(t.Context(), "alice")
	require.NoError(t, err)
	require.Len(t, data.Claims, 1)
	assert.Equal(t, "eph-a", data.Claims[0].Name)
	require.Len(t, data.Sandboxes, 1)
	assert.Equal(t, "pool-a", data.Sandboxes[0].Name)
	require.Len(t, data.Checkpoints, 1)
	assert.Equal(t, "cp-a", data.Checkpoints[0].Name)

	// Shared resources stay visible regardless of owner.
	require.Len(t, data.WarmPools, 1)
	assert.Equal(t, "shared-pool", data.WarmPools[0].Name)
	require.Len(t, data.Templates, 1)
	assert.Equal(t, "shared-template", data.Templates[0].Name)

	all, err := svc.Overview(t.Context())
	require.NoError(t, err)
	assert.Len(t, all.Claims, 3)
	assert.Len(t, all.Sandboxes, 5)
	assert.Len(t, all.Checkpoints, 3)
}

func TestService_OverviewExcludesUnclaimedWarmPoolStandbySandboxes(t *testing.T) {
	fc := newFakeClient()
	fc.sandboxes["pool-standby-1"] = k8s.SandboxInfo{
		Name:            "pool-standby-1",
		Phase:           "Running",
		Ready:           true,
		WarmPoolStandby: true,
	}
	fc.sandboxes["active-1"] = k8s.SandboxInfo{
		Name:  "active-1",
		Phase: "Running",
		Ready: true,
	}

	cfg := config.Default()
	cfg.InsecureAllowAnySSHKey = true
	cfg.DisablePodExec = false
	svc := New(cfg, fc)

	data, err := svc.Overview(t.Context())
	require.NoError(t, err)
	require.Len(t, data.Sandboxes, 1)
	assert.Equal(t, "active-1", data.Sandboxes[0].Name)
}

func TestService_AutomationSandboxOperatorTakeoverAndUserIsolation(t *testing.T) {
	fc := newFakeClient()
	fc.sandboxes["auto-sb"] = k8s.SandboxInfo{Name: "auto-sb", UID: "uid-auto", Owner: "automation", Ready: true}
	fc.sandboxes["bob-sb"] = k8s.SandboxInfo{Name: "bob-sb", UID: "uid-bob", Owner: "bob@example.com", Ready: true}
	fc.sandboxes["alice-sb"] = k8s.SandboxInfo{Name: "alice-sb", UID: "uid-alice", Owner: "alice@example.com", Ready: true}

	cfg := config.Default()
	cfg.AutomationOwner = "automation"
	svc := New(cfg, fc)

	ctx := t.Context()

	// Authenticated human operator (alice) can preview, read logs, verify access, and see automation-owned sandbox.
	sb, err := svc.EnsureRunningAndReady(ctx, "alice@example.com", "auto-sb")
	require.NoError(t, err)
	assert.Equal(t, "auto-sb", sb.Name)

	logs, err := svc.GetLogs(ctx, "alice@example.com", "auto-sb", 50)
	require.NoError(t, err)
	assert.Equal(t, "hello log\n", logs)

	sb, err = svc.VerifySandboxAccess(ctx, "alice@example.com", "auto-sb")
	require.NoError(t, err)
	assert.Equal(t, "uid-auto", sb.UID)

	ov, err := svc.OverviewFor(ctx, "alice@example.com")
	require.NoError(t, err)
	names := make([]string, 0, len(ov.Sandboxes))
	for _, s := range ov.Sandboxes {
		names = append(names, s.Name)
	}
	assert.ElementsMatch(t, []string{"alice-sb", "auto-sb"}, names)

	// Strict isolation between human users is preserved: alice cannot access bob's sandbox.
	_, err = svc.EnsureRunningAndReady(ctx, "alice@example.com", "bob-sb")
	assert.ErrorIs(t, err, owner.ErrForbidden)
	_, err = svc.GetLogs(ctx, "alice@example.com", "bob-sb", 50)
	assert.ErrorIs(t, err, owner.ErrForbidden)
	_, err = svc.VerifySandboxAccess(ctx, "alice@example.com", "bob-sb")
	assert.ErrorIs(t, err, owner.ErrForbidden)

	// Unauthenticated callers cannot access automation-owned sandboxes.
	_, err = svc.VerifySandboxAccess(ctx, "", "auto-sb")
	assert.ErrorIs(t, err, owner.ErrForbidden)

	// Missing sandbox returns ErrSandboxNotFound.
	_, err = svc.VerifySandboxAccess(ctx, "alice@example.com", "does-not-exist")
	assert.ErrorIs(t, err, ErrSandboxNotFound)
}
