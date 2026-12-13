package pushnotify

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/nakatanakatana/mytools/internal/ptysupervisor"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/k8s"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/owner"
	"github.com/nakatanakatana/mytools/internal/webpush"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeSender struct {
	sent      []Notification
	endpoints []string
	errByEP   map[string]error
}

func (f *fakeSender) Send(_ context.Context, sub webpush.Subscription, payload []byte, _ webpush.Options) error {
	if err, ok := f.errByEP[sub.Endpoint]; ok {
		return err
	}
	var n Notification
	if err := json.Unmarshal(payload, &n); err != nil {
		return err
	}
	f.sent = append(f.sent, n)
	f.endpoints = append(f.endpoints, sub.Endpoint)
	return nil
}

func TestService_VAPIDPersistenceAndExpiredPruning(t *testing.T) {
	dir := t.TempDir()
	sender := &fakeSender{
		errByEP: map[string]error{
			"https://push.example/expired": webpush.ErrSubscriptionExpired,
		},
	}

	svc1, err := New(Options{DataDir: dir, Sender: sender})
	require.NoError(t, err)
	pub1 := svc1.PublicKey()
	require.NotEmpty(t, pub1)

	require.NoError(t, svc1.Subscribe("alice@example.com", webpush.Subscription{
		Endpoint: "https://push.example/ok",
		Keys:     webpush.SubscriptionKeys{P256dh: "p256", Auth: "auth"},
	}))
	require.NoError(t, svc1.Subscribe("alice@example.com", webpush.Subscription{
		Endpoint: "https://push.example/expired",
		Keys:     webpush.SubscriptionKeys{P256dh: "p256", Auth: "auth"},
	}))

	// Re-open from same DataDir: VAPID public key and subscriptions persist.
	svc2, err := New(Options{DataDir: dir, Sender: sender})
	require.NoError(t, err)
	assert.Equal(t, pub1, svc2.PublicKey())

	require.NoError(t, svc2.Notify(t.Context(), "alice@example.com", Notification{
		Title: "Done",
		Body:  "Task finished",
		URL:   "/preview/sb-1/4096/",
	}))
	require.Len(t, sender.sent, 1)
	assert.Equal(t, "Done", sender.sent[0].Title)
	assert.Equal(t, []string{"https://push.example/ok"}, sender.endpoints)

	// Expired endpoint was pruned on 410 Gone.
	svc3, err := New(Options{DataDir: dir, Sender: sender})
	require.NoError(t, err)
	ownerKey := owner.LabelValue("alice@example.com")
	require.Len(t, svc3.subs[ownerKey], 1)
	assert.Equal(t, "https://push.example/ok", svc3.subs[ownerKey][0].Endpoint)
}

type fakeLister struct {
	sandboxes []k8s.SandboxInfo
	claims    []k8s.ClaimInfo
}

func (f *fakeLister) ListSandboxes(context.Context) ([]k8s.SandboxInfo, error) { return f.sandboxes, nil }
func (f *fakeLister) ListClaims(context.Context) ([]k8s.ClaimInfo, error)      { return f.claims, nil }

type fakeQuerier struct {
	state ptysupervisor.ProgramState
	msg   string
}

func (f *fakeQuerier) GetStatus(context.Context, string, string) (*ptysupervisor.StatusSnapshot, error) {
	return &ptysupervisor.StatusSnapshot{State: f.state, Msg: f.msg}, nil
}

type fakeNotifier struct {
	calls []struct {
		owner string
		msg   Notification
	}
}

func (f *fakeNotifier) Notify(_ context.Context, userOwner string, msg Notification) error {
	f.calls = append(f.calls, struct {
		owner string
		msg   Notification
	}{owner: userOwner, msg: msg})
	return nil
}

func TestMonitor_NotifiesOnWorkingTransitionsOnly(t *testing.T) {
	lister := &fakeLister{
		sandboxes: []k8s.SandboxInfo{{Name: "sb-1", UID: "u1", Ready: true, WarmPoolStandby: true}},
		claims:    []k8s.ClaimInfo{{Name: "claim-1", SandboxName: "sb-1", Owner: "alice"}},
	}
	querier := &fakeQuerier{state: ptysupervisor.StateIdle}
	notifier := &fakeNotifier{}
	mon := NewMonitor(lister, querier, notifier, 4096, time.Second, nil)

	// Initial idle -> no notification
	mon.Sweep(t.Context())
	assert.Empty(t, notifier.calls)

	// Transition to working -> no notification
	querier.state = ptysupervisor.StateWorking
	mon.Sweep(t.Context())
	assert.Empty(t, notifier.calls)

	// Transition working -> blocked -> sends notification
	querier.state = ptysupervisor.StateBlocked
	querier.msg = "Approve deployment?"
	mon.Sweep(t.Context())
	require.Len(t, notifier.calls, 1)
	assert.Equal(t, "alice", notifier.calls[0].owner)
	assert.Contains(t, notifier.calls[0].msg.Title, "needs your input")
	assert.Equal(t, "Approve deployment?", notifier.calls[0].msg.Body)
	assert.Equal(t, "/preview/sb-1/4096/", notifier.calls[0].msg.URL)

	// Staying blocked -> no duplicate notification
	mon.Sweep(t.Context())
	assert.Len(t, notifier.calls, 1)

	// Working again -> done -> sends completion notification
	querier.state = ptysupervisor.StateWorking
	mon.Sweep(t.Context())
	querier.state = ptysupervisor.StateDone
	querier.msg = "All tests passed"
	mon.Sweep(t.Context())
	require.Len(t, notifier.calls, 2)
	assert.Contains(t, notifier.calls[1].msg.Title, "finished task")
}
