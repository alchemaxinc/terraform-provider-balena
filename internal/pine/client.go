// Package pine is a generic client for Balena's Pine.js OData API. It knows nothing about any entity.
package pine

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
)

const (
	// DEFAULT_BASE_URL is the production Balena Cloud API, used when New gets an empty base URL.
	DEFAULT_BASE_URL = "https://api.balena-cloud.com"
	// DEFAULT_HTTP_TIMEOUT bounds a single attempt so a stuck connection cannot hang a Terraform run.
	DEFAULT_HTTP_TIMEOUT = 60 * time.Second
	// DEFAULT_MAX_RETRIES allows enough backoff to ride out a short Pine outage or rate limit.
	DEFAULT_MAX_RETRIES = 5
	// DEFAULT_PAGE_SIZE is the page length List requests, which Pine accepts as a safe $top value.
	DEFAULT_PAGE_SIZE = 1000
)

// Client talks to one Pine API root with one bearer token.
type Client struct {
	baseURL    string
	apiRoot    string
	apiToken   string
	userAgent  string
	httpClient *http.Client
	maxRetries int
}

// Option configures a Client.
type Option func(*Client)

// WithHTTPClient replaces the underlying HTTP client.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) { c.httpClient = hc }
}

// WithTimeout sets the timeout of the underlying HTTP client.
func WithTimeout(d time.Duration) Option {
	return func(c *Client) { c.httpClient.Timeout = d }
}

// WithMaxRetries sets how many times a request is retried after the first attempt.
func WithMaxRetries(n int) Option {
	return func(c *Client) { c.maxRetries = n }
}

// New returns a Client for baseURL whose resources live under apiRoot, for example "v7".
func New(baseURL, apiRoot, apiToken, userAgent string, opts ...Option) *Client {
	if baseURL == "" {
		baseURL = DEFAULT_BASE_URL
	}
	c := &Client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		apiRoot:    strings.Trim(apiRoot, "/"),
		apiToken:   apiToken,
		userAgent:  userAgent,
		httpClient: &http.Client{Timeout: DEFAULT_HTTP_TIMEOUT},
		maxRetries: DEFAULT_MAX_RETRIES,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// Query describes a List request. Top 0 with OrderByID pages through every row, Top above 0 is a single request, and
// Top 0 without OrderByID is a single request without $top.
type Query struct {
	Filter    string
	Select    []string
	Top       int
	OrderByID bool
}

type listResponse struct {
	D []map[string]any `json:"d"`
}

func (c *Client) resourcePath(resource string) string {
	return "/" + c.apiRoot + "/" + resource
}

func (c *Client) keyedPath(resource string, id int64) string {
	return c.resourcePath(resource) + "(" + strconv.FormatInt(id, 10) + ")"
}

func appendQuery(path string, parts []string) string {
	if len(parts) == 0 {
		return path
	}
	return path + "?" + strings.Join(parts, "&")
}

// Get returns the object with the given id, or an *Error with status 404 when Pine returns none.
func (c *Client) Get(ctx context.Context, resource string, id int64, selectFields []string) (map[string]any, error) {
	var parts []string
	if len(selectFields) > 0 {
		parts = append(parts, "$select="+strings.Join(selectFields, ","))
	}
	path := appendQuery(c.keyedPath(resource, id), parts)
	data, err := c.Do(ctx, http.MethodGet, path, nil, nil)
	if err != nil {
		return nil, err
	}
	var resp listResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}
	if len(resp.D) == 0 {
		return nil, &Error{
			Method:     http.MethodGet,
			Path:       withoutQuery(path),
			StatusCode: http.StatusNotFound,
			Body:       fmt.Sprintf("%s with id %d not found", resource, id),
		}
	}
	return resp.D[0], nil
}

// List returns the rows of resource that match q.
func (c *Client) List(ctx context.Context, resource string, q Query) ([]map[string]any, error) {
	var base []string
	if q.Filter != "" {
		base = append(base, "$filter="+encodeFilter(q.Filter))
	}
	if len(q.Select) > 0 {
		base = append(base, "$select="+strings.Join(q.Select, ","))
	}
	if q.OrderByID {
		base = append(base, "$orderby=id%20asc")
	}
	path := c.resourcePath(resource)

	if q.Top > 0 || !q.OrderByID {
		parts := base
		if q.Top > 0 {
			parts = append(parts[:len(parts):len(parts)], "$top="+strconv.Itoa(q.Top))
		}
		return c.listPage(ctx, appendQuery(path, parts))
	}

	var out []map[string]any
	for skip := 0; ; skip += DEFAULT_PAGE_SIZE {
		parts := append(base[:len(base):len(base)],
			"$top="+strconv.Itoa(DEFAULT_PAGE_SIZE), "$skip="+strconv.Itoa(skip))
		page, err := c.listPage(ctx, appendQuery(path, parts))
		if err != nil {
			return nil, err
		}
		out = append(out, page...)
		if len(page) < DEFAULT_PAGE_SIZE {
			return out, nil
		}
	}
}

func (c *Client) listPage(ctx context.Context, path string) ([]map[string]any, error) {
	data, err := c.Do(ctx, http.MethodGet, path, nil, nil)
	if err != nil {
		return nil, err
	}
	var resp listResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}
	return resp.D, nil
}

// Create POSTs body to resource and returns the created object.
func (c *Client) Create(ctx context.Context, resource string, body map[string]any) (map[string]any, error) {
	data, err := c.Do(ctx, http.MethodPost, c.resourcePath(resource), body, nil)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("decoding create response: %w", err)
	}
	return out, nil
}

// Patch updates the object with the given id.
func (c *Client) Patch(ctx context.Context, resource string, id int64, body map[string]any) error {
	_, err := c.Do(ctx, http.MethodPatch, c.keyedPath(resource, id), body, nil)
	return err
}

// Delete removes the object with the given id.
func (c *Client) Delete(ctx context.Context, resource string, id int64) error {
	_, err := c.Do(ctx, http.MethodDelete, c.keyedPath(resource, id), nil, nil)
	return err
}

// Do sends one request to path, which is appended to the base URL as given, and returns the body of a 2xx response.
// Keys in header override the default headers. Failed attempts are retried as retryable decides.
func (c *Client) Do(ctx context.Context, method, path string, body any, header http.Header) ([]byte, error) {
	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshalling request body: %w", err)
		}
	}

	var lastErr error
	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		var reqBody io.Reader
		if bodyBytes != nil {
			reqBody = bytes.NewReader(bodyBytes)
		}
		req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reqBody)
		if err != nil {
			return nil, redactURL(err)
		}
		req.Header.Set("Authorization", "Bearer "+c.apiToken)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", c.userAgent)
		for k, vs := range header {
			req.Header[http.CanonicalHeaderKey(k)] = vs
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("executing request: %w", redactURL(err))
			if method == http.MethodPost || ctx.Err() != nil || attempt == c.maxRetries {
				return nil, lastErr
			}
			if werr := waitBeforeRetry(ctx, "", attempt); werr != nil {
				return nil, werr
			}
			continue
		}

		data, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("reading response body: %w", readErr)
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return data, nil
		}

		apiErr := &Error{Method: method, Path: withoutQuery(path), StatusCode: resp.StatusCode, Body: string(data)}
		if !retryable(method, resp.StatusCode) || attempt == c.maxRetries {
			return nil, apiErr
		}
		if werr := waitBeforeRetry(ctx, resp.Header.Get("Retry-After"), attempt); werr != nil {
			return nil, werr
		}
		lastErr = apiErr
	}
	return nil, lastErr
}
