package slackauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/brokerclient"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeBroker struct {
	sandboxID string
	provider  string
	req       brokerclient.GrantRequest
}

func (f *fakeBroker) PutGrant(_ context.Context, sandboxID, provider string, req brokerclient.GrantRequest) (*brokerclient.Grant, error) {
	f.sandboxID = sandboxID
	f.provider = provider
	f.req = req
	return &brokerclient.Grant{SandboxID: sandboxID, Provider: provider, Owner: req.Owner, Profile: req.Profile}, nil
}

func TestSlackOAuthFlowSuccessAndStateValidation(t *testing.T) {
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		assert.Equal(t, "cid-1", r.Form.Get("client_id"))
		assert.Equal(t, "csec-1", r.Form.Get("client_secret"))
		assert.Equal(t, "auth-code-123", r.Form.Get("code"))
		assert.Equal(t, "https://sandbox-control.ts.net/_control/slack/callback", r.Form.Get("redirect_uri"))
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true,
			"authed_user": map[string]any{
				"access_token":  "xoxe.xoxp-access",
				"refresh_token": "xoxe-1-refresh",
				"expires_in":    43200,
			},
		})
	}))
	defer tokenServer.Close()

	now := time.Unix(1760000000, 0).UTC()
	broker := &fakeBroker{}
	mgr := NewManager(Options{
		ClientID:     "cid-1",
		ClientSecret: "csec-1",
		TokenURL:     tokenServer.URL,
		Broker:       broker,
		HTTPClient:   tokenServer.Client(),
		Now:          func() time.Time { return now },
	})
	require.True(t, mgr.Enabled())

	state, authURL, err := mgr.StartAuth("sb-1", "alice@example.com", "default", "https://sandbox-control.ts.net/_control/slack/callback")
	require.NoError(t, err)
	parsed, err := url.Parse(authURL)
	require.NoError(t, err)
	assert.Equal(t, "cid-1", parsed.Query().Get("client_id"))
	assert.Contains(t, parsed.Query().Get("user_scope"), "chat:write")
	assert.Contains(t, parsed.Query().Get("user_scope"), "channels:history")
	assert.Equal(t, state, parsed.Query().Get("state"))

	// Mismatched cookie state fails.
	_, err = mgr.CompleteAuth(t.Context(), "auth-code-123", state, "wrong-cookie", "alice@example.com")
	require.Error(t, err)

	// Valid callback exchanges code and stores grant in broker.
	sbID, err := mgr.CompleteAuth(t.Context(), "auth-code-123", state, state, "alice@example.com")
	require.NoError(t, err)
	assert.Equal(t, "sb-1", sbID)
	assert.Equal(t, "sb-1", broker.sandboxID)
	assert.Equal(t, "slack", broker.provider)
	assert.Equal(t, "default", broker.req.Profile)
	require.NotNil(t, broker.req.OAuth)
	assert.Equal(t, "xoxe.xoxp-access", broker.req.OAuth.AccessToken)
	assert.Equal(t, "xoxe-1-refresh", broker.req.OAuth.RefreshToken)
	require.NotNil(t, broker.req.OAuth.AccessTokenExpiresAt)
	assert.Equal(t, now.Add(12*time.Hour), *broker.req.OAuth.AccessTokenExpiresAt)

	// Replayed state fails.
	_, err = mgr.CompleteAuth(t.Context(), "auth-code-123", state, state, "alice@example.com")
	require.Error(t, err)
}
