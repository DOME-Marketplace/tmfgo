package harness

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/DOME-Marketplace/tmfgo/types"
	"github.com/hesusruiz/utils/htc"
)

type trackedResource struct {
	apiFamily    string
	resourceName string
	id           string
}

// Client is an HTTP CTK client built on htc and types.BaseURL/RequestURL.
// It automatically tracks created resources so t.Cleanup can delete leftovers.
type Client struct {
	baseURL      types.BaseURL
	htc          *htc.Client
	oidc         *MockOIDCServer
	cleanupActor Actor
	t            *testing.T

	mu      sync.Mutex
	tracked []trackedResource
}

// NewClient initializes a CTK HTTP client configured for the given mode.
func NewClient(t *testing.T, baseURL types.BaseURL, oidc *MockOIDCServer, mode Mode, cleanupActor Actor) *Client {
	t.Helper()

	cfg := &htc.Config{
		Timeout: 30 * time.Second,
	}
	if mode == ModeLocal {
		cfg.DisableRetries = true
	} else {
		cfg.MaxRetries = 2
	}

	htcClient, err := htc.New("", cfg)
	if err != nil {
		t.Fatalf("failed to initialize htc client: %v", err)
	}

	return &Client{
		baseURL:      baseURL,
		htc:          htcClient,
		oidc:         oidc,
		cleanupActor: cleanupActor,
		t:            t,
	}
}

func (c *Client) buildReq(ctx context.Context, actor Actor, headers map[string]string) *htc.Request {
	r := c.htc.R(ctx)
	if len(headers) > 0 {
		r.Headers(headers)
	}
	if tok := c.oidc.MintToken(c.t, actor); tok != "" {
		r.BearerToken(tok)
	}
	return r
}

func (c *Client) resourceURL(apiFamily, resourceName, id string) types.RequestURL {
	u := c.baseURL.JoinPath("tmf-api", apiFamily, "v4", resourceName)
	if id != "" {
		u = u.JoinSegment(id)
	}
	return u.RequestURL()
}

// Track registers a resource ID for automatic cleanup.
func (c *Client) Track(apiFamily, resourceName, id string) {
	if id == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tracked = append(c.tracked, trackedResource{
		apiFamily:    apiFamily,
		resourceName: resourceName,
		id:           id,
	})
}

// Untrack removes a resource ID from automatic cleanup tracking.
func (c *Client) Untrack(apiFamily, resourceName, id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	filtered := c.tracked[:0]
	for _, r := range c.tracked {
		if r.apiFamily == apiFamily && r.resourceName == resourceName && r.id == id {
			continue
		}
		filtered = append(filtered, r)
	}
	c.tracked = filtered
}

// CleanupAll deletes all still-tracked resources in reverse creation order as ServerOperatorLEAR.
func (c *Client) CleanupAll(ctx context.Context, t *testing.T) {
	t.Helper()

	c.mu.Lock()
	pending := make([]trackedResource, len(c.tracked))
	copy(pending, c.tracked)
	c.tracked = nil
	c.mu.Unlock()

	for i := len(pending) - 1; i >= 0; i-- {
		res := pending[i]
		resp, err := c.Delete(ctx, c.cleanupActor, res.apiFamily, res.resourceName, res.id)
		if err != nil {
			t.Logf("[CLEANUP WARN] failed deleting %s/%s id=%s: %v", res.apiFamily, res.resourceName, res.id, err)
			continue
		}
		if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNotFound {
			t.Logf("[CLEANUP WARN] DELETE %s/%s id=%s returned %d: %s", res.apiFamily, res.resourceName, res.id, resp.StatusCode, resp.String())
		}
	}
}

// Create sends POST /tmf-api/{apiFamily}/v4/{resourceName} and tracks created IDs on 201.
func (c *Client) Create(ctx context.Context, actor Actor, apiFamily, resourceName string, payload map[string]any) (*htc.Response, map[string]any, error) {
	target := c.resourceURL(apiFamily, resourceName, "")
	headers := map[string]string{
		"Content-Type": "application/json",
		"Accept":       "application/json",
	}
	resp, err := c.buildReq(ctx, actor, headers).Body(payload).Post(target.String())
	if err != nil {
		return nil, nil, err
	}
	var obj map[string]any
	if resp.StatusCode == http.StatusCreated && len(resp.Body) > 0 {
		if err := json.Unmarshal(resp.Body, &obj); err != nil {
			return resp, nil, err
		}
		if id, ok := obj["id"].(string); ok && id != "" {
			c.Track(apiFamily, resourceName, id)
		}
	}
	return resp, obj, nil
}

// Get sends GET /tmf-api/{apiFamily}/v4/{resourceName}/{id} with optional query parameters.
func (c *Client) Get(ctx context.Context, actor Actor, apiFamily, resourceName, id string, query ...url.Values) (*htc.Response, map[string]any, error) {
	target := c.resourceURL(apiFamily, resourceName, id)
	if len(query) > 0 && len(query[0]) > 0 {
		target = target.WithQuery(query[0])
	}
	headers := map[string]string{"Accept": "application/json"}
	resp, err := c.buildReq(ctx, actor, headers).Get(target.String())
	if err != nil {
		return nil, nil, err
	}
	var obj map[string]any
	if resp.IsSuccess() && len(resp.Body) > 0 {
		if err := json.Unmarshal(resp.Body, &obj); err != nil {
			return resp, nil, err
		}
	}
	return resp, obj, nil
}

// List sends GET /tmf-api/{apiFamily}/v4/{resourceName} with optional query parameters.
func (c *Client) List(ctx context.Context, actor Actor, apiFamily, resourceName string, query url.Values) (*htc.Response, []map[string]any, error) {
	target := c.resourceURL(apiFamily, resourceName, "")
	if len(query) > 0 {
		target = target.WithQuery(query)
	}
	headers := map[string]string{"Accept": "application/json"}
	resp, err := c.buildReq(ctx, actor, headers).Get(target.String())
	if err != nil {
		return nil, nil, err
	}
	var list []map[string]any
	if resp.IsSuccess() && len(resp.Body) > 0 {
		if err := json.Unmarshal(resp.Body, &list); err != nil {
			return resp, nil, err
		}
	}
	return resp, list, nil
}

// Patch sends PATCH /tmf-api/{apiFamily}/v4/{resourceName}/{id}.
func (c *Client) Patch(ctx context.Context, actor Actor, apiFamily, resourceName, id string, patch map[string]any) (*htc.Response, map[string]any, error) {
	target := c.resourceURL(apiFamily, resourceName, id)
	headers := map[string]string{
		"Content-Type": "application/json",
		"Accept":       "application/json",
	}
	resp, err := c.buildReq(ctx, actor, headers).Body(patch).Patch(target.String())
	if err != nil {
		return nil, nil, err
	}
	var obj map[string]any
	if resp.IsSuccess() && len(resp.Body) > 0 {
		if err := json.Unmarshal(resp.Body, &obj); err != nil {
			return resp, nil, err
		}
	}
	return resp, obj, nil
}

// Delete sends DELETE /tmf-api/{apiFamily}/v4/{resourceName}/{id} and untracks on 200/204/404.
func (c *Client) Delete(ctx context.Context, actor Actor, apiFamily, resourceName, id string) (*htc.Response, error) {
	target := c.resourceURL(apiFamily, resourceName, id)
	headers := map[string]string{"Accept": "application/json"}
	resp, err := c.buildReq(ctx, actor, headers).Delete(target.String())
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNotFound {
		c.Untrack(apiFamily, resourceName, id)
	}
	return resp, nil
}
