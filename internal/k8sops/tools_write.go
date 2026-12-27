package k8sops

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

// AllTools returns Tier 0 (read-only), Tier 1 (safe idempotent remediation),
// and Tier 2 (high-risk approval-gated) tools. Runtime exposure is gated by MaxTier.
func AllTools(clients KubeClients) []ToolDefinition {
	tools := Tier0Tools(clients)
	tools = append(tools, Tier1Tools(clients)...)
	tools = append(tools, Tier2Tools(clients)...)
	return tools
}

// Tier1Tools constructs Phase 2 safe, idempotent remediation tools.
func Tier1Tools(clients KubeClients) []ToolDefinition {
	w := &writeToolset{kube: clients.Kube, dyn: clients.Dynamic}
	return []ToolDefinition{
		{
			Name:        "flux_reconcile",
			Description: "Trigger immediate Flux reconciliation by patching reconcile.fluxcd.io/requestedAt on a Kustomization, HelmRelease, GitRepository, HelmRepository, or OCIRepository.",
			Tier:        1,
			InputSchema: objectSchema(map[string]any{
				"kind":      stringProp("Flux resource kind: kustomizations, helmreleases, gitrepositories, helmrepositories, or ocirepositories."),
				"namespace": stringProp("Target namespace."),
				"name":      stringProp("Target resource name."),
			}, "kind", "namespace", "name"),
			Handler: w.fluxReconcile,
		},
		{
			Name:        "eso_force_sync",
			Description: "Trigger immediate ExternalSecret refresh by patching the force-sync annotation.",
			Tier:        1,
			InputSchema: objectSchema(map[string]any{
				"namespace": stringProp("Target namespace."),
				"name":      stringProp("ExternalSecret name."),
			}, "namespace", "name"),
			Handler: w.esoForceSync,
		},
	}
}

// Tier2Tools constructs Phase 3 high-risk approval-gated tools.
func Tier2Tools(clients KubeClients) []ToolDefinition {
	w := &writeToolset{kube: clients.Kube, dyn: clients.Dynamic}
	return []ToolDefinition{
		{
			Name:        "k8s_rollout_restart",
			Description: "Trigger a rolling restart on a Deployment, StatefulSet, or DaemonSet by patching spec.template.metadata.annotations[kubectl.kubernetes.io/restartedAt].",
			Tier:        2,
			InputSchema: objectSchema(map[string]any{
				"kind":      stringProp("Workload kind: deployment, statefulset, or daemonset."),
				"namespace": stringProp("Target namespace."),
				"name":      stringProp("Workload name."),
			}, "kind", "namespace", "name"),
			Handler: w.rolloutRestart,
		},
		{
			Name:        "k8s_delete_pod",
			Description: "Delete a single Pod by namespace and name.",
			Tier:        2,
			InputSchema: objectSchema(map[string]any{
				"namespace": stringProp("Pod namespace."),
				"name":      stringProp("Pod name."),
			}, "namespace", "name"),
			Handler: w.deletePod,
		},
		{
			Name:        "k8s_scale",
			Description: "Scale a Deployment or StatefulSet to the specified non-negative replica count.",
			Tier:        2,
			InputSchema: objectSchema(map[string]any{
				"kind":      stringProp("Workload kind: deployment or statefulset."),
				"namespace": stringProp("Target namespace."),
				"name":      stringProp("Workload name."),
				"replicas":  map[string]any{"type": "integer", "description": "Desired replica count (>= 0)."},
			}, "kind", "namespace", "name", "replicas"),
			Handler: w.scaleWorkload,
		},
		{
			Name:        "k8s_cordon_drain",
			Description: "Cordon or uncordon a Kubernetes Node by updating spec.unschedulable.",
			Tier:        2,
			InputSchema: objectSchema(map[string]any{
				"node":   stringProp("Target Node name."),
				"action": stringProp("cordon (default) or uncordon."),
			}, "node"),
			Handler: w.cordonNode,
		},
		{
			Name:        "cert_force_reissue",
			Description: "Trigger cert-manager Certificate re-issuance via annotation patch.",
			Tier:        2,
			InputSchema: objectSchema(map[string]any{
				"namespace": stringProp("Certificate namespace."),
				"name":      stringProp("Certificate name."),
			}, "namespace", "name"),
			Handler: w.certForceReissue,
		},
		{
			Name:        "ceph_ops_restart_mgr",
			Description: "Safely rollout-restart rook-ceph-mgr-* Deployment(s) in the rook-ceph namespace.",
			Tier:        2,
			InputSchema: objectSchema(map[string]any{
				"namespace": stringProp("Rook-Ceph namespace (default: rook-ceph)."),
				"name":      stringProp("Optional specific rook-ceph-mgr-* Deployment name."),
			}),
			Handler: w.cephOpsRestartMgr,
		},
	}
}

