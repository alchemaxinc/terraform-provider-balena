// Package pine is a generic client for Balena's Pine.js OData API. It knows nothing about any entity.
package pine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-resty/resty/v2"
)

const (
	// DEFAULT_BASE_URL is the production Balena Cloud API, used when New gets an empty base URL.
	DEFAULT_BASE_URL = "https://api.balena-cloud.com"
	// DEFAULT_HTTP_TIMEOUT bounds a single attempt so a stuck connection cannot hang a Terraform run.
	DEFAULT_HTTP_TIMEOUT = 60 * time.Second
	// DEFAULT_MAX_RETRIES allows enough backoff to ride out a short Pine outage or rate limit.
	DEFAULT_MAX_RETRIES = 5
	// DEFAULT_RETRY_WAIT is the first wait of the exponential backoff between attempts.
	DEFAULT_RETRY_WAIT = time.Second
	// DEFAULT_PAGE_SIZE is the page length List requests, which Pine accepts as a safe $top value.
	DEFAULT_PAGE_SIZE = 1000
)

// Client talks to one Pine API root with one bearer token.
type Client struct {
	apiRoot string
	rest    *resty.Client
}

type settings struct {
	httpClient *http.Client
	timeout    time.Duration
	maxRetries int
	retryWait  time.Duration
}

// Option configures a Client.
type Option func(*settings)

// WithHTTPClient replaces the underlying HTTP client. New uses a copy, so the timeout does not change the caller's
// client.
func WithHTTPClient(hc *http.Client) Option {
	return func(s *settings) { s.httpClient = hc }
}

// WithTimeout sets the timeout of one attempt.
func WithTimeout(d time.Duration) Option {
	return func(s *settings) { s.timeout = d }
}

// WithMaxRetries sets how many times a request is retried after the first attempt.
func WithMaxRetries(n int) Option {
	return func(s *settings) { s.maxRetries = n }
}

// WithRetryWait sets the first wait of the backoff between attempts. Tests shorten it.
func WithRetryWait(d time.Duration) Option {
	return func(s *settings) { s.retryWait = d }
}

// New returns a Client for baseURL whose resources live under apiRoot, for example "v7".
func New(baseURL, apiRoot, apiToken, userAgent string, opts ...Option) *Client {
	s := settings{
		httpClient: &http.Client{},
		timeout:    DEFAULT_HTTP_TIMEOUT,
		maxRetries: DEFAULT_MAX_RETRIES,
		retryWait:  DEFAULT_RETRY_WAIT,
	}
	for _, opt := range opts {
		opt(&s)
	}
	if baseURL == "" {
		baseURL = DEFAULT_BASE_URL
	}
	hc := *s.httpClient
	hc.Timeout = s.timeout
	rest := resty.NewWithClient(&hc).
		SetBaseURL(strings.TrimRight(baseURL, "/")).
		SetHeader("Authorization", "Bearer "+apiToken).
		SetHeader("User-Agent", userAgent).
		SetHeader("Content-Type", "application/json").
		SetRetryCount(s.maxRetries).
		SetRetryWaitTime(s.retryWait).
		SetRetryMaxWaitTime(MAX_RETRY_WAIT).
		SetRetryAfter(retryAfter).
		AddRetryCondition(shouldRetry).
		SetLogger(silentLogger{})
	return &Client{apiRoot: strings.Trim(apiRoot, "/"), rest: rest}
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
	D *[]map[string]any `json:"d"`
}

// decodeRows reads the rows of a Pine response. A response without a d array is an error, so that a body such as {}
// from something other than Pine never reads as a missing or empty set.
func decodeRows(data []byte) ([]map[string]any, error) {
	var resp listResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}
	if resp.D == nil {
		return nil, errors.New("decoding response: the response has no d array")
	}
	return *resp.D, nil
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
	rows, err := decodeRows(data)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, &Error{
			Method:     http.MethodGet,
			Path:       withoutQuery(path),
			StatusCode: http.StatusNotFound,
			Body:       fmt.Sprintf("%s with id %d not found", resource, id),
		}
	}
	return rows[0], nil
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
		parts := slices.Concat(base, []string{"$top=" + strconv.Itoa(DEFAULT_PAGE_SIZE), "$skip=" + strconv.Itoa(skip)})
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
	return decodeRows(data)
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
// Keys in header override the default headers. Failed attempts are retried as shouldRetry decides.
func (c *Client) Do(ctx context.Context, method, path string, body any, header http.Header) ([]byte, error) {
	req := c.rest.R().SetContext(ctx)
	if body != nil {
		req.SetBody(body)
	}
	for k, vs := range header {
		req.Header[http.CanonicalHeaderKey(k)] = vs
	}
	resp, err := req.Execute(method, path)
	if errors.Is(err, errRetryWaitTooLong) {
		return nil, &Error{Method: method, Path: withoutQuery(path), StatusCode: resp.StatusCode(), Body: err.Error()}
	}
	if err != nil {
		return nil, fmt.Errorf("executing request: %w", redactURL(err))
	}
	if resp.IsSuccess() {
		return resp.Body(), nil
	}
	return nil, &Error{Method: method, Path: withoutQuery(path), StatusCode: resp.StatusCode(), Body: bodyWithoutFilterValues(path, string(resp.Body()))}
}
