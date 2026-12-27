package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/DOME-Marketplace/tmfgo/config"
	"github.com/DOME-Marketplace/tmfgo/internal/errl"
	"github.com/DOME-Marketplace/tmfgo/tmfserver/repository"
	"github.com/DOME-Marketplace/tmfgo/types"
	"github.com/hesusruiz/utils/htc"
)

// TMFClientConfig holds the configuration for the TMFClient service.
type TMFClientConfig struct {
	// BaseURL of the remote TMForum server.
	BaseURL types.BaseURL `json:"base_url" yaml:"base_url"`

	// Timeout in seconds for a single HTTP attempt.
	Timeout int `json:"timeout" yaml:"timeout"`

	// Default page size for requests to the remote server.
	PageSize int `json:"page_size" yaml:"page_size"`

	// If we are running in internal mode we do not use the BaseURL.
	InternalMode bool `json:"internal_mode" yaml:"internal_mode"`

	// Optional underlying htc client configuration (retries, backoff, rate limiting, max body size).
	HTC *htc.Config `json:"-" yaml:"-"`
}

// TMFClient is a client for the TMForum API backed by htc.
type TMFClient struct {
	config *TMFClientConfig
	htc    *htc.Client
}

// NewClient creates a new TMFClient with retry, backoff, and body-size protection via htc.
func NewClient(cfg *TMFClientConfig) (*TMFClient, error) {
	var cfgCopy TMFClientConfig
	if cfg != nil {
		cfgCopy = *cfg
	}
	if cfgCopy.Timeout <= 0 {
		cfgCopy.Timeout = 10
	}
	if cfgCopy.PageSize <= 0 {
		cfgCopy.PageSize = 100
	}

	var htcCfg htc.Config
	if cfgCopy.HTC != nil {
		htcCfg = *cfgCopy.HTC
	}
	if htcCfg.Timeout <= 0 {
		htcCfg.Timeout = time.Duration(cfgCopy.Timeout) * time.Second
	}

	htcClient, err := htc.New("", &htcCfg)
	if err != nil {
		return nil, errl.Errorf("failed to initialize htc client: %w", err)
	}

	return &TMFClient{
		config: &cfgCopy,
		htc:    htcClient,
	}, nil
}

func (c *TMFClient) PageSize() int {
	return c.config.PageSize
}

func authHeaders(req *Request) map[string]string {
	headers := map[string]string{
		"Content-Type": "application/json",
	}
	if req.AuthUser.AccessToken != "" {
		headers["Authorization"] = "Bearer " + req.AuthUser.AccessToken
	}
	return headers
}

func readHeaders(req *Request) map[string]string {
	headers := map[string]string{
		"Accept": "application/json",
	}
	if req.AuthUser.AccessToken != "" {
		headers["Authorization"] = "Bearer " + req.AuthUser.AccessToken
	}
	return headers
}

func parseRemoteAPIError(resp *htc.Response) error {
	apiError := &ApiError{}
	if jsonErr := json.Unmarshal(resp.Body, apiError); jsonErr != nil {
		_, code, reason := getHTTPStatusInfo(resp.StatusCode)
		return NewApiError(resp.StatusCode, code, reason, resp.String(), resp.Status, "")
	}
	apiError.statusCode = resp.StatusCode
	return apiError
}

func bindAndValidateTMFObject(resourceName string, body []byte) (repository.TMFObjectMap, error) {
	obj, err := repository.NewRemoteTMFObjectMapFromBytes(resourceName, body)
	if err != nil {
		return nil, errl.Errorf("failed to bind request body: %w", err)
	}

	validation := obj.Validate(resourceName)
	if len(validation.Errors) > 0 {
		errs := make([]error, 0, len(validation.Errors))
		for _, vErr := range validation.Errors {
			errs = append(errs, errl.Errorf("validation error on field '%s': %s (code: %s)", vErr.Field, vErr.Message, vErr.Code))
		}
		return nil, errors.Join(errs...)
	}

	return obj, nil
}

