// Package provider implements credential providers used by the broker.
package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/nakatanakatana/mytools/internal/credentialbroker/store"
)

const (
	GitHubName  = "github"
	GrafanaName = "grafana"
	GCPName     = "gcp"
	SlackName   = "slack"
	K8sName     = "k8s"
)

// ErrDenied marks a request that must be rejected.
var ErrDenied = errors.New("credential denied")

// Request describes the inbound proxy request being authorized.
type Request struct {
	SandboxID string
	Owner     string
	Method    string
	Scheme    string
	Host      string
	Path      string
	Headers   http.Header
}

// Result is the credential and metadata to return to the proxy.
type Result struct {
	Authorization string
	Metadata      map[string]any
}

// Provider authorizes one provider request using a grant.
type Provider interface {
	Name() string
	Authorize(ctx context.Context, req Request, grant *store.Grant) (*Result, error)
}

// OAuthTokenStore persists user OAuth state.
type OAuthTokenStore interface {
	GetOAuthToken(ctx context.Context, sandboxID, provider string) (*store.OAuthToken, error)
	PutOAuthToken(ctx context.Context, sandboxID, provider string, token store.OAuthToken) error
}

// Registry dispatches to providers by name.
type Registry struct {
	providers map[string]Provider
}

// NewRegistry builds a provider registry.
func NewRegistry(providers ...Provider) *Registry {
	r := &Registry{providers: map[string]Provider{}}
	for _, p := range providers {
		if p != nil {
			r.providers[p.Name()] = p
		}
	}
	return r
}

// Authorize dispatches to the named provider.
func (r *Registry) Authorize(ctx context.Context, name string, req Request, grant *store.Grant) (*Result, error) {
	p, ok := r.providers[name]
	if !ok {
		return nil, fmt.Errorf("%w: unknown provider %q", ErrDenied, name)
	}
	if grant == nil {
		return nil, fmt.Errorf("%w: grant is required", ErrDenied)
	}
	return p.Authorize(ctx, req, grant)
}

// BaseMetadata returns the extAuthz dynamic metadata shared by all providers.
func BaseMetadata(grant *store.Grant) map[string]any {
	if grant == nil {
		return map[string]any{}
	}
	tools := make([]string, 0, len(grant.AllowedTools))
	tools = append(tools, grant.AllowedTools...)
	namespaces := make([]string, 0, len(grant.AllowedNamespaces))
	namespaces = append(namespaces, grant.AllowedNamespaces...)
	metadata := map[string]any{
		"sandbox_id":         grant.SandboxID,
		"owner":              grant.Owner,
		"provider":           grant.Provider,
		"profile":            grant.Profile,
		"allowed_tools":      tools,
		"allowed_namespaces": namespaces,
	}
	if grant.Provider != "" {
		metadata[grant.Provider+"_allowed_tools"] = tools
		metadata[grant.Provider+"_allowed_namespaces"] = namespaces
	}
	return metadata
}

func isReadOnlyGrant(grant *store.Grant) bool {
	if grant == nil {
		return true
	}
	profile := strings.ToLower(grant.Profile)
	if strings.Contains(profile, "readonly") || strings.Contains(profile, "read-only") {
		return true
	}
	wrote := false
	for _, value := range grant.Permissions {
		switch strings.ToLower(value) {
		case "write", "admin", "maintain":
			wrote = true
		}
	}
	if wrote {
		return false
	}
	if v, ok := grant.Permissions["contents"]; ok {
		return !strings.EqualFold(v, "write") && !strings.EqualFold(v, "admin")
	}
	// Least privilege: a grant that does not explicitly request write access is
	// treated as read-only.
	return true
}
