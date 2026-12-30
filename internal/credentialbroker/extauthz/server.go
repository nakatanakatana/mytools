// Package extauthz implements the Envoy v3 external authorization service.
package extauthz

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	corev3 "github.com/envoyproxy/go-control-plane/envoy/config/core/v3"
	authv3 "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	typev3 "github.com/envoyproxy/go-control-plane/envoy/type/v3"
	"github.com/nakatanakatana/mytools/internal/credentialbroker/caller"
	"github.com/nakatanakatana/mytools/internal/credentialbroker/provider"
	"github.com/nakatanakatana/mytools/internal/credentialbroker/store"
	"google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/health"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/protobuf/types/known/structpb"
)

// GrantStore loads non-expired grants.
type GrantStore interface {
	GetGrant(ctx context.Context, sandboxID, provider string) (*store.Grant, error)
}

// Options configures the extAuthz server.
type Options struct {
	Resolver        caller.Resolver
	Grants          GrantStore
	Providers       *provider.Registry
	RunnerAuthToken string
	Logger          *slog.Logger
}

// Server implements envoy.service.auth.v3.Authorization.
type Server struct {
	authv3.UnimplementedAuthorizationServer
	resolver    caller.Resolver
	grants      GrantStore
	providers   *provider.Registry
	runnerToken string
	log         *slog.Logger
}

