//go:build !integration

package pine

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestGetSelectsFields(t *testing.T) {
	var uri, auth, ua, ct string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uri, auth, ua, ct = r.URL.RequestURI(), r.Header.Get("Authorization"), r.Header.Get("User-Agent"), r.Header.Get("Content-Type")
		_, _ = w.Write([]byte(`{"d":[{"id":7,"app_name":"x"}]}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "v7", "tok", "ua/1")
	got, err := c.Get(context.Background(), "application", 7, []string{"id", "app_name"})
	if err != nil {
		t.Fatal(err)
	}
	if uri != "/v7/application(7)?$select=id,app_name" {
		t.Errorf("uri = %q", uri)
	}
	if auth != "Bearer tok" || ua != "ua/1" || ct != "application/json" {
		t.Errorf("headers = %q %q %q", auth, ua, ct)
	}
	if got["app_name"] != "x" {
		t.Errorf("got = %v", got)
	}
}

func TestGetEmptyIsNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"d":[]}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "v7", "tok", "ua")
	_, err := c.Get(context.Background(), "application", 7, nil)
	if !IsNotFound(err) {
		t.Errorf("err = %v, want not found", err)
	}
	if IsUnauthorized(err) {
		t.Error("not found is not unauthorized")
	}
}

func rows(n, from int) []map[string]any {
	out := make([]map[string]any, n)
	for i := range out {
		out[i] = map[string]any{"id": from + i}
	}
	return out
}

func TestListPagesWithOrderByID(t *testing.T) {
	var mu sync.Mutex
	var uris []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		uris = append(uris, r.URL.RequestURI())
		mu.Unlock()
		sizes := map[string]int{"0": 1000, "1000": 1000, "2000": 500}
		n := sizes[r.URL.Query().Get("$skip")]
		_ = json.NewEncoder(w).Encode(map[string]any{"d": rows(n, 0)})
	}))
	defer srv.Close()

	c := New(srv.URL, "v7", "tok", "ua")
	got, err := c.List(context.Background(), "device", Query{OrderByID: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2500 {
		t.Errorf("rows = %d", len(got))
	}
	want := []string{
		"/v7/device?$orderby=id%20asc&$top=1000&$skip=0",
		"/v7/device?$orderby=id%20asc&$top=1000&$skip=1000",
		"/v7/device?$orderby=id%20asc&$top=1000&$skip=2000",
	}
	if strings.Join(uris, "\n") != strings.Join(want, "\n") {
		t.Errorf("uris = %v", uris)
	}
}

func TestListTopTwoForIdless(t *testing.T) {
	var uris []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uris = append(uris, r.URL.RequestURI())
		_ = json.NewEncoder(w).Encode(map[string]any{"d": rows(2, 0)})
	}))
	defer srv.Close()

	c := New(srv.URL, "v7", "tok", "ua")
	got, err := c.List(context.Background(), "link", Query{Top: 2, Select: []string{"a", "b"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || len(uris) != 1 {
		t.Fatalf("rows=%d uris=%v", len(got), uris)
	}
	if uris[0] != "/v7/link?$select=a,b&$top=2" {
		t.Errorf("uri = %q", uris[0])
	}

	uris = nil
	_, _ = c.List(context.Background(), "link", Query{Top: 2, OrderByID: true})
	if uris[0] != "/v7/link?$orderby=id%20asc&$top=2" {
		t.Errorf("uri = %q", uris[0])
	}

	uris = nil
	_, _ = c.List(context.Background(), "link", Query{})
	if len(uris) != 1 || uris[0] != "/v7/link" {
		t.Errorf("uris = %v", uris)
	}
}

func TestFilterEncoding(t *testing.T) {
	if got := Eq("app_name", "O'Brien"); got != "app_name eq 'O''Brien'" {
		t.Errorf("Eq = %q", got)
	}

	var raw, decoded string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw = r.URL.RawQuery
		decoded = r.URL.Query().Get("$filter")
		_, _ = w.Write([]byte(`{"d":[]}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "v7", "tok", "ua")
	filter := "owns__device/any(d:d/uuid eq 'a+b&c#d%e') and city eq 'Zürich'"
	if _, err := c.List(context.Background(), "application", Query{Filter: filter}); err != nil {
		t.Fatal(err)
	}
	wantRaw := "$filter=owns__device/any(d:d/uuid%20eq%20%27a%2Bb%26c%23d%25e%27)%20and%20city%20eq%20%27Z%C3%BCrich%27"
	if raw != wantRaw {
		t.Errorf("raw query\n got %s\nwant %s", raw, wantRaw)
	}
	if decoded != filter {
		t.Errorf("decoded = %q", decoded)
	}
}

func TestCreateReturnsObject(t *testing.T) {
	var body map[string]any
	var method, uri string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, uri = r.Method, r.URL.RequestURI()
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":9,"app_name":"n"}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "v7", "tok", "ua")
	got, err := c.Create(context.Background(), "application", map[string]any{"app_name": "n"})
	if err != nil {
		t.Fatal(err)
	}
	if method != "POST" || uri != "/v7/application" || body["app_name"] != "n" {
		t.Errorf("%s %s %v", method, uri, body)
	}
	if fmt.Sprint(got["id"]) != "9" {
		t.Errorf("got = %v", got)
	}
}

func TestPatchAndDeletePaths(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
	}))
	defer srv.Close()

	c := New(srv.URL, "v7", "tok", "ua")
	if err := c.Patch(context.Background(), "application", 3, map[string]any{"a": 1}); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete(context.Background(), "application", 3); err != nil {
		t.Fatal(err)
	}
	if strings.Join(seen, "|") != "PATCH /v7/application(3)|DELETE /v7/application(3)" {
		t.Errorf("seen = %v", seen)
	}
}

func TestDoHeaderOverride(t *testing.T) {
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	c := New(srv.URL, "v7", "tok", "ua")
	h := http.Header{}
	h.Set("Authorization", "Bearer other")
	if _, err := c.Do(context.Background(), http.MethodGet, "/whoami", nil, h); err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer other" {
		t.Errorf("auth = %q", auth)
	}
}

func TestUnauthorizedIsDistinguishable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("nope"))
	}))
	defer srv.Close()

	c := New(srv.URL, "v7", "tok", "ua")
	_, err := c.Get(context.Background(), "application", 1, nil)
	if !IsUnauthorized(err) || IsNotFound(err) {
		t.Errorf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "401") {
		t.Errorf("message = %q", err.Error())
	}
	if IsUnauthorized(nil) || IsNotFound(nil) {
		t.Error("nil error")
	}
}