type writeToolset struct {
	kube kubernetes.Interface
	dyn  dynamic.Interface
}

func (w *writeToolset) fluxReconcile(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Kind      string `json:"kind"`
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	args.Namespace = strings.TrimSpace(args.Namespace)
	args.Name = strings.TrimSpace(args.Name)
	kind := strings.ToLower(strings.TrimSpace(args.Kind))
	recordAuditTarget(ctx, args.Namespace, kind+"/"+args.Name)
	if args.Namespace == "" || args.Name == "" || kind == "" {
		return nil, fmt.Errorf("%w: kind, namespace, and name are required", errRequiredArg)
	}
	if err := checkNamespaceAllowed(ctx, args.Namespace); err != nil {
		return nil, err
	}
	if w.dyn == nil {
		return nil, fmt.Errorf("dynamic kubernetes client is not configured")
	}

	gvrMap := map[string]schema.GroupVersionResource{
		"kustomization":    {Group: "kustomize.toolkit.fluxcd.io", Version: "v1", Resource: "kustomizations"},
		"kustomizations":   {Group: "kustomize.toolkit.fluxcd.io", Version: "v1", Resource: "kustomizations"},
		"helmrelease":      {Group: "helm.toolkit.fluxcd.io", Version: "v2", Resource: "helmreleases"},
		"helmreleases":     {Group: "helm.toolkit.fluxcd.io", Version: "v2", Resource: "helmreleases"},
		"gitrepository":    {Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "gitrepositories"},
		"gitrepositories":  {Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "gitrepositories"},
		"helmrepository":   {Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "helmrepositories"},
		"helmrepositories": {Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "helmrepositories"},
		"ocirepository":    {Group: "source.toolkit.fluxcd.io", Version: "v1beta2", Resource: "ocirepositories"},
		"ocirepositories":  {Group: "source.toolkit.fluxcd.io", Version: "v1beta2", Resource: "ocirepositories"},
	}
	gvr, ok := gvrMap[kind]
	if !ok {
		return nil, fmt.Errorf("unsupported flux kind %q", args.Kind)
	}

	requestedAt := time.Now().UTC().Format(time.RFC3339Nano)
	patchBytes, err := json.Marshal(map[string]any{
		"metadata": map[string]any{
			"annotations": map[string]any{
				"reconcile.fluxcd.io/requestedAt": requestedAt,
			},
		},
	})
	if err != nil {
		return nil, err
	}
	if _, err := w.dyn.Resource(gvr).Namespace(args.Namespace).Patch(ctx, args.Name, types.MergePatchType, patchBytes, metav1.PatchOptions{}); err != nil {
		return nil, err
	}
	return map[string]any{
		"status":       "reconcile_requested",
		"resource":     gvr.Resource,
		"namespace":    args.Namespace,
		"name":         args.Name,
		"requested_at": requestedAt,
	}, nil
}

