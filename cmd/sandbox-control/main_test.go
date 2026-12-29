package main

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunTrigger_EventsFileAndEmptyShortCircuit(t *testing.T) {
	var (
		mu       sync.Mutex
		received []string
		tokens   []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		received = append(received, string(body))
		tokens = append(tokens, r.Header.Get("X-Runner-Token"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"status":"accepted"}`))
	}))
	defer srv.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// Missing events file -> exits 0 with 0 HTTP calls.
	err := runTrigger([]string{
		"--url=" + srv.URL,
		"--events-file=" + filepath.Join(t.TempDir(), "missing.jsonl"),
		"--token=tok-1",
	}, logger)
	require.NoError(t, err)
	assert.Empty(t, received)

	// Empty events file -> exits 0 with 0 HTTP calls.
	emptyPath := filepath.Join(t.TempDir(), "empty.jsonl")
	require.NoError(t, os.WriteFile(emptyPath, []byte("  \n\n"), 0o600))
	err = runTrigger([]string{
		"--url=" + srv.URL,
		"--events-file=" + emptyPath,
		"--token=tok-1",
	}, logger)
	require.NoError(t, err)
	assert.Empty(t, received)

	// Multi-line JSONL file -> sends each non-empty line with X-Runner-Token.
	eventsPath := filepath.Join(t.TempDir(), "events.jsonl")
	require.NoError(t, os.WriteFile(eventsPath, []byte("{\"event_type\":\"a\"}\n\n{\"event_type\":\"b\"}\n"), 0o600))
	err = runTrigger([]string{
		"--url=" + srv.URL,
		"--events-file=" + eventsPath,
		"--token=tok-1",
	}, logger)
	require.NoError(t, err)
	assert.Equal(t, []string{`{"event_type":"a"}`, `{"event_type":"b"}`}, received)
	assert.Equal(t, []string{"tok-1", "tok-1"}, tokens)
}
