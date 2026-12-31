package web

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/automation"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/k8s"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/owner"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/service"
)

func (s *Server) handleDynamicHook(w http.ResponseWriter, r *http.Request) {
	if s.automation == nil {
		http.NotFound(w, r)
		return
	}
	hookID := r.PathValue("hook_id")
	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		http.Error(w, "failed to read request body", http.StatusBadRequest)
		return
	}
	sigHeader := r.Header.Get("X-Webhook-Signature-256")
	if sigHeader == "" {
		sigHeader = r.Header.Get("X-Hub-Signature-256")
	}
	res, statusCode, err := s.automation.HandleWebhook(r.Context(), hookID, r.Header.Get("Authorization"), sigHeader, body)
	if err != nil {
		if statusCode == http.StatusNotFound {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(res)
}

func (s *Server) handleMCPApproval(w http.ResponseWriter, r *http.Request) {
	if s.automation == nil {
		http.NotFound(w, r)
		return
	}
	s.automation.ServeMCPApproval(w, r)
}

func (s *Server) handleApproveAPI(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.automation == nil {
		http.NotFound(w, r)
		return
	}
	approvalID := r.PathValue("id")
	var selectedGrants map[string][]string
	isForm := !strings.Contains(r.Header.Get("Content-Type"), "application/json")
	if !isForm {
		var body struct {
			ApprovedGrants map[string][]string `json:"approved_grants"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			http.Error(w, "invalid approve body: "+err.Error(), http.StatusBadRequest)
			return
		}
		selectedGrants = body.ApprovedGrants
	} else {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form body: "+err.Error(), http.StatusBadRequest)
			return
		}
		if vals := r.Form["grant"]; len(vals) > 0 {
			selectedGrants = map[string][]string{}
			for _, item := range vals {
				prov, tool, ok := strings.Cut(item, ":")
				if ok && strings.TrimSpace(prov) != "" && strings.TrimSpace(tool) != "" {
					selectedGrants[strings.TrimSpace(prov)] = append(selectedGrants[strings.TrimSpace(prov)], strings.TrimSpace(tool))
				}
			}
		}
	}

	approval, err := s.automation.Approve(r.Context(), approvalID, requester, selectedGrants)
	if err != nil {
		if errors.Is(err, automation.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if isForm && !wantsJSON(r) {
		http.Redirect(w, r, "/runs/"+url.PathEscape(approval.RunID), http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(approval)
}

func (s *Server) handleRejectAPI(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.automation == nil {
		http.NotFound(w, r)
		return
	}
	approvalID := r.PathValue("id")
	var feedback string
	isForm := !strings.Contains(r.Header.Get("Content-Type"), "application/json")
	if !isForm {
		var body struct {
			Feedback string `json:"feedback"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			http.Error(w, "invalid reject body: "+err.Error(), http.StatusBadRequest)
			return
		}
		feedback = body.Feedback
	} else {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form body: "+err.Error(), http.StatusBadRequest)
			return
		}
		feedback = r.FormValue("feedback")
	}

	approval, err := s.automation.Reject(r.Context(), approvalID, requester, feedback)
	if err != nil {
		if errors.Is(err, automation.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if isForm && !wantsJSON(r) {
		http.Redirect(w, r, "/runs/"+url.PathEscape(approval.RunID), http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(approval)
}

func (s *Server) handleRunsPage(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	var runs []automation.Run
	if s.automation != nil {
		var err error
		runs, err = s.automation.ListRuns(r.Context(), 100)
		if err != nil {
			http.Error(w, fmt.Sprintf("failed to list runs: %v", err), http.StatusInternalServerError)
			return
		}
	}
	var cronJobs []k8s.CronJobInfo
	if s.cronJobs != nil {
		if list, err := s.cronJobs.ListTriggerableCronJobs(r.Context(), s.svc.Config().CronJobNamespace); err == nil {
			cronJobs = list
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = s.runsTmpl.Execute(w, map[string]any{
		"Runs":         runs,
		"CronJobs":     cronJobs,
		"UserLogin":    requester,
		"OpenCodePort": s.svc.Config().OpenCodePort,
		"Message":      r.URL.Query().Get("msg"),
		"Error":        r.URL.Query().Get("err"),
	})
}

func (s *Server) handleListCronJobsAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireOwner(w, r); !ok {
		return
	}
	if s.cronJobs == nil {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"cronjobs":[]}`))
		return
	}
	list, err := s.cronJobs.ListTriggerableCronJobs(r.Context(), s.svc.Config().CronJobNamespace)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if list == nil {
		list = []k8s.CronJobInfo{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"cronjobs": list})
}

func (s *Server) handleTriggerCronJob(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireOwner(w, r); !ok {
		return
	}
	if s.cronJobs == nil {
		http.Error(w, "cronjob manager is not configured", http.StatusServiceUnavailable)
		return
	}
	name := strings.TrimSpace(r.PathValue("name"))
	jobName, err := s.cronJobs.TriggerCronJob(r.Context(), s.svc.Config().CronJobNamespace, name)
	if err != nil {
		if wantsJSON(r) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/runs?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	if wantsJSON(r) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{"cronjob": name, "job_name": jobName})
		return
	}
	msg := fmt.Sprintf("Triggered CronJob %s (Job %s)", name, jobName)
	http.Redirect(w, r, "/runs?msg="+url.QueryEscape(msg), http.StatusSeeOther)
}

func (s *Server) handleRunDetailPage(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireOwner(w, r); !ok {
		return
	}
	if s.automation == nil {
		http.NotFound(w, r)
		return
	}
	run, err := s.automation.GetRun(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, automation.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, fmt.Sprintf("failed to get run: %v", err), http.StatusInternalServerError)
		return
	}
	approvals, err := s.automation.ListApprovalsByRun(r.Context(), run.ID)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to list approvals: %v", err), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = s.runDetailTmpl.Execute(w, map[string]any{
		"Run":              run,
		"Approvals":        approvals,
		"TargetNamespace":  run.Scope["namespace"],
		"ScopeJSON":        automation.MarshalScopeJSON(run.Scope),
		"OpenCodePort":     s.svc.Config().OpenCodePort,
		"HasDurableRunner": s.automation.HasDurableRunner(),
		"IsRunActive":      isRunActiveStatus(run.Status),
	})
}

func isRunActiveStatus(status string) bool {
	return status == automation.RunStatusQueued ||
		status == automation.RunStatusRunning ||
		status == automation.RunStatusWaitingInput ||
		status == automation.RunStatusWaitingApproval
}

func (s *Server) handleHTMXScript(w http.ResponseWriter, _ *http.Request) {
	data, err := templateFS.ReadFile("templates/htmx.min.js")
	if err != nil {
		http.NotFound(w, nil)
		return
	}
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(data)
}

func (s *Server) handleTimeScript(w http.ResponseWriter, _ *http.Request) {
	data, err := templateFS.ReadFile("templates/time.js")
	if err != nil {
		http.NotFound(w, nil)
		return
	}
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(data)
}

func (s *Server) handleRunTimelinePartial(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireOwner(w, r); !ok {
		return
	}
	if s.automation == nil {
		http.NotFound(w, r)
		return
	}
	run, err := s.automation.GetRun(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, automation.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	incremental := r.URL.Query().Has("after")
	afterID, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	beforeID, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	tailCount, _ := strconv.Atoi(r.URL.Query().Get("tail"))

	var page automation.DurableEventPage
	if s.automation.HasDurableRunner() {
		switch {
		case tailCount > 0:
			page, _ = s.automation.QueryRunEvents(r.Context(), run.ID, automation.ListEventsQuery{Tail: tailCount})
		case beforeID > 0:
			page, _ = s.automation.QueryRunEvents(r.Context(), run.ID, automation.ListEventsQuery{BeforeID: beforeID})
		default:
			events, _ := s.automation.ListRunEvents(r.Context(), run.ID, afterID)
			page = automation.DurableEventPage{Events: events, Total: len(events)}
		}
	}
	durableEvents := page.Events
	active := isRunActiveStatus(run.Status)
	w.Header().Set("X-Run-Status", run.Status)

	if beforeID > 0 {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = s.runDetailTmpl.ExecuteTemplate(w, "timeline_items_append", durableEvents)
		return
	}

	if tailCount > 0 {
		olderCount := page.Total - len(durableEvents)
		if olderCount < 0 {
			olderCount = 0
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Timeline-Total", strconv.Itoa(page.Total))
		w.Header().Set("X-Timeline-Older-Count", strconv.Itoa(olderCount))
		_ = s.runDetailTmpl.ExecuteTemplate(w, "timeline_items", durableEvents)
		return
	}

	if incremental && len(durableEvents) == 0 {
		if !active {
			// HTTP 286 instructs htmx to stop polling without modifying existing DOM.
			w.WriteHeader(286)
			return
		}
		// HTTP 204 tells htmx to skip swapping so user text selection is never cleared.
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if !active {
		// HTTP 286 instructs htmx to stop polling once the run reaches a terminal state.
		w.WriteHeader(286)
	}
	tmplName := "timeline_items"
	if incremental {
		tmplName = "timeline_items_append"
	}
	_ = s.runDetailTmpl.ExecuteTemplate(w, tmplName, durableEvents)
}

func (s *Server) handleRunEventsAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireOwner(w, r); !ok {
		return
	}
	if s.automation == nil {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"events":[]}`))
		return
	}
	afterID, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	events, err := s.automation.ListRunEvents(r.Context(), r.PathValue("id"), afterID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	if events == nil {
		events = []automation.DurableEvent{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"events": events})
}

func (s *Server) handleSteerRunAPI(w http.ResponseWriter, r *http.Request) {
	actor, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.automation == nil {
		http.NotFound(w, r)
		return
	}
	runID := r.PathValue("id")
	var content, whenBusy string
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.Contains(ct, "application/json") {
		var body struct {
			Content  string `json:"content"`
			WhenBusy string `json:"when_busy"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
			http.Error(w, "invalid json: "+err.Error(), http.StatusBadRequest)
			return
		}
		content = body.Content
		whenBusy = body.WhenBusy
	} else {
		_ = r.ParseForm()
		content = r.FormValue("content")
		whenBusy = r.FormValue("when_busy")
	}
	wasActive := true
	if existing, err := s.automation.GetRun(r.Context(), runID); err == nil && existing != nil {
		wasActive = isRunActiveStatus(existing.Status)
	}
	if err := s.automation.SteerRun(r.Context(), runID, actor, content, whenBusy); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if strings.Contains(ct, "application/json") {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"accepted"}`))
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		if !wasActive {
			// Resuming a terminal run (failed/completed) needs a full page refresh so
			// the status badge updates to running and 3s timeline polling restarts.
			w.Header().Set("HX-Redirect", "/runs/"+url.PathEscape(runID))
		} else {
			w.Header().Set("HX-Trigger", "refreshTimeline")
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, "/runs/"+url.PathEscape(runID), http.StatusSeeOther)
}

func (s *Server) handleStartDurableSession(w http.ResponseWriter, r *http.Request) {
	actor, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.automation == nil {
		http.Error(w, "automation is not enabled", http.StatusServiceUnavailable)
		return
	}
	var req automation.ManualDurableRunRequest
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	isJSON := strings.Contains(ct, "application/json")
	if isJSON {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			http.Error(w, "invalid json: "+err.Error(), http.StatusBadRequest)
			return
		}
	} else {
		if err := r.ParseForm(); err != nil {
			http.Redirect(w, r, "/_control?tab=durable&err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
			return
		}
		req.Title = r.FormValue("title")
		req.Prompt = r.FormValue("prompt")
		req.Preset = r.FormValue("preset")
		req.Model = r.FormValue("model")
	}
	req.Actor = actor

	run, err := s.automation.StartManualDurableRun(r.Context(), req)
	if err != nil {
		if isJSON || wantsJSON(r) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/_control?tab=durable&err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	if isJSON || wantsJSON(r) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(run)
		return
	}
	http.Redirect(w, r, "/runs/"+url.PathEscape(run.ID), http.StatusSeeOther)
}

func (s *Server) requireRunnerToken(w http.ResponseWriter, r *http.Request) bool {
	expectedToken := strings.TrimSpace(s.svc.Config().RunnerAuthToken)
	if expectedToken == "" {
		http.Error(w, "runner authentication not configured", http.StatusServiceUnavailable)
		return false
	}
	gotToken := strings.TrimSpace(r.Header.Get("X-Runner-Token"))
	if subtle.ConstantTimeCompare([]byte(gotToken), []byte(expectedToken)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return false
	}
	return true
}

func (s *Server) handleInternalTurnSettled(w http.ResponseWriter, r *http.Request) {
	if !s.requireRunnerToken(w, r) {
		return
	}
	if s.automation == nil {
		http.Error(w, "automation is not enabled", http.StatusServiceUnavailable)
		return
	}
	runID := r.PathValue("id")
	var body struct {
		Status  string `json:"status"`
		Summary string `json:"summary"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		http.Error(w, "invalid json: "+err.Error(), http.StatusBadRequest)
		return
	}
	run, err := s.automation.HandleTurnSettled(r.Context(), runID, body.Status, body.Summary)
	if err != nil {
		if errors.Is(err, automation.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(run)
}

func (s *Server) handleInternalSandboxProxy(targetPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.requireRunnerToken(w, r) {
			return
		}
		if s.automation == nil || s.sandboxProxy == nil {
			http.Error(w, "sandbox proxy unavailable", http.StatusServiceUnavailable)
			return
		}
		runID := r.PathValue("id")
		sb, err := s.automation.EnsureRunSandbox(r.Context(), runID)
		if err != nil {
			http.Error(w, fmt.Sprintf("ensure sandbox for run %q: %v", runID, err), http.StatusBadGateway)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if err != nil {
			http.Error(w, "read body: "+err.Error(), http.StatusBadRequest)
			return
		}
		statusCode, respBody, err := s.sandboxProxy.ProxyJSON(r.Context(), sb.Name, sb.UID, targetPath, body)
		if err != nil {
			http.Error(w, fmt.Sprintf("proxy sandbox %q %s: %v", sb.Name, targetPath, err), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		_, _ = w.Write(respBody)
	}
}

func (s *Server) handleInternalRuleEvent(w http.ResponseWriter, r *http.Request) {
	if !s.requireRunnerToken(w, r) {
		return
	}
	if s.automation == nil {
		http.Error(w, "automation is not enabled", http.StatusServiceUnavailable)
		return
	}
	ruleName := strings.TrimSpace(r.PathValue("rule"))
	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		http.Error(w, "failed to read request body", http.StatusBadRequest)
		return
	}
	ev, err := automation.NormalizeEvent("", body)
	if err != nil {
		http.Error(w, "invalid event payload: "+err.Error(), http.StatusBadRequest)
		return
	}
	skipIfSeen := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("skip_if_seen")), "true") || r.URL.Query().Get("skip_if_seen") == "1"
	res, statusCode, err := s.automation.ProcessRuleEvent(r.Context(), ruleName, ev, skipIfSeen)
	if err != nil {
		if errors.Is(err, automation.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, err.Error(), statusCode)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(res)
}

func (s *Server) handleListRunsAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireOwner(w, r); !ok {
		return
	}
	if s.automation == nil {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"runs":[]}`))
		return
	}
	runs, err := s.automation.ListRuns(r.Context(), 100)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"runs": runs})
}

