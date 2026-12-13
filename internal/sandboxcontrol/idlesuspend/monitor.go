// Package idlesuspend periodically suspends idle persistent sandboxes
// whose pty-supervisor reports can_suspend=true (and never while working).
package idlesuspend

import (
	"context"
	"log/slog"
	"time"

	"github.com/nakatanakatana/mytools/internal/ptysupervisor"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/service"
)

// SandboxController is the subset of service.Service needed for idle suspension.
type SandboxController interface {
	Overview(ctx context.Context) (*service.DashboardData, error)
	Suspend(ctx context.Context, requester, name string) error
}

// StatusFetcher queries a sandbox's OSC 7501 status.
type StatusFetcher interface {
	GetStatus(ctx context.Context, sandboxName, sandboxUID string) (*ptysupervisor.StatusSnapshot, error)
}

// Monitor runs periodic idle checks across running persistent sandboxes.
type Monitor struct {
	svc      SandboxController
	status   StatusFetcher
	interval time.Duration
	logger   *slog.Logger
}

// New creates a Monitor.
func New(svc SandboxController, status StatusFetcher, interval time.Duration, logger *slog.Logger) *Monitor {
	if interval <= 0 {
		interval = time.Minute
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Monitor{
		svc:      svc,
		status:   status,
		interval: interval,
		logger:   logger,
	}
}

// Run executes Sweep on every tick until ctx is cancelled.
func (m *Monitor) Run(ctx context.Context) error {
	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			m.Sweep(ctx)
		}
	}
}

// Sweep checks all running persistent sandboxes once and suspends those reporting can_suspend=true.
func (m *Monitor) Sweep(ctx context.Context) {
	if m.svc == nil || m.status == nil {
		return
	}
	data, err := m.svc.Overview(ctx)
	if err != nil {
		m.logger.Warn("idle-suspend overview failed", "error", err)
		return
	}
	for _, sb := range data.Sandboxes {
		if !sb.Persistent || sb.Suspended || !sb.Ready || sb.Owner == "" {
			continue
		}
		checkCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		snap, err := m.status.GetStatus(checkCtx, sb.Name, sb.UID)
		cancel()
		if err != nil {
			m.logger.Debug("idle-suspend status check skipped", "sandbox", sb.Name, "error", err)
			continue
		}
		if snap.State == ptysupervisor.StateWorking || !snap.CanSuspend {
			continue
		}
		m.logger.Info("auto-suspending idle sandbox", "sandbox", sb.Name, "owner", sb.Owner, "state", snap.State, "idle_seconds", snap.IdleSeconds)
		if err := m.svc.Suspend(ctx, sb.Owner, sb.Name); err != nil {
			m.logger.Warn("auto-suspend failed", "sandbox", sb.Name, "error", err)
		}
	}
}
