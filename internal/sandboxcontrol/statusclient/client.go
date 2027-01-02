// Package statusclient queries pty-supervisor's GET /status via sandbox-router.
package statusclient

import (
	"bytes"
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

func noRedirects(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

// New creates a statusclient targeting routerURL.
func New(routerURL, namespace string, port int, minter proxy.SandboxTokenMinter, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{
			Timeout:       3 * time.Second,
			CheckRedirect: noRedirects,
		}
	} else {
		cloned := *httpClient
		if cloned.CheckRedirect == nil {
			cloned.CheckRedirect = noRedirects
		}
		httpClient = &cloned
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

// ApplyProfile posts a ProfileConfig to pty-supervisor via sandbox-router so
// warm-pool or running sandboxes immediately apply preset/skills/extra AGENTS.md.
func (c *Client) ApplyProfile(ctx context.Context, sandboxName, sandboxUID string, cfg ptysupervisor.ProfileConfig) error {
	payload, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.routerURL+"/profile", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Sandbox-ID", sandboxName)
	req.Header.Set("X-Sandbox-Namespace", c.namespace)
	req.Header.Set("X-Sandbox-Port", strconv.Itoa(c.port))
	if sandboxUID != "" {
		req.Header.Set("X-Sandbox-UID", sandboxUID)
	}
	if c.minter != nil {
		tok, err := c.minter.MintScopedToken(c.namespace, sandboxName, sandboxUID, c.port, http.MethodPost, "/profile")
		if err != nil {
			return fmt.Errorf("mint profile token: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("profile endpoint returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

// SyncMCP pushes the list of granted MCP servers to pty-supervisor via sandbox-router
// so ~/.pi/agent/mcp.json is updated and pi reloads cleanly without manual /mcp reconnect.
func (c *Client) SyncMCP(ctx context.Context, sandboxName, sandboxUID string, enabledMCP []string) error {
	if enabledMCP == nil {
		enabledMCP = []string{}
	}
	payload, err := json.Marshal(ptysupervisor.MCPSyncRequest{EnabledMCP: enabledMCP})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.routerURL+"/mcp/sync", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Sandbox-ID", sandboxName)
	req.Header.Set("X-Sandbox-Namespace", c.namespace)
	req.Header.Set("X-Sandbox-Port", strconv.Itoa(c.port))
	if sandboxUID != "" {
		req.Header.Set("X-Sandbox-UID", sandboxUID)
	}
	if c.minter != nil {
		tok, err := c.minter.MintScopedToken(c.namespace, sandboxName, sandboxUID, c.port, http.MethodPost, "/mcp/sync")
		if err != nil {
			return fmt.Errorf("mint mcp sync token: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("mcp sync endpoint returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

// SendPrompt injects a prompt into a running sandbox's pty-supervisor via sandbox-router.
func (c *Client) SendPrompt(ctx context.Context, sandboxName, sandboxUID, prompt string) error {
	payload, err := json.Marshal(ptysupervisor.PromptRequest{Prompt: prompt})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.routerURL+"/prompt", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Sandbox-ID", sandboxName)
	req.Header.Set("X-Sandbox-Namespace", c.namespace)
	req.Header.Set("X-Sandbox-Port", strconv.Itoa(c.port))
	if sandboxUID != "" {
		req.Header.Set("X-Sandbox-UID", sandboxUID)
	}
	if c.minter != nil {
		tok, err := c.minter.MintScopedToken(c.namespace, sandboxName, sandboxUID, c.port, http.MethodPost, "/prompt")
		if err != nil {
			return fmt.Errorf("mint prompt token: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("prompt endpoint returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return nil
}

// ProxyJSON forwards a JSON POST request to a sandbox's pty-supervisor via sandbox-router
// (used by sandbox-control to delegate pi-durable-runner bash/fs calls into pi-ephemeral).
func (c *Client) ProxyJSON(ctx context.Context, sandboxName, sandboxUID, path string, body []byte) (int, []byte, error) {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.routerURL+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Sandbox-ID", sandboxName)
	req.Header.Set("X-Sandbox-Namespace", c.namespace)
	req.Header.Set("X-Sandbox-Port", strconv.Itoa(c.port))
	if sandboxUID != "" {
		req.Header.Set("X-Sandbox-UID", sandboxUID)
	}
	if c.minter != nil {
		tok, err := c.minter.MintScopedToken(c.namespace, sandboxName, sandboxUID, c.port, http.MethodPost, path)
		if err != nil {
			return 0, nil, fmt.Errorf("mint sandbox proxy token: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	client := *c.httpClient
	client.Timeout = 310 * time.Second
	if client.CheckRedirect == nil {
		client.CheckRedirect = noRedirects
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, respBody, nil
}