func (w *writeToolset) esoForceSync(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	args.Namespace = strings.TrimSpace(args.Namespace)
	args.Name = strings.TrimSpace(args.Name)
	recordAuditTarget(ctx, args.Namespace, "externalsecret/"+args.Name)
	if args.Namespace == "" || args.Name == "" {
		return nil, fmt.Errorf("%w: namespace and name are required", errRequiredArg)
	}
	if err := checkNamespaceAllowed(ctx, args.Namespace); err != nil {
		return nil, err
	}
	if w.dyn == nil {
		return nil, fmt.Errorf("dynamic kubernetes client is not configured")
	}

	ts := strconv.FormatInt(time.Now().UTC().Unix(), 10)
	patchBytes, err := json.Marshal(map[string]any{
		"metadata": map[string]any{
			"annotations": map[string]any{
				"force-sync": ts,
			},
		},
	})
	if err != nil {
		return nil, err
	}
	gvrBeta := schema.GroupVersionResource{Group: "external-secrets.io", Version: "v1beta1", Resource: "externalsecrets"}
	if _, err := w.dyn.Resource(gvrBeta).Namespace(args.Namespace).Patch(ctx, args.Name, types.MergePatchType, patchBytes, metav1.PatchOptions{}); err != nil {
		gvrV1 := schema.GroupVersionResource{Group: "external-secrets.io", Version: "v1", Resource: "externalsecrets"}
		if _, errV1 := w.dyn.Resource(gvrV1).Namespace(args.Namespace).Patch(ctx, args.Name, types.MergePatchType, patchBytes, metav1.PatchOptions{}); errV1 != nil {
			return nil, err
		}
	}
	return map[string]any{
		"status":     "force_sync_requested",
		"namespace":  args.Namespace,
		"name":       args.Name,
		"force_sync": ts,
	}, nil
}

func (w *writeToolset) rolloutRestart(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Kind      string `json:"kind"`
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	args.Namespace = strings.TrimSpace(args.Namespace)
	args.Name = strings.TrimSpace(args.Name)
	kind := strings.ToLower(strings.TrimSpace(args.Kind))
	recordAuditTarget(ctx, args.Namespace, kind+"/"+args.Name)
	if args.Namespace == "" || args.Name == "" || kind == "" {
		return nil, fmt.Errorf("%w: kind, namespace, and name are required", errRequiredArg)
	}
	if err := checkNamespaceAllowed(ctx, args.Namespace); err != nil {
		return nil, err
	}

	restartedAt := time.Now().UTC().Format(time.RFC3339)
	patchBytes, err := json.Marshal(map[string]any{
		"spec": map[string]any{
			"template": map[string]any{
				"metadata": map[string]any{
					"annotations": map[string]any{
						"kubectl.kubernetes.io/restartedAt": restartedAt,
					},
				},
			},
		},
	})
	if err != nil {
		return nil, err
	}

	switch kind {
	case "deployment", "deployments":
		_, err = w.kube.AppsV1().Deployments(args.Namespace).Patch(ctx, args.Name, types.MergePatchType, patchBytes, metav1.PatchOptions{})
	case "statefulset", "statefulsets":
		_, err = w.kube.AppsV1().StatefulSets(args.Namespace).Patch(ctx, args.Name, types.MergePatchType, patchBytes, metav1.PatchOptions{})
	case "daemonset", "daemonsets":
		_, err = w.kube.AppsV1().DaemonSets(args.Namespace).Patch(ctx, args.Name, types.MergePatchType, patchBytes, metav1.PatchOptions{})
	default:
		return nil, fmt.Errorf("unsupported rollout restart kind %q", args.Kind)
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"status":       "restarted",
		"kind":         kind,
		"namespace":    args.Namespace,
		"name":         args.Name,
		"restarted_at": restartedAt,
	}, nil
}

