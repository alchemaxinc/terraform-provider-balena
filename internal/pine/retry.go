package pine

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-resty/resty/v2"
)

// MAX_RETRY_WAIT bounds one wait between attempts. It is long, so that a Retry-After from Pine is honoured. The
// backoff of DEFAULT_MAX_RETRIES attempts stays far below it.
const MAX_RETRY_WAIT = 10 * time.Minute

// retryable reports whether a response with status should be retried for method. POST is not idempotent, so it only
// retries on conflict and rate limit.
func retryable(method string, status int) bool {
	switch status {
	case http.StatusConflict, http.StatusTooManyRequests:
		return true
	case http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return method != http.MethodPost
	}
	return false
}

// shouldRetry is the retry condition of the resty client. A transport error is retried unless the request is a
// POST, because Pine may have created the row before the connection broke.
func shouldRetry(resp *resty.Response, err error) bool {
	if resp == nil || resp.Request == nil {
		return false
	}
	if err != nil {
		return resp.Request.Method != http.MethodPost && resp.Request.Context().Err() == nil
	}
	return retryable(resp.Request.Method, resp.StatusCode())
}

// retryAfter returns the wait that a Retry-After header asks for, in seconds or as an HTTP date. Zero makes resty
// use its exponential backoff.
func retryAfter(_ *resty.Client, resp *resty.Response) (time.Duration, error) {
	value := strings.TrimSpace(resp.Header().Get("Retry-After"))
	if secs, err := strconv.Atoi(value); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second, nil
	}
	if t, err := http.ParseTime(value); err == nil {
		return max(time.Until(t), 0), nil
	}
	return 0, nil
}

// silentLogger keeps resty from writing to stderr, which Terraform shows to the user.
type silentLogger struct{}

func (silentLogger) Errorf(string, ...any) {}
func (silentLogger) Warnf(string, ...any)  {}
func (silentLogger) Debugf(string, ...any) {}
