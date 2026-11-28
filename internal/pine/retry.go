package pine

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	// MAX_BACKOFF_STEPS caps the exponential backoff, in multiples of backoffUnit, so a long outage does not stall a run.
	MAX_BACKOFF_STEPS = 30
)

// backoffUnit is the base of the exponential backoff. Tests shorten it.
var backoffUnit = time.Second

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

// retryDelay returns the wait before the next attempt. A Retry-After value in seconds or as an HTTP date wins over
// the exponential backoff, which is capped at 30 units.
func retryDelay(retryAfter string, attempt int) time.Duration {
	if retryAfter = strings.TrimSpace(retryAfter); retryAfter != "" {
		if secs, err := strconv.Atoi(retryAfter); err == nil && secs >= 0 {
			return time.Duration(secs) * time.Second
		}
		if t, err := http.ParseTime(retryAfter); err == nil {
			if d := time.Until(t); d > 0 {
				return d
			}
		}
	}
	if attempt > 30 {
		attempt = 30
	}
	return min(backoffUnit<<attempt, MAX_BACKOFF_STEPS*backoffUnit)
}

func waitBeforeRetry(ctx context.Context, retryAfter string, attempt int) error {
	timer := time.NewTimer(retryDelay(retryAfter, attempt))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
