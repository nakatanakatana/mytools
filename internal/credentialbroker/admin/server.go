// Package admin implements the credential-broker Admin HTTP API.
package admin

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/nakatanakatana/mytools/internal/credentialbroker/provider"
	"github.com/nakatanakatana/mytools/internal/credentialbroker/store"
)

var sandboxIDRe = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)

// GrantStore is the persistence surface used by the Admin API.
type GrantStore interface {
	PutGrant(ctx context.Context, grant store.Grant) error
	GetGrant(ctx context.Context, sandboxID, provider string) (*store.Grant, error)
	ListGrants(ctx context.Context, sandboxID string) ([]store.Grant, error)
	DeleteGrant(ctx context.Context, sandboxID, provider string) error
	DeleteSandbox(ctx context.Context, sandboxID string) error
	PutOAuthToken(ctx context.Context, sandboxID, provider string, token store.OAuthToken) error
	Ping(ctx context.Context) error
}

// Options configures the Admin server.
type Options struct {
	Store     GrantStore
	Logger    *slog.Logger
	Ready     func(ctx context.Context) error
	AuthToken string
}

// Server is the credential-broker Admin HTTP handler.
type Server struct {
	store     GrantStore
	logger    *slog.Logger
	ready     func(ctx context.Context) error
	authToken string
	mux       *http.ServeMux
}

