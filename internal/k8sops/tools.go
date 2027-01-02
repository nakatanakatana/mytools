package k8sops

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

const (
	maxLogTailLines = int64(1000)
	maxLogBytes     = int64(64 << 10)
	defaultEvents   = 50
)

// KubeClients bundles typed and dynamic Kubernetes clients for k8s-ops-mcp.
type KubeClients struct {
	Kube    kubernetes.Interface
	Dynamic dynamic.Interface
}

// Tier0Tools constructs all Phase 1 read-only investigation tools.
func Tier0Tools(clients KubeClients) []ToolDefinition {
	t := &tier0Toolset{kube: clients.Kube, dyn: clients.Dynamic}
	return []ToolDefinition{
		{
			Name:        "k8s_get_pods",
			Description: "List or get Kubernetes Pods with phase, readiness, restarts, node, and container status details.",
			Tier:        0,
			InputSchema: objectSchema(map[string]any{
				"namespace":      stringProp("Target namespace (omit for all namespaces when listing)."),
				"name":           stringProp("Specific Pod name (requires namespace)."),
				"label_selector": stringProp("Optional label selector (e.g. app=my-app)."),
			}),
			Handler: t.getPods,
		},
		{
			Name:        "k8s_get_workloads",
			Description: "List or get Kubernetes workloads (deployments, statefulsets, daemonsets, replicasets, jobs, cronjobs).",
			Tier:        0,
			InputSchema: objectSchema(map[string]any{
				"kind":           stringProp("Workload kind: deployments, statefulsets, daemonsets, replicasets, jobs, or cronjobs."),
				"namespace":      stringProp("Target namespace (omit for all namespaces when listing)."),
				"name":           stringProp("Optional resource name (requires namespace)."),
				"label_selector": stringProp("Optional label selector."),
			}, "kind"),
			Handler: t.getWorkloads,
		},
		{
			Name:        "k8s_get_nodes",
			Description: "List or get Kubernetes Nodes with readiness, conditions, taints, and allocatable resources.",
			Tier:        0,
			InputSchema: objectSchema(map[string]any{
				"name":           stringProp("Optional specific Node name."),
				"label_selector": stringProp("Optional label selector."),
			}),
			Handler: t.getNodes,
		},
		{
			Name:        "k8s_get_services",
			Description: "List or get Kubernetes Services.",
			Tier:        0,
			InputSchema: objectSchema(map[string]any{
				"namespace":      stringProp("Target namespace (omit for all namespaces when listing)."),
				"name":           stringProp("Optional Service name (requires namespace)."),
				"label_selector": stringProp("Optional label selector."),
			}),
			Handler: t.getServices,
		},
		{
			Name:        "k8s_get_storage",
			Description: "List or get PersistentVolumeClaims (pvc) or PersistentVolumes (pv).",
			Tier:        0,
			InputSchema: objectSchema(map[string]any{
				"kind":      stringProp("pvc (default) or pv."),
				"namespace": stringProp("Target namespace for PVCs (omit for all namespaces)."),
				"name":      stringProp("Optional PVC or PV name."),
			}),
			Handler: t.getStorage,
		},
		{
			Name:        "k8s_get_certificates",
			Description: "List or get cert-manager resources (certificates, certificaterequests, issuers, clusterissuers, orders, challenges).",
			Tier:        0,
			InputSchema: objectSchema(map[string]any{
				"kind":      stringProp("Resource kind (default: certificates)."),
				"namespace": stringProp("Target namespace (omit for all namespaces or cluster-scoped kinds)."),
				"name":      stringProp("Optional resource name."),
			}),
			Handler: t.getCertificates,
		},
		{
			Name:        "k8s_get_external_secrets",
			Description: "List or get External Secrets Operator resources (externalsecrets, secretstores, clustersecretstores).",
			Tier:        0,
			InputSchema: objectSchema(map[string]any{
				"kind":      stringProp("Resource kind (default: externalsecrets)."),
				"namespace": stringProp("Target namespace (omit for all namespaces or clustersecretstores)."),
				"name":      stringProp("Optional resource name."),
			}),
			Handler: t.getExternalSecrets,
		},
		{
			Name:        "k8s_logs",
			Description: "Fetch recent container logs from a Pod.",
			Tier:        0,
			InputSchema: objectSchema(map[string]any{
				"namespace":  stringProp("Pod namespace."),
				"pod":        stringProp("Pod name."),
				"container":  stringProp("Optional container name."),
				"tail_lines": map[string]any{"type": "integer", "description": "Number of lines from the end (default 100, max 1000)."},
				"previous":   map[string]any{"type": "boolean", "description": "Fetch logs from the previous terminated container instance."},
			}, "namespace", "pod"),
			Handler: t.getLogs,
		},
		{
			Name:        "k8s_events",
			Description: "List recent Kubernetes Events sorted newest first.",
			Tier:        0,
			InputSchema: objectSchema(map[string]any{
				"namespace":       stringProp("Target namespace (omit for all namespaces)."),
				"involved_object": stringProp("Optional substring filter on involvedObject.name."),
				"type":            stringProp("Optional event type filter (Normal or Warning)."),
				"limit":           map[string]any{"type": "integer", "description": "Maximum events to return (default 50)."},
			}),
			Handler: t.getEvents,
		},
		{
			Name:        "flux_status",
			Description: "Inspect Flux GitOps status across kustomizations, helmreleases, gitrepositories, helmrepositories, helmcharts, and ocirepositories.",
			Tier:        0,
			InputSchema: objectSchema(map[string]any{
				"kind":      stringProp("Flux resource kind or 'all' (default: all)."),
				"namespace": stringProp("Target namespace (omit for all namespaces)."),
				"name":      stringProp("Optional resource name (when kind is specific)."),
			}),
			Handler: t.fluxStatus,
		},
		{
			Name:        "ceph_status_readonly",
			Description: "Read-only Rook-Ceph cluster health and storage status from ceph.rook.io custom resources.",
			Tier:        0,
			InputSchema: objectSchema(map[string]any{
				"namespace": stringProp("Rook-Ceph namespace (default: rook-ceph)."),
				"name":      stringProp("Optional CephCluster name."),
			}),
			Handler: t.cephStatusReadonly,
		},
	}
}

