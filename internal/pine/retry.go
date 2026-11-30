package pine

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-resty/resty/v2"
)

// MAX_RETRY_WAIT bounds one wait between attempts. The backoff of DEFAULT_MAX_RETRIES attempts stays far below it. A
// request whose Retry-After asks for more fails at once, because waiting less would only get the same answer again.
const MAX_RETRY_WAIT = 10 * time.Minute

var errRetryWaitTooLong = errors.New("the API asked for a longer wait than the provider allows")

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
// use its exponential backoff. A wait over MAX_RETRY_WAIT is an error, which stops the retries.
func retryAfter(_ *resty.Client, resp *resty.Response) (time.Duration, error) {
	value := strings.TrimSpace(resp.Header().Get("Retry-After"))
	tooLong := fmt.Errorf("%w: Retry-After is %q, and the limit is %s", errRetryWaitTooLong, value, MAX_RETRY_WAIT)
	// The seconds are compared before they become a Duration, which a huge value would overflow.
	secs, err := strconv.ParseInt(value, 10, 64)
	switch {
	case errors.Is(err, strconv.ErrRange) && !strings.HasPrefix(value, "-"):
		return 0, tooLong
	case err == nil && secs > int64(MAX_RETRY_WAIT/time.Second):
		return 0, tooLong
	case err == nil && secs > 0:
		return time.Duration(secs) * time.Second, nil
	case err == nil:
		return 0, nil
	}
	t, err := http.ParseTime(value)
	if err != nil {
		return 0, nil
	}
	wait := time.Until(t)
	if wait > MAX_RETRY_WAIT {
		return 0, tooLong
	}
	return max(wait, 0), nil
}

// silentLogger keeps resty from writing to stderr, which Terraform shows to the user.
type silentLogger struct{}

func (silentLogger) Errorf(string, ...any) {}
func (silentLogger) Warnf(string, ...any)  {}
func (silentLogger) Debugf(string, ...any) {}
