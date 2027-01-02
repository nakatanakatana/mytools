package k8sops

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestTier0NamespaceEnforcement(t *testing.T) {
	kube := fake.NewClientset(
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "p1", Namespace: "allowed-ns"}},
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "p2", Namespace: "kube-system"}},
		&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "node-1"}},
	)
	tools := Tier0Tools(KubeClients{Kube: kube})
	byName := make(map[string]ToolDefinition, len(tools))
	for _, td := range tools {
		byName[td.Name] = td
	}

	restrictedCtx := withAllowedNamespaces(context.Background(), []string{"allowed-ns"})

	// Allowed namespace succeeds
	if _, err := byName["k8s_get_pods"].Handler(restrictedCtx, json.RawMessage(`{"namespace":"allowed-ns"}`)); err != nil {
		t.Fatalf("expected allowed-ns getPods to succeed, got %v", err)
	}

	// Disallowed namespace fails
	if _, err := byName["k8s_get_pods"].Handler(restrictedCtx, json.RawMessage(`{"namespace":"kube-system"}`)); err == nil || !strings.Contains(err.Error(), "not in allowed namespaces") {
		t.Fatalf("expected disallowed namespace error, got %v", err)
	}

	// All-namespaces list fails when restricted
	if _, err := byName["k8s_get_pods"].Handler(restrictedCtx, json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "cluster-scoped") {
		t.Fatalf("expected cluster-scoped restriction error on empty namespace, got %v", err)
	}

	// Cluster-scoped k8s_get_nodes fails when restricted
	if _, err := byName["k8s_get_nodes"].Handler(restrictedCtx, json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "cluster-scoped") {
		t.Fatalf("expected cluster-scoped restriction error on getNodes, got %v", err)
	}

	// k8s_events, k8s_get_services, ceph_status_readonly (defaults to rook-ceph) fail when restricted
	if _, err := byName["k8s_events"].Handler(restrictedCtx, json.RawMessage(`{"namespace":"kube-system"}`)); err == nil {
		t.Fatalf("expected k8s_events to reject disallowed namespace")
	}
	if _, err := byName["k8s_get_services"].Handler(restrictedCtx, json.RawMessage(`{"namespace":"kube-system"}`)); err == nil {
		t.Fatalf("expected k8s_get_services to reject disallowed namespace")
	}
	if _, err := byName["ceph_status_readonly"].Handler(restrictedCtx, json.RawMessage(`{}`)); err == nil {
		t.Fatalf("expected ceph_status_readonly (default rook-ceph) to reject when restricted to allowed-ns")
	}
}

func TestServerAuthAndRequiredNamespaces(t *testing.T) {
	srv := NewServer(Options{
		MaxTier:                    0,
		Tools:                      Tier0Tools(KubeClients{Kube: fake.NewClientset()}),
		AuthToken:                  "super-secret",
		RequireAllowedNamespaces:   true,
		DisableLocalhostProtection: true,
	})

	body := bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	req := httptest.NewRequest(http.MethodPost, "/mcp", body)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	req.Header.Set("Authorization", "Bearer super-secret")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without %s when RequireAllowedNamespaces is true, got %d", HeaderAllowedNamespaces, rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	req.Header.Set("Authorization", "Bearer super-secret")
	req.Header.Set(HeaderAllowedNamespaces, "default")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid token and allowed namespaces, got %d: %s", rec.Code, rec.Body.String())
	}
}