type tier0Toolset struct {
	kube kubernetes.Interface
	dyn  dynamic.Interface
}

func (t *tier0Toolset) getPods(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Namespace     string `json:"namespace"`
		Name          string `json:"name"`
		LabelSelector string `json:"label_selector"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := checkNamespaceAllowed(ctx, args.Namespace); err != nil {
		return nil, err
	}
	if args.Name != "" {
		if args.Namespace == "" {
			return nil, fmt.Errorf("%w: namespace is required when name is set", errRequiredArg)
		}
		pod, err := t.kube.CoreV1().Pods(args.Namespace).Get(ctx, args.Name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
		return summarizePod(*pod), nil
	}
	list, err := t.kube.CoreV1().Pods(args.Namespace).List(ctx, metav1.ListOptions{LabelSelector: args.LabelSelector})
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(list.Items))
	for _, pod := range list.Items {
		out = append(out, summarizePod(pod))
	}
	return map[string]any{"count": len(out), "pods": out}, nil
}

func summarizePod(p corev1.Pod) map[string]any {
	readyCount := 0
	var restarts int32
	containers := make([]map[string]any, 0, len(p.Status.ContainerStatuses))
	for _, cs := range p.Status.ContainerStatuses {
		if cs.Ready {
			readyCount++
		}
		restarts += cs.RestartCount
		entry := map[string]any{
			"name":     cs.Name,
			"ready":    cs.Ready,
			"restarts": cs.RestartCount,
		}
		if cs.State.Waiting != nil {
			entry["waiting_reason"] = cs.State.Waiting.Reason
			entry["waiting_message"] = cs.State.Waiting.Message
		}
		if cs.State.Terminated != nil {
			entry["terminated_reason"] = cs.State.Terminated.Reason
			entry["exit_code"] = cs.State.Terminated.ExitCode
		}
		containers = append(containers, entry)
	}
	return map[string]any{
		"name":       p.Name,
		"namespace":  p.Namespace,
		"phase":      string(p.Status.Phase),
		"ready":      fmt.Sprintf("%d/%d", readyCount, len(p.Spec.Containers)),
		"restarts":   restarts,
		"node":       p.Spec.NodeName,
		"pod_ip":     p.Status.PodIP,
		"created_at": p.CreationTimestamp.UTC().Format(time.RFC3339),
		"containers": containers,
	}
}

func (t *tier0Toolset) getWorkloads(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Kind          string `json:"kind"`
		Namespace     string `json:"namespace"`
		Name          string `json:"name"`
		LabelSelector string `json:"label_selector"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := checkNamespaceAllowed(ctx, args.Namespace); err != nil {
		return nil, err
	}
	kind := strings.ToLower(strings.TrimSpace(args.Kind))
	opts := metav1.ListOptions{LabelSelector: args.LabelSelector}
	switch kind {
	case "deployment", "deployments":
		if args.Name != "" {
			if args.Namespace == "" {
				return nil, fmt.Errorf("%w: namespace is required when name is set", errRequiredArg)
			}
			d, err := t.kube.AppsV1().Deployments(args.Namespace).Get(ctx, args.Name, metav1.GetOptions{})
			if err != nil {
				return nil, err
			}
			return map[string]any{"name": d.Name, "namespace": d.Namespace, "replicas": d.Status.Replicas, "ready": d.Status.ReadyReplicas, "available": d.Status.AvailableReplicas, "conditions": d.Status.Conditions}, nil
		}
		list, err := t.kube.AppsV1().Deployments(args.Namespace).List(ctx, opts)
		if err != nil {
			return nil, err
		}
		items := make([]map[string]any, 0, len(list.Items))
		for _, d := range list.Items {
			items = append(items, map[string]any{"name": d.Name, "namespace": d.Namespace, "replicas": d.Status.Replicas, "ready": d.Status.ReadyReplicas, "available": d.Status.AvailableReplicas})
		}
		return map[string]any{"kind": "deployments", "count": len(items), "items": items}, nil
	case "statefulset", "statefulsets":
		list, err := t.kube.AppsV1().StatefulSets(args.Namespace).List(ctx, opts)
		if err != nil {
			return nil, err
		}
		items := make([]map[string]any, 0, len(list.Items))
		for _, s := range list.Items {
			if args.Name != "" && s.Name != args.Name {
				continue
			}
			items = append(items, map[string]any{"name": s.Name, "namespace": s.Namespace, "replicas": s.Status.Replicas, "ready": s.Status.ReadyReplicas})
		}
		return map[string]any{"kind": "statefulsets", "count": len(items), "items": items}, nil
	case "daemonset", "daemonsets":
		list, err := t.kube.AppsV1().DaemonSets(args.Namespace).List(ctx, opts)
		if err != nil {
			return nil, err
		}
		items := make([]map[string]any, 0, len(list.Items))
		for _, ds := range list.Items {
			if args.Name != "" && ds.Name != args.Name {
				continue
			}
			items = append(items, map[string]any{"name": ds.Name, "namespace": ds.Namespace, "desired": ds.Status.DesiredNumberScheduled, "ready": ds.Status.NumberReady})
		}
		return map[string]any{"kind": "daemonsets", "count": len(items), "items": items}, nil
	case "replicaset", "replicasets":
		list, err := t.kube.AppsV1().ReplicaSets(args.Namespace).List(ctx, opts)
		if err != nil {
			return nil, err
		}
		items := make([]map[string]any, 0, len(list.Items))
		for _, rs := range list.Items {
			if args.Name != "" && rs.Name != args.Name {
				continue
			}
			items = append(items, map[string]any{"name": rs.Name, "namespace": rs.Namespace, "replicas": rs.Status.Replicas, "ready": rs.Status.ReadyReplicas})
		}
		return map[string]any{"kind": "replicasets", "count": len(items), "items": items}, nil
	case "job", "jobs":
		list, err := t.kube.BatchV1().Jobs(args.Namespace).List(ctx, opts)
		if err != nil {
			return nil, err
		}
		items := make([]map[string]any, 0, len(list.Items))
		for _, j := range list.Items {
			if args.Name != "" && j.Name != args.Name {
				continue
			}
			items = append(items, map[string]any{"name": j.Name, "namespace": j.Namespace, "active": j.Status.Active, "succeeded": j.Status.Succeeded, "failed": j.Status.Failed})
		}
		return map[string]any{"kind": "jobs", "count": len(items), "items": items}, nil
	case "cronjob", "cronjobs":
		list, err := t.kube.BatchV1().CronJobs(args.Namespace).List(ctx, opts)
		if err != nil {
			return nil, err
		}
		items := make([]map[string]any, 0, len(list.Items))
		for _, cj := range list.Items {
			if args.Name != "" && cj.Name != args.Name {
				continue
			}
			items = append(items, map[string]any{"name": cj.Name, "namespace": cj.Namespace, "schedule": cj.Spec.Schedule, "suspend": cj.Spec.Suspend != nil && *cj.Spec.Suspend})
		}
		return map[string]any{"kind": "cronjobs", "count": len(items), "items": items}, nil
	default:
		return nil, fmt.Errorf("unsupported workload kind %q", args.Kind)
	}
}

