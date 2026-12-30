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
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nakatanakatana/mytools/internal/credentialbroker/store"
)

func testGrant(provider string) *store.Grant {
	return &store.Grant{
		SandboxID:         "sb-1",
		Owner:             "alice@example.com",
		Provider:          provider,
		Profile:           "dev-coder",
		Repositories:      []string{"nakatanakatana/mytools"},
		Permissions:       map[string]string{"contents": "write", "pull_requests": "write"},
		AllowedTools:      []string{"get_file_contents", "create_pull_request"},
		GCPServiceAccount: "agent-dev@example.iam.gserviceaccount.com",
		GCPScopes:         []string{"https://www.googleapis.com/auth/cloud-platform.read-only"},
	}
}

type fakeOAuthStore struct {
	mu     sync.Mutex
	tokens map[string]store.OAuthToken
	gets   atomic.Int64
	puts   atomic.Int64
}

func (f *fakeOAuthStore) GetOAuthToken(_ context.Context, sandboxID, provider string) (*store.OAuthToken, error) {
	f.gets.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	tok, ok := f.tokens[sandboxID+"/"+provider]
	if !ok {
		return nil, store.ErrNotFound
	}
	return &tok, nil
}

func (f *fakeOAuthStore) PutOAuthToken(_ context.Context, sandboxID, provider string, token store.OAuthToken) error {
	f.puts.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tokens[sandboxID+"/"+provider] = token
	return nil
}

func generateRSAKeyPEM(t *testing.T) ([]byte, *rsa.PublicKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), &key.PublicKey
}

func decodeJWT(t *testing.T, token string, pub *rsa.PublicKey) map[string]any {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("JWT parts = %d", len(parts))
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, hash[:], sig); err != nil {
		t.Fatalf("JWT signature: %v", err)
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatal(err)
	}
	return claims
}

func TestGitHubAppInstallationTokenAndBasicAuth(t *testing.T) {
	pemKey, pub := generateRSAKeyPEM(t)
	var tokenRequests atomic.Int64
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/app/installations/42/access_tokens" {
			http.NotFound(w, r)
			return
		}
		tokenRequests.Add(1)
		auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		claims := decodeJWT(t, auth, pub)
		if claims["iss"] != float64(123) {
			t.Errorf("iss = %v", claims["iss"])
		}
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotBody)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"token":      "inst-token",
			"expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
		})
	}))
	defer server.Close()

	gh, err := NewGitHub(GitHubOptions{
		AppID:          123,
		InstallationID: 42,
		PrivateKeyPEM:  pemKey,
		APIBaseURL:     server.URL,
		HTTPClient:     server.Client(),
		TokenStore:     &fakeOAuthStore{tokens: map[string]store.OAuthToken{}},
	})
	if err != nil {
		t.Fatalf("new github: %v", err)
	}
	grant := testGrant(GitHubName)
	result, err := gh.Authorize(t.Context(), Request{Method: http.MethodGet, Host: "agentgateway.proxy.svc", Path: "/github/org/repo.git/info/refs"}, grant)
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	user, pass, ok := parseBasic(result.Authorization)
	if !ok || user != "x-access-token" || pass != "inst-token" {
		t.Fatalf("authorization = %q (user=%q pass=%q ok=%v)", result.Authorization, user, pass, ok)
	}
	if gotBody["repositories"] == nil || gotBody["permissions"] == nil {
		t.Fatalf("installation request body = %v", gotBody)
	}
	repos, ok := gotBody["repositories"].([]any)
	if !ok || len(repos) != 1 || repos[0] != "mytools" {
		t.Fatalf("installation request repositories = %#v, want [\"mytools\"] (owner prefix stripped)", gotBody["repositories"])
	}
	if result.Metadata["github_allowed_tools"] == nil {
		t.Fatalf("metadata = %v", result.Metadata)
	}

	// Second request is served from the in-memory cache.
	if _, err := gh.Authorize(t.Context(), Request{Method: http.MethodGet, Host: "agentgateway.proxy.svc", Path: "/github/org/repo.git/info/refs"}, grant); err != nil {
		t.Fatal(err)
	}
	if tokenRequests.Load() != 1 {
		t.Fatalf("installation token requests = %d, want 1", tokenRequests.Load())
	}
}

