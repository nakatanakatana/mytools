package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/brokerclient"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/githubauth"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/owner"
)

func (s *Server) handleSlackLogin(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.slackAuth == nil || !s.slackAuth.Enabled() {
		redirectWithError(w, r, "Slack OAuth is not configured")
		return
	}
	sandboxID := strings.TrimSpace(r.URL.Query().Get("sandbox"))
	if sandboxID == "" {
		redirectWithError(w, r, "sandbox is required for Slack login")
		return
	}
	// Verify requester owns the sandbox before starting OAuth.
	if _, err := s.svc.EnsureRunningAndReady(r.Context(), requester, sandboxID); err != nil && errors.Is(err, owner.ErrForbidden) {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	profile := strings.TrimSpace(r.URL.Query().Get("profile"))
	scheme := "https"
	if r.TLS == nil && !strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") && strings.HasPrefix(r.Host, "localhost") {
		scheme = "http"
	}
	redirectURI := fmt.Sprintf("%s://%s/_control/slack/callback", scheme, r.Host)
	state, authURL, err := s.slackAuth.StartAuth(sandboxID, requester, profile, redirectURI)
	if err != nil {
		redirectWithError(w, r, fmt.Sprintf("Slack OAuth start failed: %v", err))
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     slackOAuthStateCookie,
		Value:    state,
		Path:     "/_control/slack/callback",
		MaxAge:   600,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   scheme == "https",
	})
	http.Redirect(w, r, authURL, http.StatusFound)
}

