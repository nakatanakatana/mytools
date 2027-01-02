// Package brokerclient calls the credential-broker Admin API.
package brokerclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Grant is a redacted grant returned by the Admin API.
type Grant struct {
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

// GrantRequest is the Admin API PUT body.
type GrantRequest struct {
	Owner        string            `json:"owner,omitempty"`
	Profile      string            `json:"profile,omitempty"`
	Repositories []string          `json:"repositories,omitempty"`
	Permissions  map[string]string `json:"permissions,omitempty"`
	GCPSA        string            `json:"gcp_sa,omitempty"`
	GCPScopes         []string          `json:"gcp_scopes,omitempty"`
	AllowedTools      []string          `json:"allowed_tools,omitempty"`
	AllowedNamespaces []string          `json:"allowed_namespaces,omitempty"`
	TTLSeconds        int64             `json:"ttl_seconds,omitempty"`
	ExpiresAt    *time.Time        `json:"expires_at,omitempty"`
	OAuth        *OAuthTokens      `json:"oauth,omitempty"`
}

// OAuthTokens carries optional user OAuth state for a grant.
type OAuthTokens struct {
	RefreshToken         string     `json:"refresh_token,omitempty"`
	AccessToken          string     `json:"access_token,omitempty"`
	AccessTokenExpiresAt *time.Time `json:"access_token_expires_at,omitempty"`
}

// HTTPError is a non-2xx Admin API response.
type HTTPError struct {
	StatusCode int
	Message    string
}

func (e *HTTPError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("credential-broker admin returned HTTP %d", e.StatusCode)
	}
	return fmt.Sprintf("credential-broker admin returned HTTP %d: %s", e.StatusCode, e.Message)
}

// Client is an Admin API client.
type Client struct {
	base      *url.URL
	http      *http.Client
	authToken string
}

// SetAuthToken configures a Bearer token sent on Admin API requests.
func (c *Client) SetAuthToken(token string) {
	c.authToken = strings.TrimSpace(token)
}

// New constructs a client. baseURL must be an http(s) URL.
func New(baseURL string, httpClient *http.Client) (*Client, error) {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("invalid credential-broker admin URL %q", baseURL)
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{base: u, http: httpClient}, nil
}

// PutGrant creates or updates one grant.
func (c *Client) PutGrant(ctx context.Context, sandboxID, provider string, req GrantRequest) (*Grant, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	httpReq, err := c.newRequest(ctx, http.MethodPut, sandboxID, provider, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	var out Grant
	if err := c.do(httpReq, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteGrant revokes one provider grant.
func (c *Client) DeleteGrant(ctx context.Context, sandboxID, provider string) error {
	httpReq, err := c.newRequest(ctx, http.MethodDelete, sandboxID, provider, nil)
	if err != nil {
		return err
	}
	return c.do(httpReq, nil)
}

// RevokeGrant explicitly revokes one provider grant via POST .../revoke.
func (c *Client) RevokeGrant(ctx context.Context, sandboxID, provider string) error {
	httpReq, err := c.newRequest(ctx, http.MethodPost, sandboxID, provider, nil)
	if err != nil {
		return err
	}
	httpReq.URL.Path += "/revoke"
	return c.do(httpReq, nil)
}

// DeleteSandbox revokes every grant for a sandbox.
func (c *Client) DeleteSandbox(ctx context.Context, sandboxID string) error {
	httpReq, err := c.newRequest(ctx, http.MethodDelete, sandboxID, "", nil)
	if err != nil {
		return err
	}
	return c.do(httpReq, nil)
}

// ListGrants returns the redacted grants for a sandbox.
func (c *Client) ListGrants(ctx context.Context, sandboxID string) ([]Grant, error) {
	httpReq, err := c.newRequest(ctx, http.MethodGet, sandboxID, "", nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Grants []Grant `json:"grants"`
	}
	if err := c.do(httpReq, &out); err != nil {
		return nil, err
	}
	return out.Grants, nil
}

func (c *Client) newRequest(ctx context.Context, method, sandboxID, provider string, body io.Reader) (*http.Request, error) {
	if strings.TrimSpace(sandboxID) == "" || strings.ContainsAny(sandboxID, "/?#") {
		return nil, fmt.Errorf("invalid sandbox ID %q", sandboxID)
	}
	if strings.ContainsAny(provider, "/?#") {
		return nil, fmt.Errorf("invalid provider %q", provider)
	}
	u := *c.base
	basePath := strings.TrimRight(c.base.Path, "/")
	u.Path = basePath + "/v1/sandboxes/" + sandboxID
	if method != http.MethodDelete || provider != "" {
		u.Path += "/grants"
	}
	if provider != "" {
		u.Path += "/" + provider
	}
	u.RawPath = ""
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if c.authToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.authToken)
	}
	return req, nil
}

func (c *Client) do(req *http.Request, out any) error {
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("credential-broker admin request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		var payload struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &payload)
		return &HTTPError{StatusCode: resp.StatusCode, Message: payload.Error}
	}
	if out == nil || resp.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out); err != nil {
		return fmt.Errorf("decode credential-broker admin response: %w", err)
	}
	return nil
}
