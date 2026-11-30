//go:build !integration

package pinetest_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
	"github.com/alchemaxinc/terraform-provider-balena/internal/pine/pinetest"
)

func equal(t *testing.T, want, got any, msg ...any) {
	t.Helper()
	if !reflect.DeepEqual(want, got) {
		t.Errorf("want %#v, got %#v %v", want, got, msg)
	}
}

func jsonEq(t *testing.T, want, got string) {
	t.Helper()
	var w, g any
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("want is not JSON: %v", err)
	}
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatalf("got is not JSON %q: %v", got, err)
	}
	if !reflect.DeepEqual(w, g) {
		t.Errorf("want %s, got %s", want, got)
	}
}

func contains(t *testing.T, s, sub string) {
	t.Helper()
	if !strings.Contains(s, sub) {
		t.Errorf("%q does not contain %q", s, sub)
	}
}

func noError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func do(t *testing.T, method, rawURL, body string) (int, string) {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, rawURL, r)
	noError(t, err)
	resp, err := http.DefaultClient.Do(req)
	noError(t, err)
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	noError(t, err)
	return resp.StatusCode, string(data)
}

func newServer(t *testing.T) *pinetest.Server {
	s := pinetest.New(t, "v7")
	s.AddEntity("device", []string{"id", "device_name", "is_online", "belongs_to__application", "secret"},
		map[string]string{"belongs_to__application": "application"})
	return s
}

func TestFakeServerSemantics(t *testing.T) {
	s := newServer(t)
	s.HideFromDefault("device", "secret")
	s.RejectSelect("device", "secret")
	base := s.URL + "/v7/device"

	t.Run("create returns the default view unwrapped", func(t *testing.T) {
		status, body := do(t, http.MethodPost, base, `{"device_name":"a","belongs_to__application":7,"secret":"x"}`)
		equal(t, http.StatusCreated, status)
		jsonEq(t, `{"id":1,"device_name":"a","is_online":null,"belongs_to__application":{"__id":7}}`, body)
	})

	for _, n := range []string{"b", "c", "d"} {
		do(t, http.MethodPost, base, `{"device_name":"`+n+`","is_online":true,"belongs_to__application":8}`)
	}

	t.Run("get by id with select", func(t *testing.T) {
		status, body := do(t, http.MethodGet, base+"(1)?$select=device_name,belongs_to__application", "")
		equal(t, http.StatusOK, status)
		jsonEq(t, `{"d":[{"device_name":"a","belongs_to__application":{"__id":7}}]}`, body)
	})

	t.Run("get without select hides fields", func(t *testing.T) {
		_, body := do(t, http.MethodGet, base+"(1)", "")
		if strings.Contains(body, "secret") {
			t.Errorf("default view leaks secret: %s", body)
		}
	})

	t.Run("unknown entity", func(t *testing.T) {
		status, body := do(t, http.MethodGet, s.URL+"/v7/nope", "")
		equal(t, http.StatusUnauthorized, status)
		equal(t, "", body)
	})

	t.Run("unknown and rejected select", func(t *testing.T) {
		status, body := do(t, http.MethodGet, base+"?$select=bogus", "")
		equal(t, http.StatusUnauthorized, status)
		equal(t, "", body)
		status, _ = do(t, http.MethodGet, base+"?$select=secret", "")
		equal(t, http.StatusUnauthorized, status)
	})

	t.Run("filter eq and", func(t *testing.T) {
		f := url.QueryEscape("(is_online eq true) and (belongs_to__application eq 8) and device_name eq 'c'")
		_, body := do(t, http.MethodGet, base+"?$select=id&$filter="+f, "")
		jsonEq(t, `{"d":[{"id":3}]}`, body)
		f = url.QueryEscape("is_online eq null")
		_, body = do(t, http.MethodGet, base+"?$select=id&$filter="+f, "")
		jsonEq(t, `{"d":[{"id":1}]}`, body)
	})

	t.Run("filter errors", func(t *testing.T) {
		status, _ := do(t, http.MethodGet, base+"?$filter="+url.QueryEscape("id gt 1"), "")
		equal(t, http.StatusBadRequest, status)
	})

	t.Run("orderby top skip", func(t *testing.T) {
		_, body := do(t, http.MethodGet, base+"?$select=id&$orderby=id%20asc&$top=2&$skip=1", "")
		jsonEq(t, `{"d":[{"id":2},{"id":3}]}`, body)
	})

	t.Run("patch merges", func(t *testing.T) {
		status, body := do(t, http.MethodPatch, base+"(1)", `{"device_name":"z","belongs_to__application":9}`)
		equal(t, http.StatusOK, status)
		equal(t, "OK", body)
		rows := s.Rows("device")
		equal(t, "z", rows[0]["device_name"])
		equal(t, int64(9), rows[0]["belongs_to__application"])
		status, _ = do(t, http.MethodPatch, base+"(99)", `{}`)
		equal(t, http.StatusNotFound, status)
	})

	t.Run("delete", func(t *testing.T) {
		status, _ := do(t, http.MethodDelete, base+"(2)", "")
		equal(t, http.StatusOK, status)
		status, _ = do(t, http.MethodDelete, base+"(2)", "")
		equal(t, http.StatusNotFound, status)
		_, body := do(t, http.MethodGet, base+"(2)", "")
		jsonEq(t, `{"d":[]}`, body)
	})

	t.Run("requests are recorded", func(t *testing.T) {
		reqs := s.Requests()
		if len(reqs) == 0 {
			t.Fatal("no requests recorded")
		}
		equal(t, "POST", reqs[0].Method)
		equal(t, "/v7/device", reqs[0].Path)
		equal(t, "a", reqs[0].Body["device_name"])
	})
}