// New constructs the extAuthz server.
func New(opts Options) (*Server, error) {
	if opts.Resolver == nil {
		return nil, errors.New("extauthz: resolver is required")
	}
	if opts.Grants == nil {
		return nil, errors.New("extauthz: grant store is required")
	}
	if opts.Providers == nil {
		return nil, errors.New("extauthz: provider registry is required")
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	return &Server{
		resolver:    opts.Resolver,
		grants:      opts.Grants,
		providers:   opts.Providers,
		runnerToken: strings.TrimSpace(opts.RunnerAuthToken),
		log:         opts.Logger,
	}, nil
}

// Register registers the Authorization service and grpc.health.v1 on a gRPC
// server. The returned health server can be flipped to NOT_SERVING on shutdown.
func (s *Server) Register(server *grpc.Server) *health.Server {
	authv3.RegisterAuthorizationServer(server, s)
	healthServer := health.NewServer()
	healthv1.RegisterHealthServer(server, healthServer)
	healthServer.SetServingStatus("", healthv1.HealthCheckResponse_SERVING)
	healthServer.SetServingStatus("envoy.service.auth.v3.Authorization", healthv1.HealthCheckResponse_SERVING)
	return healthServer
}

// Check authorizes one proxied request. Every error path is fail-closed and
// returned as an HTTP 403 rather than a gRPC error.
func (s *Server) Check(ctx context.Context, req *authv3.CheckRequest) (*authv3.CheckResponse, error) {
	attrs := req.GetAttributes()
	httpReq := attrs.GetRequest().GetHttp()
	sourceIP := attrs.GetSource().GetAddress().GetSocketAddress().GetAddress()
	logArgs := []any{
		"source_ip", sourceIP,
		"method", httpReq.GetMethod(),
		"path", httpReq.GetPath(),
		"host", httpReq.GetHost(),
	}
	if sourceIP == "" {
		return s.deny("missing source IP", logArgs...), nil
	}
	usedRunnerAuth := false
	identity, err := s.resolver.Resolve(ctx, sourceIP)
	if err != nil || identity == nil || identity.SandboxID == "" {
		identity = s.resolveRunnerIdentity(httpReq.GetHeaders())
		if identity == nil {
			return s.deny("unknown sandbox caller", logArgs...), nil
		}
		usedRunnerAuth = true
	}
	logArgs = append(logArgs, "sandbox_id", identity.SandboxID, "pod", identity.PodName, "namespace", identity.Namespace)

	if isApprovalPath(httpReq.GetPath()) {
		metadataStruct, err := toStruct(map[string]any{
			"sandbox_id": identity.SandboxID,
			"owner":      identity.Owner,
			"provider":   "approval",
		})
		if err != nil {
			s.log.Warn("approval metadata encode failed", append(logArgs, "error", err)...)
			return s.deny("metadata encode failed", logArgs...), nil
		}
		s.log.Info("ext_authz decision", append(logArgs, "provider", "approval", "decision", "allow")...)
		removeHeaders := []string{"authorization"}
		if usedRunnerAuth {
			removeHeaders = append(removeHeaders, "x-runner-token", "x-runner-sandbox-id")
		}
		return &authv3.CheckResponse{
			Status:          &status.Status{Code: int32(codes.OK)},
			DynamicMetadata: metadataStruct,
			HttpResponse: &authv3.CheckResponse_OkResponse{
				OkResponse: &authv3.OkHttpResponse{
					Headers: []*corev3.HeaderValueOption{{
						Header:       &corev3.HeaderValue{Key: "x-sandbox-id", Value: identity.SandboxID},
						AppendAction: corev3.HeaderValueOption_OVERWRITE_IF_EXISTS_OR_ADD,
					}},
					HeadersToRemove: removeHeaders,
				},
			},
		}, nil
	}

	if isLLMPath(httpReq.GetPath()) {
		metadataStruct, err := toStruct(map[string]any{
			"sandbox_id": identity.SandboxID,
			"owner":      identity.Owner,
			"provider":   "llm",
		})
		if err != nil {
			s.log.Warn("llm metadata encode failed", append(logArgs, "error", err)...)
			return s.deny("metadata encode failed", logArgs...), nil
		}
		s.log.Info("ext_authz decision", append(logArgs, "provider", "llm", "decision", "allow")...)
		removeHeaders := []string{"authorization"}
		if usedRunnerAuth {
			removeHeaders = append(removeHeaders, "x-runner-token", "x-runner-sandbox-id")
		}
		return &authv3.CheckResponse{
			Status:          &status.Status{Code: int32(codes.OK)},
			DynamicMetadata: metadataStruct,
			HttpResponse: &authv3.CheckResponse_OkResponse{
				OkResponse: &authv3.OkHttpResponse{
					Headers: []*corev3.HeaderValueOption{
						{
							Header:       &corev3.HeaderValue{Key: "x-opencode-session", Value: identity.SandboxID},
							AppendAction: corev3.HeaderValueOption_OVERWRITE_IF_EXISTS_OR_ADD,
						},
						{
							Header:       &corev3.HeaderValue{Key: "x-bf-lh-sandbox-id", Value: identity.SandboxID},
							AppendAction: corev3.HeaderValueOption_OVERWRITE_IF_EXISTS_OR_ADD,
						},
					},
					HeadersToRemove: removeHeaders,
				},
			},
		}, nil
	}

	providerName, ok := providerForPath(httpReq.GetPath())
	if !ok {
		return s.deny("unknown credential target", logArgs...), nil
	}
	logArgs = append(logArgs, "provider", providerName)

	grant, err := s.grants.GetGrant(ctx, identity.SandboxID, providerName)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			s.log.Warn("grant lookup failed", append(logArgs, "error", err)...)
		}
		return s.deny("no grant for provider", logArgs...), nil
	}
	if grant.Owner == "" && identity.Owner != "" {
		grant.Owner = identity.Owner
	}
	logArgs = append(logArgs, "owner", grant.Owner, "profile", grant.Profile)

	result, err := s.providers.Authorize(ctx, providerName, provider.Request{
		SandboxID: identity.SandboxID,
		Owner:     grant.Owner,
		Method:    httpReq.GetMethod(),
		Scheme:    httpReq.GetScheme(),
		Host:      httpReq.GetHost(),
		Path:      httpReq.GetPath(),
		Headers:   headerMap(httpReq.GetHeaders()),
	}, grant)
	if err != nil {
		s.log.Info("ext_authz decision", append(logArgs, "decision", "deny", "reason", err.Error())...)
		return s.denyResponse(), nil
	}

	metadata := result.Metadata
	if metadata == nil {
		metadata = provider.BaseMetadata(grant)
	}
	if _, ok := metadata["owner"]; !ok && grant.Owner != "" {
		metadata["owner"] = grant.Owner
	}
	metadataStruct, err := toStruct(metadata)
	if err != nil {
		s.log.Warn("dynamic metadata encode failed", append(logArgs, "error", err)...)
		return s.deny("metadata encode failed", logArgs...), nil
	}

	okResponse := &authv3.OkHttpResponse{}
	if usedRunnerAuth {
		okResponse.HeadersToRemove = append(okResponse.HeadersToRemove, "x-runner-token", "x-runner-sandbox-id")
	}
	if result.Authorization != "" {
		okResponse.Headers = append(okResponse.Headers, &corev3.HeaderValueOption{
			Header:       &corev3.HeaderValue{Key: "authorization", Value: result.Authorization},
			AppendAction: corev3.HeaderValueOption_OVERWRITE_IF_EXISTS_OR_ADD,
		})
	} else {
		// No provider credential: strip any sandbox-supplied Authorization.
		okResponse.HeadersToRemove = append(okResponse.HeadersToRemove, "authorization")
	}
	if providerName == provider.K8sName {
		allowedNS := cleanNamespaces(grant.AllowedNamespaces)
		if len(allowedNS) > 0 {
			okResponse.Headers = append(okResponse.Headers, &corev3.HeaderValueOption{
				Header:       &corev3.HeaderValue{Key: "x-k8s-allowed-namespaces", Value: strings.Join(allowedNS, ",")},
				AppendAction: corev3.HeaderValueOption_OVERWRITE_IF_EXISTS_OR_ADD,
			})
		} else {
			okResponse.HeadersToRemove = append(okResponse.HeadersToRemove, "x-k8s-allowed-namespaces")
		}
	}
	s.log.Info("ext_authz decision", append(logArgs, "decision", "allow", "header_injected", result.Authorization != "")...)
	return &authv3.CheckResponse{
		Status:          &status.Status{Code: int32(codes.OK)},
		DynamicMetadata: metadataStruct,
		HttpResponse: &authv3.CheckResponse_OkResponse{
			OkResponse: okResponse,
		},
	}, nil
}

