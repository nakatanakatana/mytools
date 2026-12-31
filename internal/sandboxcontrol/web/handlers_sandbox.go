package web

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/nakatanakatana/mytools/internal/ptysupervisor"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/automation"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/brokerclient"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/githubauth"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/k8s"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/owner"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/proxy"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/service"
)

type dashboardAPIResponse struct {
	Namespace          string                                   `json:"namespace"`
	UserLogin          string                                   `json:"user_login"`
	Sandboxes          []k8s.SandboxInfo                        `json:"sandboxes"`
	WarmPools          []k8s.WarmPoolInfo                       `json:"warm_pools"`
	Checkpoints        []k8s.CheckpointInfo                     `json:"checkpoints"`
	Claims             []k8s.ClaimInfo                          `json:"claims"`
	AgentStatuses      map[string]*ptysupervisor.StatusSnapshot `json:"agent_statuses"`
	SandboxGrants      map[string][]brokerclient.Grant          `json:"sandbox_grants"`
	HasDurableRunner   bool                                     `json:"has_durable_runner"`
	Runs               []automation.Run                         `json:"runs"`
	PendingApprovals   []automation.Approval                    `json:"pending_approvals"`
	CronJobs           []k8s.CronJobInfo                        `json:"cron_jobs"`
	PushEnabled        bool                                     `json:"push_enabled"`
	SlackAuthEnabled   bool                                     `json:"slack_auth_enabled"`
	GitHubAuth         *githubauth.StatusSnapshot               `json:"github_auth,omitempty"`
	ActivePreview      string                                   `json:"active_preview,omitempty"`
	EphemeralTemplate  string                                   `json:"ephemeral_template"`
	PersistentTemplate string                                   `json:"persistent_template"`
	OpenCodePort       int                                      `json:"opencode_port"`
}

func (s *Server) handleDashboardAPI(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	data, err := s.svc.OverviewFor(r.Context(), requester)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to load overview: %v", err), http.StatusInternalServerError)
		return
	}
	if data == nil {
		data = &service.DashboardData{Namespace: s.svc.Config().Namespace}
	}
	cfg := s.svc.Config()

	var (
		hasDurable       bool
		runs             []automation.Run
		pendingApprovals []automation.Approval
		cronJobs         []k8s.CronJobInfo
	)
	if s.automation != nil {
		hasDurable = s.automation.HasDurableRunner()
		if list, listErr := s.automation.ListRuns(r.Context(), 50); listErr == nil {
			runs = list
		}
		if pend, pendErr := s.automation.ListPendingApprovals(r.Context()); pendErr == nil {
			pendingApprovals = pend
		}
	}
	if s.cronJobs != nil {
		if list, cjErr := s.cronJobs.ListTriggerableCronJobs(r.Context(), cfg.CronJobNamespace); cjErr == nil {
			cronJobs = list
		}
	}

	sandboxes := data.Sandboxes
	if sandboxes == nil {
		sandboxes = []k8s.SandboxInfo{}
	}
	warmPools := data.WarmPools
	if warmPools == nil {
		warmPools = []k8s.WarmPoolInfo{}
	}
	checkpoints := data.Checkpoints
	if checkpoints == nil {
		checkpoints = []k8s.CheckpointInfo{}
	}
	claims := data.Claims
	if claims == nil {
		claims = []k8s.ClaimInfo{}
	}
	if runs == nil {
		runs = []automation.Run{}
	}
	if pendingApprovals == nil {
		pendingApprovals = []automation.Approval{}
	}
	if cronJobs == nil {
		cronJobs = []k8s.CronJobInfo{}
	}
	agentStatuses := s.fetchAgentStatuses(r.Context(), sandboxes)
	if agentStatuses == nil {
		agentStatuses = map[string]*ptysupervisor.StatusSnapshot{}
	}
	sandboxGrants := s.fetchSandboxGrants(r.Context(), requester, sandboxes)
	if sandboxGrants == nil {
		sandboxGrants = map[string][]brokerclient.Grant{}
	}

	resp := dashboardAPIResponse{
		Namespace:          data.Namespace,
		UserLogin:          requester,
		Sandboxes:          sandboxes,
		WarmPools:          warmPools,
		Checkpoints:        checkpoints,
		Claims:             claims,
		AgentStatuses:      agentStatuses,
		SandboxGrants:      sandboxGrants,
		HasDurableRunner:   hasDurable,
		Runs:               runs,
		PendingApprovals:   pendingApprovals,
		CronJobs:           cronJobs,
		PushEnabled:        s.pushSvc != nil,
		SlackAuthEnabled:   s.slackAuth != nil && s.slackAuth.Enabled(),
		EphemeralTemplate:  cfg.EphemeralTemplate,
		PersistentTemplate: cfg.PersistentTemplate,
		OpenCodePort:       cfg.OpenCodePort,
	}
	if c, err := r.Cookie(proxy.PreviewTargetCookieName); err == nil {
		if sb, port, parseErr := proxy.ParsePreviewTargetCookie(c.Value); parseErr == nil {
			resp.ActivePreview = fmt.Sprintf("%s:%d", sb, port)
		}
	}
	if s.ghAuth != nil {
		snap := s.ghAuth.Status(r.Context(), "")
		resp.GitHubAuth = &snap
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) fetchAgentStatuses(ctx context.Context, sandboxes []k8s.SandboxInfo) map[string]*ptysupervisor.StatusSnapshot {
	if s.statusFetcher == nil || len(sandboxes) == 0 {
		return nil
	}
	out := make(map[string]*ptysupervisor.StatusSnapshot, len(sandboxes))
	for _, sb := range sandboxes {
		if sb.Suspended || !sb.Ready {
			continue
		}
		reqCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		st, err := s.statusFetcher.GetStatus(reqCtx, sb.Name, sb.UID)
		cancel()
		if err == nil && st != nil {
			out[sb.Name] = st
		}
	}
	return out
}