func (w *writeToolset) deletePod(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	args.Namespace = strings.TrimSpace(args.Namespace)
	args.Name = strings.TrimSpace(args.Name)
	recordAuditTarget(ctx, args.Namespace, "pod/"+args.Name)
	if args.Namespace == "" || args.Name == "" {
		return nil, fmt.Errorf("%w: namespace and name are required", errRequiredArg)
	}
	if err := checkNamespaceAllowed(ctx, args.Namespace); err != nil {
		return nil, err
	}
	if err := w.kube.CoreV1().Pods(args.Namespace).Delete(ctx, args.Name, metav1.DeleteOptions{}); err != nil {
		return nil, err
	}
	return map[string]any{
		"status":    "deleted",
		"namespace": args.Namespace,
		"pod":       args.Name,
	}, nil
}

func (w *writeToolset) scaleWorkload(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Kind      string `json:"kind"`
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
		Replicas  *int32 `json:"replicas"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	args.Namespace = strings.TrimSpace(args.Namespace)
	args.Name = strings.TrimSpace(args.Name)
	kind := strings.ToLower(strings.TrimSpace(args.Kind))
	recordAuditTarget(ctx, args.Namespace, kind+"/"+args.Name)
	if args.Namespace == "" || args.Name == "" || kind == "" || args.Replicas == nil {
		return nil, fmt.Errorf("%w: kind, namespace, name, and replicas are required", errRequiredArg)
	}
	if *args.Replicas < 0 {
		return nil, fmt.Errorf("replicas must not be negative (got %d)", *args.Replicas)
	}
	if err := checkNamespaceAllowed(ctx, args.Namespace); err != nil {
		return nil, err
	}

	patchBytes, err := json.Marshal(map[string]any{
		"spec": map[string]any{
			"replicas": *args.Replicas,
		},
	})
	if err != nil {
		return nil, err
	}

	var oldReplicas int32
	switch kind {
	case "deployment", "deployments":
		cur, err := w.kube.AppsV1().Deployments(args.Namespace).Get(ctx, args.Name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
		if cur.Spec.Replicas != nil {
			oldReplicas = *cur.Spec.Replicas
		}
		if _, err := w.kube.AppsV1().Deployments(args.Namespace).Patch(ctx, args.Name, types.MergePatchType, patchBytes, metav1.PatchOptions{}); err != nil {
			return nil, err
		}
	case "statefulset", "statefulsets":
		cur, err := w.kube.AppsV1().StatefulSets(args.Namespace).Get(ctx, args.Name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
		if cur.Spec.Replicas != nil {
			oldReplicas = *cur.Spec.Replicas
		}
		if _, err := w.kube.AppsV1().StatefulSets(args.Namespace).Patch(ctx, args.Name, types.MergePatchType, patchBytes, metav1.PatchOptions{}); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unsupported scale kind %q (use deployment or statefulset)", args.Kind)
	}

	recordAuditTarget(ctx, args.Namespace, kind+"/"+args.Name, "old_replicas", oldReplicas, "new_replicas", *args.Replicas)
	return map[string]any{
		"status":       "scaled",
		"kind":         kind,
		"namespace":    args.Namespace,
		"name":         args.Name,
		"old_replicas": oldReplicas,
		"new_replicas": *args.Replicas,
	}, nil
}

func (w *writeToolset) cordonNode(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Node   string `json:"node"`
		Action string `json:"action"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	args.Node = strings.TrimSpace(args.Node)
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "cordon"
	}
	recordAuditTarget(ctx, "", "node/"+args.Node, "action", action)
	if args.Node == "" {
		return nil, fmt.Errorf("%w: node is required", errRequiredArg)
	}
	if err := checkNamespaceAllowed(ctx, ""); err != nil {
		return nil, err
	}
	var unschedulable bool
	switch action {
	case "cordon":
		unschedulable = true
	case "uncordon":
		unschedulable = false
	default:
		return nil, fmt.Errorf("unsupported action %q (use cordon or uncordon)", args.Action)
	}
	patchBytes, err := json.Marshal(map[string]any{
		"spec": map[string]any{
			"unschedulable": unschedulable,
		},
	})
	if err != nil {
		return nil, err
	}
	if _, err := w.kube.CoreV1().Nodes().Patch(ctx, args.Node, types.MergePatchType, patchBytes, metav1.PatchOptions{}); err != nil {
		return nil, err
	}
	return map[string]any{
		"status":        action + "ed",
		"node":          args.Node,
		"unschedulable": unschedulable,
	}, nil
}