func (t *tier0Toolset) getNodes(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Name          string `json:"name"`
		LabelSelector string `json:"label_selector"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := checkNamespaceAllowed(ctx, ""); err != nil {
		return nil, err
	}
	if args.Name != "" {
		n, err := t.kube.CoreV1().Nodes().Get(ctx, args.Name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
		return summarizeNode(*n), nil
	}
	list, err := t.kube.CoreV1().Nodes().List(ctx, metav1.ListOptions{LabelSelector: args.LabelSelector})
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(list.Items))
	for _, n := range list.Items {
		items = append(items, summarizeNode(n))
	}
	return map[string]any{"count": len(items), "nodes": items}, nil
}

func summarizeNode(n corev1.Node) map[string]any {
	conds := make([]map[string]any, 0, len(n.Status.Conditions))
	ready := false
	for _, c := range n.Status.Conditions {
		if c.Type == corev1.NodeReady && c.Status == corev1.ConditionTrue {
			ready = true
		}
		conds = append(conds, map[string]any{
			"type":    string(c.Type),
			"status":  string(c.Status),
			"reason":  c.Reason,
			"message": c.Message,
		})
	}
	return map[string]any{
		"name":            n.Name,
		"ready":           ready,
		"unschedulable":   n.Spec.Unschedulable,
		"kubelet_version": n.Status.NodeInfo.KubeletVersion,
		"taints":          n.Spec.Taints,
		"allocatable":     n.Status.Allocatable,
		"conditions":      conds,
	}
}

func (t *tier0Toolset) getServices(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Namespace     string `json:"namespace"`
		Name          string `json:"name"`
		LabelSelector string `json:"label_selector"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := checkNamespaceAllowed(ctx, args.Namespace); err != nil {
		return nil, err
	}
	list, err := t.kube.CoreV1().Services(args.Namespace).List(ctx, metav1.ListOptions{LabelSelector: args.LabelSelector})
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(list.Items))
	for _, svc := range list.Items {
		if args.Name != "" && svc.Name != args.Name {
			continue
		}
		items = append(items, map[string]any{
			"name":       svc.Name,
			"namespace":  svc.Namespace,
			"type":       string(svc.Spec.Type),
			"cluster_ip": svc.Spec.ClusterIP,
			"ports":      svc.Spec.Ports,
		})
	}
	return map[string]any{"count": len(items), "services": items}, nil
}

