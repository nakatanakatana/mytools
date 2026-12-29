package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/nakatanakatana/mytools/internal/ptysupervisor"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/brokerclient"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/config"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/k8s"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/owner"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

// ErrSandboxNotFound is returned when a target sandbox or bound claim does not exist.
var ErrSandboxNotFound = errors.New("sandbox not found")

// DashboardData aggregates all resources displayed in the Web UI and CLI.
type DashboardData struct {
	Namespace   string               `json:"namespace"`
	WarmPools   []k8s.WarmPoolInfo   `json:"warmPools"`
	Sandboxes   []k8s.SandboxInfo    `json:"sandboxes"`
	Claims      []k8s.ClaimInfo      `json:"claims"`
	Checkpoints []k8s.CheckpointInfo `json:"checkpoints"`
	Templates   []k8s.TemplateInfo   `json:"templates"`
}

// ProfileApplier applies AGENTS.md/skills profile settings to a running sandbox.
type ProfileApplier interface {
	ApplyProfile(ctx context.Context, sandboxName, sandboxUID string, cfg ptysupervisor.ProfileConfig) error
}

// MCPSyncer pushes granted MCP server lists to a running sandbox's pty-supervisor.
type MCPSyncer interface {
	SyncMCP(ctx context.Context, sandboxName, sandboxUID string, enabledMCP []string) error
}

// CreateRequest specifies parameters to create or fork a sandbox.
type CreateRequest struct {
	Name            string
	Owner           string
	Template        string
	TTL             time.Duration
	Checkpoint      string
	PiPreset        string
	PiSkills        []string
	PiExtraAgentsMD string
}

// CreateResult describes the created resource.
type CreateResult struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"` // "SandboxClaim" or "Sandbox"
	Template string `json:"template"`
}

// GrantBroker is the credential-broker Admin API subset used by Service.
type GrantBroker interface {
	PutGrant(ctx context.Context, sandboxID, provider string, req brokerclient.GrantRequest) (*brokerclient.Grant, error)
	DeleteGrant(ctx context.Context, sandboxID, provider string) error
	DeleteSandbox(ctx context.Context, sandboxID string) error
	ListGrants(ctx context.Context, sandboxID string) ([]brokerclient.Grant, error)
}

// Service coordinates sandbox lifecycle operations across Web UI, Preview Proxy, and SSH Gateway.
type Service struct {
	cfg          config.Config
	client         k8s.Client
	broker         GrantBroker
	profileApplier ProfileApplier
	mcpSyncer      MCPSyncer
	logger         *slog.Logger
	now          func() time.Time
	pollInterval time.Duration
}

// New constructs a Service with production defaults. An optional broker enables
// owner-scoped credential grant management.
func New(cfg config.Config, client k8s.Client, brokers ...GrantBroker) *Service {
	s := &Service{
		cfg:          cfg,
		client:       client,
		logger:       slog.Default(),
		now:          time.Now,
		pollInterval: 500 * time.Millisecond,
	}
	if len(brokers) > 0 {
		s.broker = brokers[0]
	}
	return s
}

// SetLogger overrides the service logger.
func (s *Service) SetLogger(logger *slog.Logger) {
	if logger != nil {
		s.logger = logger
	}
}

// SetProfileApplier configures runtime profile application for warm-pool sandboxes.
func (s *Service) SetProfileApplier(applier ProfileApplier) {
	s.profileApplier = applier
}

// SetMCPSyncer configures runtime MCP config sync and reload after grant changes.
func (s *Service) SetMCPSyncer(syncer MCPSyncer) {
	s.mcpSyncer = syncer
}

// Config returns the active configuration.
func (s *Service) Config() config.Config {
	return s.cfg
}

// Ping checks Kubernetes API reachability in the sandbox namespace.
func (s *Service) Ping(ctx context.Context) error {
	return s.client.Ping(ctx)
}