func TestGitHubBearerForAPIAndReadOnlyChecks(t *testing.T) {
	pemKey, _ := generateRSAKeyPEM(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"token": "inst-token", "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
	}))
	defer server.Close()
	gh, err := NewGitHub(GitHubOptions{
		AppID: 1, InstallationID: 2, PrivateKeyPEM: pemKey, APIBaseURL: server.URL, HTTPClient: server.Client(),
		TokenStore: &fakeOAuthStore{tokens: map[string]store.OAuthToken{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	grant := testGrant(GitHubName)
	result, err := gh.Authorize(t.Context(), Request{Method: http.MethodPost, Host: "agentgateway.proxy.svc", Path: "/github-api/repos/o/r/pulls"}, grant)
	if err != nil {
		t.Fatalf("api authorize: %v", err)
	}
	if result.Authorization != "Bearer inst-token" {
		t.Fatalf("api authorization = %q", result.Authorization)
	}

	readOnly := testGrant(GitHubName)
	readOnly.Profile = "readonly-investigator"
	readOnly.Permissions = map[string]string{"contents": "read"}
	for _, req := range []Request{
		{Method: http.MethodPost, Host: "agentgateway.proxy.svc", Path: "/github/org/repo.git/git-receive-pack"},
		{Method: http.MethodPost, Host: "agentgateway.proxy.svc", Path: "/github-api/repos/o/r/pulls"},
	} {
		if _, err := gh.Authorize(t.Context(), req, readOnly); !errors.Is(err, ErrDenied) {
			t.Fatalf("read-only %s error = %v, want ErrDenied", req.Path, err)
		}
	}
}

func TestGitHubUserOAuthPriorityAndRefresh(t *testing.T) {
	pemKey, _ := generateRSAKeyPEM(t)
	var appCalls atomic.Int64
	appServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		appCalls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"token": "app-token", "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
	}))
	defer appServer.Close()

	var refreshCalls atomic.Int64
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refreshCalls.Add(1)
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		if r.Form.Get("refresh_token") != "old-refresh" || r.Form.Get("grant_type") != "refresh_token" {
			t.Errorf("refresh form = %v", r.Form)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "new-access",
			"refresh_token": "new-refresh",
			"expires_in":    3600,
		})
	}))
	defer tokenServer.Close()

	tokenStore := &fakeOAuthStore{tokens: map[string]store.OAuthToken{
		"sb-1/github": {
			RefreshToken:         "old-refresh",
			AccessToken:          "old-access",
			AccessTokenExpiresAt: time.Now().Add(-time.Hour),
		},
	}}
	gh, err := NewGitHub(GitHubOptions{
		AppID: 1, InstallationID: 2, PrivateKeyPEM: pemKey,
		APIBaseURL: appServer.URL, HTTPClient: appServer.Client(),
		OAuthClientID: "client", OAuthClientSecret: "secret", OAuthTokenURL: tokenServer.URL,
		TokenStore: tokenStore,
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := gh.Authorize(t.Context(), Request{Method: http.MethodGet, Host: "agentgateway.proxy.svc", Path: "/github/o/r.git/info/refs"}, testGrant(GitHubName))
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	_, pass, _ := parseBasic(result.Authorization)
	if pass != "new-access" {
		t.Fatalf("authorization password = %q", pass)
	}
	if refreshCalls.Load() != 1 || appCalls.Load() != 0 {
		t.Fatalf("refresh=%d app=%d", refreshCalls.Load(), appCalls.Load())
	}

	// A non-expired user access token takes priority over the App.
	tokenStore.tokens["sb-1/github"] = store.OAuthToken{AccessToken: "user-access", AccessTokenExpiresAt: time.Now().Add(time.Hour)}
	result, err = gh.Authorize(t.Context(), Request{Method: http.MethodGet, Host: "agentgateway.proxy.svc", Path: "/github/o/r.git/info/refs"}, testGrant(GitHubName))
	if err != nil {
		t.Fatal(err)
	}
	_, pass, _ = parseBasic(result.Authorization)
	if pass != "user-access" || appCalls.Load() != 0 {
		t.Fatalf("user token not preferred: pass=%q appCalls=%d", pass, appCalls.Load())
	}
}

func TestSlackAccessTokenAndMetadata(t *testing.T) {
	tokenStore := &fakeOAuthStore{tokens: map[string]store.OAuthToken{
		"sb-1/slack": {AccessToken: "xoxe-valid", AccessTokenExpiresAt: time.Now().Add(time.Hour)},
	}}
	slack, err := NewSlack(SlackOptions{ClientID: "cid", ClientSecret: "secret", TokenStore: tokenStore})
	if err != nil {
		t.Fatal(err)
	}
	result, err := slack.Authorize(t.Context(), Request{Method: http.MethodPost, Path: "/mcp/slack"}, testGrant(SlackName))
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if result.Authorization != "Bearer xoxe-valid" {
		t.Fatalf("authorization = %q", result.Authorization)
	}
	if result.Metadata["slack_allowed_tools"] == nil {
		t.Fatalf("metadata = %v", result.Metadata)
	}
}

func TestSlackRefreshRotationPersistsNewTokens(t *testing.T) {
	var refreshCalls atomic.Int64
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refreshCalls.Add(1)
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "old-refresh" {
			t.Errorf("refresh form = %v", r.Form)
		}
		if r.Form.Get("client_id") != "cid" || r.Form.Get("client_secret") != "secret" {
			t.Errorf("client credentials = %v", r.Form)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":            true,
			"access_token":  "xoxe-new-access",
			"refresh_token": "xoxe-new-refresh",
			"expires_in":    43200,
		})
	}))
	defer tokenServer.Close()

	tokenStore := &fakeOAuthStore{tokens: map[string]store.OAuthToken{
		"sb-1/slack": {
			AccessToken:          "xoxe-old-access",
			RefreshToken:         "old-refresh",
			AccessTokenExpiresAt: time.Now().Add(-time.Minute),
		},
	}}
	slack, err := NewSlack(SlackOptions{
		ClientID: "cid", ClientSecret: "secret", TokenURL: tokenServer.URL, TokenStore: tokenStore,
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := slack.Authorize(t.Context(), Request{Method: http.MethodPost, Path: "/slack/events"}, testGrant(SlackName))
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if result.Authorization != "Bearer xoxe-new-access" {
		t.Fatalf("authorization = %q", result.Authorization)
	}
	stored, err := tokenStore.GetOAuthToken(t.Context(), "sb-1", SlackName)
	if err != nil {
		t.Fatal(err)
	}
	if stored.AccessToken != "xoxe-new-access" || stored.RefreshToken != "xoxe-new-refresh" || !stored.AccessTokenExpiresAt.After(time.Now()) {
		t.Fatalf("rotated token not persisted: %+v", stored)
	}
	if refreshCalls.Load() != 1 {
		t.Fatalf("refresh calls = %d, want 1", refreshCalls.Load())
	}
}

func TestSlackRefreshFailureAndMissingToken(t *testing.T) {
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "invalid_refresh_token"})
	}))
	defer tokenServer.Close()

	tokenStore := &fakeOAuthStore{tokens: map[string]store.OAuthToken{
		"sb-1/slack": {RefreshToken: "bad-refresh", AccessTokenExpiresAt: time.Now().Add(-time.Minute)},
	}}
	slack, err := NewSlack(SlackOptions{ClientID: "cid", ClientSecret: "secret", TokenURL: tokenServer.URL, TokenStore: tokenStore})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := slack.Authorize(t.Context(), Request{Path: "/mcp/slack"}, testGrant(SlackName)); !errors.Is(err, ErrDenied) {
		t.Fatalf("refresh failure = %v, want ErrDenied", err)
	}

	if _, err := slack.Authorize(t.Context(), Request{Path: "/mcp/slack"}, testGrant(SlackName)); err == nil {
		t.Fatal("expected failure for missing token")
	}
}

