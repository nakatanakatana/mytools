// Package k8sops implements the Streamable HTTP k8s-ops-mcp server with
// tiered Kubernetes, Flux, External Secrets, cert-manager, and Rook-Ceph tools.
package k8sops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

const (
	serverName               = "k8s-ops-mcp"
	serverVersion            = "0.2.0"
	defaultMCPProtocol       = "2025-03-26"
	HeaderAllowedNamespaces  = "X-K8s-Allowed-Namespaces"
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
	MaxTier int
	Tools   []ToolDefinition
	Ready   func(ctx context.Context) error
	Logger  *slog.Logger
}

// Server serves Streamable HTTP MCP requests alongside /healthz and /readyz.
type Server struct {
	maxTier int
	tools   []ToolDefinition
	toolMap map[string]ToolDefinition
	ready   func(ctx context.Context) error
	logger  *slog.Logger
	mux     *http.ServeMux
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
		maxTier: opts.MaxTier,
		tools:   opts.Tools,
		toolMap: toolMap,
		ready:   opts.Ready,
		logger:  opts.Logger,
		mux:     http.NewServeMux(),
	}
	s.routes()
	return s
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

func (s *Server) handleMCPDelete(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

type jsonRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, jsonRPCResponse{
			JSONRPC: "2.0",
			Error:   &jsonRPCError{Code: -32700, Message: "failed to read request body"},
		})
		return
	}
	trimmed := trimLeftSpace(raw)
	if len(trimmed) == 0 {
		writeJSON(w, http.StatusBadRequest, jsonRPCResponse{
			JSONRPC: "2.0",
			Error:   &jsonRPCError{Code: -32700, Message: "empty request body"},
		})
		return
	}

	ctx := withAllowedNamespaces(r.Context(), parseAllowedNamespacesHeader(r.Header.Get(HeaderAllowedNamespaces)))

	if trimmed[0] == '[' {
		var batch []jsonRPCRequest
		if err := json.Unmarshal(trimmed, &batch); err != nil {
			writeJSON(w, http.StatusBadRequest, jsonRPCResponse{
				JSONRPC: "2.0",
				Error:   &jsonRPCError{Code: -32700, Message: "invalid JSON-RPC batch"},
			})
			return
		}
		responses := make([]jsonRPCResponse, 0, len(batch))
		for _, req := range batch {
			if resp := s.dispatch(ctx, req); resp != nil {
				responses = append(responses, *resp)
			}
		}
		if len(responses) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		writeJSON(w, http.StatusOK, responses)
		return
	}

	var req jsonRPCRequest
	if err := json.Unmarshal(trimmed, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, jsonRPCResponse{
			JSONRPC: "2.0",
			Error:   &jsonRPCError{Code: -32700, Message: "invalid JSON-RPC request"},
		})
		return
	}
	resp := s.dispatch(ctx, req)
	if resp == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) dispatch(ctx context.Context, req jsonRPCRequest) *jsonRPCResponse {
	isNotification := len(req.ID) == 0 || string(req.ID) == "null"
	if req.JSONRPC != "" && req.JSONRPC != "2.0" {
		if isNotification {
			return nil
		}
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &jsonRPCError{Code: -32600, Message: "unsupported jsonrpc version"},
		}
	}

	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		proto := params.ProtocolVersion
		if proto == "" {
			proto = defaultMCPProtocol
		}
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": proto,
				"capabilities": map[string]any{
					"tools": map[string]any{"listChanged": false},
				},
				"serverInfo": map[string]any{
					"name":    serverName,
					"version": serverVersion,
				},
			},
		}
	case "notifications/initialized", "notifications/cancelled":
		return nil
	case "ping":
		if isNotification {
			return nil
		}
		return &jsonRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		exposed := make([]ToolDefinition, 0, len(s.tools))
		for _, t := range s.tools {
			if t.Tier <= s.maxTier {
				exposed = append(exposed, t)
			}
		}
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": exposed},
		}
	case "tools/call":
		return s.handleToolCall(ctx, req)
	default:
		if isNotification {
			return nil
		}
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &jsonRPCError{Code: -32601, Message: fmt.Sprintf("method %q not found", req.Method)},
		}
	}
}

func (s *Server) handleToolCall(ctx context.Context, req jsonRPCRequest) *jsonRPCResponse {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil || params.Name == "" {
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &jsonRPCError{Code: -32602, Message: "invalid tools/call params"},
		}
	}
	tool, ok := s.toolMap[params.Name]
	if !ok {
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &jsonRPCError{Code: -32602, Message: fmt.Sprintf("unknown tool %q", params.Name)},
		}
	}
	if tool.Tier > s.maxTier {
		s.logger.Warn("tool call blocked by max tier", "tool", tool.Name, "tier", tool.Tier, "max_tier", s.maxTier)
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &jsonRPCError{Code: -32602, Message: fmt.Sprintf("tool %q (tier %d) exceeds max tier %d", tool.Name, tool.Tier, s.maxTier)},
		}
	}

	audit := &toolAuditInfo{}
	callCtx := withAuditInfo(ctx, audit)
	allowedNS := allowedNamespacesFromContext(ctx)

	start := time.Now()
	result, err := tool.Handler(callCtx, params.Arguments)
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
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content": []map[string]any{{"type": "text", "text": err.Error()}},
				"isError": true,
			},
		}
	}

	text, err := formatToolResult(result)
	if err != nil {
		return &jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &jsonRPCError{Code: -32603, Message: fmt.Sprintf("encode tool result: %v", err)},
		}
	}
	s.logger.Info("mcp tool call", append(logAttrs, "is_error", false)...)
	return &jsonRPCResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
		Result: map[string]any{
			"content": []map[string]any{{"type": "text", "text": text}},
			"isError": false,
		},
	}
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