func (t *tier0Toolset) getStorage(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Kind      string `json:"kind"`
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	kind := strings.ToLower(strings.TrimSpace(args.Kind))
	if kind == "" {
		kind = "pvc"
	}
	switch kind {
	case "pvc", "pvcs", "persistentvolumeclaims":
		if err := checkNamespaceAllowed(ctx, args.Namespace); err != nil {
			return nil, err
		}
		list, err := t.kube.CoreV1().PersistentVolumeClaims(args.Namespace).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		items := make([]map[string]any, 0, len(list.Items))
		for _, pvc := range list.Items {
			if args.Name != "" && pvc.Name != args.Name {
				continue
			}
			sc := ""
			if pvc.Spec.StorageClassName != nil {
				sc = *pvc.Spec.StorageClassName
			}
			items = append(items, map[string]any{
				"name":          pvc.Name,
				"namespace":     pvc.Namespace,
				"phase":         string(pvc.Status.Phase),
				"storage_class": sc,
				"volume_name":   pvc.Spec.VolumeName,
				"capacity":      pvc.Status.Capacity,
			})
		}
		return map[string]any{"kind": "pvc", "count": len(items), "items": items}, nil
	case "pv", "pvs", "persistentvolumes":
		if err := checkNamespaceAllowed(ctx, ""); err != nil {
			return nil, err
		}
		list, err := t.kube.CoreV1().PersistentVolumes().List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		items := make([]map[string]any, 0, len(list.Items))
		for _, pv := range list.Items {
			if args.Name != "" && pv.Name != args.Name {
				continue
			}
			items = append(items, map[string]any{
				"name":          pv.Name,
				"phase":         string(pv.Status.Phase),
				"storage_class": pv.Spec.StorageClassName,
				"capacity":      pv.Spec.Capacity,
			})
		}
		return map[string]any{"kind": "pv", "count": len(items), "items": items}, nil
	default:
		return nil, fmt.Errorf("unsupported storage kind %q (use pvc or pv)", args.Kind)
	}
}

