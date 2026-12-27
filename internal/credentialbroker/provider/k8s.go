package provider

import (
	"context"

	"github.com/nakatanakatana/mytools/internal/credentialbroker/store"
)

// K8s authorizes access to k8s-ops-mcp behind agentgateway.
// Cluster credentials live in k8s-ops-mcp's own least-privilege ServiceAccount;
// this provider contributes grant, tool-allowlist, and namespace-scope metadata only.
type K8s struct{}

// NewK8s constructs the K8s provider.
func NewK8s() *K8s { return &K8s{} }

// Name implements Provider.
func (k *K8s) Name() string { return K8sName }

// Authorize returns metadata for mcpAuthorization CEL rules.
func (k *K8s) Authorize(_ context.Context, _ Request, grant *store.Grant) (*Result, error) {
	return &Result{Metadata: BaseMetadata(grant)}, nil
}