func (s *Server) fetchSandboxGrants(ctx context.Context, requester string, sandboxes []k8s.SandboxInfo) map[string][]brokerclient.Grant {
	if len(sandboxes) == 0 {
		return nil
	}
	out := make(map[string][]brokerclient.Grant, len(sandboxes))
	for _, sb := range sandboxes {
		reqCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		grants, err := s.svc.ListGrants(reqCtx, requester, sb.Name)
		cancel()
		if err == nil && len(grants) > 0 {
			out[sb.Name] = grants
		}
	}
	return out
}

func (s *Server) handleOverviewJSON(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	data, err := s.svc.OverviewFor(r.Context(), requester)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(data)
}

func (s *Server) handleCreateSandbox(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}

	var (
		name, tmpl, rawTTL, checkpoint, piPreset, piSkillsRaw, piExtra string
		piSkills                                                       []string
	)
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	isJSON := strings.Contains(ct, "application/json")
	if isJSON {
		var body struct {
			Name            string   `json:"name"`
			Template        string   `json:"template"`
			TTL             string   `json:"ttl"`
			Checkpoint      string   `json:"checkpoint"`
			PiPreset        string   `json:"pi_preset"`
			PiSkills        []string `json:"pi_skills"`
			PiExtraAgentsMD string   `json:"pi_extra_agents_md"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("invalid json: %v", err)})
			return
		}
		name = body.Name
		tmpl = body.Template
		rawTTL = strings.TrimSpace(body.TTL)
		checkpoint = body.Checkpoint
		piPreset = strings.TrimSpace(body.PiPreset)
		piSkills = body.PiSkills
		piExtra = strings.TrimSpace(body.PiExtraAgentsMD)
	} else {
		if err := r.ParseForm(); err != nil {
			if wantsJSON(r) {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("invalid form: %v", err)})
				return
			}
			redirectWithError(w, r, fmt.Sprintf("invalid form: %v", err))
			return
		}
		name = r.FormValue("name")
		tmpl = r.FormValue("template")
		rawTTL = strings.TrimSpace(r.FormValue("ttl"))
		checkpoint = r.FormValue("checkpoint")
		piPreset = strings.TrimSpace(r.FormValue("pi_preset"))
		piSkillsRaw = r.FormValue("pi_skills")
		piExtra = strings.TrimSpace(r.FormValue("pi_extra_agents_md"))
		for _, rawSkill := range strings.Split(piSkillsRaw, ",") {
			if sk := strings.TrimSpace(rawSkill); sk != "" {
				piSkills = append(piSkills, sk)
			}
		}
	}

	var ttl time.Duration
	if rawTTL != "" {
		d, err := time.ParseDuration(rawTTL)
		if err != nil {
			if isJSON || wantsJSON(r) {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("invalid ttl %q: %v", rawTTL, err)})
				return
			}
			redirectWithError(w, r, fmt.Sprintf("invalid ttl %q: %v", rawTTL, err))
			return
		}
		ttl = d
	}

	res, err := s.svc.Create(r.Context(), service.CreateRequest{
		Name:            name,
		Owner:           requester,
		Template:        tmpl,
		TTL:             ttl,
		Checkpoint:      checkpoint,
		PiPreset:        piPreset,
		PiSkills:        piSkills,
		PiExtraAgentsMD: piExtra,
	})
	if err != nil {
		if isJSON || wantsJSON(r) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		redirectWithError(w, r, err.Error())
		return
	}
	if isJSON || wantsJSON(r) {
		writeJSON(w, http.StatusCreated, map[string]any{
			"result":  res,
			"message": fmt.Sprintf("Created %s %q (%s)", res.Kind, res.Name, res.Template),
		})
		return
	}
	tab := "ephemeral"
	if res.Template == s.svc.Config().PersistentTemplate {
		tab = "persistent"
	}
	http.Redirect(w, r, proxy.ControlBasePath+"?tab="+tab+"&msg="+url.QueryEscape(fmt.Sprintf("Created %s %q (%s)", res.Kind, res.Name, res.Template)), http.StatusSeeOther)
}

func (s *Server) handleSuspend(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if err := s.svc.Suspend(r.Context(), requester, name); err != nil {
		handleActionError(w, r, err)
		return
	}
	msg := fmt.Sprintf("Suspended sandbox %q", name)
	if wantsJSON(r) {
		writeJSON(w, http.StatusOK, map[string]string{"message": msg})
		return
	}
	redirectWithMessage(w, r, msg)
}

func (s *Server) handleResume(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if err := s.svc.Resume(r.Context(), requester, name); err != nil {
		handleActionError(w, r, err)
		return
	}
	msg := fmt.Sprintf("Resuming sandbox %q", name)
	if wantsJSON(r) {
		writeJSON(w, http.StatusOK, map[string]string{"message": msg})
		return
	}
	redirectWithMessage(w, r, msg)
}

func (s *Server) handleDeleteSandbox(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if err := s.svc.Delete(r.Context(), requester, name); err != nil {
		handleActionError(w, r, err)
		return
	}
	msg := fmt.Sprintf("Deleted %q", name)
	if wantsJSON(r) {
		writeJSON(w, http.StatusOK, map[string]string{"message": msg})
		return
	}
	redirectWithMessage(w, r, msg)
}

func (s *Server) handleCreateCheckpoint(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	_ = r.ParseForm()
	cpName, err := s.svc.CreateCheckpoint(r.Context(), requester, name, r.FormValue("checkpoint"))
	if err != nil {
		handleActionError(w, r, err)
		return
	}
	msg := fmt.Sprintf("Created checkpoint %q from %q", cpName, name)
	if wantsJSON(r) {
		writeJSON(w, http.StatusCreated, map[string]string{"checkpoint": cpName, "message": msg})
		return
	}
	redirectWithMessage(w, r, msg)
}

func (s *Server) handleDeleteCheckpoint(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	if err := s.svc.DeleteCheckpoint(r.Context(), requester, name); err != nil {
		handleActionError(w, r, err)
		return
	}
	msg := fmt.Sprintf("Deleted checkpoint %q", name)
	if wantsJSON(r) {
		writeJSON(w, http.StatusOK, map[string]string{"message": msg})
		return
	}
	redirectWithMessage(w, r, msg)
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	tail := int64(200)
	if rawTail := r.URL.Query().Get("tail"); rawTail != "" {
		if n, err := strconv.ParseInt(rawTail, 10, 64); err == nil && n > 0 {
			tail = n
		}
	}
	logs, err := s.svc.GetLogs(r.Context(), requester, name, tail)
	if err != nil {
		status := http.StatusBadGateway
		if owner.IsForbidden(err) {
			status = http.StatusForbidden
		}
		http.Error(w, fmt.Sprintf("failed to fetch logs: %v", err), status)
		return
	}
	if r.URL.Query().Get("format") == "text" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(logs))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = fmt.Fprintf(w, `<!DOCTYPE html><html><head><meta charset="utf-8"><title>Logs: %s</title><style>body{margin:0;padding:1rem;background:#0f172a;color:#e2e8f0;font-family:ui-monospace,monospace}pre{white-space:pre-wrap;word-break:break-word}a{color:#38bdf8}</style></head><body><p><a href="/_control">Back</a> · <a href="/_control/sandboxes/%s/logs?tail=%d">Refresh</a> · <a href="/_control/sandboxes/%s/logs?tail=%d&format=text">Raw</a></p><pre>%s</pre></body></html>`,
		template.HTMLEscapeString(name),
		url.PathEscape(name), tail,
		url.PathEscape(name), tail,
		template.HTMLEscapeString(logs),
	)
}
