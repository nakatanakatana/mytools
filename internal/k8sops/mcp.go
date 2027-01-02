// Package k8sops implements the Streamable HTTP k8s-ops-mcp server with
// tiered Kubernetes, Flux, External Secrets, cert-manager, and Rook-Ceph tools.
package k8sops

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	serverName              = "k8s-ops-mcp"
	serverVersion           = "0.2.0"
	HeaderAllowedNamespaces = "X-K8s-Allowed-Namespaces"
)

type ctxKeyAllowedNamespaces struct{}
type ctxKeyAuditInfo struct{}

type toolAuditInfo struct {
	Namespace string
	Resource  string
	Extra     map[string]any
}

func withAllowedNamespaces(ctx context.Context, namespaces []string) context.Context {
	return context.WithValue(ctx, ctxKeyAllowedNamespaces{}, namespaces)
}

func allowedNamespacesFromContext(ctx context.Context) []string {
	v, _ := ctx.Value(ctxKeyAllowedNamespaces{}).([]string)
	return v
}

func withAuditInfo(ctx context.Context, info *toolAuditInfo) context.Context {
	return context.WithValue(ctx, ctxKeyAuditInfo{}, info)
}

func recordAuditTarget(ctx context.Context, namespace, resource string, extra ...any) {
	info, _ := ctx.Value(ctxKeyAuditInfo{}).(*toolAuditInfo)
	if info == nil {
		return
	}
	info.Namespace = namespace
	info.Resource = resource
	if len(extra) >= 2 {
		if info.Extra == nil {
			info.Extra = map[string]any{}
		}
		for i := 0; i+1 < len(extra); i += 2 {
			if k, ok := extra[i].(string); ok {
				info.Extra[k] = extra[i+1]
			}
		}
	}
}

func parseAllowedNamespacesHeader(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		if ns := strings.TrimSpace(part); ns != "" {
			out = append(out, ns)
		}
	}
	return out
}

func checkNamespaceAllowed(ctx context.Context, namespace string) error {
	allowed := allowedNamespacesFromContext(ctx)
	if len(allowed) == 0 {
		return nil
	}
	for _, a := range allowed {
		if a == "*" {
			return nil
		}
	}
	if strings.TrimSpace(namespace) == "" {
		return fmt.Errorf("cluster-scoped operation is not permitted when %s is restricted to %v", HeaderAllowedNamespaces, allowed)
	}
	for _, a := range allowed {
		if a == namespace {
			return nil
		}
	}
	return fmt.Errorf("namespace %q is not in allowed namespaces %v", namespace, allowed)
}

// ToolHandler executes one MCP tool call and returns a JSON-serializable result or string.
type ToolHandler func(ctx context.Context, args json.RawMessage) (any, error)

// ToolDefinition describes one MCP tool and its risk tier.
type ToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Tier        int            `json:"-"`
	InputSchema map[string]any `json:"inputSchema"`
	Handler     ToolHandler    `json:"-"`
}

// Options configures the k8s-ops-mcp HTTP server.
type Options struct {
	MaxTier                    int
	Tools                      []ToolDefinition
	Ready                      func(ctx context.Context) error
	Logger                     *slog.Logger
	AuthToken                  string
	RequireAllowedNamespaces   bool
	DisableLocalhostProtection bool
}

// Server serves Streamable HTTP MCP requests alongside /healthz and /readyz.
type Server struct {
	maxTier                  int
	toolMap                  map[string]ToolDefinition
	ready                    func(ctx context.Context) error
	logger                   *slog.Logger
	authToken                string
	requireAllowedNamespaces bool
	mcpHTTP                  http.Handler
	mux                      *http.ServeMux
}

// NewServer creates a Streamable HTTP MCP server enforcing opts.MaxTier.
func NewServer(opts Options) *Server {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	toolMap := make(map[string]ToolDefinition, len(opts.Tools))
	for _, t := range opts.Tools {
		toolMap[t.Name] = t
	}
	s := &Server{
		maxTier:                  opts.MaxTier,
		toolMap:                  toolMap,
		ready:                    opts.Ready,
		logger:                   opts.Logger,
		authToken:                strings.TrimSpace(opts.AuthToken),
		requireAllowedNamespaces: opts.RequireAllowedNamespaces,
		mux:                      http.NewServeMux(),
	}

	mcpSrv := mcp.NewServer(&mcp.Implementation{
		Name:    serverName,
		Version: serverVersion,
	}, nil)
	mcpSrv.AddReceivingMiddleware(s.tierCheckMiddleware)

	for _, t := range opts.Tools {
		if t.Tier > opts.MaxTier {
			continue
		}
		tool := t
		mcpSrv.AddTool(&mcp.Tool{
			Name:        tool.Name,
			Description: tool.Description,
			InputSchema: tool.InputSchema,
		}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return s.invokeTool(ctx, tool, req.Params.Arguments)
		})
	}

	s.mcpHTTP = mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return mcpSrv
	}, &mcp.StreamableHTTPOptions{
		Stateless:                  true,
		JSONResponse:               true,
		DisableLocalhostProtection: opts.DisableLocalhostProtection,
	})
	s.routes()
	return s
}