func TestFakeServerHooksFailuresAndModel(t *testing.T) {
	s := newServer(t)
	base := s.URL + "/v7/device"
	s.OnCreate("device", func(row map[string]any) { row["device_name"] = "hooked" })
	s.OnPatch("device", func(row map[string]any) { row["is_online"] = true })

	_, body := do(t, http.MethodPost, base, `{}`)
	contains(t, body, `"hooked"`)
	do(t, http.MethodPatch, base+"(1)", `{}`)
	equal(t, true, s.Rows("device")[0]["is_online"])

	s.FailNext("GET", "device", http.StatusServiceUnavailable, 2)
	for i := 0; i < 2; i++ {
		status, body := do(t, http.MethodGet, base, "")
		equal(t, http.StatusServiceUnavailable, status)
		equal(t, "", body)
	}
	status, _ := do(t, http.MethodGet, base, "")
	equal(t, http.StatusOK, status)

	id := s.Seed("device", map[string]any{"device_name": "seeded"})
	equal(t, int64(2), id)

	m, err := model.Load()
	noError(t, err)
	ms := pinetest.FromModel(t, m)
	e := m.Entities[0]
	names := append([]string{e.Name, e.TerraformName}, e.Synonyms...)
	for _, n := range names {
		status, body := do(t, http.MethodGet, ms.URL+"/v7/"+n, "")
		equal(t, http.StatusOK, status, n)
		var out map[string]any
		noError(t, json.Unmarshal([]byte(body), &out))
	}
}

func TestFakeServerRejectedPatchChangesNothing(t *testing.T) {
	s := newServer(t)
	base := s.URL + "/v7/device"
	do(t, http.MethodPost, base, `{"device_name":"a"}`)

	for range 20 {
		status, _ := do(t, http.MethodPatch, base+"(1)", `{"device_name":"b","is_online":true,"no_such_field":1}`)
		equal(t, http.StatusBadRequest, status)
	}
	_, body := do(t, http.MethodGet, base+"(1)?$select=device_name,is_online", "")
	jsonEq(t, `{"d":[{"device_name":"a","is_online":null}]}`, body)
}
