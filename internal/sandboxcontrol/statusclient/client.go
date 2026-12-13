// Package statusclient queries pty-supervisor's GET /status via sandbox-router.
package statusclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/nakatanakatana/mytools/internal/ptysupervisor"
	"github.com/nakatanakatana/mytools/internal/sandboxcontrol/proxy"
)

// Client fetches OSC 7501 status snapshots through sandbox-router.
type Client struct {
	routerURL  string
	namespace  string
	port       int
	minter     proxy.SandboxTokenMinter
	httpClient *http.Client
}

// New creates a statusclient targeting routerURL.
func New(routerURL, namespace string, port int, minter proxy.SandboxTokenMinter, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 3 * time.Second}
	}
	return &Client{
		routerURL:  strings.TrimRight(strings.TrimSpace(routerURL), "/"),
		namespace:  namespace,
		port:       port,
		minter:     minter,
		httpClient: httpClient,
	}
}

// GetStatus queries GET /status on the sandbox's pty-supervisor via sandbox-router.
func (c *Client) GetStatus(ctx context.Context, sandboxName, sandboxUID string) (*ptysupervisor.StatusSnapshot, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.routerURL+"/status", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Sandbox-ID", sandboxName)
	req.Header.Set("X-Sandbox-Namespace", c.namespace)
	req.Header.Set("X-Sandbox-Port", strconv.Itoa(c.port))
	if sandboxUID != "" {
		req.Header.Set("X-Sandbox-UID", sandboxUID)
	}
	if c.minter != nil {
		tok, err := c.minter.MintScopedToken(c.namespace, sandboxName, sandboxUID, c.port, http.MethodGet, "/status")
		if err != nil {
			return nil, fmt.Errorf("mint status token: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status endpoint returned HTTP %d", resp.StatusCode)
	}
	var snap ptysupervisor.StatusSnapshot
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&snap); err != nil {
		return nil, err
	}
	return &snap, nil
}
