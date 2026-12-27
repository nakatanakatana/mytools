package ptysupervisor

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOSCScannerAndParsers(t *testing.T) {
	now := time.Unix(1760000000, 0).UTC()
	token := "super-secret-pty-token"

	var gotCodes []int
	var gotBodies []string
	scanner := NewOSCScanner(func(code int, body string) {
		gotCodes = append(gotCodes, code)
		gotBodies = append(gotBodies, body)
	})

	msgB64 := base64.StdEncoding.EncodeToString([]byte("running tests"))
	osc7501 := fmt.Sprintf("\x1b]7501;state=working:app=pi:msg=%s\x07", msgB64)

	argvB64 := strings.Join([]string{
		base64.StdEncoding.EncodeToString([]byte("pi")),
		base64.StdEncoding.EncodeToString([]byte("--session")),
		base64.StdEncoding.EncodeToString([]byte("ses_123")),
	}, ",")
	body7577 := fmt.Sprintf("pid=42;time=%d;argv=%s", now.Unix(), argvB64)
	mac7577 := ComputeOSC7577MAC(body7577, token)
	osc7577 := fmt.Sprintf("\x1b]7577;%s;mac=%s\x1b\\", body7577, mac7577)

	// Feed split across arbitrary chunk boundaries.
	stream := "hello " + osc7501 + " middle " + osc7577 + " tail"
	for i := 0; i < len(stream); i += 5 {
		end := min(i+5, len(stream))
		scanner.Write([]byte(stream[i:end]))
	}

	require.Equal(t, []int{7501, 7577}, gotCodes)

	ev7501, err := ParseOSC7501(gotBodies[0])
	require.NoError(t, err)
	assert.Equal(t, StateWorking, ev7501.State)
	assert.Equal(t, "pi", ev7501.App)
	assert.Equal(t, "running tests", ev7501.Msg)

	ev7577, err := ParseAndVerifyOSC7577(gotBodies[1], token, now, []string{"pi"})
	require.NoError(t, err)
	assert.Equal(t, []string{"pi", "--session", "ses_123"}, ev7577.Argv)

	// Reject bad MAC.
	_, err = ParseAndVerifyOSC7577(body7577+";mac="+strings.Repeat("0", 64), token, now, []string{"pi"})
	require.Error(t, err)

	// Reject stale timestamp (> 60s).
	_, err = ParseAndVerifyOSC7577(gotBodies[1], token, now.Add(2*time.Minute), []string{"pi"})
	require.Error(t, err)

	// Reject disallowed binary even with valid MAC.
	badArgv := base64.StdEncoding.EncodeToString([]byte("/bin/sh"))
	badBody := fmt.Sprintf("pid=42;time=%d;argv=%s", now.Unix(), badArgv)
	badPayload := fmt.Sprintf("%s;mac=%s", badBody, ComputeOSC7577MAC(badBody, token))
	_, err = ParseAndVerifyOSC7577(badPayload, token, now, []string{"pi"})
	require.Error(t, err)
}

func TestResumeStoreAndRingBuffer(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state", "resume.json")
	store := NewResumeStore(path, []string{"pi"})

	st, err := store.Load()
	require.NoError(t, err)
	assert.Nil(t, st)

	require.NoError(t, store.Save(ResumeState{
		Argv:      []string{"pi", "--session", "ses_abc"},
		Cwd:       "/workspace",
		UpdatedAt: time.Now().UTC(),
	}))
	loaded, err := store.Load()
	require.NoError(t, err)
	require.NotNil(t, loaded)
	assert.Equal(t, []string{"pi", "--session", "ses_abc"}, loaded.Argv)

	// Tampering with resume.json to a disallowed binary must fail validation on Load.
	require.NoError(t, os.WriteFile(path, []byte(`{"argv":["/bin/sh","-c","id"]}`), 0o600))
	_, err = store.Load()
	require.Error(t, err)

	require.NoError(t, store.Clear())
	st, err = store.Load()
	require.NoError(t, err)
	assert.Nil(t, st)

	rb := NewRingBuffer(8)
	rb.Write([]byte("abcd"))
	assert.Equal(t, []byte("abcd"), rb.Bytes())
	rb.Write([]byte("efghij"))
	assert.Equal(t, []byte("cdefghij"), rb.Bytes())
}

