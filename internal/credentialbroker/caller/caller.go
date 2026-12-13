// Package caller maps sandbox Pod IP addresses to sandbox identity.
package caller

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"
)

const (
	// OwnerLabel is the ownership label stamped by sandbox-control.
	OwnerLabel = "sandbox.nakatanakatana.app/owner"
	// SandboxNameHashLabel marks Sandbox Pods and enables a server-side filter.
	SandboxNameHashLabel = "agents.x-k8s.io/sandbox-name-hash"
)

// ErrNotFound means the source IP does not belong to a running Sandbox Pod.
var ErrNotFound = errors.New("caller not found")

// Identity is the resolved sandbox caller.
type Identity struct {
	SandboxID  string
	SandboxUID string
	Namespace  string
	PodName    string
	PodIP      string
	Owner      string
}

// Resolver maps a source IP to a sandbox identity.
type Resolver interface {
	Resolve(ctx context.Context, ip string) (*Identity, error)
}

// SandboxOwnerGetter resolves an owner label from the Sandbox CR. It is an
// optional fallback when the Pod does not carry the owner label directly.
type SandboxOwnerGetter interface {
	SandboxOwner(ctx context.Context, namespace, sandboxName string) (string, error)
}

// DeleteHandler is called when the last Pod for a sandbox disappears.
type DeleteHandler func(ctx context.Context, sandboxID string) error

// Options configures the Pod informer resolver.
type Options struct {
	Client       kubernetes.Interface
	Namespace    string
	ResyncPeriod time.Duration
	OwnerGetter  SandboxOwnerGetter
	OnDelete     DeleteHandler
	Logger       *slog.Logger
}

// InformerResolver resolves callers using a read-only Pod informer.
type InformerResolver struct {
	factory     informers.SharedInformerFactory
	informer    cache.SharedIndexInformer
	ownerGetter SandboxOwnerGetter
	onDelete    DeleteHandler
	logger      *slog.Logger

	mu             sync.RWMutex
	byIP           map[string]Identity
	byPod          map[types.UID]Identity
	bySandbox      map[string]map[types.UID]struct{}
	ownerCache     map[string]string
	deletedSandbox map[string]struct{}

	stopOnce sync.Once
	stopCh   chan struct{}
}

// NewInformerResolver constructs a resolver. Start and WaitForSync must be
// called before serving traffic.
func NewInformerResolver(_ context.Context, opts Options) (*InformerResolver, error) {
	if opts.Client == nil {
		return nil, errors.New("caller: Kubernetes client is required")
	}
	if strings.TrimSpace(opts.Namespace) == "" {
		return nil, errors.New("caller: namespace is required")
	}
	if opts.ResyncPeriod <= 0 {
		opts.ResyncPeriod = 30 * time.Second
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	selector := labels.SelectorFromSet(labels.Set{})
	if req, err := labels.NewRequirement(SandboxNameHashLabel, "exists", nil); err == nil {
		selector = labels.NewSelector().Add(*req)
	}
	factory := informers.NewSharedInformerFactoryWithOptions(
		opts.Client,
		opts.ResyncPeriod,
		informers.WithNamespace(opts.Namespace),
		informers.WithTweakListOptions(func(o *metav1.ListOptions) {
			o.LabelSelector = selector.String()
		}),
	)
	podInformer := factory.Core().V1().Pods().Informer()
	r := &InformerResolver{
		factory:        factory,
		informer:       podInformer,
		ownerGetter:    opts.OwnerGetter,
		onDelete:       opts.OnDelete,
		logger:         opts.Logger,
		byIP:           map[string]Identity{},
		byPod:          map[types.UID]Identity{},
		bySandbox:      map[string]map[types.UID]struct{}{},
		ownerCache:     map[string]string{},
		deletedSandbox: map[string]struct{}{},
		stopCh:         make(chan struct{}),
	}
	if _, err := podInformer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc:    r.onAddOrUpdate,
		UpdateFunc: func(_, newObj any) { r.onAddOrUpdate(newObj) },
		DeleteFunc: r.onDeletePod,
	}); err != nil {
		return nil, fmt.Errorf("caller: add Pod handler: %w", err)
	}
	return r, nil
}

