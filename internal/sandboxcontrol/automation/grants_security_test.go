package automation

import (
	"testing"
	"time"
)

func TestBuildGrantRequest_NamespaceValidationAndPolicyConfinement(t *testing.T) {
	// Malicious wildcard or comma-injected scope must be ignored
	req := buildGrantRequest(
		"automation",
		GrantPolicy{AllowedTools: []string{"k8s_get_pods"}},
		Run{Scope: map[string]string{"namespace": "*"}},
		"k8s",
		nil, nil, nil,
		time.Hour,
	)
	if len(req.AllowedNamespaces) != 0 {
		t.Fatalf("expected wildcard run.Scope namespace to be ignored, got %v", req.AllowedNamespaces)
	}

	req = buildGrantRequest(
		"automation",
		GrantPolicy{AllowedTools: []string{"k8s_get_pods"}},
		Run{Scope: map[string]string{"namespace": "default,kube-system"}},
		"k8s",
		nil, nil, nil,
		time.Hour,
	)
	if len(req.AllowedNamespaces) != 0 {
		t.Fatalf("expected comma-injected run.Scope namespace to be ignored, got %v", req.AllowedNamespaces)
	}

	// Policy-defined AllowedNamespaces must NOT be widened by run.Scope
	req = buildGrantRequest(
		"automation",
		GrantPolicy{AllowedTools: []string{"k8s_get_pods"}, AllowedNamespaces: []string{"app-ns"}},
		Run{Scope: map[string]string{"namespace": "kube-system"}},
		"k8s",
		nil, nil, nil,
		time.Hour,
	)
	if len(req.AllowedNamespaces) != 1 || req.AllowedNamespaces[0] != "app-ns" {
		t.Fatalf("expected policy AllowedNamespaces [app-ns] not to be widened, got %v", req.AllowedNamespaces)
	}

	// Valid DNS-1123 label is accepted when policy.AllowedNamespaces is empty
	req = buildGrantRequest(
		"automation",
		GrantPolicy{AllowedTools: []string{"k8s_get_pods"}},
		Run{Scope: map[string]string{"namespace": "my-app"}},
		"k8s",
		nil, nil, nil,
		time.Hour,
	)
	if len(req.AllowedNamespaces) != 1 || req.AllowedNamespaces[0] != "my-app" {
		t.Fatalf("expected valid DNS-1123 namespace [my-app], got %v", req.AllowedNamespaces)
	}
}