func TestSupervisorStatusAndWebSocketRelay(t *testing.T) {
	now := time.Unix(1760000000, 0).UTC()
	cur := now
	sup, err := New(Options{
		Command:       []string{"sh", "-c", "printf 'READY\\n'; cat"},
		AllowedBins:   []string{"sh"},
		WorkDir:       t.TempDir(),
		HomeDir:       t.TempDir(),
		IdleThreshold: 10 * time.Minute,
		Now:           func() time.Time { return cur },
	})
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	runErr := make(chan error, 1)
	go func() { runErr <- sup.Run(ctx) }()

	require.Eventually(t, func() bool {
		return sup.Status().Running
	}, 3*time.Second, 20*time.Millisecond)

	// Working state blocks can_suspend even past idle threshold.
	sup.handleOSC(7501, "state=working:app=pi")
	cur = now.Add(20 * time.Minute)
	assert.False(t, sup.Status().CanSuspend)

	// Idle state past threshold allows can_suspend.
	sup.handleOSC(7501, "state=idle:app=pi")
	cur = cur.Add(11 * time.Minute)
	assert.True(t, sup.Status().CanSuspend)

	srv := httptest.NewServer(NewServer(sup, "", nil))
	defer srv.Close()

	// GET /status
	resp, err := http.Get(srv.URL + "/status")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	var snap StatusSnapshot
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&snap))
	assert.Equal(t, StateIdle, snap.State)
	assert.True(t, snap.CanSuspend)

	// WebSocket relay round-trip
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/pty"
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	require.NoError(t, err)
	defer func() { _ = conn.CloseNow() }()

	require.NoError(t, conn.Write(ctx, websocket.MessageText, []byte(`{"type":"resize","cols":100,"rows":30}`)))
	require.NoError(t, conn.Write(ctx, websocket.MessageBinary, []byte("PING_TEST\n")))

	readCtx, readCancel := context.WithTimeout(ctx, 3*time.Second)
	defer readCancel()
	var combined strings.Builder
	for !strings.Contains(combined.String(), "PING_TEST") {
		_, data, err := conn.Read(readCtx)
		require.NoError(t, err)
		combined.Write(data)
	}
	assert.Contains(t, combined.String(), "PING_TEST")

	cancel()
	if err := <-runErr; err != nil {
		assert.ErrorIs(t, err, context.Canceled)
	}
}