func TestSlackConcurrentRefreshSingleflight(t *testing.T) {
	var refreshCalls atomic.Int64
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		refreshCalls.Add(1)
		time.Sleep(20 * time.Millisecond)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true, "access_token": "xoxe-new", "refresh_token": "refresh-new", "expires_in": 43200,
		})
	}))
	defer tokenServer.Close()

	tokenStore := &fakeOAuthStore{tokens: map[string]store.OAuthToken{
		"sb-1/slack": {RefreshToken: "refresh-old", AccessTokenExpiresAt: time.Now().Add(-time.Minute)},
	}}
	slack, err := NewSlack(SlackOptions{ClientID: "cid", ClientSecret: "secret", TokenURL: tokenServer.URL, TokenStore: tokenStore})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := slack.Authorize(t.Context(), Request{Path: "/mcp/slack"}, testGrant(SlackName))
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if refreshCalls.Load() != 1 {
		t.Fatalf("refresh calls = %d, want 1", refreshCalls.Load())
	}
}

func TestGrafanaMetadata(t *testing.T) {
	g := NewGrafana()
	result, err := g.Authorize(t.Context(), Request{Method: http.MethodPost, Path: "/mcp/grafana"}, testGrant(GrafanaName))
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if result.Authorization != "" {
		t.Fatalf("grafana injected Authorization %q", result.Authorization)
	}
	tools, ok := result.Metadata["grafana_allowed_tools"].([]string)
	if !ok || len(tools) != 2 {
		t.Fatalf("grafana metadata = %v", result.Metadata)
	}
}

type fakeOIDCSource struct{ token string }

func (f fakeOIDCSource) Token(context.Context) (string, error) { return f.token, nil }