// New constructs the Admin HTTP handler.
func New(opts Options) (*Server, error) {
	if opts.Store == nil {
		return nil, errors.New("admin: store is required")
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	s := &Server{
		store:     opts.Store,
		logger:    opts.Logger,
		ready:     opts.Ready,
		authToken: strings.TrimSpace(opts.AuthToken),
		mux:       http.NewServeMux(),
	}
	s.routes()
	return s, nil
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /readyz", s.handleReadyz)
	s.mux.HandleFunc("PUT /v1/sandboxes/{sandbox_id}/grants/{provider}", s.requireAuth(s.handlePutGrant))
	s.mux.HandleFunc("DELETE /v1/sandboxes/{sandbox_id}/grants/{provider}", s.requireAuth(s.handleDeleteGrant))
	s.mux.HandleFunc("POST /v1/sandboxes/{sandbox_id}/grants/{provider}/revoke", s.requireAuth(s.handleDeleteGrant))
	s.mux.HandleFunc("DELETE /v1/sandboxes/{sandbox_id}", s.requireAuth(s.handleDeleteSandbox))
	s.mux.HandleFunc("GET /v1/sandboxes/{sandbox_id}/grants", s.requireAuth(s.handleListGrants))
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.authToken != "" {
			auth := strings.TrimSpace(r.Header.Get("Authorization"))
			var token string
			if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
				token = strings.TrimSpace(auth[7:])
			}
			if len(token) != len(s.authToken) || subtle.ConstantTimeCompare([]byte(token), []byte(s.authToken)) != 1 {
				writeError(w, http.StatusUnauthorized, "unauthorized")
				return
			}
		}
		next(w, r)
	}
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if err := s.store.Ping(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not ready"})
		return
	}
	if s.ready != nil {
		if err := s.ready(ctx); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not ready"})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

type putGrantRequest struct {
	Owner             string            `json:"owner"`
	Profile           string            `json:"profile"`
	Repositories      []string          `json:"repositories"`
	Permissions       map[string]string `json:"permissions"`
	GCPSA             string            `json:"gcp_sa"`
	GCPServiceAccount string            `json:"gcp_service_account"`
	GCPScopes         []string          `json:"gcp_scopes"`
	AllowedTools      []string          `json:"allowed_tools"`
	AllowedNamespaces []string          `json:"allowed_namespaces"`
	TTLSeconds        int64             `json:"ttl_seconds"`
	ExpiresAt         *time.Time        `json:"expires_at"`
	OAuth             *oauthRequest     `json:"oauth"`
}

type oauthRequest struct {
	RefreshToken         string     `json:"refresh_token"`
	AccessToken          string     `json:"access_token"`
	AccessTokenExpiresAt *time.Time `json:"access_token_expires_at"`
}

type grantResponse struct {
	SandboxID    string            `json:"sandbox_id"`
	Owner        string            `json:"owner"`
	Provider     string            `json:"provider"`
	Profile      string            `json:"profile,omitempty"`
	Repositories []string          `json:"repositories,omitempty"`
	Permissions  map[string]string `json:"permissions,omitempty"`
	GCPSA        string            `json:"gcp_sa,omitempty"`
	GCPScopes         []string          `json:"gcp_scopes,omitempty"`
	AllowedTools      []string          `json:"allowed_tools,omitempty"`
	AllowedNamespaces []string          `json:"allowed_namespaces,omitempty"`
	ExpiresAt         *time.Time        `json:"expires_at,omitempty"`
	CreatedAt    *time.Time        `json:"created_at,omitempty"`
	UpdatedAt    *time.Time        `json:"updated_at,omitempty"`
}

func (s *Server) handlePutGrant(w http.ResponseWriter, r *http.Request) {
	sandboxID := r.PathValue("sandbox_id")
	providerName := r.PathValue("provider")
	if !validSandboxID(sandboxID) {
		writeError(w, http.StatusBadRequest, "invalid sandbox_id")
		return
	}
	if !validProvider(providerName) {
		writeError(w, http.StatusBadRequest, "unsupported provider")
		return
	}

	var req putGrantRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Owner = strings.TrimSpace(req.Owner)
	if req.Owner == "" {
		writeError(w, http.StatusBadRequest, "owner is required")
		return
	}
	if strings.TrimSpace(req.GCPServiceAccount) == "" {
		req.GCPServiceAccount = req.GCPSA
	}
	expiresAt, err := grantExpiry(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if providerName == provider.GCPName && strings.TrimSpace(req.GCPServiceAccount) == "" {
		writeError(w, http.StatusBadRequest, "gcp_service_account is required for gcp grants")
		return
	}
	if req.OAuth != nil && req.OAuth.RefreshToken == "" && req.OAuth.AccessToken == "" {
		writeError(w, http.StatusBadRequest, "oauth requires refresh_token or access_token")
		return
	}

	grant := store.Grant{
		SandboxID:         sandboxID,
		Owner:             req.Owner,
		Provider:          providerName,
		Profile:           strings.TrimSpace(req.Profile),
		Repositories:      req.Repositories,
		Permissions:       req.Permissions,
		GCPServiceAccount: strings.TrimSpace(req.GCPServiceAccount),
		GCPScopes:         req.GCPScopes,
		AllowedTools:      req.AllowedTools,
		AllowedNamespaces: req.AllowedNamespaces,
		ExpiresAt:         expiresAt,
	}
	if err := s.store.PutGrant(r.Context(), grant); err != nil {
		s.logger.Error("put grant failed", "sandbox_id", sandboxID, "provider", providerName, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to store grant")
		return
	}
	if req.OAuth != nil {
		token := store.OAuthToken{RefreshToken: req.OAuth.RefreshToken, AccessToken: req.OAuth.AccessToken}
		if req.OAuth.AccessTokenExpiresAt != nil {
			token.AccessTokenExpiresAt = *req.OAuth.AccessTokenExpiresAt
		}
		if err := s.store.PutOAuthToken(r.Context(), sandboxID, providerName, token); err != nil {
			s.logger.Error("put OAuth token failed", "sandbox_id", sandboxID, "provider", providerName, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to store OAuth token")
			return
		}
	}
	stored, err := s.store.GetGrant(r.Context(), sandboxID, providerName)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read stored grant")
		return
	}
	s.logger.Info("grant upserted", "sandbox_id", sandboxID, "provider", providerName, "owner", req.Owner, "profile", req.Profile)
	writeJSON(w, http.StatusOK, toGrantResponse(stored))
}

func (s *Server) handleDeleteGrant(w http.ResponseWriter, r *http.Request) {
	sandboxID := r.PathValue("sandbox_id")
	providerName := r.PathValue("provider")
	if !validSandboxID(sandboxID) {
		writeError(w, http.StatusBadRequest, "invalid sandbox_id")
		return
	}
	if !validProvider(providerName) {
		writeError(w, http.StatusBadRequest, "unsupported provider")
		return
	}
	if err := s.store.DeleteGrant(r.Context(), sandboxID, providerName); err != nil {
		s.logger.Error("delete grant failed", "sandbox_id", sandboxID, "provider", providerName, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete grant")
		return
	}
	s.logger.Info("grant revoked", "sandbox_id", sandboxID, "provider", providerName)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteSandbox(w http.ResponseWriter, r *http.Request) {
	sandboxID := r.PathValue("sandbox_id")
	if !validSandboxID(sandboxID) {
		writeError(w, http.StatusBadRequest, "invalid sandbox_id")
		return
	}
	if err := s.store.DeleteSandbox(r.Context(), sandboxID); err != nil {
		s.logger.Error("delete sandbox grants failed", "sandbox_id", sandboxID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete sandbox grants")
		return
	}
	s.logger.Info("sandbox grants revoked", "sandbox_id", sandboxID)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListGrants(w http.ResponseWriter, r *http.Request) {
	sandboxID := r.PathValue("sandbox_id")
	if !validSandboxID(sandboxID) {
		writeError(w, http.StatusBadRequest, "invalid sandbox_id")
		return
	}
	grants, err := s.store.ListGrants(r.Context(), sandboxID)
	if err != nil {
		s.logger.Error("list grants failed", "sandbox_id", sandboxID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to list grants")
		return
	}
	out := make([]grantResponse, 0, len(grants))
	for i := range grants {
		out = append(out, toGrantResponse(&grants[i]))
	}
	writeJSON(w, http.StatusOK, map[string]any{"sandbox_id": sandboxID, "grants": out})
}

func grantExpiry(req putGrantRequest) (time.Time, error) {
	if req.TTLSeconds < 0 {
		return time.Time{}, errors.New("ttl_seconds must not be negative")
	}
	if req.TTLSeconds > 0 && req.ExpiresAt != nil {
		return time.Time{}, errors.New("set either ttl_seconds or expires_at, not both")
	}
	expiresAt := time.Time{}
	if req.ExpiresAt != nil {
		expiresAt = req.ExpiresAt.UTC()
	} else if req.TTLSeconds > 0 {
		expiresAt = time.Now().UTC().Add(time.Duration(req.TTLSeconds) * time.Second)
	}
	if !expiresAt.IsZero() && !expiresAt.After(time.Now()) {
		return time.Time{}, errors.New("grant expiry must be in the future")
	}
	return expiresAt, nil
}

func toGrantResponse(grant *store.Grant) grantResponse {
	resp := grantResponse{
		SandboxID:    grant.SandboxID,
		Owner:        grant.Owner,
		Provider:     grant.Provider,
		Profile:      grant.Profile,
		Repositories: grant.Repositories,
		Permissions:  grant.Permissions,
		GCPSA:        grant.GCPServiceAccount,
		GCPScopes:         grant.GCPScopes,
		AllowedTools:      grant.AllowedTools,
		AllowedNamespaces: grant.AllowedNamespaces,
	}
	if !grant.ExpiresAt.IsZero() {
		t := grant.ExpiresAt
		resp.ExpiresAt = &t
	}
	if !grant.CreatedAt.IsZero() {
		t := grant.CreatedAt
		resp.CreatedAt = &t
	}
	if !grant.UpdatedAt.IsZero() {
		t := grant.UpdatedAt
		resp.UpdatedAt = &t
	}
	return resp
}

func decodeJSON(w http.ResponseWriter, r *http.Request, out any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("request body is required")
		}
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	if dec.More() {
		return errors.New("request body must contain a single JSON object")
	}
	return nil
}

func validSandboxID(id string) bool {
	return sandboxIDRe.MatchString(id)
}

func validProvider(name string) bool {
	switch name {
	case provider.GitHubName, provider.GrafanaName, provider.GCPName, provider.SlackName, provider.K8sName:
		return true
	default:
		return false
	}
}

func writeJSON(w http.ResponseWriter, statusCode int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, statusCode int, message string) {
	writeJSON(w, statusCode, map[string]string{"error": message})
}
