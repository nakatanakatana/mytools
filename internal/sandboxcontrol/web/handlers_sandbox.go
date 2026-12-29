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
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/k8s"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/owner"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/proxy"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/service"
)

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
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
	activeTab := normalizeDashboardTab(r.URL.Query().Get("tab"))
	var persistentSBs, ephemeralSBs []k8s.SandboxInfo
	for _, sb := range data.Sandboxes {
		if sb.Persistent {
			persistentSBs = append(persistentSBs, sb)
		} else {
			ephemeralSBs = append(ephemeralSBs, sb)
		}
	}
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

	view := dashboardView{
		ActiveTab:           activeTab,
		Data:                data,
		PersistentSandboxes: persistentSBs,
		EphemeralSandboxes:  ephemeralSBs,
		AgentStatuses:       s.fetchAgentStatuses(r.Context(), data.Sandboxes),
		SandboxGrants:       s.fetchSandboxGrants(r.Context(), requester, data.Sandboxes),
		HasDurableRunner:    hasDurable,
		Runs:                runs,
		PendingApprovals:    pendingApprovals,
		CronJobs:            cronJobs,
		PushEnabled:         s.pushSvc != nil,
		SlackAuthEnabled:    s.slackAuth != nil && s.slackAuth.Enabled(),
		UserLogin:           requester,
		EphemeralTemplate:   cfg.EphemeralTemplate,
		PersistentTemplate:  cfg.PersistentTemplate,
		OpenCodePort:        cfg.OpenCodePort,
		Message:             r.URL.Query().Get("msg"),
		Error:               r.URL.Query().Get("err"),
	}
	if c, err := r.Cookie(proxy.PreviewTargetCookieName); err == nil {
		if sb, port, parseErr := proxy.ParsePreviewTargetCookie(c.Value); parseErr == nil {
			view.ActivePreview = fmt.Sprintf("%s:%d", sb, port)
		}
	}
	if s.ghAuth != nil {
		snap := s.ghAuth.Status(r.Context(), "")
		view.GitHubAuth = &snap
		if snap.Proxy != nil && snap.Proxy.UserTokenExpiresAt != nil {
			view.GitHubTokenExpires = time.Unix(*snap.Proxy.UserTokenExpiresAt, 0).UTC().Format("2006-01-02 15:04 UTC")
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tmpl.Execute(w, view); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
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
	if err := r.ParseForm(); err != nil {
		redirectWithError(w, r, fmt.Sprintf("invalid form: %v", err))
		return
	}
	var ttl time.Duration
	if rawTTL := strings.TrimSpace(r.FormValue("ttl")); rawTTL != "" {
		d, err := time.ParseDuration(rawTTL)
		if err != nil {
			redirectWithError(w, r, fmt.Sprintf("invalid ttl %q: %v", rawTTL, err))
			return
		}
		ttl = d
	}

	var piSkills []string
	for _, rawSkill := range strings.Split(r.FormValue("pi_skills"), ",") {
		if sk := strings.TrimSpace(rawSkill); sk != "" {
			piSkills = append(piSkills, sk)
		}
	}

	res, err := s.svc.Create(r.Context(), service.CreateRequest{
		Name:            r.FormValue("name"),
		Owner:           requester,
		Template:        r.FormValue("template"),
		TTL:             ttl,
		Checkpoint:      r.FormValue("checkpoint"),
		PiPreset:        strings.TrimSpace(r.FormValue("pi_preset")),
		PiSkills:        piSkills,
		PiExtraAgentsMD: strings.TrimSpace(r.FormValue("pi_extra_agents_md")),
	})
	if err != nil {
		redirectWithError(w, r, err.Error())
		return
	}
	tab := "ephemeral"
	if res.Template == s.svc.Config().PersistentTemplate {
		tab = "persistent"
	}
	http.Redirect(w, r, proxy.ControlBasePath+"?tab="+tab+"&msg="+url.QueryEscape(fmt.Sprintf("Created %s %q (%s)", res.Kind, res.Name, res.Template)), http.StatusSeeOther)
}

func normalizeDashboardTab(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "durable", "persistent", "ephemeral", "settings":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "durable"
	}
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
	redirectWithMessage(w, r, fmt.Sprintf("Suspended sandbox %q", name))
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
	redirectWithMessage(w, r, fmt.Sprintf("Resuming sandbox %q", name))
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
	redirectWithMessage(w, r, fmt.Sprintf("Deleted %q", name))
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
	redirectWithMessage(w, r, fmt.Sprintf("Created checkpoint %q from %q", cpName, name))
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
	redirectWithMessage(w, r, fmt.Sprintf("Deleted checkpoint %q", name))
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