func (s *Server) handleGetRunAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireOwner(w, r); !ok {
		return
	}
	if s.automation == nil {
		http.NotFound(w, r)
		return
	}
	run, err := s.automation.GetRun(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, automation.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(run)
}

func (s *Server) handleListHooksAPI(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireOwner(w, r); !ok {
		return
	}
	if s.automation == nil {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"hooks":[]}`))
		return
	}
	hooks, err := s.automation.ListHooks(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"hooks": hooks})
}

func (s *Server) handleCreateHookAPI(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.automation == nil {
		http.Error(w, "automation is not enabled", http.StatusServiceUnavailable)
		return
	}
	var req automation.CreateHookRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		http.Error(w, "invalid hook request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.TargetType) == automation.TargetTypeSandbox {
		sb, err := s.svc.VerifySandboxAccess(r.Context(), requester, strings.TrimSpace(req.TargetName))
		if err != nil {
			if owner.IsForbidden(err) {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if sb != nil && sb.UID != "" {
			if req.SandboxUID != "" && req.SandboxUID != sb.UID {
				http.Error(w, "sandbox_uid does not match target sandbox", http.StatusBadRequest)
				return
			}
			req.SandboxUID = sb.UID
		}
	}
	resp, err := s.automation.CreateHook(r.Context(), req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleDeleteHookAPI(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.automation == nil {
		http.NotFound(w, r)
		return
	}
	id := r.PathValue("id")
	h, err := s.automation.GetHook(r.Context(), id)
	if err != nil {
		if errors.Is(err, automation.ErrNotFound) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if h.TargetType == automation.TargetTypeSandbox {
		if _, err := s.svc.VerifySandboxAccess(r.Context(), requester, h.TargetName); err != nil {
			if owner.IsForbidden(err) {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
			// Allow deleting orphaned hooks whose target sandbox no longer exists.
			if !errors.Is(err, service.ErrSandboxNotFound) {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
		}
	}
	if err := s.automation.DeleteHook(r.Context(), id); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