func (t *tier0Toolset) getCertificates(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Kind      string `json:"kind"`
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	kind := strings.ToLower(strings.TrimSpace(args.Kind))
	if kind == "" {
		kind = "certificates"
	}
	gvrMap := map[string]struct {
		gvr        schema.GroupVersionResource
		namespaced bool
	}{
		"certificates":        {gvr: schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}, namespaced: true},
		"certificaterequests": {gvr: schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "certificaterequests"}, namespaced: true},
		"issuers":             {gvr: schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "issuers"}, namespaced: true},
		"clusterissuers":      {gvr: schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "clusterissuers"}, namespaced: false},
		"orders":              {gvr: schema.GroupVersionResource{Group: "acme.cert-manager.io", Version: "v1", Resource: "orders"}, namespaced: true},
		"challenges":          {gvr: schema.GroupVersionResource{Group: "acme.cert-manager.io", Version: "v1", Resource: "challenges"}, namespaced: true},
	}
	target, ok := gvrMap[kind]
	if !ok {
		return nil, fmt.Errorf("unsupported cert-manager kind %q", kind)
	}
	if target.namespaced {
		if err := checkNamespaceAllowed(ctx, args.Namespace); err != nil {
			return nil, err
		}
	} else {
		if err := checkNamespaceAllowed(ctx, ""); err != nil {
			return nil, err
		}
	}
	return t.listDynamicSummary(ctx, target.gvr, target.namespaced, args.Namespace, args.Name)
}

func (t *tier0Toolset) getExternalSecrets(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Kind      string `json:"kind"`
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	kind := strings.ToLower(strings.TrimSpace(args.Kind))
	if kind == "" {
		kind = "externalsecrets"
	}
	var namespaced bool
	switch kind {
	case "externalsecrets", "secretstores":
		namespaced = true
	case "clustersecretstores":
		namespaced = false
	default:
		return nil, fmt.Errorf("unsupported external-secrets kind %q", kind)
	}
	if namespaced {
		if err := checkNamespaceAllowed(ctx, args.Namespace); err != nil {
			return nil, err
		}
	} else {
		if err := checkNamespaceAllowed(ctx, ""); err != nil {
			return nil, err
		}
	}
	gvr := schema.GroupVersionResource{Group: "external-secrets.io", Version: "v1beta1", Resource: kind}
	res, err := t.listDynamicSummary(ctx, gvr, namespaced, args.Namespace, args.Name)
	if err != nil {
		gvrV1 := schema.GroupVersionResource{Group: "external-secrets.io", Version: "v1", Resource: kind}
		if resV1, errV1 := t.listDynamicSummary(ctx, gvrV1, namespaced, args.Namespace, args.Name); errV1 == nil {
			return resV1, nil
		}
		return nil, err
	}
	return res, nil
}

