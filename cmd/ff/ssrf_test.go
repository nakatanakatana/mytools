package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"gotest.tools/v3/assert"
	"gotest.tools/v3/assert/cmp"
)

func TestHandlerBlocksSSRF(t *testing.T) {
	t.Parallel()

	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`<rss version="2.0"><channel><title>Internal</title></channel></rss>`))
	}))
	defer mockServer.Close()

	// Default createHandler must use the SSRF-hardened client and block loopback/private targets.
	handler := createHandler(CreateFiltersMap(nil, nil), CreateModifierMap())

	cases := []struct {
		name string
		url  string
	}{
		{name: "loopback httptest server", url: mockServer.URL},
		{name: "metadata IP", url: "http://169.254.169.254/latest/meta-data/"},
		{name: "localhost hostname", url: "http://localhost:8080/feed.xml"},
		{name: "file scheme", url: "file:///etc/passwd"},
		{name: "private IP", url: "http://10.0.0.1/feed.xml"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/?url="+tc.url, nil)
			rec := httptest.NewRecorder()
			handler(rec, req)

			assert.Equal(t, rec.Code, http.StatusBadRequest)
			assert.Assert(t, cmp.Contains(rec.Body.String(), "ParseURL Error"))
		})
	}
}
