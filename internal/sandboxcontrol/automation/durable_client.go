package automation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DurableEvent represents one persisted timeline entry from pi-durable-runner.
type DurableEvent struct {
	ID        int64  `json:"id"`
	RunID     string `json:"run_id"`
	Timestamp string `json:"timestamp"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Detail    string `json:"detail"`
}

// DurableEventPage is a paginated slice of timeline events with total count.
type DurableEventPage struct {
	Events []DurableEvent `json:"events"`
	Total  int            `json:"total"`
}

// ListEventsQuery specifies how to query events from pi-durable-runner.
type ListEventsQuery struct {
	AfterID  int64
	BeforeID int64
	Tail     int
	Limit    int
}

// DurableRunnerClient communicates with the central pi-durable-runner service.
type DurableRunnerClient interface {
	StartRun(ctx context.Context, runID, prompt, systemPrompt, model string) error
	SubmitInput(ctx context.Context, runID, content, whenBusy, actor string) error
	AbortRun(ctx context.Context, runID string) error
	ListEvents(ctx context.Context, runID string, afterID int64) ([]DurableEvent, error)
}

// DurableRunnerEventQuerier is an optional extension implemented by clients that
// support server-side tail/before pagination.
type DurableRunnerEventQuerier interface {
	QueryEvents(ctx context.Context, runID string, q ListEventsQuery) (DurableEventPage, error)
}

const listEventsTimeout = 5 * time.Second

// HTTPDurableRunnerClient implements DurableRunnerClient over HTTP.
type HTTPDurableRunnerClient struct {
	baseURL     string
	runnerToken string
	httpClient  *http.Client
}

// NewHTTPDurableRunnerClient creates an HTTP client for pi-durable-runner.
func NewHTTPDurableRunnerClient(baseURL, runnerToken string) *HTTPDurableRunnerClient {
	return &HTTPDurableRunnerClient{
		baseURL:     strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		runnerToken: strings.TrimSpace(runnerToken),
		httpClient:  &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *HTTPDurableRunnerClient) StartRun(ctx context.Context, runID, prompt, systemPrompt, model string) error {
	payload := map[string]any{
		"run_id":        runID,
		"prompt":        prompt,
		"system_prompt": systemPrompt,
		"model":         model,
	}
	return c.doJSON(ctx, http.MethodPost, "/v1/runs", payload, nil)
}

func (c *HTTPDurableRunnerClient) SubmitInput(ctx context.Context, runID, content, whenBusy, actor string) error {
	payload := map[string]any{
		"content":   content,
		"when_busy": whenBusy,
		"actor":     actor,
	}
	return c.doJSON(ctx, http.MethodPost, "/v1/runs/"+url.PathEscape(runID)+"/input", payload, nil)
}

func (c *HTTPDurableRunnerClient) AbortRun(ctx context.Context, runID string) error {
	return c.doJSON(ctx, http.MethodPost, "/v1/runs/"+url.PathEscape(runID)+"/abort", map[string]any{}, nil)
}

func (c *HTTPDurableRunnerClient) ListEvents(ctx context.Context, runID string, afterID int64) ([]DurableEvent, error) {
	page, err := c.QueryEvents(ctx, runID, ListEventsQuery{AfterID: afterID})
	if err != nil {
		return nil, err
	}
	return page.Events, nil
}

func (c *HTTPDurableRunnerClient) QueryEvents(ctx context.Context, runID string, q ListEventsQuery) (DurableEventPage, error) {
	qctx, cancel := context.WithTimeout(ctx, listEventsTimeout)
	defer cancel()
	params := url.Values{}
	if q.Tail > 0 {
		params.Set("tail", fmt.Sprintf("%d", q.Tail))
	} else if q.BeforeID > 0 {
		params.Set("before", fmt.Sprintf("%d", q.BeforeID))
	} else {
		params.Set("after", fmt.Sprintf("%d", q.AfterID))
	}
	if q.Limit > 0 {
		params.Set("limit", fmt.Sprintf("%d", q.Limit))
	}
	path := fmt.Sprintf("/v1/runs/%s/events?%s", url.PathEscape(runID), params.Encode())
	var resp DurableEventPage
	if err := c.doJSON(qctx, http.MethodGet, path, nil, &resp); err != nil {
		return DurableEventPage{}, err
	}
	if resp.Total < len(resp.Events) {
		resp.Total = len(resp.Events)
	}
	return resp, nil
}

func (c *HTTPDurableRunnerClient) doJSON(ctx context.Context, method, path string, body any, out any) error {
	var bodyReader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.runnerToken != "" {
		req.Header.Set("X-Runner-Token", c.runnerToken)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("pi-durable-runner %s %s: HTTP %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return err
		}
	}
	return nil
}