func TestSupervisorProfileCompositionAndSkills(t *testing.T) {
	cfgDir := t.TempDir()
	homeDir := t.TempDir()
	runtimeDir := t.TempDir()

	require.NoError(t, os.WriteFile(filepath.Join(cfgDir, "AGENTS.md"), []byte("Base rule"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(cfgDir, "preset-infra-ops.md"), []byte("Infra preset"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(cfgDir, "skill-k8s-debug.md"), []byte("# k8s-debug"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(cfgDir, "skill-git-review.md"), []byte("# git-review"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(runtimeDir, "pi-preset"), []byte("infra-ops"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(runtimeDir, "pi-skills"), []byte("k8s-debug"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(runtimeDir, "pi-extra-agents-md"), []byte("Task specific note"), 0o600))

	sup, err := New(Options{
		Command:     []string{"sh"},
		AllowedBins: []string{"sh"},
		WorkDir:     t.TempDir(),
		ConfigDir:   cfgDir,
		RuntimeDir:  runtimeDir,
		HomeDir:     homeDir,
	})
	require.NoError(t, err)
	require.NoError(t, sup.syncAgentConfig())

	agentsRaw, err := os.ReadFile(filepath.Join(homeDir, ".pi", "agent", "AGENTS.md"))
	require.NoError(t, err)
	assert.Contains(t, string(agentsRaw), "Base rule")
	assert.Contains(t, string(agentsRaw), "Infra preset")
	assert.Contains(t, string(agentsRaw), "Task specific note")

	k8sSkill, err := os.ReadFile(filepath.Join(homeDir, ".pi", "agent", "skills", "k8s-debug", "SKILL.md"))
	require.NoError(t, err)
	assert.Equal(t, "# k8s-debug", string(k8sSkill))
	_, err = os.Stat(filepath.Join(homeDir, ".pi", "agent", "skills", "git-review"))
	assert.ErrorIs(t, err, os.ErrNotExist)

	// Runtime ApplyProfile switches skills cleanly.
	require.NoError(t, sup.ApplyProfile(ProfileConfig{
		Preset:        "default",
		Skills:        []string{"git-review"},
		ExtraAgentsMD: "Review PR carefully",
	}, false))
	agentsRaw, err = os.ReadFile(filepath.Join(homeDir, ".pi", "agent", "AGENTS.md"))
	require.NoError(t, err)
	assert.Contains(t, string(agentsRaw), "Base rule")
	assert.NotContains(t, string(agentsRaw), "Infra preset")
	assert.Contains(t, string(agentsRaw), "Review PR carefully")
	_, err = os.Stat(filepath.Join(homeDir, ".pi", "agent", "skills", "git-review", "SKILL.md"))
	assert.NoError(t, err)
	_, err = os.Stat(filepath.Join(homeDir, ".pi", "agent", "skills", "k8s-debug"))
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestSupervisorMCPSyncFilteringAndDeferredReload(t *testing.T) {
	cfgDir := t.TempDir()
	homeDir := t.TempDir()

	mcpTemplate := `{
  "mcpServers": {
    "github": {"url": "http://agentgateway:8080/mcp/github"},
    "grafana": {"url": "http://agentgateway:8080/mcp/grafana"},
    "slack": {"url": "http://agentgateway:8080/mcp/slack"}
  }
}`
	require.NoError(t, os.WriteFile(filepath.Join(cfgDir, "mcp.json"), []byte(mcpTemplate), 0o600))

	sup, err := New(Options{
		Command:     []string{"sh", "-c", "printf 'READY\\n'; cat"},
		AllowedBins: []string{"sh"},
		WorkDir:     t.TempDir(),
		ConfigDir:   cfgDir,
		HomeDir:     homeDir,
	})
	require.NoError(t, err)
	require.NoError(t, sup.syncAgentConfig())

	readMCPKeys := func() []string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(homeDir, ".pi", "agent", "mcp.json"))
		require.NoError(t, err)
		var parsed struct {
			MCPServers map[string]json.RawMessage `json:"mcpServers"`
		}
		require.NoError(t, json.Unmarshal(raw, &parsed))
		keys := make([]string, 0, len(parsed.MCPServers))
		for k := range parsed.MCPServers {
			keys = append(keys, k)
		}
		return keys
	}

	// Initially no MCP servers are enabled.
	assert.Empty(t, readMCPKeys())

	// Enable grafana while idle (no running cmd yet -> config written, no reload needed).
	reloaded, deferred, err := sup.SyncMCP([]string{"grafana"})
	require.NoError(t, err)
	assert.False(t, reloaded)
	assert.False(t, deferred)
	assert.ElementsMatch(t, []string{"grafana"}, readMCPKeys())

	// While working -> mcp.json updated, reload deferred until done.
	sup.handleOSC(7501, "state=working:app=pi")
	reloaded, deferred, err = sup.SyncMCP([]string{"grafana", "slack"})
	require.NoError(t, err)
	assert.False(t, reloaded)
	assert.True(t, deferred)
	assert.ElementsMatch(t, []string{"grafana", "slack"}, readMCPKeys())

	// Leaving working state clears pendingReload.
	sup.handleOSC(7501, "state=done:app=pi")
	sup.mu.Lock()
	pending := sup.pendingReload
	sup.mu.Unlock()
	assert.False(t, pending)

	// Revoking all grants leaves mcpServers empty.
	reloaded, deferred, err = sup.SyncMCP(nil)
	require.NoError(t, err)
	assert.False(t, reloaded)
	assert.False(t, deferred)
	assert.Empty(t, readMCPKeys())
}

func TestServerPostPrompt(t *testing.T) {
	sup, err := New(Options{
		Command:     []string{"sh", "-c", "printf 'READY\\n'; cat"},
		AllowedBins: []string{"sh"},
		WorkDir:     t.TempDir(),
		HomeDir:     t.TempDir(),
	})
	require.NoError(t, err)

	srv := httptest.NewServer(NewServer(sup, "", nil))
	defer srv.Close()

	// Before PTY starts -> 503 Service Unavailable.
	resp, err := http.Post(srv.URL+"/prompt", "application/json", strings.NewReader(`{"prompt":"hello"}`))
	require.NoError(t, err)
	assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	_ = resp.Body.Close()

	// Empty prompt -> 400 Bad Request.
	resp, err = http.Post(srv.URL+"/prompt", "application/json", strings.NewReader(`{"prompt":"   "}`))
	require.NoError(t, err)
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode)
	_ = resp.Body.Close()

	// Start PTY and verify single-line and multi-line prompt injection.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	runErr := make(chan error, 1)
	go func() { runErr <- sup.Run(ctx) }()

	require.Eventually(t, func() bool {
		return sup.Status().Running
	}, 3*time.Second, 20*time.Millisecond)

	_, outCh, unsub := sup.Subscribe()
	defer unsub()

	resp, err = http.Post(srv.URL+"/prompt", "application/json", strings.NewReader(`{"prompt":"INVESTIGATE_ALERT_1"}`))
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	var pr PromptResponse
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&pr))
	_ = resp.Body.Close()
	assert.True(t, pr.Accepted)
	assert.Greater(t, pr.Bytes, 0)

	resp, err = http.Post(srv.URL+"/prompt", "application/json", strings.NewReader(`{"prompt":"LINE_ONE\nLINE_TWO"}`))
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	_ = resp.Body.Close()

	deadline := time.After(3 * time.Second)
	var buf strings.Builder
	for !strings.Contains(buf.String(), "INVESTIGATE_ALERT_1") || !strings.Contains(buf.String(), "LINE_TWO") {
		select {
		case chunk := <-outCh:
			buf.Write(chunk)
		case <-deadline:
			t.Fatalf("timed out waiting for echoed prompts, got %q", buf.String())
		}
	}

	cancel()
	if err := <-runErr; err != nil {
		assert.ErrorIs(t, err, context.Canceled)
	}
}
