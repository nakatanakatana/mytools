// Package slackauth implements Slack OAuth v2 Authorization Code Flow for
// granting rotating Slack MCP tokens to individual sandboxes via credential-broker.
package slackauth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/brokerclient"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/owner"
	"golang.org/x/oauth2"
)

const (
	defaultAuthorizeURL = "https://slack.com/oauth/v2/authorize"
	defaultTokenURL     = "https://slack.com/api/oauth.v2.access"
	defaultStateTTL     = 10 * time.Minute

	// DefaultUserScopes grants read access across channels/DMs/search plus sending messages.
	DefaultUserScopes = "channels:read,channels:history,groups:read,groups:history,im:read,im:history,users:read,search:read,chat:write"
)

// GrantWriter persists a Slack OAuth grant into credential-broker.
type GrantWriter interface {
	PutGrant(ctx context.Context, sandboxID, provider string, req brokerclient.GrantRequest) (*brokerclient.Grant, error)
}

// Options configures the Slack OAuth manager.
type Options struct {
	ClientID     string
	ClientSecret string
	UserScopes   string
	AuthorizeURL string
	TokenURL     string
	Broker       GrantWriter
	HTTPClient   *http.Client
	Logger       *slog.Logger
	Now          func() time.Time
}

type pendingState struct {
	SandboxID   string
	Owner       string
	Profile     string
	RedirectURI string
	ExpiresAt   time.Time
}

// Manager coordinates Slack OAuth v2 login and callback token exchange.
type Manager struct {
	clientID     string
	clientSecret string
	userScopes   string
	authorizeURL string
	tokenURL     string
	broker       GrantWriter
	httpClient   *http.Client
	logger       *slog.Logger
	now          func() time.Time

	mu     sync.Mutex
	states map[string]pendingState
}

// NewManager constructs a Manager. Enabled() returns false if client credentials or broker are missing.
func NewManager(opts Options) *Manager {
	if opts.AuthorizeURL == "" {
		opts.AuthorizeURL = defaultAuthorizeURL
	}
	if opts.TokenURL == "" {
		opts.TokenURL = defaultTokenURL
	}
	if strings.TrimSpace(opts.UserScopes) == "" {
		opts.UserScopes = DefaultUserScopes
	}
	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{Timeout: 15 * time.Second}
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Manager{
		clientID:     strings.TrimSpace(opts.ClientID),
		clientSecret: strings.TrimSpace(opts.ClientSecret),
		userScopes:   strings.TrimSpace(opts.UserScopes),
		authorizeURL: opts.AuthorizeURL,
		tokenURL:     opts.TokenURL,
		broker:       opts.Broker,
		httpClient:   opts.HTTPClient,
		logger:       opts.Logger,
		now:          opts.Now,
		states:       map[string]pendingState{},
	}
}

// Enabled reports whether Slack OAuth login is configured.
func (m *Manager) Enabled() bool {
	return m != nil && m.clientID != "" && m.clientSecret != "" && m.broker != nil
}

// StartAuth generates a one-time CSRF state and returns (state, authorizeURL).
func (m *Manager) StartAuth(sandboxID, userOwner, profile, redirectURI string) (string, string, error) {
	if !m.Enabled() {
		return "", "", errors.New("slack oauth is not configured")
	}
	sandboxID = strings.TrimSpace(sandboxID)
	normalizedOwner := owner.LabelValue(userOwner)
	if sandboxID == "" || normalizedOwner == "" {
		return "", "", errors.New("sandbox and owner are required")
	}
	profile = strings.TrimSpace(profile)
	if profile == "" {
		profile = "default"
	}

	state, err := randomStateHex(24)
	if err != nil {
		return "", "", fmt.Errorf("generate oauth state: %w", err)
	}
	now := m.now()

	m.mu.Lock()
	for k, v := range m.states {
		if now.After(v.ExpiresAt) {
			delete(m.states, k)
		}
	}
	m.states[state] = pendingState{
		SandboxID:   sandboxID,
		Owner:       normalizedOwner,
		Profile:     profile,
		RedirectURI: redirectURI,
		ExpiresAt:   now.Add(defaultStateTTL),
	}
	m.mu.Unlock()

	authURL := m.oauthConfig(redirectURI).AuthCodeURL(
		state,
		oauth2.SetAuthURLParam("user_scope", m.userScopes),
	)
	return state, authURL, nil
}

