package automation

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	approvalMCPServerName = "sandbox-approval-mcp"
	approvalMCPVersion    = "0.1.0"
	approvalToolName      = "sandbox_request_approval"
	reportToolName        = "sandbox_submit_report"
)

type ctxKeySandboxID struct{}

func withSandboxID(ctx context.Context, sandboxID string) context.Context {
	return context.WithValue(ctx, ctxKeySandboxID{}, sandboxID)
}

func sandboxIDFromContext(ctx context.Context) string {
	v, _ := ctx.Value(ctxKeySandboxID{}).(string)
	return v
}

// ServeMCPApproval serves Streamable HTTP MCP requests on POST /mcp/approval.
// The caller's sandbox identity must be injected upstream via X-Sandbox-ID by
// agentgateway + credential-broker extAuthz.
func (e *Engine) ServeMCPApproval(w http.ResponseWriter, r *http.Request) {
	if e.approvalAuthToken != "" {
		var tok string
		if auth := strings.TrimSpace(r.Header.Get("Authorization")); len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
			tok = strings.TrimSpace(auth[7:])
		} else {
			tok = strings.TrimSpace(r.Header.Get("X-Runner-Token"))
		}
		if len(tok) != len(e.approvalAuthToken) || subtle.ConstantTimeCompare([]byte(tok), []byte(e.approvalAuthToken)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	}

	sandboxID := strings.TrimSpace(r.Header.Get("X-Sandbox-ID"))
	if sandboxID == "" {
		http.Error(w, "unauthorized: missing X-Sandbox-ID header", http.StatusUnauthorized)
		return
	}

	req := r.Clone(withSandboxID(r.Context(), sandboxID))
	if strings.TrimSpace(req.Header.Get("Content-Type")) == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if strings.TrimSpace(req.Header.Get("Accept")) == "" {
		req.Header.Set("Accept", "application/json, text/event-stream")
	}
	e.approvalMCPHandler().ServeHTTP(w, req)
}

func (e *Engine) approvalMCPHandler() http.Handler {
	e.mcpOnce.Do(func() {
		srv := mcp.NewServer(&mcp.Implementation{
			Name:    approvalMCPServerName,
			Version: approvalMCPVersion,
		}, nil)

		srv.AddTool(&mcp.Tool{
			Name:        approvalToolName,
			Description: "Submit a Mode B human approval request for high-risk Tier 2 actions. Transitions the current Run to waiting_approval and notifies the operator.",
			InputSchema: map[string]any{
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
		}, e.handleApprovalTool)

		srv.AddTool(&mcp.Tool{
			Name:        reportToolName,
			Description: "Submit the final investigation and remediation report for the current Run. Saves the report to the Run summary, transitions the Run to completed (or failed), revokes any active escalated grants, and notifies the operator.",
			InputSchema: map[string]any{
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
		}, e.handleReportTool)

		e.mcpHTTP = mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
			return srv
		}, &mcp.StreamableHTTPOptions{
			Stateless:                  true,
			JSONResponse:               true,
			DisableLocalhostProtection: true,
		})
	})
	return e.mcpHTTP
}

func (e *Engine) handleApprovalTool(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var input RequestApprovalInput
	if err := json.Unmarshal(req.Params.Arguments, &input); err != nil {
		return toolErrorResult("invalid arguments: " + err.Error()), nil
	}
	approval, err := e.RequestApproval(ctx, sandboxIDFromContext(ctx), input)
	if err != nil {
		return toolErrorResult(err.Error()), nil
	}
	payload, _ := json.MarshalIndent(map[string]any{
		"approval_id": approval.ID,
		"run_id":      approval.RunID,
		"status":      approval.Status,
		"message":     "Approval request submitted. Wait for operator decision before executing Tier 2 actions.",
	}, "", "  ")
	return toolTextResult(string(payload)), nil
}

func (e *Engine) handleReportTool(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var input SubmitReportInput
	if err := json.Unmarshal(req.Params.Arguments, &input); err != nil {
		return toolErrorResult("invalid arguments: " + err.Error()), nil
	}
	run, err := e.SubmitReport(ctx, sandboxIDFromContext(ctx), input)
	if err != nil {
		return toolErrorResult(err.Error()), nil
	}
	payload, _ := json.MarshalIndent(map[string]any{
		"run_id":  run.ID,
		"status":  run.Status,
		"message": "Report saved to Run summary.",
	}, "", "  ")
	return toolTextResult(string(payload)), nil
}

func toolTextResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: text}},
	}
}

func toolErrorResult(msg string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: msg}},
		IsError: true,
	}
}
