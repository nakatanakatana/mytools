package provider

import (
	"context"

	"github.com/nakatanakatana/mytools/internal/credentialbroker/store"
)

// Grafana authorizes access to the dedicated read-only grafana-mcp-agent.
// The shared Grafana token is injected by the gateway, not per sandbox; this
// provider contributes grant and tool-scope metadata only.
type Grafana struct{}

// NewGrafana constructs the Grafana provider.
func NewGrafana() *Grafana { return &Grafana{} }

// Name implements Provider.
func (g *Grafana) Name() string { return GrafanaName }

// Authorize returns metadata for mcpAuthorization CEL rules.
func (g *Grafana) Authorize(_ context.Context, _ Request, grant *store.Grant) (*Result, error) {
	return &Result{Metadata: BaseMetadata(grant)}, nil
}
