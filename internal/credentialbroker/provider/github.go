package provider

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nakatanakatana/mytools/internal/credentialbroker/store"
	"github.com/nakatanakatana/mytools/internal/credentialbroker/tokencache"
)

const (
	defaultGitHubAPIURL   = "https://api.github.com"
	defaultGitHubTokenURL = "https://github.com/login/oauth/access_token"
)

// GitHubOptions configures the GitHub credential provider.
type GitHubOptions struct {
	AppID          int64
	InstallationID int64
	PrivateKeyPEM  []byte
	APIBaseURL     string

	OAuthClientID     string
	OAuthClientSecret string
	OAuthTokenURL     string

	HTTPClient *http.Client
	TokenStore OAuthTokenStore
	Tokens     *tokencache.Cache
	Now        func() time.Time
}

// GitHub issues downscoped user OAuth or GitHub App installation tokens.
type GitHub struct {
	appID          int64
	installationID int64
	privateKey     *rsa.PrivateKey
	apiBaseURL     string
	oauthClientID  string
	oauthSecret    string
	oauthTokenURL  string
	httpClient     *http.Client
	tokenStore     OAuthTokenStore
	tokens         *tokencache.Cache
	now            func() time.Time
}

// NewGitHub constructs a GitHub provider. App credentials are optional when
// only user OAuth grants are used.
func NewGitHub(opts GitHubOptions) (*GitHub, error) {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{Timeout: 20 * time.Second}
	}
	if opts.Tokens == nil {
		opts.Tokens = tokencache.New()
	}
	if opts.APIBaseURL == "" {
		opts.APIBaseURL = defaultGitHubAPIURL
	}
	if opts.OAuthTokenURL == "" {
		opts.OAuthTokenURL = defaultGitHubTokenURL
	}
	var key *rsa.PrivateKey
	if len(opts.PrivateKeyPEM) > 0 {
		parsed, err := parseRSAPrivateKey(opts.PrivateKeyPEM)
		if err != nil {
			return nil, err
		}
		key = parsed
	}
	return &GitHub{
		appID:          opts.AppID,
		installationID: opts.InstallationID,
		privateKey:     key,
		apiBaseURL:     strings.TrimRight(opts.APIBaseURL, "/"),
		oauthClientID:  opts.OAuthClientID,
		oauthSecret:    opts.OAuthClientSecret,
		oauthTokenURL:  opts.OAuthTokenURL,
		httpClient:     opts.HTTPClient,
		tokenStore:     opts.TokenStore,
		tokens:         opts.Tokens,
		now:            opts.Now,
	}, nil
}

// Name implements Provider.
func (g *GitHub) Name() string { return GitHubName }

// Authorize returns a user OAuth token when available, otherwise a downscoped
// GitHub App installation token.
func (g *GitHub) Authorize(ctx context.Context, req Request, grant *store.Grant) (*Result, error) {
	if err := checkGitHubReadOnly(grant, req); err != nil {
		return nil, err
	}
	if token, ok, err := g.userToken(ctx, grant.SandboxID); err != nil {
		return nil, err
	} else if ok {
		return &Result{Authorization: githubAuthorization(req, token), Metadata: BaseMetadata(grant)}, nil
	}
	if !g.appConfigured() {
		return nil, fmt.Errorf("%w: no GitHub user OAuth token and GitHub App is not configured", ErrDenied)
	}
	token, err := g.installationToken(ctx, grant)
	if err != nil {
		return nil, err
	}
	return &Result{Authorization: githubAuthorization(req, token), Metadata: BaseMetadata(grant)}, nil
}

func (g *GitHub) appConfigured() bool {
	return g.appID > 0 && g.installationID > 0 && g.privateKey != nil
}

func (g *GitHub) userToken(ctx context.Context, sandboxID string) (string, bool, error) {
	if g.tokenStore == nil {
		return "", false, nil
	}
	tok, err := g.tokenStore.GetOAuthToken(ctx, sandboxID, GitHubName)
	if errors.Is(err, store.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("%w: load GitHub OAuth token: %v", ErrDenied, err)
	}
	if tok.AccessToken != "" && (tok.AccessTokenExpiresAt.IsZero() || g.now().Add(time.Minute).Before(tok.AccessTokenExpiresAt)) {
		return tok.AccessToken, true, nil
	}
	if tok.RefreshToken == "" {
		return "", false, nil
	}
	refreshed, err := g.refreshOAuth(ctx, tok.RefreshToken)
	if err != nil {
		return "", false, err
	}
	if refreshed.RefreshToken == "" {
		refreshed.RefreshToken = tok.RefreshToken
	}
	if err := g.tokenStore.PutOAuthToken(ctx, sandboxID, GitHubName, refreshed); err != nil {
		return "", false, fmt.Errorf("%w: persist refreshed GitHub OAuth token: %v", ErrDenied, err)
	}
	return refreshed.AccessToken, true, nil
}

