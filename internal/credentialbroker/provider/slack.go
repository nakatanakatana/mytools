package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/nakatanakatana/mytools/internal/credentialbroker/store"
	"golang.org/x/sync/singleflight"
)

const defaultSlackTokenURL = "https://slack.com/api/oauth.v2.access"

// SlackOptions configures the Slack OAuth token-rotation provider.
type SlackOptions struct {
	ClientID     string
	ClientSecret string
	TokenURL     string
	HTTPClient   *http.Client
	TokenStore   OAuthTokenStore
	Now          func() time.Time
}

// Slack refreshes rotating Slack OAuth v2 tokens and injects Bearer auth.
type Slack struct {
	clientID     string
	clientSecret string
	tokenURL     string
	httpClient   *http.Client
	tokenStore   OAuthTokenStore
	now          func() time.Time
	group        singleflight.Group
}

// NewSlack constructs the Slack provider.
func NewSlack(opts SlackOptions) (*Slack, error) {
	if opts.TokenStore == nil {
		return nil, errors.New("slack: OAuth token store is required")
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{Timeout: 20 * time.Second}
	}
	if opts.TokenURL == "" {
		opts.TokenURL = defaultSlackTokenURL
	}
	return &Slack{
		clientID:     opts.ClientID,
		clientSecret: opts.ClientSecret,
		tokenURL:     opts.TokenURL,
		httpClient:   opts.HTTPClient,
		tokenStore:   opts.TokenStore,
		now:          opts.Now,
	}, nil
}

// Name implements Provider.
func (s *Slack) Name() string { return SlackName }

// Authorize returns a Bearer token, refreshing rotated Slack tokens when the
// stored access token is expired.
func (s *Slack) Authorize(ctx context.Context, _ Request, grant *store.Grant) (*Result, error) {
	token, err := s.validAccessToken(ctx, grant.SandboxID)
	if err != nil {
		return nil, err
	}
	if token == "" {
		token, err = s.refreshSingleflight(ctx, grant.SandboxID)
		if err != nil {
			return nil, err
		}
	}
	return &Result{Authorization: "Bearer " + token, Metadata: BaseMetadata(grant)}, nil
}

func (s *Slack) validAccessToken(ctx context.Context, sandboxID string) (string, error) {
	tok, err := s.tokenStore.GetOAuthToken(ctx, sandboxID, SlackName)
	if errors.Is(err, store.ErrNotFound) {
		return "", fmt.Errorf("%w: no Slack OAuth token", ErrDenied)
	}
	if err != nil {
		return "", fmt.Errorf("%w: load Slack OAuth token: %v", ErrDenied, err)
	}
	if tok.AccessToken != "" && (tok.AccessTokenExpiresAt.IsZero() || s.now().Add(time.Minute).Before(tok.AccessTokenExpiresAt)) {
		return tok.AccessToken, nil
	}
	return "", nil
}

func (s *Slack) refreshSingleflight(ctx context.Context, sandboxID string) (string, error) {
	value, err, _ := s.group.Do("slack:"+sandboxID, func() (any, error) {
		// Another request may have rotated the token while we waited.
		if token, err := s.validAccessToken(ctx, sandboxID); err != nil || token != "" {
			return token, err
		}
		return s.refresh(ctx, sandboxID)
	})
	if err != nil {
		return "", err
	}
	token, _ := value.(string)
	if token == "" {
		return "", fmt.Errorf("%w: Slack refresh produced no access token", ErrDenied)
	}
	return token, nil
}

func (s *Slack) refresh(ctx context.Context, sandboxID string) (string, error) {
	if s.clientID == "" || s.clientSecret == "" {
		return "", fmt.Errorf("%w: Slack OAuth client credentials are not configured", ErrDenied)
	}
	tok, err := s.tokenStore.GetOAuthToken(ctx, sandboxID, SlackName)
	if err != nil {
		return "", fmt.Errorf("%w: load Slack refresh token: %v", ErrDenied, err)
	}
	if tok.RefreshToken == "" {
		return "", fmt.Errorf("%w: Slack access token is expired and no refresh token is available", ErrDenied)
	}
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {tok.RefreshToken},
		"client_id":     {s.clientID},
		"client_secret": {s.clientSecret},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("%w: build Slack refresh request: %v", ErrDenied, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: refresh Slack OAuth token: %v", ErrDenied, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("%w: Slack OAuth refresh returned %s", ErrDenied, resp.Status)
	}
	var payload struct {
		OK           bool   `json:"ok"`
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
		Error        string `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("%w: decode Slack OAuth refresh: %v", ErrDenied, err)
	}
	if !payload.OK || payload.AccessToken == "" {
		reason := payload.Error
		if reason == "" {
			reason = "unknown error"
		}
		return "", fmt.Errorf("%w: Slack OAuth refresh failed: %s", ErrDenied, reason)
	}
	refreshToken := payload.RefreshToken
	if refreshToken == "" {
		refreshToken = tok.RefreshToken
	}
	rotated := store.OAuthToken{
		AccessToken:  payload.AccessToken,
		RefreshToken: refreshToken,
	}
	if payload.ExpiresIn > 0 {
		rotated.AccessTokenExpiresAt = s.now().Add(time.Duration(payload.ExpiresIn) * time.Second)
	}
	if err := s.tokenStore.PutOAuthToken(ctx, sandboxID, SlackName, rotated); err != nil {
		return "", fmt.Errorf("%w: persist rotated Slack OAuth token: %v", ErrDenied, err)
	}
	return payload.AccessToken, nil
}
