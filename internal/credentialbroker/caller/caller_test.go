package caller

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	k8sfake "k8s.io/client-go/kubernetes/fake"
)

const (
	testOwnerLabel = "sandbox.nakatanakatana.app/owner"
	testHashLabel  = "agents.x-k8s.io/sandbox-name-hash"
)

func sandboxPod(name, uid, sandbox, sandboxUID, ip, owner string, ready bool) *corev1.Pod {
	status := corev1.ConditionFalse
	phase := corev1.PodPending
	if ready {
		status = corev1.ConditionTrue
		phase = corev1.PodRunning
	}
	labels := map[string]string{testHashLabel: "hash"}
	if owner != "" {
		labels[testOwnerLabel] = owner
	}
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "sandbox",
			UID:       types.UID(uid),
			Labels:    labels,
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: "agents.x-k8s.io/v1beta1",
				Kind:       "Sandbox",
				Name:       sandbox,
				UID:        types.UID(sandboxUID),
				Controller: boolPtr(true),
			}},
		},
		Status: corev1.PodStatus{
			Phase: phase,
			PodIP: ip,
			PodIPs: []corev1.PodIP{
				{IP: ip},
			},
			Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: status}},
		},
	}
}

func boolPtr(v bool) *bool { return &v }

type fakeOwnerGetter struct {
	owner string
	calls atomic.Int64
}

func (f *fakeOwnerGetter) SandboxOwner(context.Context, string, string) (string, error) {
	f.calls.Add(1)
	return f.owner, nil
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met before deadline")
}

func TestInformerResolverResolvesReadySandboxPodAndOwnerFallback(t *testing.T) {
	pod := sandboxPod("sb-1-pod", "pod-uid-1", "sb-1", "sandbox-uid-1", "10.0.0.1", "", true)
	getter := &fakeOwnerGetter{owner: "alice@example.com"}
	client := k8sfake.NewClientset(pod)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, err := NewInformerResolver(ctx, Options{
		Client:      client,
		Namespace:   "sandbox",
		OwnerGetter: getter,
	})
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}
	r.Start(ctx)
	if !r.WaitForSync(ctx) {
		t.Fatal("informer did not sync")
	}

	waitFor(t, func() bool {
		id, err := r.Resolve(ctx, "10.0.0.1")
		return err == nil && id != nil
	})
	id, err := r.Resolve(ctx, "10.0.0.1")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if id.SandboxID != "sb-1" || id.SandboxUID != "sandbox-uid-1" || id.Owner != "alice@example.com" || id.PodName != "sb-1-pod" {
		t.Fatalf("identity = %+v", id)
	}
	if getter.calls.Load() != 1 {
		t.Fatalf("owner lookup calls = %d, want 1", getter.calls.Load())
	}
	if _, err := r.Resolve(ctx, "10.0.0.2"); err != ErrNotFound {
		t.Fatalf("unknown IP error = %v", err)
	}
}

func TestInformerResolverIgnoresNotReadyAndNonSandboxPods(t *testing.T) {
	notReady := sandboxPod("pending", "pod-uid-pending", "sb-pending", "sandbox-uid-pending", "10.0.0.2", "alice", false)
	plain := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "other", Namespace: "sandbox", UID: "other-uid", Labels: map[string]string{testHashLabel: "x"}},
		Status:     corev1.PodStatus{Phase: corev1.PodRunning, PodIP: "10.0.0.3"},
	}
	client := k8sfake.NewClientset(notReady, plain)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, err := NewInformerResolver(ctx, Options{Client: client, Namespace: "sandbox"})
	if err != nil {
		t.Fatal(err)
	}
	r.Start(ctx)
	if !r.WaitForSync(ctx) {
		t.Fatal("informer did not sync")
	}
	for _, ip := range []string{"10.0.0.2", "10.0.0.3"} {
		if _, err := r.Resolve(ctx, ip); err != ErrNotFound {
			t.Fatalf("resolve %s error = %v, want ErrNotFound", ip, err)
		}
	}
}

func TestInformerResolverDeletesSandboxWhenLastPodGoesAway(t *testing.T) {
	pod1 := sandboxPod("sb-1-pod-a", "pod-uid-a", "sb-1", "sandbox-uid-1", "10.0.0.1", "alice", true)
	pod2 := sandboxPod("sb-1-pod-b", "pod-uid-b", "sb-1", "sandbox-uid-1", "10.0.0.2", "alice", true)
	var deleted atomic.Value
	client := k8sfake.NewClientset(pod1, pod2)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r, err := NewInformerResolver(ctx, Options{
		Client:    client,
		Namespace: "sandbox",
		OnDelete: func(_ context.Context, sandboxID string) error {
			deleted.Store(sandboxID)
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	r.Start(ctx)
	if !r.WaitForSync(ctx) {
		t.Fatal("informer did not sync")
	}
	waitFor(t, func() bool {
		_, err := r.Resolve(ctx, "10.0.0.2")
		return err == nil
	})

	if err := client.CoreV1().Pods("sandbox").Delete(ctx, pod1.Name, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		_, err := r.Resolve(ctx, "10.0.0.1")
		return err == ErrNotFound
	})
	if got := deleted.Load(); got != nil {
		t.Fatalf("DeleteSandbox called while a replacement Pod remains: %v", got)
	}

	if err := client.CoreV1().Pods("sandbox").Delete(ctx, pod2.Name, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return deleted.Load() == "sb-1" })
}
