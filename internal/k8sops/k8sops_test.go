package k8sops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8sfake "k8s.io/client-go/kubernetes/fake"
)

func newTestServer(t *testing.T, maxTier int, readyFn func(context.Context) error) *Server {
	t.Helper()

	kube := k8sfake.NewClientset(
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Name: "rook-ceph-osd-0", Namespace: "rook-ceph", Labels: map[string]string{"app": "rook-ceph-osd"}},
			Spec:       corev1.PodSpec{NodeName: "node-1", Containers: []corev1.Container{{Name: "osd"}}},
			Status: corev1.PodStatus{
				Phase: corev1.PodRunning,
				PodIP: "10.0.0.10",
				ContainerStatuses: []corev1.ContainerStatus{
					{Name: "osd", Ready: true, RestartCount: 2},
				},
			},
		},
		&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Name: "kustomize-controller", Namespace: "flux-system"},
			Status:     appsv1.DeploymentStatus{Replicas: 1, ReadyReplicas: 1, AvailableReplicas: 1},
		},
		&corev1.Node{
			ObjectMeta: metav1.ObjectMeta{Name: "node-1"},
			Status: corev1.NodeStatus{
				Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: corev1.ConditionTrue}},
			},
		},
		&corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Name: "ev-1", Namespace: "rook-ceph"},
			Type:           "Warning",
			Reason:         "BackOff",
			Message:        "Back-off restarting failed container",
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "rook-ceph-osd-0"},
			LastTimestamp:  metav1.NewTime(time.Now().UTC()),
		},
	)

	scheme := runtime.NewScheme()
	gvrToListKind := map[schema.GroupVersionResource]string{
		{Group: "kustomize.toolkit.fluxcd.io", Version: "v1", Resource: "kustomizations"}:     "KustomizationList",
		{Group: "helm.toolkit.fluxcd.io", Version: "v2", Resource: "helmreleases"}:            "HelmReleaseList",
		{Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "gitrepositories"}:       "GitRepositoryList",
		{Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "helmrepositories"}:      "HelmRepositoryList",
		{Group: "source.toolkit.fluxcd.io", Version: "v1", Resource: "helmcharts"}:            "HelmChartList",
		{Group: "source.toolkit.fluxcd.io", Version: "v1beta2", Resource: "ocirepositories"}:  "OCIRepositoryList",
		{Group: "ceph.rook.io", Version: "v1", Resource: "cephclusters"}:                      "CephClusterList",
		{Group: "ceph.rook.io", Version: "v1", Resource: "cephblockpools"}:                    "CephBlockPoolList",
		{Group: "ceph.rook.io", Version: "v1", Resource: "cephfilesystems"}:                   "CephFilesystemList",
		{Group: "ceph.rook.io", Version: "v1", Resource: "cephobjectstores"}:                  "CephObjectStoreList",
		{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}:                   "CertificateList",
		{Group: "external-secrets.io", Version: "v1beta1", Resource: "externalsecrets"}:       "ExternalSecretList",
	}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, gvrToListKind,
		&unstructured.Unstructured{
			Object: map[string]any{
				"apiVersion": "kustomize.toolkit.fluxcd.io/v1",
				"kind":       "Kustomization",
				"metadata":   map[string]any{"name": "flux-system", "namespace": "flux-system"},
				"status": map[string]any{
					"lastAppliedRevision": "main@sha1:abc123",
					"conditions": []any{
						map[string]any{"type": "Ready", "status": "True", "reason": "ReconciliationSucceeded"},
					},
				},
			},
		},
		&unstructured.Unstructured{
			Object: map[string]any{
				"apiVersion": "ceph.rook.io/v1",
				"kind":       "CephCluster",
				"metadata":   map[string]any{"name": "rook-ceph", "namespace": "rook-ceph"},
				"status": map[string]any{
					"phase": "Ready",
					"ceph":  map[string]any{"health": "HEALTH_WARN"},
				},
			},
		},
		&unstructured.Unstructured{
			Object: map[string]any{
				"apiVersion": "cert-manager.io/v1",
				"kind":       "Certificate",
				"metadata":   map[string]any{"name": "ingress-tls", "namespace": "default"},
				"status": map[string]any{
					"conditions": []any{
						map[string]any{"type": "Ready", "status": "True"},
					},
				},
			},
		},
		&unstructured.Unstructured{
			Object: map[string]any{
				"apiVersion": "external-secrets.io/v1beta1",
				"kind":       "ExternalSecret",
				"metadata":   map[string]any{"name": "app-secret", "namespace": "default"},
				"status": map[string]any{
					"conditions": []any{
						map[string]any{"type": "Ready", "status": "True"},
					},
				},
			},
		},
	)

	tools := append(Tier0Tools(KubeClients{Kube: kube, Dynamic: dyn}), ToolDefinition{
		Name:        "flux_reconcile",
		Description: "Tier 1 test tool",
		Tier:        1,
		InputSchema: objectSchema(map[string]any{}),
		Handler:     func(context.Context, json.RawMessage) (any, error) { return "reconciled", nil },
	})

	return NewServer(Options{
		MaxTier: maxTier,
		Tools:   tools,
		Ready:   readyFn,
	})
}