func (s *Server) tierCheckMiddleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if method == "tools/call" {
			if callReq, ok := req.(*mcp.CallToolRequest); ok {
				if tool, exists := s.toolMap[callReq.Params.Name]; exists && tool.Tier > s.maxTier {
					s.logger.Warn("tool call blocked by max tier", "tool", tool.Name, "tier", tool.Tier, "max_tier", s.maxTier)
					return nil, &jsonrpc.Error{
						Code:    jsonrpc.CodeInvalidParams,
						Message: fmt.Sprintf("tool %q (tier %d) exceeds max tier %d", tool.Name, tool.Tier, s.maxTier),
					}
				}
			}
		}
		return next(ctx, method, req)
	}
}

func (s *Server) invokeTool(ctx context.Context, tool ToolDefinition, rawArgs json.RawMessage) (*mcp.CallToolResult, error) {
	audit := &toolAuditInfo{}
	callCtx := withAuditInfo(ctx, audit)
	allowedNS := allowedNamespacesFromContext(ctx)

	start := time.Now()
	result, err := tool.Handler(callCtx, rawArgs)
	duration := time.Since(start)

	logAttrs := []any{
		"tool", tool.Name,
		"tier", tool.Tier,
		"namespace", audit.Namespace,
		"resource", audit.Resource,
		"allowed_namespaces", allowedNS,
		"duration_ms", duration.Milliseconds(),
	}
	for k, v := range audit.Extra {
		logAttrs = append(logAttrs, k, v)
	}

	if err != nil {
		s.logger.Info("mcp tool call", append(logAttrs, "is_error", true, "error", err.Error())...)
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}},
			IsError: true,
		}, nil
	}

	text, err := formatToolResult(result)
	if err != nil {
		return nil, &jsonrpc.Error{
			Code:    jsonrpc.CodeInternalError,
			Message: fmt.Sprintf("encode tool result: %v", err),
		}
	}
	s.logger.Info("mcp tool call", append(logAttrs, "is_error", false)...)
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: text}},
	}, nil
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /readyz", s.handleReadyz)
	s.mux.HandleFunc("POST /{$}", s.handleMCP)
	s.mux.HandleFunc("POST /mcp", s.handleMCP)
	s.mux.HandleFunc("GET /{$}", s.handleMCPMethodNotAllowed)
	s.mux.HandleFunc("GET /mcp", s.handleMCPMethodNotAllowed)
	s.mux.HandleFunc("DELETE /{$}", s.handleMCPDelete)
	s.mux.HandleFunc("DELETE /mcp", s.handleMCPDelete)
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	if s.ready != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if err := s.ready(ctx); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not ready", "error": err.Error()})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (s *Server) handleMCPMethodNotAllowed(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Allow", "POST, DELETE")
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
}

func (s *Server) authorize(r *http.Request) bool {
	if s.authToken == "" {
		return true
	}
	var token string
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		token = strings.TrimSpace(auth[7:])
	} else {
		token = strings.TrimSpace(r.Header.Get("X-K8s-Ops-Token"))
	}
	if len(token) != len(s.authToken) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(s.authToken)) == 1
}

func (s *Server) handleMCPDelete(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	allowed := parseAllowedNamespacesHeader(r.Header.Get(HeaderAllowedNamespaces))
	if s.requireAllowedNamespaces && len(allowed) == 0 {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": HeaderAllowedNamespaces + " header is required"})
		return
	}
	ctx := withAllowedNamespaces(r.Context(), allowed)
	req := r.Clone(ctx)
	if strings.TrimSpace(req.Header.Get("Content-Type")) == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if strings.TrimSpace(req.Header.Get("Accept")) == "" {
		req.Header.Set("Accept", "application/json, text/event-stream")
	}
	s.mcpHTTP.ServeHTTP(w, req)
}

func formatToolResult(v any) (string, error) {
	if s, ok := v.(string); ok {
		return s, nil
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func trimLeftSpace(b []byte) []byte {
	i := 0
	for i < len(b) && (b[i] == ' ' || b[i] == '\t' || b[i] == '\n' || b[i] == '\r') {
		i++
	}
	return b[i:]
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func decodeArgs(raw json.RawMessage, out any) error {
	if len(trimLeftSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("invalid tool arguments: %w", err)
	}
	return nil
}

var errRequiredArg = errors.New("missing required argument")