// Overview collects warm pools, sandboxes, claims, checkpoints, and templates.
func (s *Service) Overview(ctx context.Context) (*DashboardData, error) {
	pools, err := s.client.ListWarmPools(ctx)
	if err != nil {
		return nil, err
	}
	sandboxes, err := s.client.ListSandboxes(ctx)
	if err != nil {
		return nil, err
	}
	claims, err := s.client.ListClaims(ctx)
	if err != nil {
		return nil, err
	}
	checkpoints, err := s.client.ListCheckpoints(ctx)
	if err != nil {
		return nil, err
	}
	templates, err := s.client.ListTemplates(ctx)
	if err != nil {
		return nil, err
	}

	claimBySandbox := make(map[string]string, len(claims))
	for _, c := range claims {
		if c.SandboxName != "" {
			claimBySandbox[c.SandboxName] = c.Name
		}
	}
	activeSandboxes := make([]k8s.SandboxInfo, 0, len(sandboxes))
	for i := range sandboxes {
		if cn, ok := claimBySandbox[sandboxes[i].Name]; ok {
			sandboxes[i].ClaimName = cn
		}
		if sandboxes[i].WarmPoolStandby && sandboxes[i].ClaimName == "" {
			continue
		}
		activeSandboxes = append(activeSandboxes, sandboxes[i])
	}
	sandboxes = activeSandboxes

	slices.SortFunc(pools, func(a, b k8s.WarmPoolInfo) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(sandboxes, func(a, b k8s.SandboxInfo) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(claims, func(a, b k8s.ClaimInfo) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(checkpoints, func(a, b k8s.CheckpointInfo) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(templates, func(a, b k8s.TemplateInfo) int { return strings.Compare(a.Name, b.Name) })

	return &DashboardData{
		Namespace:   s.cfg.Namespace,
		WarmPools:   pools,
		Sandboxes:   sandboxes,
		Claims:      claims,
		Checkpoints: checkpoints,
		Templates:   templates,
	}, nil
}

// OverviewFor returns the dashboard filtered to resources owned by requester.
// Warm pools and templates are cluster-wide and remain visible.
func (s *Service) OverviewFor(ctx context.Context, requester string) (*DashboardData, error) {
	data, err := s.Overview(ctx)
	if err != nil {
		return nil, err
	}
	claimOwners := make(map[string]string, len(data.Claims))
	claims := make([]k8s.ClaimInfo, 0, len(data.Claims))
	for _, c := range data.Claims {
		claimOwners[c.Name] = c.Owner
		if s.checkAccess(c.Owner, requester) == nil {
			claims = append(claims, c)
		}
	}
	data.Claims = claims

	sandboxes := make([]k8s.SandboxInfo, 0, len(data.Sandboxes))
	for _, sb := range data.Sandboxes {
		effectiveOwner := sb.Owner
		if effectiveOwner == "" && sb.ClaimName != "" {
			effectiveOwner = claimOwners[sb.ClaimName]
		}
		if s.checkAccess(effectiveOwner, requester) == nil {
			sandboxes = append(sandboxes, sb)
		}
	}
	data.Sandboxes = sandboxes

	checkpoints := make([]k8s.CheckpointInfo, 0, len(data.Checkpoints))
	for _, cp := range data.Checkpoints {
		if owner.Check(cp.Owner, requester) == nil {
			checkpoints = append(checkpoints, cp)
		}
	}
	data.Checkpoints = checkpoints
	return data, nil
}

// ListGrants returns credential grants for an owned sandbox.
func (s *Service) ListGrants(ctx context.Context, requester, sandboxName string) ([]brokerclient.Grant, error) {
	sb, _, err := s.ownedSandbox(ctx, requester, sandboxName)
	if err != nil {
		return nil, err
	}
	if s.broker == nil {
		return nil, errors.New("credential-broker is not configured")
	}
	return s.broker.ListGrants(ctx, sb.Name)
}

// PutGrant creates or updates a credential grant for an owned sandbox. The
// grant owner is always derived from the authenticated requester.
func (s *Service) PutGrant(ctx context.Context, requester, sandboxName, provider string, req brokerclient.GrantRequest) (*brokerclient.Grant, error) {
	if !validCredentialProvider(provider) {
		return nil, fmt.Errorf("unsupported credential provider %q", provider)
	}
	sb, _, err := s.ownedSandbox(ctx, requester, sandboxName)
	if err != nil {
		return nil, err
	}
	if s.broker == nil {
		return nil, errors.New("credential-broker is not configured")
	}
	req.Owner = owner.LabelValue(requester)
	grant, err := s.broker.PutGrant(ctx, sb.Name, provider, req)
	if err != nil {
		return nil, err
	}
	s.SyncSandboxMCP(ctx, sb.Name)
	return grant, nil
}

// DeleteGrant revokes one credential grant for an owned sandbox.
func (s *Service) DeleteGrant(ctx context.Context, requester, sandboxName, provider string) error {
	if !validCredentialProvider(provider) {
		return fmt.Errorf("unsupported credential provider %q", provider)
	}
	sb, _, err := s.ownedSandbox(ctx, requester, sandboxName)
	if err != nil {
		return err
	}
	if s.broker == nil {
		return errors.New("credential-broker is not configured")
	}
	if err := s.broker.DeleteGrant(ctx, sb.Name, provider); err != nil {
		return err
	}
	s.SyncSandboxMCP(ctx, sb.Name)
	return nil
}

// SyncSandboxMCP is best-effort: reads the sandbox's active grants from credential-broker
// and pushes them to pty-supervisor so ~/.pi/agent/mcp.json and pi reload automatically.
func (s *Service) SyncSandboxMCP(ctx context.Context, sandboxName string) {
	if s.mcpSyncer == nil || s.broker == nil || sandboxName == "" {
		return
	}
	syncCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	grants, err := s.broker.ListGrants(syncCtx, sandboxName)
	if err != nil {
		s.logger.Warn("mcp sync: list grants failed", "sandbox", sandboxName, "error", err)
		return
	}
	sb, err := s.client.GetSandbox(syncCtx, sandboxName)
	if err != nil || sb == nil || !sb.Ready || sb.Suspended {
		return
	}
	enabled := make([]string, 0, len(grants))
	for _, g := range grants {
		if g.Provider != "" {
			enabled = append(enabled, g.Provider)
		}
	}
	if err := s.mcpSyncer.SyncMCP(syncCtx, sb.Name, sb.UID, enabled); err != nil {
		s.logger.Warn("mcp sync: push to pty-supervisor failed", "sandbox", sb.Name, "error", err)
	}
}

func validCredentialProvider(provider string) bool {
	switch provider {
	case "github", "grafana", "gcp", "slack", "k8s":
		return true
	default:
		return false
	}
}

// revokeGrants is best-effort: a broker outage must not block sandbox lifecycle operations.
func (s *Service) revokeGrants(ctx context.Context, sandboxID string) {
	if s.broker == nil || sandboxID == "" {
		return
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.broker.DeleteSandbox(cleanupCtx, sandboxID); err != nil {
		logger := s.logger
		if logger == nil {
			logger = slog.Default()
		}
		logger.Warn("revoke credential grants failed", "sandbox_id", sandboxID, "error", err)
	}
}

// Create creates either a SandboxClaim (for ephemeral warm pool checkout) or a direct Sandbox
// (for persistent templates or checkpoint forks).
func (s *Service) Create(ctx context.Context, req CreateRequest) (*CreateResult, error) {
	requester := owner.LabelValue(req.Owner)
	if requester == "" {
		return nil, fmt.Errorf("%w: an owner identity is required to create a sandbox", owner.ErrForbidden)
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = fmt.Sprintf("sb-%s", s.now().UTC().Format("20060102-150405"))
	}
	if !config.IsValidDNS1123Label(name) {
		return nil, fmt.Errorf("invalid sandbox name %q: must be a DNS-1123 label", name)
	}
	if req.TTL < 0 {
		return nil, errors.New("ttl must not be negative")
	}

	var shutdownTime *time.Time
	if req.TTL > 0 {
		t := s.now().UTC().Add(req.TTL)
		shutdownTime = &t
	}

	checkpoint := strings.TrimSpace(req.Checkpoint)
	if checkpoint != "" && !config.IsValidDNS1123Label(checkpoint) {
		return nil, fmt.Errorf("invalid checkpoint name %q", checkpoint)
	}
	if checkpoint != "" {
		cp, err := s.findCheckpoint(ctx, checkpoint)
		if err != nil {
			return nil, err
		}
		if err := owner.Check(cp.Owner, requester); err != nil {
			return nil, err
		}
	}

	tmpl := strings.TrimSpace(req.Template)
	if checkpoint != "" {
		if tmpl == "" || tmpl == s.cfg.EphemeralTemplate {
			tmpl = s.cfg.PersistentTemplate
		}
	} else if tmpl == "" {
		tmpl = s.cfg.EphemeralTemplate
	}

	if checkpoint == "" && tmpl == s.cfg.EphemeralTemplate {
		if err := s.client.CreateClaim(ctx, name, s.cfg.EphemeralWarmPool, requester, shutdownTime); err != nil {
			return nil, err
		}
		if s.profileApplier != nil && (req.PiPreset != "" || len(req.PiSkills) > 0 || req.PiExtraAgentsMD != "") {
			prof := ptysupervisor.ProfileConfig{
				Preset:        strings.TrimSpace(req.PiPreset),
				Skills:        append([]string(nil), req.PiSkills...),
				ExtraAgentsMD: strings.TrimSpace(req.PiExtraAgentsMD),
			}
			go s.applyProfileWhenClaimReady(context.WithoutCancel(ctx), name, prof)
		}
		return &CreateResult{
			Name:     name,
			Kind:     "SandboxClaim",
			Template: tmpl,
		}, nil
	}

	if err := s.client.CreateSandboxFromTemplate(ctx, k8s.CreateSandboxOptions{
		Name:                name,
		TemplateName:        tmpl,
		Owner:               requester,
		WorkspaceVolumeName: s.cfg.WorkspaceVolumeName,
		CheckpointName:      checkpoint,
		ShutdownTime:        shutdownTime,
		PiPreset:            strings.TrimSpace(req.PiPreset),
		PiSkills:            req.PiSkills,
		PiExtraAgentsMD:     strings.TrimSpace(req.PiExtraAgentsMD),
	}); err != nil {
		return nil, err
	}
	return &CreateResult{
		Name:     name,
		Kind:     "Sandbox",
		Template: tmpl,
	}, nil
}

func (s *Service) applyProfileWhenClaimReady(ctx context.Context, claimName string, prof ptysupervisor.ProfileConfig) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	for {
		claims, err := s.client.ListClaims(ctx)
		if err == nil {
			for _, c := range claims {
				if c.Name == claimName && c.SandboxName != "" {
					if sb, sbErr := s.client.GetSandbox(ctx, c.SandboxName); sbErr == nil && sb != nil && sb.Ready {
						if applyErr := s.profileApplier.ApplyProfile(ctx, sb.Name, sb.UID, prof); applyErr != nil {
							s.logger.Warn("apply pi profile to warm-pool sandbox failed", "sandbox", sb.Name, "error", applyErr)
						} else {
							s.logger.Info("applied pi profile to warm-pool sandbox", "sandbox", sb.Name, "preset", prof.Preset)
						}
						return
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			s.logger.Warn("timed out waiting for warm-pool sandbox to apply pi profile", "claim", claimName)
			return
		case <-ticker.C:
		}
	}
}

// Suspend transitions a Sandbox into Suspended operatingMode.
func (s *Service) Suspend(ctx context.Context, requester, name string) error {
	sb, _, err := s.ownedSandbox(ctx, requester, name)
	if err != nil {
		return err
	}
	if err := s.client.SetSandboxOperatingMode(ctx, sb.Name, k8s.OperatingModeSuspended); err != nil {
		return err
	}
	s.revokeGrants(ctx, sb.Name)
	return nil
}

// Resume transitions a Sandbox into Running operatingMode without waiting for Ready.
func (s *Service) Resume(ctx context.Context, requester, name string) error {
	sb, _, err := s.ownedSandbox(ctx, requester, name)
	if err != nil {
		return err
	}
	return s.client.SetSandboxOperatingMode(ctx, sb.Name, k8s.OperatingModeRunning)
}

// SetShutdownTime updates the shutdownTime on a Sandbox and any SandboxClaim
// bound to it. Passing nil clears the shutdownTime.
func (s *Service) SetShutdownTime(ctx context.Context, requester, name string, shutdownTime *time.Time) error {
	sb, _, err := s.ownedSandbox(ctx, requester, name)
	if err != nil {
		return err
	}
	if err := s.client.SetSandboxShutdownTime(ctx, sb.Name, shutdownTime); err != nil {
		return err
	}
	claims, err := s.client.ListClaims(ctx)
	if err != nil {
		return err
	}
	for _, c := range claims {
		if c.SandboxName == sb.Name || c.Name == name {
			if err := s.client.SetClaimShutdownTime(ctx, c.Name, shutdownTime); err != nil {
				return err
			}
		}
	}
	return nil
}

// EnsureRunningAndReady resumes the sandbox if it is suspended and waits until Ready=True.
// Returns the resolved SandboxInfo.
func (s *Service) EnsureRunningAndReady(ctx context.Context, requester, name string) (*k8s.SandboxInfo, error) {
	sb, _, err := s.ownedSandbox(ctx, requester, name)
	if err != nil {
		return nil, err
	}
	target := sb.Name
	if sb.Ready && !sb.Suspended {
		return sb, nil
	}
	if sb.Suspended || sb.OperatingMode == k8s.OperatingModeSuspended {
		if err := s.client.SetSandboxOperatingMode(ctx, target, k8s.OperatingModeRunning); err != nil {
			return nil, err
		}
	}

	waitCtx, cancel := context.WithTimeout(ctx, s.cfg.ResumeTimeout)
	defer cancel()

	ticker := time.NewTicker(s.pollInterval)
	defer ticker.Stop()

	for {
		cur, err := s.client.GetSandbox(waitCtx, target)
		if err != nil {
			return nil, err
		}
		if cur.Ready && !cur.Suspended {
			return cur, nil
		}
		select {
		case <-waitCtx.Done():
			return nil, fmt.Errorf("timed out waiting for sandbox %q to become Ready (last phase=%s, reason=%s): %w", target, cur.Phase, cur.ReadyReason, waitCtx.Err())
		case <-ticker.C:
		}
	}
}

// CreateCheckpoint creates a VolumeSnapshot from a persistent sandbox's workspace PVC.
func (s *Service) CreateCheckpoint(ctx context.Context, requester, sandboxName, checkpointName string) (string, error) {
	sb, sandboxOwner, err := s.ownedSandbox(ctx, requester, sandboxName)
	if err != nil {
		return "", err
	}
	target := sb.Name
	if !sb.Persistent {
		return "", fmt.Errorf("sandbox %q is not persistent (no volumeClaimTemplates); checkpoints require a persistent sandbox", target)
	}

	cpName := strings.TrimSpace(checkpointName)
	if cpName == "" {
		cpName = fmt.Sprintf("%s-%s", target, s.now().UTC().Format("20060102-150405"))
	}
	if !config.IsValidDNS1123Label(cpName) {
		return "", fmt.Errorf("invalid checkpoint name %q: must be a DNS-1123 label", cpName)
	}

	wsVol := sb.WorkspaceVolumeName
	if wsVol == "" {
		wsVol = s.cfg.WorkspaceVolumeName
	}
	pvcName := fmt.Sprintf("%s-%s", wsVol, target)

	if err := s.client.CreateCheckpoint(ctx, cpName, pvcName, s.cfg.SnapshotClassName, target, sandboxOwner); err != nil {
		return "", err
	}
	return cpName, nil
}

// DeleteCheckpoint deletes a VolumeSnapshot by name after verifying ownership.
func (s *Service) DeleteCheckpoint(ctx context.Context, requester, name string) error {
	if !config.IsValidDNS1123Label(name) {
		return fmt.Errorf("invalid checkpoint name %q", name)
	}
	cp, err := s.findCheckpoint(ctx, name)
	if err != nil {
		return err
	}
	if err := owner.Check(cp.Owner, requester); err != nil {
		return err
	}
	return s.client.DeleteCheckpoint(ctx, name)
}

// Delete removes a SandboxClaim (if matched by claim name or bound sandbox name) or a Sandbox.
func (s *Service) Delete(ctx context.Context, requester, name string) error {
	if !config.IsValidDNS1123Label(name) {
		return fmt.Errorf("invalid sandbox name %q", name)
	}
	claims, err := s.client.ListClaims(ctx)
	if err == nil {
		for _, c := range claims {
			if c.Name == name || c.SandboxName == name {
				if err := s.checkAccess(c.Owner, requester); err != nil {
					return err
				}
				if err := s.client.DeleteClaim(ctx, c.Name); err != nil {
					return err
				}
				s.revokeGrants(ctx, c.SandboxName)
				return nil
			}
		}
	}
	sb, _, err := s.ownedSandbox(ctx, requester, name)
	if err != nil {
		return err
	}
	if err := s.client.DeleteSandbox(ctx, sb.Name); err != nil {
		return err
	}
	s.revokeGrants(ctx, sb.Name)
	return nil
}

// GetLogs fetches recent logs from the sandbox's backing pod.
func (s *Service) GetLogs(ctx context.Context, requester, sandboxName string, tailLines int64) (string, error) {
	sb, _, err := s.ownedSandbox(ctx, requester, sandboxName)
	if err != nil {
		return "", err
	}
	podName, err := s.client.ResolvePodName(ctx, sb)
	if err != nil {
		return "", err
	}
	return s.client.GetPodLogs(ctx, podName, s.cfg.DefaultExecContainer, tailLines)
}

// StreamLogs streams logs from the sandbox's backing pod.
func (s *Service) StreamLogs(ctx context.Context, requester, sandboxName string, tailLines int64, follow bool) (io.ReadCloser, error) {
	sb, _, err := s.ownedSandbox(ctx, requester, sandboxName)
	if err != nil {
		return nil, err
	}
	podName, err := s.client.ResolvePodName(ctx, sb)
	if err != nil {
		return nil, err
	}
	return s.client.StreamPodLogs(ctx, podName, s.cfg.DefaultExecContainer, tailLines, follow)
}

// Exec ensures the sandbox is running and ready, resolves its backing pod, and attaches via pods/exec.
func (s *Service) Exec(ctx context.Context, requester, sandboxName string, opts k8s.ExecOptions) error {
	if s.cfg.DisablePodExec {
		return errors.New("pods/exec is disabled; use the sandbox-router PTY endpoint (Phase 3) instead")
	}
	sb, err := s.EnsureRunningAndReady(ctx, requester, sandboxName)
	if err != nil {
		return err
	}
	podName, err := s.client.ResolvePodName(ctx, sb)
	if err != nil {
		return err
	}
	opts.PodName = podName
	if opts.ContainerName == "" {
		opts.ContainerName = s.cfg.DefaultExecContainer
	}
	if len(opts.Command) == 0 {
		opts.Command = []string{s.cfg.DefaultExecShell}
	}
	return s.client.ExecPod(ctx, opts)
}

// VerifySandboxAccess resolves name and verifies that requester is authorized
// to access it (either as its owner or as an authenticated operator for an
// automation-owned sandbox) without mutating sandbox state.
func (s *Service) VerifySandboxAccess(ctx context.Context, requester, name string) (*k8s.SandboxInfo, error) {
	sb, _, err := s.ownedSandbox(ctx, requester, name)
	if err != nil {
		return nil, err
	}
	return sb, nil
}

func (s *Service) checkAccess(resourceOwner, requester string) error {
	if err := owner.Check(resourceOwner, requester); err == nil {
		return nil
	}
	// Allow any authenticated Tailscale user to inspect/take over automation-owned sandboxes.
	autoOwner := owner.LabelValue(s.cfg.AutomationOwner)
	if autoOwner != "" && owner.LabelValue(requester) != "" && owner.LabelValue(resourceOwner) == autoOwner {
		return nil
	}
	return owner.Check(resourceOwner, requester)
}

// ownedSandbox resolves name, enforces ownership, and returns the Sandbox with its
// effective owner. Warm-pool Sandboxes may not carry the label themselves, so the
// bound SandboxClaim's owner is used as a fallback.
func (s *Service) ownedSandbox(ctx context.Context, requester, name string) (*k8s.SandboxInfo, string, error) {
	target, err := s.resolveSandboxName(ctx, name)
	if err != nil {
		return nil, "", err
	}
	sb, err := s.client.GetSandbox(ctx, target)
	if err != nil {
		return nil, "", err
	}
	effectiveOwner := sb.Owner
	if effectiveOwner == "" {
		claims, err := s.client.ListClaims(ctx)
		if err != nil {
			return nil, "", err
		}
		for _, c := range claims {
			if c.SandboxName == sb.Name && c.Owner != "" {
				effectiveOwner = c.Owner
				break
			}
		}
	}
	if requester == "" && s.cfg.AllowUnauthenticatedPreview {
		// Explicit development-only escape hatch for the preview proxy.
		return sb, effectiveOwner, nil
	}
	if err := s.checkAccess(effectiveOwner, requester); err != nil {
		return nil, "", err
	}
	return sb, effectiveOwner, nil
}

func (s *Service) findCheckpoint(ctx context.Context, name string) (*k8s.CheckpointInfo, error) {
	checkpoints, err := s.client.ListCheckpoints(ctx)
	if err != nil {
		return nil, err
	}
	for i := range checkpoints {
		if checkpoints[i].Name == name {
			return &checkpoints[i], nil
		}
	}
	return nil, fmt.Errorf("checkpoint %q not found", name)
}

func (s *Service) resolveSandboxName(ctx context.Context, name string) (string, error) {
	if !config.IsValidDNS1123Label(name) {
		return "", fmt.Errorf("invalid sandbox name %q", name)
	}
	if _, err := s.client.GetSandbox(ctx, name); err == nil {
		return name, nil
	} else if !apierrors.IsNotFound(err) {
		return "", err
	}
	// Fallback: allow targeting by SandboxClaim name.
	claims, err := s.client.ListClaims(ctx)
	if err != nil {
		return "", err
	}
	for _, c := range claims {
		if c.Name == name && c.SandboxName != "" {
			return c.SandboxName, nil
		}
	}
	return "", fmt.Errorf("sandbox %q: %w", name, ErrSandboxNotFound)
}