// Start launches the informer until ctx is cancelled.
func (r *InformerResolver) Start(ctx context.Context) {
	go func() {
		<-ctx.Done()
		r.stopOnce.Do(func() { close(r.stopCh) })
	}()
	r.factory.Start(r.stopCh)
}

// WaitForSync waits for the initial Pod LIST.
func (r *InformerResolver) WaitForSync(ctx context.Context) bool {
	return cache.WaitForCacheSync(ctx.Done(), r.informer.HasSynced)
}

// Synced reports whether the initial Pod LIST has completed.
func (r *InformerResolver) Synced() bool {
	return r.informer.HasSynced()
}

// Resolve returns the identity for ip.
func (r *InformerResolver) Resolve(_ context.Context, ip string) (*Identity, error) {
	normalized := normalizeIP(ip)
	if normalized == "" {
		return nil, ErrNotFound
	}
	r.mu.RLock()
	id, ok := r.byIP[normalized]
	r.mu.RUnlock()
	if !ok {
		return nil, ErrNotFound
	}
	return &id, nil
}

func (r *InformerResolver) onAddOrUpdate(obj any) {
	pod, ok := obj.(*corev1.Pod)
	if !ok {
		return
	}
	r.applyPod(context.Background(), pod)
}

func (r *InformerResolver) onDeletePod(obj any) {
	if tombstone, ok := obj.(cache.DeletedFinalStateUnknown); ok {
		obj = tombstone.Obj
	}
	pod, ok := obj.(*corev1.Pod)
	if !ok {
		return
	}
	sandboxID := ""
	if ref, ok := sandboxOwner(pod); ok {
		sandboxID = ref.Name
	}
	r.removePod(pod.UID)
	if sandboxID == "" {
		return
	}

	r.mu.Lock()
	if len(r.bySandbox[sandboxID]) > 0 {
		r.mu.Unlock()
		return
	}
	if _, already := r.deletedSandbox[sandboxID]; already {
		r.mu.Unlock()
		return
	}
	r.deletedSandbox[sandboxID] = struct{}{}
	r.mu.Unlock()

	if r.onDelete == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := r.onDelete(ctx, sandboxID); err != nil {
		r.logger.Warn("sandbox cleanup failed", "sandbox_id", sandboxID, "error", err)
	}
}