func (c *TMFClient) tmfWriteObject(
	ctx context.Context,
	method string,
	req *Request,
	payload repository.TMFObjectMap,
	includeID bool,
	isExpectedStatus func(int) bool,
) (repository.TMFObjectMap, error) {
	upstream, err := config.UpstreamURL(c.config.InternalMode, req.ResourceName, req.APIfamily, c.config.BaseURL)
	if err != nil {
		return nil, errl.Errorf("failed to get target url: %w", err)
	}

	var target types.RequestURL
	if includeID {
		target = upstream.JoinSegment(req.ID).RequestURL()
	} else {
		target = upstream.RequestURL()
	}

	resp, err := c.do(ctx, method, target, payload, authHeaders(req))
	if err != nil {
		return nil, errl.Errorf("remote server returned error: %w", err)
	}

	if !isExpectedStatus(resp.StatusCode) {
		slog.Error("unexpected status code from remote server",
			slog.Int("status_code", resp.StatusCode),
			slog.String("response_body", resp.String()),
			slog.String("path", target.String()))

		if reqBodyJSON, err := json.MarshalIndent(payload, "", "  "); err == nil {
			slog.Error(string(reqBodyJSON))
		}

		return nil, parseRemoteAPIError(resp)
	}

	return bindAndValidateTMFObject(req.ResourceName, resp.Body)
}

// TMFGet retrieves a single TMF object from the remote server.
// It returns (nil, nil) if the remote server responds with 404 Not Found.
// It intentionally does not validate the returned object, since upstream records may omit fields like lastUpdate.
func (c *TMFClient) TMFGet(ctx context.Context, req *Request) (repository.TMFObjectMap, error) {
	if req == nil || req.ID == "" {
		return nil, errl.Errorf("request ID is required for TMFGet")
	}

	upstream, err := config.UpstreamURL(c.config.InternalMode, req.ResourceName, req.APIfamily, c.config.BaseURL)
	if err != nil {
		return nil, errl.Errorf("failed to get target url: %w", err)
	}
	target := upstream.JoinSegment(req.ID).RequestURL()

	resp, err := c.Get(ctx, target, readHeaders(req))
	if err != nil {
		return nil, errl.Errorf("remote server returned error: %w", err)
	}

	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}

	if !resp.IsSuccess() {
		slog.Error("unexpected status code from remote server",
			slog.Int("status_code", resp.StatusCode),
			slog.String("response_body", resp.String()),
			slog.String("path", target.String()))
		return nil, parseRemoteAPIError(resp)
	}

	obj, err := repository.NewRemoteTMFObjectMapFromBytes(req.ResourceName, resp.Body)
	if err != nil {
		return nil, errl.Errorf("failed to bind response body: %w", err)
	}

	return obj, nil
}

func (c *TMFClient) TMFPost(ctx context.Context, req *Request, objMap repository.TMFObjectMap) (repository.TMFObjectMap, error) {
	return c.tmfWriteObject(ctx, http.MethodPost, req, objMap, false, func(status int) bool {
		return status == http.StatusCreated
	})
}

// TMFPut is used to forward PUT requests to the remote server.
// req is the incoming request and objMap is the object to be sent to the remote server.
func (c *TMFClient) TMFPut(ctx context.Context, req *Request, objMap repository.TMFObjectMap) (repository.TMFObjectMap, error) {
	return c.tmfWriteObject(ctx, http.MethodPut, req, objMap, true, func(status int) bool {
		return status == http.StatusOK || status == http.StatusCreated
	})
}

// TMFPatch is used to forward PATCH requests to the remote server.
// req is the incoming request and patchMap is the object to be sent to the remote server.
func (c *TMFClient) TMFPatch(ctx context.Context, req *Request, patchMap repository.TMFObjectMap) (repository.TMFObjectMap, error) {
	return c.tmfWriteObject(ctx, http.MethodPatch, req, patchMap, true, func(status int) bool {
		return status >= http.StatusOK && status < http.StatusMultipleChoices
	})
}