func (t *tier0Toolset) getLogs(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Namespace string `json:"namespace"`
		Pod       string `json:"pod"`
		Container string `json:"container"`
		TailLines int64  `json:"tail_lines"`
		Previous  bool   `json:"previous"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if args.Namespace == "" || args.Pod == "" {
		return nil, fmt.Errorf("%w: namespace and pod are required", errRequiredArg)
	}
	if err := checkNamespaceAllowed(ctx, args.Namespace); err != nil {
		return nil, err
	}
	tail := args.TailLines
	if tail <= 0 {
		tail = 100
	}
	if tail > maxLogTailLines {
		tail = maxLogTailLines
	}
	limitBytes := maxLogBytes
	stream, err := t.kube.CoreV1().Pods(args.Namespace).GetLogs(args.Pod, &corev1.PodLogOptions{
		Container:  args.Container,
		TailLines:  &tail,
		Previous:   args.Previous,
		LimitBytes: &limitBytes,
	}).Stream(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Close() }()
	data, err := io.ReadAll(io.LimitReader(stream, maxLogBytes))
	if err != nil {
		return nil, err
	}
	return string(data), nil
}

func (t *tier0Toolset) getEvents(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Namespace      string `json:"namespace"`
		InvolvedObject string `json:"involved_object"`
		Type           string `json:"type"`
		Limit          int    `json:"limit"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := checkNamespaceAllowed(ctx, args.Namespace); err != nil {
		return nil, err
	}
	limit := args.Limit
	if limit <= 0 {
		limit = defaultEvents
	}
	if limit > 200 {
		limit = 200
	}
	list, err := t.kube.CoreV1().Events(args.Namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	items := list.Items
	sort.Slice(items, func(i, j int) bool {
		ti := eventTimestamp(items[i])
		tj := eventTimestamp(items[j])
		return ti.After(tj)
	})
	out := make([]map[string]any, 0, min(limit, len(items)))
	for _, ev := range items {
		if args.Type != "" && !strings.EqualFold(ev.Type, args.Type) {
			continue
		}
		if args.InvolvedObject != "" && !strings.Contains(strings.ToLower(ev.InvolvedObject.Name), strings.ToLower(args.InvolvedObject)) {
			continue
		}
		out = append(out, map[string]any{
			"namespace":       ev.Namespace,
			"type":            ev.Type,
			"reason":          ev.Reason,
			"message":         ev.Message,
			"count":           ev.Count,
			"involved_object": fmt.Sprintf("%s/%s", ev.InvolvedObject.Kind, ev.InvolvedObject.Name),
			"last_seen":       eventTimestamp(ev).UTC().Format(time.RFC3339),
		})
		if len(out) >= limit {
			break
		}
	}
	return map[string]any{"count": len(out), "events": out}, nil
}

func eventTimestamp(ev corev1.Event) time.Time {
	if !ev.LastTimestamp.IsZero() {
		return ev.LastTimestamp.Time
	}
	if !ev.EventTime.IsZero() {
		return ev.EventTime.Time
	}
	return ev.CreationTimestamp.Time
}

func (t *tier0Toolset) fluxStatus(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Kind      string `json:"kind"`
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := checkNamespaceAllowed(ctx, args.Namespace); err != nil {
		return nil, err
	}
	kind := strings.ToLower(strings.TrimSpace(args.Kind))
	if kind == "" {
		kind = "all"
	}
	fluxGVRs := map[string]schema.GroupVersionResource{
		"kustomizations":   {Group: "kustomize.toolkit.fluxcd.io", Version: "v1", Resource: "kustomizations"},
		"helmreleases":     {Group: "helm.toolkit.fluxcd.io", Version: "v2", Resource: "helmreleases"},
		"gitrepositories":  {Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "gitrepositories"},
		"helmrepositories": {Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "helmrepositories"},
		"helmcharts":       {Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "helmcharts"},
		"ocirepositories":  {Group: "source.toolkit.fluxcd.io", Version: "v1beta2", Resource: "ocirepositories"},
	}
	if kind != "all" {
		gvr, ok := fluxGVRs[kind]
		if !ok {
			return nil, fmt.Errorf("unsupported flux kind %q", kind)
		}
		return t.listDynamicSummary(ctx, gvr, true, args.Namespace, args.Name)
	}
	result := make(map[string]any, len(fluxGVRs))
	for k, gvr := range fluxGVRs {
		res, err := t.listDynamicSummary(ctx, gvr, true, args.Namespace, "")
		if err != nil {
			result[k] = map[string]any{"error": err.Error()}
			continue
		}
		result[k] = res
	}
	return result, nil
}

func (t *tier0Toolset) cephStatusReadonly(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	ns := strings.TrimSpace(args.Namespace)
	if ns == "" {
		ns = "rook-ceph"
	}
	if err := checkNamespaceAllowed(ctx, ns); err != nil {
		return nil, err
	}
	if t.dyn == nil {
		return nil, fmt.Errorf("dynamic kubernetes client is not configured")
	}

	clusterGVR := schema.GroupVersionResource{Group: "ceph.rook.io", Version: "v1", Resource: "cephclusters"}
	clusterList, err := t.dyn.Resource(clusterGVR).Namespace(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	clusters := make([]map[string]any, 0, len(clusterList.Items))
	for _, item := range clusterList.Items {
		if args.Name != "" && item.GetName() != args.Name {
			continue
		}
		status, _, _ := unstructured.NestedMap(item.Object, "status")
		clusters = append(clusters, map[string]any{
			"name":      item.GetName(),
			"namespace": item.GetNamespace(),
			"phase":     status["phase"],
			"state":     status["state"],
			"message":   status["message"],
			"ceph":      status["ceph"],
			"storage":   status["storage"],
		})
	}

	out := map[string]any{
		"namespace": ns,
		"clusters":  clusters,
	}
	for _, resName := range []string{"cephblockpools", "cephfilesystems", "cephobjectstores"} {
		gvr := schema.GroupVersionResource{Group: "ceph.rook.io", Version: "v1", Resource: resName}
		if summary, err := t.listDynamicSummary(ctx, gvr, true, ns, ""); err == nil {
			out[resName] = summary
		}
	}
	return out, nil
}

func (t *tier0Toolset) listDynamicSummary(ctx context.Context, gvr schema.GroupVersionResource, namespaced bool, namespace, name string) (map[string]any, error) {
	if t.dyn == nil {
		return nil, fmt.Errorf("dynamic kubernetes client is not configured")
	}
	var list *unstructured.UnstructuredList
	var err error
	if namespaced {
		list, err = t.dyn.Resource(gvr).Namespace(namespace).List(ctx, metav1.ListOptions{})
	} else {
		list, err = t.dyn.Resource(gvr).List(ctx, metav1.ListOptions{})
	}
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(list.Items))
	for _, obj := range list.Items {
		if name != "" && obj.GetName() != name {
			continue
		}
		items = append(items, summarizeUnstructured(obj))
	}
	return map[string]any{
		"resource": gvr.Resource,
		"count":    len(items),
		"items":    items,
	}, nil
}

func summarizeUnstructured(obj unstructured.Unstructured) map[string]any {
	entry := map[string]any{
		"name":      obj.GetName(),
		"namespace": obj.GetNamespace(),
	}
	if suspended, found, _ := unstructured.NestedBool(obj.Object, "spec", "suspend"); found {
		entry["suspended"] = suspended
	}
	if phase, found, _ := unstructured.NestedString(obj.Object, "status", "phase"); found && phase != "" {
		entry["phase"] = phase
	}
	if rev, found, _ := unstructured.NestedString(obj.Object, "status", "lastAppliedRevision"); found && rev != "" {
		entry["last_applied_revision"] = rev
	}
	if conds, found, _ := unstructured.NestedSlice(obj.Object, "status", "conditions"); found {
		summarized := make([]map[string]any, 0, len(conds))
		for _, rawCond := range conds {
			m, ok := rawCond.(map[string]any)
			if !ok {
				continue
			}
			summarized = append(summarized, map[string]any{
				"type":    m["type"],
				"status":  m["status"],
				"reason":  m["reason"],
				"message": m["message"],
			})
		}
		entry["conditions"] = summarized
	}
	return entry
}

func objectSchema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{
		"type":       "object",
		"properties": props,
	}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func stringProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}
