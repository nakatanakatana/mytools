package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/nakatanakatana/mytools/internal/credentialbroker/store"
	"github.com/nakatanakatana/mytools/internal/credentialbroker/tokencache"
)

const (
	defaultSTSURL            = "https://sts.googleapis.com/v1/token"
	defaultIAMCredentialsURL = "https://iamcredentials.googleapis.com/v1"
	defaultGCPScope          = "https://www.googleapis.com/auth/cloud-platform"
	stsFederatedScope        = "https://www.googleapis.com/auth/cloud-platform"
)

// OIDCTokenSource supplies a Pocket ID OIDC JWT for GCP WIF.
type OIDCTokenSource interface {
	Token(ctx context.Context) (string, error)
}

// FileOIDCTokenSource reads a JWT from a mounted file on every call.
type FileOIDCTokenSource struct {
	Path string
}

// Token returns the trimmed token file contents.
func (f FileOIDCTokenSource) Token(_ context.Context) (string, error) {
	if strings.TrimSpace(f.Path) == "" {
		return "", fmt.Errorf("%w: GCP OIDC token path is not configured", ErrDenied)
	}
	raw, err := os.ReadFile(f.Path)
	if err != nil {
		return "", fmt.Errorf("%w: read GCP OIDC token: %v", ErrDenied, err)
	}
	token := strings.TrimSpace(string(raw))
	if token == "" {
		return "", fmt.Errorf("%w: GCP OIDC token file is empty", ErrDenied)
	}
	return token, nil
}

// GCPOptions configures the GCP Workload Identity Federation provider.
type GCPOptions struct {
	WIFAudience       string
	STSURL            string
	IAMCredentialsURL string
	OIDCTokenSource   OIDCTokenSource
	HTTPClient        *http.Client
	Tokens            *tokencache.Cache
	Now               func() time.Time
	DefaultScopes     []string
}

// GCP exchanges a Pocket ID OIDC JWT for a downscoped GCP access token.
type GCP struct {
	audience     string
	stsURL       string
	iamURL       string
	oidc         OIDCTokenSource
	httpClient   *http.Client
	tokens       *tokencache.Cache
	now          func() time.Time
	defaultScope []string
}

// NewGCP constructs the GCP provider.
func NewGCP(opts GCPOptions) (*GCP, error) {
	if strings.TrimSpace(opts.WIFAudience) == "" {
		return nil, fmt.Errorf("%w: GCP WIF audience is required", ErrDenied)
	}
	if opts.OIDCTokenSource == nil {
		return nil, fmt.Errorf("%w: GCP OIDC token source is required", ErrDenied)
	}
	if opts.STSURL == "" {
		opts.STSURL = defaultSTSURL
	}
	if opts.IAMCredentialsURL == "" {
		opts.IAMCredentialsURL = defaultIAMCredentialsURL
	}
	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{Timeout: 20 * time.Second}
	}
	if opts.Tokens == nil {
		opts.Tokens = tokencache.New()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if len(opts.DefaultScopes) == 0 {
		opts.DefaultScopes = []string{defaultGCPScope}
	}
	return &GCP{
		audience:     opts.WIFAudience,
		stsURL:       opts.STSURL,
		iamURL:       strings.TrimRight(opts.IAMCredentialsURL, "/"),
		oidc:         opts.OIDCTokenSource,
		httpClient:   opts.HTTPClient,
		tokens:       opts.Tokens,
		now:          opts.Now,
		defaultScope: append([]string(nil), opts.DefaultScopes...),
	}, nil
}

// Name implements Provider.
func (g *GCP) Name() string { return GCPName }

// Authorize returns a Bearer token for the grant's service account and scopes.
func (g *GCP) Authorize(ctx context.Context, _ Request, grant *store.Grant) (*Result, error) {
	if grant == nil || strings.TrimSpace(grant.GCPServiceAccount) == "" {
		return nil, fmt.Errorf("%w: GCP grant has no service account", ErrDenied)
	}
	scopes := grant.GCPScopes
	if len(scopes) == 0 {
		scopes = g.defaultScope
	}
	key := "gcp:" + grant.GCPServiceAccount + ":" + strings.Join(scopes, "\x00")
	tok, err := g.tokens.Get(ctx, key, func(ctx context.Context) (tokencache.Token, error) {
		return g.refresh(ctx, grant.GCPServiceAccount, scopes)
	})
	if err != nil {
		return nil, err
	}
	return &Result{Authorization: "Bearer " + tok.Value, Metadata: BaseMetadata(grant)}, nil
}

func (g *GCP) refresh(ctx context.Context, serviceAccount string, scopes []string) (tokencache.Token, error) {
	oidcToken, err := g.oidc.Token(ctx)
	if err != nil {
		return tokencache.Token{}, err
	}
	federated, err := g.exchangeSTS(ctx, oidcToken)
	if err != nil {
		return tokencache.Token{}, err
	}
	accessToken, expiresAt, err := g.generateAccessToken(ctx, federated, serviceAccount, scopes)
	if err != nil {
		return tokencache.Token{}, err
	}
	return tokencache.Token{Value: accessToken, ExpiresAt: expiresAt}, nil
}

func (g *GCP) exchangeSTS(ctx context.Context, oidcToken string) (string, error) {
	form := url.Values{
		"grant_type":           {"urn:ietf:params:oauth:grant-type:token-exchange"},
		"audience":             {g.audience},
		"scope":                {stsFederatedScope},
		"requested_token_type": {"urn:ietf:params:oauth:token-type:access_token"},
		"subject_token_type":   {"urn:ietf:params:oauth:token-type:jwt"},
		"subject_token":        {oidcToken},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.stsURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("%w: build GCP STS request: %v", ErrDenied, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := g.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: exchange GCP STS token: %v", ErrDenied, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("%w: GCP STS returned %s", ErrDenied, resp.Status)
	}
	var payload struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("%w: decode GCP STS response: %v", ErrDenied, err)
	}
	if payload.AccessToken == "" {
		return "", fmt.Errorf("%w: GCP STS response had no access token", ErrDenied)
	}
	return payload.AccessToken, nil
}

func (g *GCP) generateAccessToken(ctx context.Context, federatedToken, serviceAccount string, scopes []string) (string, time.Time, error) {
	endpoint := fmt.Sprintf("%s/projects/-/serviceAccounts/%s:generateAccessToken", g.iamURL, url.PathEscape(serviceAccount))
	payload, _ := json.Marshal(map[string]any{"scope": scopes, "lifetime": "3600s"})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(payload)))
	if err != nil {
		return "", time.Time{}, fmt.Errorf("%w: build IAM generateAccessToken request: %v", ErrDenied, err)
	}
	req.Header.Set("Authorization", "Bearer "+federatedToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := g.httpClient.Do(req)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("%w: call IAM generateAccessToken: %v", ErrDenied, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", time.Time{}, fmt.Errorf("%w: IAM generateAccessToken returned %s", ErrDenied, resp.Status)
	}
	var out struct {
		AccessToken string `json:"accessToken"`
		ExpireTime  string `json:"expireTime"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", time.Time{}, fmt.Errorf("%w: decode IAM generateAccessToken: %v", ErrDenied, err)
	}
	if out.AccessToken == "" {
		return "", time.Time{}, fmt.Errorf("%w: IAM generateAccessToken returned no token", ErrDenied)
	}
	expires := g.now().Add(50 * time.Minute)
	if out.ExpireTime != "" {
		if parsed, err := time.Parse(time.RFC3339, out.ExpireTime); err == nil {
			expires = parsed
		}
	}
	return out.AccessToken, expires, nil
}