func (r *InformerResolver) applyPod(ctx context.Context, pod *corev1.Pod) {
	ref, ok := sandboxOwner(pod)
	if !ok || !podRunningReady(pod) {
		r.removePod(pod.UID)
		return
	}
	ips := podIPs(pod)
	if len(ips) == 0 {
		r.removePod(pod.UID)
		return
	}
	owner := strings.TrimSpace(pod.Labels[OwnerLabel])
	if owner == "" {
		owner = r.lookupOwner(ctx, pod.Namespace, ref.Name)
	}
	if owner == "" {
		r.logger.Warn("sandbox Pod has no resolvable owner; caller will fail closed", "pod", pod.Name, "sandbox_id", ref.Name)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.removePodLocked(pod.UID)
	id := Identity{
		SandboxID:  ref.Name,
		SandboxUID: string(ref.UID),
		Namespace:  pod.Namespace,
		PodName:    pod.Name,
		PodIP:      ips[0],
		Owner:      owner,
	}
	r.byPod[pod.UID] = id
	for _, ip := range ips {
		r.byIP[ip] = id
	}
	if r.bySandbox[id.SandboxID] == nil {
		r.bySandbox[id.SandboxID] = map[types.UID]struct{}{}
	}
	r.bySandbox[id.SandboxID][pod.UID] = struct{}{}
	delete(r.deletedSandbox, id.SandboxID)
}

func (r *InformerResolver) lookupOwner(ctx context.Context, namespace, sandboxName string) string {
	key := namespace + "/" + sandboxName
	r.mu.RLock()
	owner := r.ownerCache[key]
	r.mu.RUnlock()
	if owner != "" || r.ownerGetter == nil {
		return owner
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	owner, err := r.ownerGetter.SandboxOwner(lookupCtx, namespace, sandboxName)
	if err != nil {
		r.logger.Warn("resolve Sandbox owner failed", "sandbox_id", sandboxName, "error", err)
		return ""
	}
	owner = strings.TrimSpace(owner)
	if owner != "" {
		r.mu.Lock()
		r.ownerCache[key] = owner
		r.mu.Unlock()
	}
	return owner
}

func (r *InformerResolver) removePod(podUID types.UID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.removePodLocked(podUID)
}

func (r *InformerResolver) removePodLocked(podUID types.UID) {
	id, ok := r.byPod[podUID]
	if !ok {
		return
	}
	delete(r.byPod, podUID)
	for ip, cur := range r.byIP {
		if cur.SandboxUID == id.SandboxUID && cur.PodName == id.PodName {
			delete(r.byIP, ip)
		}
	}
	if pods := r.bySandbox[id.SandboxID]; pods != nil {
		delete(pods, podUID)
		if len(pods) == 0 {
			delete(r.bySandbox, id.SandboxID)
		}
	}
}

func sandboxOwner(pod *corev1.Pod) (*metav1.OwnerReference, bool) {
	for i := range pod.OwnerReferences {
		ref := &pod.OwnerReferences[i]
		if ref.Kind == "Sandbox" && ref.Controller != nil && *ref.Controller {
			return ref, true
		}
	}
	return nil, false
}

func podRunningReady(pod *corev1.Pod) bool {
	if pod.Status.Phase != corev1.PodRunning {
		return false
	}
	for _, cond := range pod.Status.Conditions {
		if cond.Type == corev1.PodReady {
			return cond.Status == corev1.ConditionTrue
		}
	}
	return false
}

func podIPs(pod *corev1.Pod) []string {
	seen := map[string]struct{}{}
	var out []string
	add := func(raw string) {
		if ip := normalizeIP(raw); ip != "" {
			if _, ok := seen[ip]; !ok {
				seen[ip] = struct{}{}
				out = append(out, ip)
			}
		}
	}
	for _, pip := range pod.Status.PodIPs {
		add(pip.IP)
	}
	add(pod.Status.PodIP)
	return out
}

func normalizeIP(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	}
	raw = strings.Trim(raw, "[]")
	if ip := net.ParseIP(raw); ip != nil {
		return ip.String()
	}
	return raw
}

var sandboxGVR = schema.GroupVersionResource{Group: "agents.x-k8s.io", Version: "v1beta1", Resource: "sandboxes"}

// DynamicSandboxOwnerGetter reads the owner label from a Sandbox CR.
type DynamicSandboxOwnerGetter struct {
	client dynamic.Interface
}

// NewDynamicSandboxOwnerGetter constructs a getter backed by the dynamic client.
func NewDynamicSandboxOwnerGetter(client dynamic.Interface) *DynamicSandboxOwnerGetter {
	return &DynamicSandboxOwnerGetter{client: client}
}

// SandboxOwner returns the owner label, or an empty string if the Sandbox has no
// owner label. A missing Sandbox is treated as an empty owner.
func (g *DynamicSandboxOwnerGetter) SandboxOwner(ctx context.Context, namespace, sandboxName string) (string, error) {
	if g == nil || g.client == nil {
		return "", nil
	}
	obj, err := g.client.Resource(sandboxGVR).Namespace(namespace).Get(ctx, sandboxName, metav1.GetOptions{})
	if err != nil {
		return "", err
	}
	return obj.GetLabels()[OwnerLabel], nil
}