func postRPC(t *testing.T, srv http.Handler, body any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	srv.ServeHTTP(rec, req)
	return rec
}

func TestHealthAndReadyz(t *testing.T) {
	srv := newTestServer(t, 0, nil)
	for _, path := range []string{"/healthz", "/readyz"} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		assert.Equal(t, http.StatusOK, rec.Code)
	}

	unready := newTestServer(t, 0, func(context.Context) error { return errors.New("api unreachable") })
	rec := httptest.NewRecorder()
	unready.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
}

func TestMCPProtocolAndTierEnforcement(t *testing.T) {
	srv := newTestServer(t, 0, nil)

	// initialize
	rec := postRPC(t, srv, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params":  map[string]any{"protocolVersion": "2025-03-26"},
	})
	assert.Equal(t, http.StatusOK, rec.Code)
	var initResp jsonRPCResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &initResp))
	assert.Nil(t, initResp.Error)

	// notifications/initialized -> 202 Accepted
	rec = postRPC(t, srv, map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/initialized",
	})
	assert.Equal(t, http.StatusAccepted, rec.Code)

	// tools/list only includes Tier 0 tools
	rec = postRPC(t, srv, map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/list",
	})
	assert.Equal(t, http.StatusOK, rec.Code)
	var listResp struct {
		Result struct {
			Tools []ToolDefinition `json:"tools"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &listResp))
	names := make([]string, 0, len(listResp.Result.Tools))
	for _, tool := range listResp.Result.Tools {
		names = append(names, tool.Name)
	}
	assert.Contains(t, names, "k8s_get_pods")
	assert.Contains(t, names, "flux_status")
	assert.Contains(t, names, "ceph_status_readonly")
	assert.NotContains(t, names, "flux_reconcile")

	// Calling Tier 1 tool when MaxTier=0 is rejected
	rec = postRPC(t, srv, map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/call",
		"params":  map[string]any{"name": "flux_reconcile", "arguments": map[string]any{}},
	})
	assert.Equal(t, http.StatusOK, rec.Code)
	var blockedResp jsonRPCResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &blockedResp))
	require.NotNil(t, blockedResp.Error)
	assert.Contains(t, blockedResp.Error.Message, "exceeds max tier")
}

func TestTier0ToolsExecution(t *testing.T) {
	srv := newTestServer(t, 0, nil)

	cases := []struct {
		tool     string
		args     map[string]any
		contains string
	}{
		{tool: "k8s_get_pods", args: map[string]any{"namespace": "rook-ceph"}, contains: "rook-ceph-osd-0"},
		{tool: "k8s_get_workloads", args: map[string]any{"kind": "deployments", "namespace": "flux-system"}, contains: "kustomize-controller"},
		{tool: "k8s_get_nodes", args: map[string]any{}, contains: "node-1"},
		{tool: "k8s_events", args: map[string]any{"namespace": "rook-ceph", "type": "Warning"}, contains: "BackOff"},
		{tool: "flux_status", args: map[string]any{"kind": "kustomizations", "namespace": "flux-system"}, contains: "main@sha1:abc123"},
		{tool: "ceph_status_readonly", args: map[string]any{"namespace": "rook-ceph"}, contains: "HEALTH_WARN"},
		{tool: "k8s_get_certificates", args: map[string]any{"namespace": "default"}, contains: "ingress-tls"},
		{tool: "k8s_get_external_secrets", args: map[string]any{"namespace": "default"}, contains: "app-secret"},
	}

	for _, tc := range cases {
		t.Run(tc.tool, func(t *testing.T) {
			rec := postRPC(t, srv, map[string]any{
				"jsonrpc": "2.0",
				"id":      10,
				"method":  "tools/call",
				"params":  map[string]any{"name": tc.tool, "arguments": tc.args},
			})
			assert.Equal(t, http.StatusOK, rec.Code)
			assert.Contains(t, rec.Body.String(), tc.contains)
		})
	}
}
