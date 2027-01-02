package ptysupervisor

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServer_ExecAndWorkspaceFS(t *testing.T) {
	ws := t.TempDir()
	srv := NewServer(nil, "", nil)
	srv.workspaceDir = ws

	// Write a file inside workspace.
	writeReq := httptest.NewRequest(http.MethodPost, "/fs/write", strings.NewReader(`{"path":"sub/hello.txt","content":"hello durable"}`))
	writeReq.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, writeReq)
	require.Equal(t, http.StatusOK, rec.Code)

	// Read it back.
	readReq := httptest.NewRequest(http.MethodPost, "/fs/read", strings.NewReader(`{"path":"sub/hello.txt"}`))
	readReq.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, readReq)
	require.Equal(t, http.StatusOK, rec.Code)
	var readResp fsReadResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &readResp))
	assert.Equal(t, "hello durable", readResp.Content)

	// Reject path traversal outside workspace.
	escapeReq := httptest.NewRequest(http.MethodPost, "/fs/read", strings.NewReader(`{"path":"../../etc/passwd"}`))
	escapeReq.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, escapeReq)
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	// Execute command inside workspace.
	execReq := httptest.NewRequest(http.MethodPost, "/exec", strings.NewReader(`{"command":"cat sub/hello.txt"}`))
	execReq.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, execReq)
	require.Equal(t, http.StatusOK, rec.Code)
	var execResp execResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &execResp))
	assert.Equal(t, 0, execResp.ExitCode)
	assert.Equal(t, "hello durable", execResp.Stdout)

	// Reject non-JSON Content-Type to defend against simple-request CSRF.
	csrfReq := httptest.NewRequest(http.MethodPost, "/exec", strings.NewReader(`{"command":"id"}`))
	csrfReq.Header.Set("Content-Type", "text/plain")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, csrfReq)
	assert.Equal(t, http.StatusUnsupportedMediaType, rec.Code)

	// Reject cross-origin WebSocket upgrade (CSWSH).
	wsReq := httptest.NewRequest(http.MethodGet, "/ws/pty", nil)
	wsReq.Host = "sandbox.internal:4096"
	wsReq.Header.Set("Origin", "https://evil.example")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, wsReq)
	assert.Equal(t, http.StatusForbidden, rec.Code)
}