func TestGCPExchangeAndBearerInjection(t *testing.T) {
	var stsCalls, iamCalls atomic.Int64
	sts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stsCalls.Add(1)
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		if r.Form.Get("subject_token") != "pocket-id-jwt" || r.Form.Get("audience") != "//iam.googleapis.com/projects/p/locations/global/workloadIdentityPools/w/providers/pocket" {
			t.Errorf("STS form = %v", r.Form)
		}
		if r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:token-exchange" {
			t.Errorf("grant_type = %q", r.Form.Get("grant_type"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "federated-token", "token_type": "Bearer"})
	}))
	defer sts.Close()
	iam := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		iamCalls.Add(1)
		if r.Header.Get("Authorization") != "Bearer federated-token" {
			t.Errorf("IAM Authorization = %q", r.Header.Get("Authorization"))
		}
		if !strings.Contains(r.URL.Path, "/projects/-/serviceAccounts/agent-dev@example.iam.gserviceaccount.com:generateAccessToken") {
			t.Errorf("IAM path = %q", r.URL.Path)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		scopes, _ := body["scope"].([]any)
		if len(scopes) != 1 || scopes[0] != "https://www.googleapis.com/auth/cloud-platform.read-only" {
			t.Errorf("IAM scope = %v", body["scope"])
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"accessToken": "gcp-access",
			"expireTime":  time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
		})
	}))
	defer iam.Close()

	gcp, err := NewGCP(GCPOptions{
		WIFAudience:       "//iam.googleapis.com/projects/p/locations/global/workloadIdentityPools/w/providers/pocket",
		STSURL:            sts.URL,
		IAMCredentialsURL: iam.URL,
		OIDCTokenSource:   fakeOIDCSource{token: "pocket-id-jwt"},
		HTTPClient:        sts.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	grant := testGrant(GCPName)
	result, err := gcp.Authorize(t.Context(), Request{Method: http.MethodPost, Path: "/mcp/gcp"}, grant)
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if result.Authorization != "Bearer gcp-access" {
		t.Fatalf("authorization = %q", result.Authorization)
	}
	if _, err := gcp.Authorize(t.Context(), Request{Method: http.MethodPost, Path: "/mcp/gcp"}, grant); err != nil {
		t.Fatal(err)
	}
	if stsCalls.Load() != 1 || iamCalls.Load() != 1 {
		t.Fatalf("sts=%d iam=%d, want cached single refresh", stsCalls.Load(), iamCalls.Load())
	}

	bad := testGrant(GCPName)
	bad.GCPServiceAccount = ""
	if _, err := gcp.Authorize(t.Context(), Request{Method: http.MethodPost, Path: "/mcp/gcp"}, bad); !errors.Is(err, ErrDenied) {
		t.Fatalf("missing SA error = %v", err)
	}
}

func TestRegistry(t *testing.T) {
	r := NewRegistry(NewGrafana())
	if _, err := r.Authorize(t.Context(), "missing", Request{}, testGrant("missing")); !errors.Is(err, ErrDenied) {
		t.Fatalf("unknown provider error = %v", err)
	}
	if _, err := r.Authorize(t.Context(), GrafanaName, Request{}, testGrant(GrafanaName)); err != nil {
		t.Fatalf("authorize grafana: %v", err)
	}
}

func parseBasic(header string) (string, string, bool) {
	const prefix = "Basic "
	if !strings.HasPrefix(header, prefix) {
		return "", "", false
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(header, prefix))
	if err != nil {
		return "", "", false
	}
	user, pass, ok := strings.Cut(string(raw), ":")
	return user, pass, ok
}

func TestFileOIDCTokenSource(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/token"
	if err := os.WriteFile(path, []byte("  jwt-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	src := FileOIDCTokenSource{Path: path}
	tok, err := src.Token(t.Context())
	if err != nil || tok != "jwt-token" {
		t.Fatalf("token = %q, %v", tok, err)
	}
}

func TestBaseMetadataEmptyAllowedToolsMarshalsAsArray(t *testing.T) {
	meta := BaseMetadata(&store.Grant{
		SandboxID: "sb-1",
		Owner:     "alice",
		Provider:  GrafanaName,
		Profile:   "read-only",
	})
	raw, err := json.Marshal(meta)
	if err != nil {
		t.Fatalf("marshal metadata: %v", err)
	}
	if !strings.Contains(string(raw), `"grafana_allowed_tools":[]`) {
		t.Fatalf("expected empty JSON array for grafana_allowed_tools, got %s", string(raw))
	}
	if !strings.Contains(string(raw), `"allowed_tools":[]`) {
		t.Fatalf("expected empty JSON array for allowed_tools, got %s", string(raw))
	}
}