func (g *GitHub) refreshOAuth(ctx context.Context, refreshToken string) (store.OAuthToken, error) {
	if g.oauthClientID == "" || g.oauthSecret == "" {
		return store.OAuthToken{}, fmt.Errorf("%w: GitHub OAuth client credentials are not configured", ErrDenied)
	}
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
		"client_id":     {g.oauthClientID},
		"client_secret": {g.oauthSecret},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.oauthTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return store.OAuthToken{}, fmt.Errorf("%w: build GitHub OAuth refresh request: %v", ErrDenied, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := g.httpClient.Do(req)
	if err != nil {
		return store.OAuthToken{}, fmt.Errorf("%w: refresh GitHub OAuth token: %v", ErrDenied, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return store.OAuthToken{}, fmt.Errorf("%w: GitHub OAuth refresh returned %s", ErrDenied, resp.Status)
	}
	var payload struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
		Error        string `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return store.OAuthToken{}, fmt.Errorf("%w: decode GitHub OAuth refresh: %v", ErrDenied, err)
	}
	if payload.Error != "" || payload.AccessToken == "" {
		return store.OAuthToken{}, fmt.Errorf("%w: GitHub OAuth refresh failed: %s", ErrDenied, payload.Error)
	}
	tok := store.OAuthToken{AccessToken: payload.AccessToken, RefreshToken: payload.RefreshToken}
	if payload.ExpiresIn > 0 {
		tok.AccessTokenExpiresAt = g.now().Add(time.Duration(payload.ExpiresIn) * time.Second)
	}
	return tok, nil
}

func (g *GitHub) installationToken(ctx context.Context, grant *store.Grant) (string, error) {
	key := g.installationCacheKey(grant)
	tok, err := g.tokens.Get(ctx, key, func(ctx context.Context) (tokencache.Token, error) {
		return g.requestInstallationToken(ctx, grant)
	})
	if err != nil {
		return "", err
	}
	return tok.Value, nil
}

func (g *GitHub) installationCacheKey(grant *store.Grant) string {
	repos := append([]string(nil), grant.Repositories...)
	sort.Strings(repos)
	perms := make([]string, 0, len(grant.Permissions))
	for k, v := range grant.Permissions {
		perms = append(perms, k+"="+v)
	}
	sort.Strings(perms)
	return "github-app:" + strconv.FormatInt(g.installationID, 10) + ":" + strings.Join(repos, ",") + ":" + strings.Join(perms, ",")
}

func (g *GitHub) requestInstallationToken(ctx context.Context, grant *store.Grant) (tokencache.Token, error) {
	jwt, err := g.appJWT()
	if err != nil {
		return tokencache.Token{}, err
	}
	body := map[string]any{}
	if repos := normalizeInstallationRepositories(grant.Repositories); len(repos) > 0 {
		body["repositories"] = repos
	}
	if len(grant.Permissions) > 0 {
		body["permissions"] = grant.Permissions
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return tokencache.Token{}, fmt.Errorf("%w: encode installation token request: %v", ErrDenied, err)
	}
	endpoint := fmt.Sprintf("%s/app/installations/%d/access_tokens", g.apiBaseURL, g.installationID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(raw)))
	if err != nil {
		return tokencache.Token{}, fmt.Errorf("%w: build installation token request: %v", ErrDenied, err)
	}
	req.Header.Set("Authorization", "Bearer "+jwt)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Content-Type", "application/json")
	resp, err := g.httpClient.Do(req)
	if err != nil {
		return tokencache.Token{}, fmt.Errorf("%w: request GitHub installation token: %v", ErrDenied, err)
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if msg := extractGitHubErrorMessage(respBody); msg != "" {
			return tokencache.Token{}, fmt.Errorf("%w: GitHub installation token returned %s: %s", ErrDenied, resp.Status, msg)
		}
		return tokencache.Token{}, fmt.Errorf("%w: GitHub installation token returned %s", ErrDenied, resp.Status)
	}
	var payload struct {
		Token     string `json:"token"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := json.Unmarshal(respBody, &payload); err != nil {
		return tokencache.Token{}, fmt.Errorf("%w: decode installation token: %v", ErrDenied, err)
	}
	if payload.Token == "" {
		return tokencache.Token{}, fmt.Errorf("%w: GitHub installation token response was empty", ErrDenied)
	}
	expires := g.now().Add(50 * time.Minute)
	if payload.ExpiresAt != "" {
		if parsed, err := time.Parse(time.RFC3339, payload.ExpiresAt); err == nil {
			expires = parsed
		}
	}
	return tokencache.Token{Value: payload.Token, ExpiresAt: expires}, nil
}

// normalizeInstallationRepositories converts "owner/repo" entries into the bare
// repository names required by GitHub's POST /app/installations/{id}/access_tokens API.
func normalizeInstallationRepositories(repos []string) []string {
	if len(repos) == 0 {
		return nil
	}
	out := make([]string, 0, len(repos))
	seen := make(map[string]struct{}, len(repos))
	for _, r := range repos {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if _, after, ok := strings.Cut(r, "/"); ok {
			r = strings.TrimSpace(after)
		}
		if r == "" {
			continue
		}
		if _, dup := seen[r]; dup {
			continue
		}
		seen[r] = struct{}{}
		out = append(out, r)
	}
	return out
}

func extractGitHubErrorMessage(body []byte) string {
	var errResp struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &errResp); err != nil {
		return ""
	}
	msg := strings.TrimSpace(errResp.Message)
	if len(msg) > 256 {
		return msg[:256] + "..."
	}
	return msg
}

func (g *GitHub) appJWT() (string, error) {
	now := g.now().UTC()
	header, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	claims, _ := json.Marshal(map[string]any{
		"iat": now.Add(-time.Minute).Unix(),
		"exp": now.Add(9 * time.Minute).Unix(),
		"iss": g.appID,
	})
	unsigned := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(unsigned))
	sig, err := rsa.SignPKCS1v15(rand.Reader, g.privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("%w: sign GitHub App JWT: %v", ErrDenied, err)
	}
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func githubAuthorization(req Request, token string) string {
	host := strings.ToLower(req.Host)
	path := strings.ToLower(req.Path)
	if strings.Contains(host, "api.github.com") || strings.Contains(host, "api.githubcopilot.com") ||
		strings.HasPrefix(path, "/github-api/") || strings.HasPrefix(path, "/mcp/github") {
		return "Bearer " + token
	}
	return "Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token))
}

func checkGitHubReadOnly(grant *store.Grant, req Request) error {
	if !isReadOnlyGrant(grant) {
		return nil
	}
	rawPath := strings.TrimSpace(req.Path)
	if !strings.HasPrefix(rawPath, "/") {
		return fmt.Errorf("%w: invalid request path for read-only grant", ErrDenied)
	}
	u, err := url.ParseRequestURI(rawPath)
	if err != nil {
		return fmt.Errorf("%w: malformed request path for read-only grant", ErrDenied)
	}
	decodedPath := strings.ToLower(path.Clean(u.Path))
	rawQueryLower := strings.ToLower(u.RawQuery)
	if strings.Contains(decodedPath, "git-receive-pack") || strings.Contains(rawQueryLower, "git-receive-pack") {
		return fmt.Errorf("%w: write access is not permitted by this grant", ErrDenied)
	}
	if values, err := url.ParseQuery(u.RawQuery); err != nil {
		return fmt.Errorf("%w: malformed query string for read-only grant", ErrDenied)
	} else {
		for k, vals := range values {
			if strings.Contains(strings.ToLower(k), "git-receive-pack") {
				return fmt.Errorf("%w: write access is not permitted by this grant", ErrDenied)
			}
			for _, v := range vals {
				if strings.Contains(strings.ToLower(v), "git-receive-pack") {
					return fmt.Errorf("%w: write access is not permitted by this grant", ErrDenied)
				}
			}
		}
	}

	method := strings.ToUpper(strings.TrimSpace(req.Method))
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return nil
	case http.MethodPost:
		if strings.HasPrefix(decodedPath, "/github/") && strings.HasSuffix(decodedPath, "/git-upload-pack") {
			return nil
		}
		return fmt.Errorf("%w: write access is not permitted by a read-only grant", ErrDenied)
	default:
		return fmt.Errorf("%w: method %s is not permitted by a read-only grant", ErrDenied, method)
	}
}

func parseRSAPrivateKey(raw []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, errors.New("github: private key is not PEM")
	}
	if key, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		if rsaKey, ok := key.(*rsa.PrivateKey); ok {
			return rsaKey, nil
		}
		return nil, errors.New("github: PKCS#8 key is not RSA")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	return nil, errors.New("github: unsupported RSA private key encoding")
}
