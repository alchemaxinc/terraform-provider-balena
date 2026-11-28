//go:build !integration

package pine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func fastBackoff(t *testing.T) {
	t.Helper()
	old := backoffUnit
	backoffUnit = time.Millisecond
	t.Cleanup(func() { backoffUnit = old })
}

func TestRetryAfterSecondsAndHTTPDate(t *testing.T) {
	ctx := context.Background()

	start := time.Now()
	if err := waitBeforeRetry(ctx, "0", 3); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Error("Retry-After: 0 should not wait")
	}

	if got := retryDelay("2", 0); got != 2*time.Second {
		t.Errorf("seconds delay = %v", got)
	}
	date := time.Now().Add(3 * time.Second).UTC().Format(http.TimeFormat)
	if got := retryDelay(date, 0); got <= 0 || got > 3*time.Second {
		t.Errorf("http date delay = %v", got)
	}
	past := time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat)
	if got := retryDelay(past, 2); got != 4*time.Second {
		t.Errorf("past date should fall back to backoff, got %v", got)
	}
	if got := retryDelay("", 10); got != 30*time.Second {
		t.Errorf("cap = %v", got)
	}
	if got := retryDelay("garbage", 1); got != 2*time.Second {
		t.Errorf("garbage = %v", got)
	}
}

func TestWaitBeforeRetryHonoursContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := waitBeforeRetry(ctx, "30", 0); err == nil {
		t.Error("want context error")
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
	fastBackoff(t)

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
		c := New(srv.URL, "v7", "tok", "ua", WithMaxRetries(5))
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
		c := New(srv.URL, "v7", "tok", "ua", WithMaxRetries(5))
		if _, err := c.Create(context.Background(), "application", map[string]any{}); err == nil {
			t.Error("want error")
		}
		if got := atomic.LoadInt32(&calls); got != 1 {
			t.Errorf("calls = %d, want 1", got)
		}
	})
}

func TestPatchRetriesServerErrors(t *testing.T) {
	fastBackoff(t)
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	c := New(srv.URL, "v7", "tok", "ua")
	if err := c.Patch(context.Background(), "application", 7, map[string]any{"a": 1}); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Errorf("calls = %d, want 3", got)
	}
}

func TestGetRetriesTransportErrors(t *testing.T) {
	fastBackoff(t)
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
	c := New(srv.URL, "v7", "tok", "ua")
	if _, err := c.Get(context.Background(), "application", 7, nil); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Errorf("calls = %d, want 2", got)
	}
}

func TestGivesUpAfterMaxRetries(t *testing.T) {
	fastBackoff(t)
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	c := New(srv.URL, "v7", "tok", "ua", WithMaxRetries(2))
	err := c.Delete(context.Background(), "application", 7)
	if e, ok := err.(*Error); !ok || e.StatusCode != 502 {
		t.Fatalf("err = %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Errorf("calls = %d, want 3", got)
	}
}
