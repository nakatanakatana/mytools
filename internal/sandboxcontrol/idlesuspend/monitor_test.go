package idlesuspend

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nakatanakatana/mytools/internal/ptysupervisor"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/k8s"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/service"
	"github.com/stretchr/testify/assert"
)

type fakeController struct {
	data      *service.DashboardData
	suspended []string
}

func (f *fakeController) Overview(context.Context) (*service.DashboardData, error) {
	return f.data, nil
}
func (f *fakeController) Suspend(_ context.Context, _, name string) error {
	f.suspended = append(f.suspended, name)
	return nil
}

type fakeStatusFetcher struct {
	statuses map[string]*ptysupervisor.StatusSnapshot
	errs     map[string]error
}

func (f *fakeStatusFetcher) GetStatus(_ context.Context, name, _ string) (*ptysupervisor.StatusSnapshot, error) {
	if err, ok := f.errs[name]; ok {
		return nil, err
	}
	return f.statuses[name], nil
}

func TestMonitor_SweepRespectsWorkingAndSuspendsIdlePersistent(t *testing.T) {
	ctrl := &fakeController{
		data: &service.DashboardData{
			Sandboxes: []k8s.SandboxInfo{
				{Name: "p-idle", Owner: "alice", Persistent: true, Ready: true},
				{Name: "p-working", Owner: "alice", Persistent: true, Ready: true},
				{Name: "p-err", Owner: "alice", Persistent: true, Ready: true},
				{Name: "e-idle", Owner: "alice", Persistent: false, Ready: true},
				{Name: "p-suspended", Owner: "alice", Persistent: true, Ready: false, Suspended: true},
			},
		},
	}
	fetcher := &fakeStatusFetcher{
		statuses: map[string]*ptysupervisor.StatusSnapshot{
			"p-idle":    {State: ptysupervisor.StateIdle, CanSuspend: true, IdleSeconds: 2000},
			"p-working": {State: ptysupervisor.StateWorking, CanSuspend: true, IdleSeconds: 2000},
			"e-idle":    {State: ptysupervisor.StateIdle, CanSuspend: true, IdleSeconds: 2000},
		},
		errs: map[string]error{
			"p-err": errors.New("timeout"),
		},
	}

	m := New(ctrl, fetcher, time.Minute, nil)
	m.Sweep(t.Context())

	assert.Equal(t, []string{"p-idle"}, ctrl.suspended)
}
