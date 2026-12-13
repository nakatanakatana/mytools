package githubauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/brokerclient"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeBroker struct {
	mu      sync.Mutex
	grants  map[string]brokerclient.Grant
	lastReq *brokerclient.GrantRequest
	putErr  error
}

func newFakeBroker() *fakeBroker {
	return &fakeBroker{grants: map[string]brokerclient.Grant{}}
}

func (f *fakeBroker) ListGrants(_ context.Context, sandboxID string) ([]brokerclient.Grant, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []brokerclient.Grant
	for _, g := range f.grants {
		if g.SandboxID == sandboxID {
			out = append(out, g)
		}
	}
	return out, nil
}

func (f *fakeBroker) PutGrant(_ context.Context, sandboxID, provider string, req brokerclient.GrantRequest) (*brokerclient.Grant, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.putErr != nil {
		return nil, f.putErr
	}
	copied := req
	f.lastReq = &copied
	g := brokerclient.Grant{
		SandboxID: sandboxID,
		Owner:     req.Owner,
		Provider:  provider,
		Profile:   req.Profile,
	}
	if req.OAuth != nil && req.OAuth.AccessTokenExpiresAt != nil {
		exp := *req.OAuth.AccessTokenExpiresAt
		g.ExpiresAt = &exp
	}
	f.grants[sandboxID+"/"+provider] = g
	return &g, nil
}

func (f *fakeBroker) DeleteGrant(_ context.Context, sandboxID, provider string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.grants, sandboxID+"/"+provider)
	return nil
}

func TestManager_DeviceFlowHappyPathWithSlowDownAndLogout(t *testing.T) {
	var pollCount atomic.Int32
	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/login/device/code":
			require.NoError(t, r.ParseForm())
			assert.Equal(t, "Iv1.testclient", r.FormValue("client_id"))
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device_code":      "dev-secret-code",
				"user_code":        "ABCD-1234",
				"verification_uri": "https://github.com/login/device",
				"expires_in":       600,
				"interval":         0,
			})
		case "/login/oauth/access_token":
			require.NoError(t, r.ParseForm())
			assert.Equal(t, "Iv1.testclient", r.FormValue("client_id"))
			assert.Equal(t, "dev-secret-code", r.FormValue("device_code"))
			assert.Equal(t, "urn:ietf:params:oauth:grant-type:device_code", r.FormValue("grant_type"))

			n := pollCount.Add(1)
			switch n {
			case 1:
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "authorization_pending"})
			case 2:
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "slow_down"})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "ghu_secret_token",
					"expires_in":    28800,
					"refresh_token": "ghr_secret_refresh",
				})
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ghSrv.Close()

	broker := newFakeBroker()
	mgr := NewManager(Options{
		ClientID:        "Iv1.testclient",
		Broker:          broker,
		GitHubBaseURL:   ghSrv.URL,
		MinPollInterval: 10 * time.Millisecond,
		SlowDownStep:    10 * time.Millisecond,
	})
	defer mgr.Close()

	status, done, err := mgr.StartDeviceFlow(t.Context(), "dev-1", "alice")
	require.NoError(t, err)
	assert.Equal(t, FlowStatePending, status.State)
	assert.Equal(t, "dev-1", status.SandboxID)
	assert.Equal(t, "ABCD-1234", status.UserCode)
	assert.Equal(t, "https://github.com/login/device", status.VerificationURI)

	// Ensure FlowStatus JSON never leaks sensitive fields.
	raw, err := json.Marshal(status)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "dev-secret-code")

	select {
	case final := <-done:
		assert.Equal(t, FlowStateCompleted, final.State)
		assert.Equal(t, "dev-1", final.SandboxID)
		assert.Empty(t, final.Error)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for device flow completion")
	}

	broker.mu.Lock()
	req := broker.lastReq
	broker.mu.Unlock()
	require.NotNil(t, req)
	require.NotNil(t, req.OAuth)
	assert.Equal(t, "alice", req.Owner)
	assert.Equal(t, "github-oauth", req.Profile)
	assert.Equal(t, "ghu_secret_token", req.OAuth.AccessToken)
	assert.Equal(t, "ghr_secret_refresh", req.OAuth.RefreshToken)
	require.NotNil(t, req.OAuth.AccessTokenExpiresAt)

	snap := mgr.Status(t.Context(), "dev-1")
	require.NotNil(t, snap.Proxy)
	assert.Equal(t, "user_oauth", snap.Proxy.Mode)
	assert.Equal(t, FlowStateCompleted, snap.Flow.State)

	// Status without sandbox returns flow only and no proxy error.
	globalSnap := mgr.Status(t.Context(), "")
	assert.Nil(t, globalSnap.Proxy)
	assert.Empty(t, globalSnap.ProxyError)

	// Logout revokes the github grant for dev-1.
	out, err := mgr.Logout(t.Context(), "dev-1")
	require.NoError(t, err)
	assert.Equal(t, "none", out.Mode)
	snapAfter := mgr.Status(t.Context(), "dev-1")
	require.NotNil(t, snapAfter.Proxy)
	assert.Equal(t, "none", snapAfter.Proxy.Mode)
}

func TestManager_DeviceFlowDeniedAndConcurrentCancellation(t *testing.T) {
	var codeCalls atomic.Int32
	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/login/device/code":
			n := codeCalls.Add(1)
			code := "CODE-1"
			if n > 1 {
				code = "CODE-2"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"device_code":      "dev-" + code,
				"user_code":        code,
				"verification_uri": "https://github.com/login/device",
				"expires_in":       600,
				"interval":         0,
			})
		case "/login/oauth/access_token":
			require.NoError(t, r.ParseForm())
			if r.FormValue("device_code") == "dev-CODE-1" {
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "authorization_pending"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "access_denied"})
		}
	}))
	defer ghSrv.Close()

	mgr := NewManager(Options{
		ClientID:        "Iv1.test",
		Broker:          newFakeBroker(),
		GitHubBaseURL:   ghSrv.URL,
		MinPollInterval: 15 * time.Millisecond,
	})
	defer mgr.Close()

	st1, done1, err := mgr.StartDeviceFlow(t.Context(), "dev-1", "alice")
	require.NoError(t, err)
	assert.Equal(t, "CODE-1", st1.UserCode)

	// Starting a second flow must cancel the first one.
	st2, done2, err := mgr.StartDeviceFlow(t.Context(), "dev-2", "alice")
	require.NoError(t, err)
	assert.Equal(t, "CODE-2", st2.UserCode)

	select {
	case f1 := <-done1:
		assert.Equal(t, FlowStateFailed, f1.State)
	case <-time.After(2 * time.Second):
		t.Fatal("first session was not cancelled")
	}

	select {
	case f2 := <-done2:
		assert.Equal(t, FlowStateFailed, f2.State)
		assert.Contains(t, f2.Error, "denied")
	case <-time.After(2 * time.Second):
		t.Fatal("second session did not finish")
	}
}

func TestManager_DisabledWhenClientIDOrBrokerMissing(t *testing.T) {
	mgr := NewManager(Options{Broker: newFakeBroker()})
	assert.False(t, mgr.Enabled())
	_, _, err := mgr.StartDeviceFlow(t.Context(), "dev-1", "alice")
	require.Error(t, err)

	mgrNoBroker := NewManager(Options{ClientID: "Iv1.test"})
	assert.False(t, mgrNoBroker.Enabled())
	_, _, err = mgrNoBroker.StartDeviceFlow(t.Context(), "dev-1", "alice")
	require.Error(t, err)
}