func (m *Manager) oauthConfig(redirectURI string) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     m.clientID,
		ClientSecret: m.clientSecret,
		RedirectURL:  redirectURI,
		Endpoint: oauth2.Endpoint{
			AuthURL:   m.authorizeURL,
			TokenURL:  m.tokenURL,
			AuthStyle: oauth2.AuthStyleInParams,
		},
	}
}

// CompleteAuth validates state + cookie + owner, exchanges code for rotating Slack OAuth tokens,
// and stores the grant in credential-broker. Returns the authorized sandbox ID.
func (m *Manager) CompleteAuth(ctx context.Context, code, state, cookieState, userOwner string) (string, error) {
	if !m.Enabled() {
		return "", errors.New("slack oauth is not configured")
	}
	if code == "" || state == "" {
		return "", errors.New("missing oauth code or state")
	}
	if cookieState == "" || subtle.ConstantTimeCompare([]byte(state), []byte(cookieState)) != 1 {
		return "", errors.New("invalid oauth state cookie")
	}

	m.mu.Lock()
	pending, ok := m.states[state]
	if ok {
		delete(m.states, state)
	}
	m.mu.Unlock()
	if !ok || m.now().After(pending.ExpiresAt) {
		return "", errors.New("oauth state expired or unknown")
	}
	if owner.LabelValue(userOwner) != pending.Owner {
		return "", fmt.Errorf("%w: oauth state owner mismatch", owner.ErrForbidden)
	}

	tok, err := m.exchangeCode(ctx, code, pending.RedirectURI)
	if err != nil {
		return "", err
	}

	if _, err := m.broker.PutGrant(ctx, pending.SandboxID, "slack", brokerclient.GrantRequest{
		Owner:   pending.Owner,
		Profile: pending.Profile,
		OAuth:   tok,
	}); err != nil {
		return "", fmt.Errorf("store slack grant in credential-broker: %w", err)
	}
	return pending.SandboxID, nil
}

func (m *Manager) exchangeCode(ctx context.Context, code, redirectURI string) (*brokerclient.OAuthTokens, error) {
	form := url.Values{
		"client_id":     {m.clientID},
		"client_secret": {m.clientSecret},
		"code":          {code},
		"redirect_uri":  {redirectURI},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("slack oauth.v2.access request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("slack oauth.v2.access returned %s", resp.Status)
	}

	var payload struct {
		OK         bool   `json:"ok"`
		Error      string `json:"error"`
		AuthedUser struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
			ExpiresIn    int64  `json:"expires_in"`
		} `json:"authed_user"`
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("decode slack oauth.v2.access response: %w", err)
	}
	if !payload.OK {
		return nil, fmt.Errorf("slack oauth.v2.access error: %s", payload.Error)
	}

	accessToken := payload.AuthedUser.AccessToken
	refreshToken := payload.AuthedUser.RefreshToken
	expiresIn := payload.AuthedUser.ExpiresIn
	if accessToken == "" {
		accessToken = payload.AccessToken
		refreshToken = payload.RefreshToken
		expiresIn = payload.ExpiresIn
	}
	if accessToken == "" && refreshToken == "" {
		return nil, errors.New("slack oauth.v2.access returned neither access_token nor refresh_token")
	}
	out := &brokerclient.OAuthTokens{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
	}
	if expiresIn > 0 {
		exp := m.now().UTC().Add(time.Duration(expiresIn) * time.Second)
		out.AccessTokenExpiresAt = &exp
	}
	return out, nil
}

func randomStateHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