func (w *writeToolset) certForceReissue(ctx context.Context, raw json.RawMessage) (any, error) {
	var args struct {
		Namespace string `json:"namespace"`
		Name      string `json:"name"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	args.Namespace = strings.TrimSpace(args.Namespace)
	args.Name = strings.TrimSpace(args.Name)
	recordAuditTarget(ctx, args.Namespace, "certificate/"+args.Name)
	if args.Namespace == "" || args.Name == "" {
		return nil, fmt.Errorf("%w: namespace and name are required", errRequiredArg)
	}
	if err := checkNamespaceAllowed(ctx, args.Namespace); err != nil {
		return nil, err
	}
	if w.dyn == nil {
		return nil, fmt.Errorf("dynamic kubernetes client is not configured")
	}

	requestedAt := time.Now().UTC().Format(time.RFC3339)
	patchBytes, err := json.Marshal(map[string]any{
		"metadata": map[string]any{
			"annotations": map[string]any{
				"cert-manager.io/issue-temporary-certificate":          "true",
				"k8s-ops-mcp.nakatanakatana.app/reissue-requested-at": requestedAt,
			},
		},
	})
	if err != nil {
		return nil, err
	}
	gvr := schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}
	if _, err := w.dyn.Resource(gvr).Namespace(args.Namespace).Patch(ctx, args.Name, types.MergePatchType, patchBytes, metav1.PatchOptions{}); err != nil {
		return nil, err
	}
	return map[string]any{
		"status":       "reissue_requested",
		"namespace":    args.Namespace,
		"certificate":  args.Name,
		"requested_at": requestedAt,
	}, nil
}

func (w *writeToolset) cephOpsRestartMgr(ctx context.Context, raw json.RawMessage) (any, error) {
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
	targetName := strings.TrimSpace(args.Name)
	recordAuditTarget(ctx, ns, "deployment/"+targetName)
	if err := checkNamespaceAllowed(ctx, ns); err != nil {
		return nil, err
	}

	var targets []string
	if targetName != "" {
		if !strings.HasPrefix(targetName, "rook-ceph-mgr-") {
			return nil, fmt.Errorf("ceph_ops_restart_mgr only permits rook-ceph-mgr-* deployments, got %q", targetName)
		}
		targets = []string{targetName}
	} else {
		list, err := w.kube.AppsV1().Deployments(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, err
		}
		for _, d := range list.Items {
			if strings.HasPrefix(d.Name, "rook-ceph-mgr-") {
				targets = append(targets, d.Name)
			}
		}
		if len(targets) == 0 {
			return nil, fmt.Errorf("no rook-ceph-mgr-* deployments found in namespace %q", ns)
		}
	}

	restartedAt := time.Now().UTC().Format(time.RFC3339)
	patchBytes, err := json.Marshal(map[string]any{
		"spec": map[string]any{
			"template": map[string]any{
				"metadata": map[string]any{
					"annotations": map[string]any{
						"kubectl.kubernetes.io/restartedAt": restartedAt,
					},
				},
			},
		},
	})
	if err != nil {
		return nil, err
	}

	for _, name := range targets {
		if _, err := w.kube.AppsV1().Deployments(ns).Patch(ctx, name, types.MergePatchType, patchBytes, metav1.PatchOptions{}); err != nil {
			return nil, err
		}
	}
	recordAuditTarget(ctx, ns, "deployment/"+strings.Join(targets, ","))
	return map[string]any{
		"status":       "restarted",
		"namespace":    ns,
		"deployments":  targets,
		"restarted_at": restartedAt,
	}, nil
}