// TMFDelete deletes a single TMF object from the remote server.
func (c *TMFClient) TMFDelete(ctx context.Context, req *Request) error {
	if req == nil || req.ID == "" {
		return errl.Errorf("request ID is required for TMFDelete")
	}

	upstream, err := config.UpstreamURL(c.config.InternalMode, req.ResourceName, req.APIfamily, c.config.BaseURL)
	if err != nil {
		return errl.Errorf("failed to get target url: %w", err)
	}
	target := upstream.JoinSegment(req.ID).RequestURL()

	resp, err := c.Delete(ctx, target, readHeaders(req))
	if err != nil {
		return errl.Errorf("remote server returned error: %w", err)
	}

	if !resp.IsSuccess() {
		slog.Error("unexpected status code from remote server",
			slog.Int("status_code", resp.StatusCode),
			slog.String("response_body", resp.String()),
			slog.String("path", target.String()))
		return parseRemoteAPIError(resp)
	}

	return nil
}

// processObject is a function provided by the caller of GetAllObjectsOfType which processes an object of a specific type.
// It takes the object type and the object being processed as input.
// It returns the processed object, a boolean indicating whether to continue processing, and an error if any.
// If processObject returns false, it means that the caller wants to stop processing the objects.
type processObject func(obj repository.TMFObjectMap) (repository.TMFObjectMap, bool, error)

// TMFGetList retrieves a list of TMF objects from the remote server.
// It does not perform any validation of the objects, but delegates it to the processObject callback provided by the caller.
func (c *TMFClient) TMFGetList(
	ctx context.Context,
	resourceName string,
	queryParams url.Values,
	pageSize int,
	pageOffset int,
	headers map[string]string,
	processObject processObject,
	healthRequest bool,
) ([]repository.TMFObjectMap, int, error) {
	remoteTotalObjects := -1

	// Check that the resource is a valid one
	rd := config.ResourceDefinition(resourceName)
	if rd == nil {
		return nil, 0, errl.Errorf("unknown resource type: %s", resourceName)
	}

	upstream, err := config.UpstreamURL(c.config.InternalMode, resourceName, rd.ApiFamily, c.config.BaseURL)
	if err != nil {
		return nil, 0, errl.Errorf("failed to get target url: %w", err)
	}

	// Add the limit and offset to the query parameters without mutating the caller's map
	target := upstream.WithQuery(queryParams).
		SetQuery("limit", strconv.Itoa(pageSize)).
		SetQuery("offset", strconv.Itoa(pageOffset))

	if !healthRequest {
		slog.Debug("sending request to remote", "path", target.String())
	}

	resp, err := c.Get(ctx, target, headers)
	if err != nil {
		return nil, 0, errl.Errorf("remote server returned error: %w", err)
	}

	// Check the content type of the response and return an error if it is not JSON
	if !strings.Contains(resp.Headers.Get("Content-Type"), "application/json") {
		return nil, 0, errl.Errorf("remote server returned non-JSON content type: %s", resp.Headers.Get("Content-Type"))
	}

	if resp.StatusCode >= 300 {
		slog.Error("unexpected status code from remote server", slog.Int("status_code", resp.StatusCode), slog.String("response_body", resp.String()), slog.String("path", target.String()))

		var errMsgs []string
		var errorResponse map[string]any
		if jsonErr := json.Unmarshal(resp.Body, &errorResponse); jsonErr == nil {
			if reason, ok := errorResponse["reason"].(string); ok {
				errMsgs = append(errMsgs, reason)
			}
			if message, ok := errorResponse["message"].(string); ok {
				errMsgs = append(errMsgs, message)
			}
		}

		if len(errMsgs) > 0 {
			return nil, 0, errl.Errorf("remote server returned status %d: %s", resp.StatusCode, strings.Join(errMsgs, ", "))
		}

		return nil, 0, errl.Errorf("remote server returned status %d: %s", resp.StatusCode, resp.String())
	}

	var objects []repository.TMFObjectMap
	if err := json.Unmarshal(resp.Body, &objects); err != nil {
		return nil, 0, errl.Errorf("remote server returned invalid JSON: %w", err)
	}

	// Silently normalize @type from each object's NGSI-LD URN id.
	// Individual object errors are ignored here so one malformed upstream record
	// does not abort the entire page; callers validate per object.
	for i := range objects {
		_ = objects[i].NormalizeTypeFromID(resourceName)
	}

	if totalHeader := resp.Headers.Get("X-Total-Count"); totalHeader != "" {
		if val, err := strconv.Atoi(totalHeader); err == nil {
			remoteTotalObjects = val
		} else {
			slog.Warn("Failed to parse X-Total-Count header", "value", totalHeader, "error", err)
		}
	}

	// Process each object with the user-supplied logic
	var cont bool
	if processObject != nil {
		for i := range objects {
			objects[i], cont, err = processObject(objects[i])
			// In case of error we just log it and continue with the next object
			if err != nil {
				err = errl.Error(err)
				slog.Error("processing object", "object_id", objects[i].ID(), "error", err)
			}
			// If the user wants to stop processing, we return the objects retrieved so far
			if !cont {
				return objects, remoteTotalObjects, nil
			}
		}
	}

	return objects, remoteTotalObjects, nil
}