func providerForPath(path string) (string, bool) {
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	p := strings.ToLower(path)
	switch {
	case pathMatches(p, "/github"), pathMatches(p, "/github-api"), pathMatches(p, "/mcp/github"):
		return provider.GitHubName, true
	case pathMatches(p, "/mcp/grafana"), pathMatches(p, "/grafana"):
		return provider.GrafanaName, true
	case pathMatches(p, "/mcp/gcp"), pathMatches(p, "/gcp"):
		return provider.GCPName, true
	case pathMatches(p, "/mcp/slack"), pathMatches(p, "/slack"):
		return provider.SlackName, true
	case pathMatches(p, "/mcp/k8s"), pathMatches(p, "/k8s"):
		return provider.K8sName, true
	default:
		return "", false
	}
}

func isApprovalPath(path string) bool {
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	return pathMatches(strings.ToLower(path), "/mcp/approval")
}

func isLLMPath(path string) bool {
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	return pathMatches(strings.ToLower(path), "/llm")
}

func (s *Server) resolveRunnerIdentity(headers map[string]string) *caller.Identity {
	if s.runnerToken == "" || len(headers) == 0 {
		return nil
	}
	var token, sandboxID string
	for k, v := range headers {
		switch strings.ToLower(k) {
		case "x-runner-token":
			token = strings.TrimSpace(v)
		case "x-runner-sandbox-id":
			sandboxID = strings.TrimSpace(v)
		}
	}
	if token == "" || sandboxID == "" {
		return nil
	}
	if subtle.ConstantTimeCompare([]byte(token), []byte(s.runnerToken)) != 1 {
		return nil
	}
	return &caller.Identity{
		SandboxID: sandboxID,
		Owner:     "automation",
		PodName:   "pi-durable-runner",
		Namespace: "agent-sandbox-system",
	}
}

func cleanNamespaces(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, ns := range in {
		if trimmed := strings.TrimSpace(ns); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func pathMatches(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

func (s *Server) deny(reason string, logArgs ...any) *authv3.CheckResponse {
	s.log.Info("ext_authz decision", append(logArgs, "decision", "deny", "reason", reason)...)
	return s.denyResponse()
}

func (s *Server) denyResponse() *authv3.CheckResponse {
	return &authv3.CheckResponse{
		Status: &status.Status{Code: int32(codes.PermissionDenied), Message: "forbidden"},
		HttpResponse: &authv3.CheckResponse_DeniedResponse{
			DeniedResponse: &authv3.DeniedHttpResponse{
				Status: &typev3.HttpStatus{Code: typev3.StatusCode_Forbidden},
				Headers: []*corev3.HeaderValueOption{{
					Header: &corev3.HeaderValue{Key: "content-type", Value: "application/json"},
				}},
				Body: `{"error":"forbidden"}`,
			},
		},
	}
}

func headerMap(in map[string]string) http.Header {
	out := make(http.Header, len(in))
	for key, value := range in {
		out.Set(key, value)
	}
	return out
}

func toStruct(metadata map[string]any) (*structpb.Struct, error) {
	raw, err := json.Marshal(metadata)
	if err != nil {
		return nil, fmt.Errorf("marshal metadata: %w", err)
	}
	var generic map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return nil, fmt.Errorf("normalize metadata: %w", err)
	}
	return structpb.NewStruct(generic)
}
