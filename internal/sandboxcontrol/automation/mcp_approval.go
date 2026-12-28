package automation

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const (
	approvalMCPServerName = "sandbox-approval-mcp"
	approvalMCPVersion    = "0.1.0"
	approvalMCPProtocol   = "2025-03-26"
	approvalToolName      = "sandbox_request_approval"
	reportToolName        = "sandbox_submit_report"
)

type mcpRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpRPCError    `json:"error,omitempty"`
}

type mcpRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// ServeMCPApproval serves Streamable HTTP MCP requests on POST /mcp/approval.
// The caller's sandbox identity must be injected upstream via X-Sandbox-ID by
// agentgateway + credential-broker extAuthz.
func (e *Engine) ServeMCPApproval(w http.ResponseWriter, r *http.Request) {
	sandboxID := strings.TrimSpace(r.Header.Get("X-Sandbox-ID"))
	if sandboxID == "" {
		http.Error(w, "unauthorized: missing X-Sandbox-ID header", http.StatusUnauthorized)
		return
	}

	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeMCPJSON(w, http.StatusBadRequest, mcpRPCResponse{
			JSONRPC: "2.0",
			Error:   &mcpRPCError{Code: -32700, Message: "failed to read request body"},
		})
		return
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		writeMCPJSON(w, http.StatusBadRequest, mcpRPCResponse{
			JSONRPC: "2.0",
			Error:   &mcpRPCError{Code: -32700, Message: "empty request body"},
		})
		return
	}

	var req mcpRPCRequest
	if err := json.Unmarshal([]byte(trimmed), &req); err != nil {
		writeMCPJSON(w, http.StatusBadRequest, mcpRPCResponse{
			JSONRPC: "2.0",
			Error:   &mcpRPCError{Code: -32700, Message: "invalid JSON-RPC request"},
		})
		return
	}

	resp := e.dispatchApprovalMCP(r.Context(), sandboxID, req)
	if resp == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeMCPJSON(w, http.StatusOK, resp)
}

func (e *Engine) dispatchApprovalMCP(ctx context.Context, sandboxID string, req mcpRPCRequest) *mcpRPCResponse {
	isNotification := len(req.ID) == 0 || string(req.ID) == "null"
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		proto := params.ProtocolVersion
		if proto == "" {
			proto = approvalMCPProtocol
		}
		return &mcpRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": proto,
				"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
				"serverInfo":      map[string]any{"name": approvalMCPServerName, "version": approvalMCPVersion},
			},
		}
	case "notifications/initialized", "notifications/cancelled":
		return nil
	case "ping":
		if isNotification {
			return nil
		}
		return &mcpRPCResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		return &mcpRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"tools": []map[string]any{{
					"name":        approvalToolName,
					"description": "Submit a Mode B human approval request for high-risk Tier 2 actions. Transitions the current Run to waiting_approval and notifies the operator.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"root_cause": map[string]any{"type": "string", "description": "Root cause analysis and supporting evidence (Markdown)."},
							"plan":       map[string]any{"type": "string", "description": "Exact step-by-step remediation plan and blast radius (Markdown)."},
							"rollback":   map[string]any{"type": "string", "description": "Rollback procedure if the action fails (Markdown)."},
							"requested_grants": map[string]any{
								"type":        "object",
								"description": "Map of provider name (e.g. k8s, github) to list of requested tool names.",
								"additionalProperties": map[string]any{
									"type":  "array",
									"items": map[string]any{"type": "string"},
								},
							},
						},
						"required": []string{"root_cause", "plan", "requested_grants"},
					},
				}, {
					"name":        reportToolName,
					"description": "Submit the final investigation and remediation report for the current Run. Saves the report to the Run summary, transitions the Run to completed (or failed), revokes any active escalated grants, and notifies the operator.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"summary": map[string]any{"type": "string", "description": "Detailed post-remediation / triage report including root cause, actions taken, and verification results."},
							"status": map[string]any{
								"type":        "string",
								"enum":        []string{RunStatusCompleted, RunStatusFailed},
								"description": "Final run status (defaults to completed).",
							},
						},
						"required": []string{"summary"},
					},
				}},
			},
		}
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return &mcpRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &mcpRPCError{Code: -32602, Message: "invalid tools/call params"},
			}
		}
		switch params.Name {
		case approvalToolName:
			var input RequestApprovalInput
			if err := json.Unmarshal(params.Arguments, &input); err != nil {
				return &mcpRPCResponse{
					JSONRPC: "2.0",
					ID:      req.ID,
					Result: map[string]any{
						"content": []map[string]any{{"type": "text", "text": "invalid arguments: " + err.Error()}},
						"isError": true,
					},
				}
			}
			approval, err := e.RequestApproval(ctx, sandboxID, input)
			if err != nil {
				return &mcpRPCResponse{
					JSONRPC: "2.0",
					ID:      req.ID,
					Result: map[string]any{
						"content": []map[string]any{{"type": "text", "text": err.Error()}},
						"isError": true,
					},
				}
			}
			payload, _ := json.MarshalIndent(map[string]any{
				"approval_id": approval.ID,
				"run_id":      approval.RunID,
				"status":      approval.Status,
				"message":     "Approval request submitted. Wait for operator decision before executing Tier 2 actions.",
			}, "", "  ")
			return &mcpRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: map[string]any{
					"content": []map[string]any{{"type": "text", "text": string(payload)}},
					"isError": false,
				},
			}
		case reportToolName:
			var input SubmitReportInput
			if err := json.Unmarshal(params.Arguments, &input); err != nil {
				return &mcpRPCResponse{
					JSONRPC: "2.0",
					ID:      req.ID,
					Result: map[string]any{
						"content": []map[string]any{{"type": "text", "text": "invalid arguments: " + err.Error()}},
						"isError": true,
					},
				}
			}
			run, err := e.SubmitReport(ctx, sandboxID, input)
			if err != nil {
				return &mcpRPCResponse{
					JSONRPC: "2.0",
					ID:      req.ID,
					Result: map[string]any{
						"content": []map[string]any{{"type": "text", "text": err.Error()}},
						"isError": true,
					},
				}
			}
			payload, _ := json.MarshalIndent(map[string]any{
				"run_id":  run.ID,
				"status":  run.Status,
				"message": "Report saved to Run summary.",
			}, "", "  ")
			return &mcpRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: map[string]any{
					"content": []map[string]any{{"type": "text", "text": string(payload)}},
					"isError": false,
				},
			}
		default:
			return &mcpRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &mcpRPCError{Code: -32602, Message: fmt.Sprintf("unsupported tool %q", params.Name)},
			}
		}
	default:
		if isNotification {
			return nil
		}
		return &mcpRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &mcpRPCError{Code: -32601, Message: fmt.Sprintf("method %q not found", req.Method)},
		}
	}
}

func writeMCPJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
