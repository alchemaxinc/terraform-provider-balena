//go:build !integration

package pine

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-resty/resty/v2"
)

func TestRetryAfter(t *testing.T) {
	header := func(value string) *resty.Response {
		raw := &http.Response{Header: http.Header{}}
		if value != "" {
			raw.Header.Set("Retry-After", value)
		}
		return &resty.Response{RawResponse: raw}
	}
	future := time.Now().Add(3 * time.Second).UTC().Format(http.TimeFormat)
	past := time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat)

	for _, tc := range []struct {
		value    string
		min, max time.Duration
	}{
		{"2", 2 * time.Second, 2 * time.Second},
		{future, time.Nanosecond, 3 * time.Second},
		{past, 0, 0},
		{"0", 0, 0},
		{"garbage", 0, 0},
		{"", 0, 0},
		{"600", 10 * time.Minute, 10 * time.Minute},
		{"-5", 0, 0},
		{"-99999999999999999999", 0, 0},
	} {
		got, err := retryAfter(nil, header(tc.value))
		if err != nil || got < tc.min || got > tc.max {
			t.Errorf("Retry-After %q: wait = %v, err = %v, want %v to %v", tc.value, got, err, tc.min, tc.max)
		}
	}
}

func TestLongRetryAfterFailsAtOnce(t *testing.T) {
	for _, value := range []string{
		"3600",
		"18446744074",
		"99999999999999999999",
		time.Now().Add(time.Hour).UTC().Format(http.TimeFormat),
	} {
		var calls int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&calls, 1)
			w.Header().Set("Retry-After", value)
			w.WriteHeader(http.StatusTooManyRequests)
		}))

		c := New(srv.URL, "v7", "tok", "ua", WithRetryWait(time.Millisecond))
		start := time.Now()
		_, err := c.Create(context.Background(), "application", map[string]any{"app_name": "a"})
		srv.Close()
		var perr *Error
		if !errors.As(err, &perr) || perr.StatusCode != http.StatusTooManyRequests ||
			!strings.Contains(err.Error(), "POST /v7/application: HTTP 429") || !strings.Contains(err.Error(), "limit is 10m0s") {
			t.Errorf("Retry-After %q: err = %v, want a *pine.Error with status 429", value, err)
		}
		if got := atomic.LoadInt32(&calls); got != 1 || time.Since(start) > 5*time.Second {
			t.Errorf("Retry-After %q: %d calls after %v, want one call and no wait", value, got, time.Since(start))
		}
	}
}

func TestRetryable(t *testing.T) {
	for _, s := range []int{409, 429, 500, 502, 503, 504} {
		if !retryable(http.MethodGet, s) || !retryable(http.MethodPatch, s) || !retryable(http.MethodDelete, s) {
			t.Errorf("status %d should retry for GET/PATCH/DELETE", s)
		}
	}
	for _, s := range []int{409, 429} {
		if !retryable(http.MethodPost, s) {
			t.Errorf("POST %d should retry", s)
		}
	}
	for _, s := range []int{500, 502, 503, 504, 400, 404} {
		if retryable(http.MethodPost, s) {
			t.Errorf("POST %d should not retry", s)
		}
	}
	if retryable(http.MethodGet, 404) {
		t.Error("404 should not retry")
	}
}

func TestPostRetriesOnlyConflictAndRateLimit(t *testing.T) {
	run := func(t *testing.T, statuses []int) (int32, error) {
		t.Helper()
		var calls int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := int(atomic.AddInt32(&calls, 1))
			s := statuses[len(statuses)-1]
			if n <= len(statuses) {
				s = statuses[n-1]
			}
			if s == 429 {
				w.Header().Set("Retry-After", "0")
			}
			w.WriteHeader(s)
			if s == 201 {
				_, _ = w.Write([]byte(`{"id":1}`))
			}
		}))
		defer srv.Close()
		c := New(srv.URL, "v7", "tok", "ua", WithMaxRetries(5), WithRetryWait(time.Millisecond))
		_, err := c.Create(context.Background(), "application", map[string]any{"a": 1})
		return atomic.LoadInt32(&calls), err
	}

	t.Run("503 is not retried", func(t *testing.T) {
		calls, err := run(t, []int{503})
		if calls != 1 || err == nil {
			t.Errorf("calls=%d err=%v", calls, err)
		}
	})
	t.Run("409 then 201", func(t *testing.T) {
		calls, err := run(t, []int{409, 201})
		if calls != 2 || err != nil {
			t.Errorf("calls=%d err=%v", calls, err)
		}
	})
	t.Run("429 then 201", func(t *testing.T) {
		calls, err := run(t, []int{429, 201})
		if calls != 2 || err != nil {
			t.Errorf("calls=%d err=%v", calls, err)
		}
	})
	t.Run("transport error is not retried", func(t *testing.T) {
		var calls int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&calls, 1)
			hj, _ := w.(http.Hijacker)
			conn, _, _ := hj.Hijack()
			_ = conn.Close()
		}))
		defer srv.Close()
		c := New(srv.URL, "v7", "tok", "ua", WithMaxRetries(5), WithRetryWait(time.Millisecond))
		if _, err := c.Create(context.Background(), "application", map[string]any{}); err == nil {
			t.Error("want error")
		}
		if got := atomic.LoadInt32(&calls); got != 1 {
			t.Errorf("calls = %d, want 1", got)
		}
	})
}

func TestPatchRetriesServerErrors(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	c := New(srv.URL, "v7", "tok", "ua", WithRetryWait(time.Millisecond))
	if err := c.Patch(context.Background(), "application", 7, map[string]any{"a": 1}); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Errorf("calls = %d, want 3", got)
	}
}

func TestGetRetriesTransportErrors(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) == 1 {
			hj, _ := w.(http.Hijacker)
			conn, _, _ := hj.Hijack()
			_ = conn.Close()
			return
		}
		_, _ = w.Write([]byte(`{"d":[{"id":7}]}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "v7", "tok", "ua", WithRetryWait(time.Millisecond))
	if _, err := c.Get(context.Background(), "application", 7, nil); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Errorf("calls = %d, want 2", got)
	}
}

func TestGivesUpAfterMaxRetries(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	c := New(srv.URL, "v7", "tok", "ua", WithMaxRetries(2), WithRetryWait(time.Millisecond))
	err := c.Delete(context.Background(), "application", 7)
	var e *Error
	if !errors.As(err, &e) || e.StatusCode != http.StatusBadGateway {
		t.Fatalf("err = %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Errorf("calls = %d, want 3", got)
	}
}