// Get sends a GET request to the remote server.
func (c *TMFClient) Get(ctx context.Context, target types.RequestURL, headers map[string]string) (*htc.Response, error) {
	return c.do(ctx, http.MethodGet, target, nil, headers)
}

// Post sends a POST request to the remote server.
func (c *TMFClient) Post(ctx context.Context, target types.RequestURL, body any, headers map[string]string) (*htc.Response, error) {
	return c.do(ctx, http.MethodPost, target, body, headers)
}

// Put sends a PUT request to the remote server.
func (c *TMFClient) Put(ctx context.Context, target types.RequestURL, body any, headers map[string]string) (*htc.Response, error) {
	return c.do(ctx, http.MethodPut, target, body, headers)
}

// Patch sends a PATCH request to the remote server.
func (c *TMFClient) Patch(ctx context.Context, target types.RequestURL, body any, headers map[string]string) (*htc.Response, error) {
	return c.do(ctx, http.MethodPatch, target, body, headers)
}

// Delete sends a DELETE request to the remote server.
func (c *TMFClient) Delete(ctx context.Context, target types.RequestURL, headers map[string]string) (*htc.Response, error) {
	return c.do(ctx, http.MethodDelete, target, nil, headers)
}

// do sends an HTTP request to the remote server via htc.
func (c *TMFClient) do(ctx context.Context, method string, target types.RequestURL, body any, headers map[string]string) (*htc.Response, error) {
	if target.IsZero() {
		return nil, errl.Errorf("target URL is empty")
	}

	r := c.htc.R(ctx)
	if len(headers) > 0 {
		r.Headers(headers)
	}
	if body != nil {
		r.Body(body)
	}

	var (
		resp *htc.Response
		err  error
	)
	switch method {
	case http.MethodGet:
		resp, err = r.Get(target.String())
	case http.MethodPost:
		resp, err = r.Post(target.String())
	case http.MethodPut:
		resp, err = r.Put(target.String())
	case http.MethodPatch:
		resp, err = r.Patch(target.String())
	case http.MethodDelete:
		resp, err = r.Delete(target.String())
	default:
		return nil, errl.Errorf("unsupported HTTP method %q for %s", method, target.String())
	}

	if err != nil {
		return nil, errl.Errorf("error sending %s request to %s: %w", method, target.String(), err)
	}

	return resp, nil
}