func (s *Server) handleSlackCallback(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.slackAuth == nil || !s.slackAuth.Enabled() {
		redirectWithError(w, r, "Slack OAuth is not configured")
		return
	}
	// Clear one-time state cookie immediately.
	http.SetCookie(w, &http.Cookie{
		Name:     slackOAuthStateCookie,
		Value:    "",
		Path:     "/_control/slack/callback",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	if errParam := strings.TrimSpace(r.URL.Query().Get("error")); errParam != "" {
		redirectWithError(w, r, fmt.Sprintf("Slack authorization declined: %s", errParam))
		return
	}
	cookieVal := ""
	if c, err := r.Cookie(slackOAuthStateCookie); err == nil {
		cookieVal = c.Value
	}
	sandboxID, err := s.slackAuth.CompleteAuth(r.Context(), r.URL.Query().Get("code"), r.URL.Query().Get("state"), cookieVal, requester)
	if err != nil {
		redirectWithError(w, r, fmt.Sprintf("Slack authorization failed: %v", err))
		return
	}
	s.svc.SyncSandboxMCP(r.Context(), sandboxID)
	redirectWithMessage(w, r, fmt.Sprintf("Slack MCP authorized for %s", sandboxID))
}

func (s *Server) handleGitHubStatus(w http.ResponseWriter, r *http.Request) {
	if s.ghAuth == nil {
		http.Error(w, "github auth not configured", http.StatusNotFound)
		return
	}
	sandboxID := strings.TrimSpace(r.URL.Query().Get("sandbox"))
	if sandboxID != "" {
		requester, ok := requireOwner(w, r)
		if !ok {
			return
		}
		if _, err := s.svc.ListGrants(r.Context(), requester, sandboxID); err != nil {
			writeOwnerOrBadRequestError(w, err)
			return
		}
	}
	snap := s.ghAuth.Status(r.Context(), sandboxID)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(snap)
}

func (s *Server) handleGitHubLogin(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.ghAuth == nil || !s.ghAuth.Enabled() {
		if wantsJSON(r) {
			http.Error(w, "github device flow is disabled", http.StatusBadRequest)
			return
		}
		redirectWithError(w, r, "GitHub Device Flow is disabled (GITHUB_APP_CLIENT_ID is not set)")
		return
	}
	sandboxID := extractGitHubSandboxID(r)
	if sandboxID == "" {
		if wantsJSON(r) {
			http.Error(w, "sandbox is required", http.StatusBadRequest)
			return
		}
		redirectWithError(w, r, "Select a sandbox before starting GitHub Device Flow")
		return
	}
	if _, err := s.svc.ListGrants(r.Context(), requester, sandboxID); err != nil {
		if wantsJSON(r) {
			writeOwnerOrBadRequestError(w, err)
			return
		}
		redirectWithError(w, r, err.Error())
		return
	}
	flow, done, err := s.ghAuth.StartDeviceFlow(r.Context(), sandboxID, requester)
	if err != nil {
		if wantsJSON(r) {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		redirectWithError(w, r, err.Error())
		return
	}
	if done != nil {
		go func(sb string, ch <-chan githubauth.FlowStatus) {
			res, ok := <-ch
			if !ok || res.State != githubauth.FlowStateCompleted {
				return
			}
			syncCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			s.svc.SyncSandboxMCP(syncCtx, sb)
		}(sandboxID, done)
	}
	if wantsJSON(r) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(flow)
		return
	}
	redirectWithMessage(w, r, fmt.Sprintf("GitHub Device Flow started for %s. Enter code %s at %s", sandboxID, flow.UserCode, flow.VerificationURI))
}

func (s *Server) handleGitHubLogout(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	if s.ghAuth == nil {
		if wantsJSON(r) {
			http.Error(w, "github auth not configured", http.StatusNotFound)
			return
		}
		redirectWithError(w, r, "GitHub auth is not configured")
		return
	}
	sandboxID := extractGitHubSandboxID(r)
	if sandboxID == "" {
		if wantsJSON(r) {
			http.Error(w, "sandbox is required", http.StatusBadRequest)
			return
		}
		redirectWithError(w, r, "Select a sandbox before revoking GitHub auth")
		return
	}
	if _, err := s.svc.ListGrants(r.Context(), requester, sandboxID); err != nil {
		if wantsJSON(r) {
			writeOwnerOrBadRequestError(w, err)
			return
		}
		redirectWithError(w, r, err.Error())
		return
	}
	st, err := s.ghAuth.Logout(r.Context(), sandboxID)
	if err != nil {
		if wantsJSON(r) {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		redirectWithError(w, r, err.Error())
		return
	}
	s.svc.SyncSandboxMCP(r.Context(), sandboxID)
	if wantsJSON(r) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(st)
		return
	}
	redirectWithMessage(w, r, fmt.Sprintf("Revoked GitHub grant for %s (mode: %s)", sandboxID, st.Mode))
}

func extractGitHubSandboxID(r *http.Request) string {
	if v := strings.TrimSpace(r.URL.Query().Get("sandbox")); v != "" {
		return v
	}
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		var body struct {
			Sandbox   string `json:"sandbox"`
			SandboxID string `json:"sandbox_id"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<16)).Decode(&body); err == nil {
			if v := strings.TrimSpace(body.SandboxID); v != "" {
				return v
			}
			if v := strings.TrimSpace(body.Sandbox); v != "" {
				return v
			}
		}
		return ""
	}
	_ = r.ParseForm()
	if v := strings.TrimSpace(r.FormValue("sandbox_id")); v != "" {
		return v
	}
	return strings.TrimSpace(r.FormValue("sandbox"))
}

func (s *Server) handleListGrants(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	grants, err := s.svc.ListGrants(r.Context(), requester, name)
	if err != nil {
		handleGrantError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"sandbox": name, "grants": grants})
}

func (s *Server) handlePutGrant(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	providerName := r.PathValue("provider")
	if !validGrantProvider(providerName) {
		http.Error(w, "unsupported provider", http.StatusBadRequest)
		return
	}
	var req brokerclient.GrantRequest
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("invalid grant body: %v", err), http.StatusBadRequest)
		return
	}
	grant, err := s.svc.PutGrant(r.Context(), requester, name, providerName, req)
	if err != nil {
		handleGrantError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(grant)
}

func (s *Server) handleDeleteGrant(w http.ResponseWriter, r *http.Request) {
	requester, ok := requireOwner(w, r)
	if !ok {
		return
	}
	name := r.PathValue("name")
	providerName := r.PathValue("provider")
	if !validGrantProvider(providerName) {
		http.Error(w, "unsupported provider", http.StatusBadRequest)
		return
	}
	if err := s.svc.DeleteGrant(r.Context(), requester, name, providerName); err != nil {
		handleGrantError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func validGrantProvider(providerName string) bool {
	switch providerName {
	case "github", "grafana", "gcp", "slack", "k8s":
		return true
	default:
		return false
	}
}

func handleGrantError(w http.ResponseWriter, err error) {
	status := http.StatusBadGateway
	if owner.IsForbidden(err) {
		status = http.StatusForbidden
	} else {
		var httpErr *brokerclient.HTTPError
		if errors.As(err, &httpErr) {
			switch {
			case httpErr.StatusCode >= 400 && httpErr.StatusCode < 500:
				status = httpErr.StatusCode
			default:
				status = http.StatusBadGateway
			}
		}
	}
	http.Error(w, err.Error(), status)
}
