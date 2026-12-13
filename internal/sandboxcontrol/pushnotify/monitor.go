package pushnotify

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/nakatanakatana/mytools/internal/ptysupervisor"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/k8s"
)

// SandboxLister returns active sandboxes and claims so owners can be resolved.
type SandboxLister interface {
	ListSandboxes(ctx context.Context) ([]k8s.SandboxInfo, error)
	ListClaims(ctx context.Context) ([]k8s.ClaimInfo, error)
}

// StatusQuerier queries OSC 7501 status from a sandbox's pty-supervisor.
type StatusQuerier interface {
	GetStatus(ctx context.Context, sandboxName, sandboxUID string) (*ptysupervisor.StatusSnapshot, error)
}

// Notifier delivers a notification to a sandbox owner.
type Notifier interface {
	Notify(ctx context.Context, userOwner string, msg Notification) error
}

// Monitor polls active sandboxes and sends Web Push notifications when an agent
// transitions from working to done/idle/blocked/error.
type Monitor struct {
	lister      SandboxLister
	status      StatusQuerier
	notifier    Notifier
	previewPort int
	interval    time.Duration
	logger      *slog.Logger

	mu         sync.Mutex
	lastStates map[string]ptysupervisor.ProgramState
}

// NewMonitor builds a state-transition notification monitor.
func NewMonitor(lister SandboxLister, status StatusQuerier, notifier Notifier, previewPort int, interval time.Duration, logger *slog.Logger) *Monitor {
	if previewPort <= 0 {
		previewPort = 4096
	}
	if interval <= 0 {
		interval = 10 * time.Second
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Monitor{
		lister:      lister,
		status:      status,
		notifier:    notifier,
		previewPort: previewPort,
		interval:    interval,
		logger:      logger,
		lastStates:  map[string]ptysupervisor.ProgramState{},
	}
}

// Run polls until ctx is cancelled.
func (m *Monitor) Run(ctx context.Context) {
	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()
	for {
		m.Sweep(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Sweep executes one status poll pass across ready, non-suspended sandboxes.
func (m *Monitor) Sweep(ctx context.Context) {
	sandboxes, err := m.lister.ListSandboxes(ctx)
	if err != nil {
		m.logger.Debug("push monitor: list sandboxes failed", "error", err)
		return
	}
	claimOwnerBySandbox := map[string]string{}
	if claims, err := m.lister.ListClaims(ctx); err == nil {
		for _, c := range claims {
			if c.SandboxName != "" && c.Owner != "" {
				claimOwnerBySandbox[c.SandboxName] = c.Owner
			}
		}
	}

	seen := make(map[string]struct{}, len(sandboxes))
	for _, sb := range sandboxes {
		if sb.Suspended || !sb.Ready {
			continue
		}
		if sb.WarmPoolStandby && claimOwnerBySandbox[sb.Name] == "" && sb.Owner == "" {
			continue
		}
		seen[sb.Name] = struct{}{}

		reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		snap, err := m.status.GetStatus(reqCtx, sb.Name, sb.UID)
		cancel()
		if err != nil || snap == nil {
			continue
		}

		m.mu.Lock()
		prev, hadPrev := m.lastStates[sb.Name]
		m.lastStates[sb.Name] = snap.State
		m.mu.Unlock()

		if !hadPrev || prev != ptysupervisor.StateWorking {
			continue
		}
		ownerName := sb.Owner
		if ownerName == "" {
			ownerName = claimOwnerBySandbox[sb.Name]
		}
		if ownerName == "" {
			continue
		}
		if notif, ok := buildTransitionNotification(sb.Name, m.previewPort, snap); ok {
			notifyCtx, notifyCancel := context.WithTimeout(ctx, 10*time.Second)
			_ = m.notifier.Notify(notifyCtx, ownerName, notif)
			notifyCancel()
		}
	}

	m.mu.Lock()
	for name := range m.lastStates {
		if _, ok := seen[name]; !ok {
			delete(m.lastStates, name)
		}
	}
	m.mu.Unlock()
}

func buildTransitionNotification(sandbox string, port int, snap *ptysupervisor.StatusSnapshot) (Notification, bool) {
	targetURL := fmt.Sprintf("/preview/%s/%d/", sandbox, port)
	body := snap.Msg
	switch snap.State {
	case ptysupervisor.StateBlocked:
		if body == "" {
			body = "Waiting for user input or approval."
		}
		return Notification{
			Title:   fmt.Sprintf("[Pi] %s needs your input", sandbox),
			Body:    body,
			URL:     targetURL,
			Sandbox: sandbox,
			State:   string(snap.State),
			Tag:     "pi-" + sandbox,
		}, true
	case ptysupervisor.StateError:
		if body == "" {
			body = "Agent stopped with an error."
		}
		return Notification{
			Title:   fmt.Sprintf("[Pi] %s encountered an error", sandbox),
			Body:    body,
			URL:     targetURL,
			Sandbox: sandbox,
			State:   string(snap.State),
			Tag:     "pi-" + sandbox,
		}, true
	case ptysupervisor.StateDone, ptysupervisor.StateIdle:
		if body == "" {
			body = "Task completed."
		}
		return Notification{
			Title:   fmt.Sprintf("[Pi] %s finished task", sandbox),
			Body:    body,
			URL:     targetURL,
			Sandbox: sandbox,
			State:   string(snap.State),
			Tag:     "pi-" + sandbox,
		}, true
	default:
		return Notification{}, false
	}
}
