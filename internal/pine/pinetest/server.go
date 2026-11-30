// Package pinetest is an in-memory fake of Balena's Pine.js OData API for tests.
package pinetest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/alchemaxinc/terraform-provider-balena/internal/model"
)

// Request is one request the Server received.
type Request struct {
	Method   string
	Path     string
	RawQuery string
	Body     map[string]any
}

type table struct {
	name     string
	fields   map[string]bool
	refs     map[string]string
	hidden   map[string]bool
	reject   map[string]bool
	rows     []map[string]any
	nextID   int64
	onCreate func(map[string]any)
	onPatch  func(map[string]any)
}

type failure struct {
	method string
	entity string
	status int
	times  int
}

// Server is a fake Pine API listening on a local port. It is safe for concurrent use.
type Server struct {
	// URL is the base URL of the fake, without the API root.
	URL string

	t       testing.TB
	apiRoot string
	srv     *httptest.Server

	mu       sync.Mutex
	tables   map[string]*table
	failures []*failure
	requests []Request
}

// New starts a fake Pine server that serves entities under /<apiRoot>/ and closes it when t finishes.
func New(t testing.TB, apiRoot string) *Server {
	s := &Server{t: t, apiRoot: strings.Trim(apiRoot, "/"), tables: map[string]*table{}}
	s.srv = httptest.NewServer(http.HandlerFunc(s.handle))
	s.URL = s.srv.URL
	t.Cleanup(s.srv.Close)
	return s
}

// FromModel starts a fake with one table per model entity. The table answers to the canonical name, every synonym and
// the Terraform name, and its fields are the API names of the entity.
func FromModel(t testing.TB, m *model.Model) *Server {
	s := New(t, m.Source.APIVersion)
	for _, e := range m.Entities {
		fields := make([]string, 0, len(e.Fields))
		refs := map[string]string{}
		for _, f := range e.Fields {
			fields = append(fields, f.APIName)
			if f.Reference != "" {
				refs[f.APIName] = f.Reference
			}
		}
		names := append([]string{e.Name, e.TerraformName}, e.Synonyms...)
		s.addTable(e.Name, names, fields, refs)
	}
	return s
}

// AddEntity registers a table under name. Fields are the stored columns and refs maps a reference column to the entity
// it points to. The id column always exists.
func (s *Server) AddEntity(name string, fields []string, refs map[string]string) {
	s.addTable(name, []string{name}, fields, refs)
}

func (s *Server) addTable(name string, aliases, fields []string, refs map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tb := &table{
		name:   name,
		fields: map[string]bool{"id": true},
		refs:   map[string]string{},
		hidden: map[string]bool{},
		reject: map[string]bool{},
	}
	for _, f := range fields {
		tb.fields[f] = true
	}
	for f, target := range refs {
		tb.refs[f] = target
	}
	for _, a := range aliases {
		if a != "" {
			s.tables[a] = tb
		}
	}
}

func (s *Server) table(entity string) *table {
	tb := s.tables[entity]
	if tb == nil {
		s.t.Helper()
		s.t.Fatalf("pinetest: unknown entity %q", entity)
	}
	return tb
}

// HideFromDefault leaves fields out of GETs without $select and out of POST responses, like Pine does for fields that
// are only readable on request.
func (s *Server) HideFromDefault(entity string, fields ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tb := s.table(entity)
	for _, f := range fields {
		tb.hidden[f] = true
	}
}

// RejectSelect makes a $select of any of the fields fail with 401, like Pine does for fields it does not expose.
func (s *Server) RejectSelect(entity string, fields ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tb := s.table(entity)
	for _, f := range fields {
		tb.reject[f] = true
	}
}

// OnCreate sets a hook that may change a new row before it is stored and returned.
func (s *Server) OnCreate(entity string, fn func(row map[string]any)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.table(entity).onCreate = fn
}

// OnPatch sets a hook that may change a row after a PATCH body is merged into it.
func (s *Server) OnPatch(entity string, fn func(row map[string]any)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.table(entity).onPatch = fn
}

// FailNext makes the next times requests with method on entity answer status with an empty body.
func (s *Server) FailNext(method, entity string, status, times int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name := entity
	if tb := s.tables[entity]; tb != nil {
		name = tb.name
	}
	s.failures = append(s.failures, &failure{method: method, entity: name, status: status, times: times})
}

// Seed stores row and returns its id. Reference fields take a bare id.
func (s *Server) Seed(entity string, row map[string]any) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	tb := s.table(entity)
	stored := tb.newRow(row)
	return stored["id"].(int64)
}

// Rows returns copies of the stored rows of entity in id order. Reference fields hold bare ids.
func (s *Server) Rows(entity string) []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	tb := s.table(entity)
	out := make([]map[string]any, len(tb.rows))
	for i, r := range tb.rows {
		out[i] = copyRow(r)
	}
	return out
}

// Requests returns every request received so far, in order.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

func copyRow(r map[string]any) map[string]any {
	out := make(map[string]any, len(r))
	for k, v := range r {
		out[k] = v
	}
	return out
}

func (tb *table) newRow(body map[string]any) map[string]any {
	tb.nextID++
	row := map[string]any{}
	for f := range tb.fields {
		row[f] = nil
	}
	for k, v := range body {
		row[k] = tb.normalize(k, v)
	}
	row["id"] = tb.nextID
	if tb.onCreate != nil {
		tb.onCreate(row)
	}
	tb.rows = append(tb.rows, row)
	return row
}

func (tb *table) normalize(field string, v any) any {
	if _, ok := tb.refs[field]; !ok || v == nil {
		return v
	}
	if m, ok := v.(map[string]any); ok {
		v = m["__id"]
	}
	if n, ok := toNumber(v); ok {
		return int64(n)
	}
	return v
}

func (tb *table) render(row map[string]any, fields []string) map[string]any {
	out := map[string]any{}
	for _, f := range fields {
		v := row[f]
		if _, ok := tb.refs[f]; ok && v != nil {
			v = map[string]any{"__id": v}
		}
		out[f] = v
	}
	return out
}

func (tb *table) defaultFields() []string {
	var out []string
	for f := range tb.fields {
		if !tb.hidden[f] {
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out
}

func toNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	raw, _ := io.ReadAll(r.Body)
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &body)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, Request{Method: r.Method, Path: r.URL.Path, RawQuery: r.URL.RawQuery, Body: body})

	rest, ok := strings.CutPrefix(r.URL.Path, "/"+s.apiRoot+"/")
	if !ok {
		status(w, http.StatusNotFound)
		return
	}
	entity, id, hasID, err := parseResource(rest)
	if err != nil {
		status(w, http.StatusBadRequest)
		return
	}
	tb := s.tables[entity]
	canonical := entity
	if tb != nil {
		canonical = tb.name
	}

	for _, f := range s.failures {
		if f.times > 0 && f.method == r.Method && f.entity == canonical {
			f.times--
			status(w, f.status)
			return
		}
	}
	if tb == nil {
		status(w, http.StatusUnauthorized)
		return
	}

	switch r.Method {
	case http.MethodGet:
		s.get(w, r, tb, id, hasID)
	case http.MethodPost:
		s.post(w, tb, body)
	case http.MethodPatch:
		s.patch(w, tb, id, hasID, body)
	case http.MethodDelete:
		s.delete(w, tb, id, hasID)
	default:
		status(w, http.StatusMethodNotAllowed)
	}
}

func status(w http.ResponseWriter, code int) {
	w.WriteHeader(code)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func parseResource(rest string) (entity string, id int64, hasID bool, err error) {
	open := strings.IndexByte(rest, '(')
	if open < 0 {
		return rest, 0, false, nil
	}
	if !strings.HasSuffix(rest, ")") {
		return "", 0, false, fmt.Errorf("malformed key in %q", rest)
	}
	id, err = strconv.ParseInt(rest[open+1:len(rest)-1], 10, 64)
	if err != nil {
		return "", 0, false, err
	}
	return rest[:open], id, true, nil
}

func (tb *table) find(id int64) (int, map[string]any) {
	for i, r := range tb.rows {
		if r["id"].(int64) == id {
			return i, r
		}
	}
	return -1, nil
}

func (s *Server) get(w http.ResponseWriter, r *http.Request, tb *table, id int64, hasID bool) {
	q := r.URL.Query()
	fields := tb.defaultFields()
	if sel := q.Get("$select"); sel != "" {
		fields = strings.Split(sel, ",")
		for _, f := range fields {
			if !tb.fields[f] || tb.reject[f] {
				status(w, http.StatusUnauthorized)
				return
			}
		}
	}

	var rows []map[string]any
	if hasID {
		if _, row := tb.find(id); row != nil {
			rows = append(rows, row)
		}
	} else {
		conds, err := parseFilter(q.Get("$filter"))
		if err != nil {
			status(w, http.StatusBadRequest)
			return
		}
		for _, c := range conds {
			if !tb.fields[c.field] {
				status(w, http.StatusBadRequest)
				return
			}
		}
		for _, row := range tb.rows {
			if matches(row, conds) {
				rows = append(rows, row)
			}
		}
		if ob := q.Get("$orderby"); ob != "" && ob != "id asc" {
			status(w, http.StatusBadRequest)
			return
		}
		skip, top, err := parsePaging(q)
		if err != nil {
			status(w, http.StatusBadRequest)
			return
		}
		if skip > len(rows) {
			skip = len(rows)
		}
		rows = rows[skip:]
		if top >= 0 && top < len(rows) {
			rows = rows[:top]
		}
	}

	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, tb.render(row, fields))
	}
	writeJSON(w, http.StatusOK, map[string]any{"d": out})
}

func parsePaging(q url.Values) (skip, top int, err error) {
	top = -1
	if v := q.Get("$skip"); v != "" {
		if skip, err = strconv.Atoi(v); err != nil || skip < 0 {
			return 0, 0, fmt.Errorf("bad $skip %q", v)
		}
	}
	if v := q.Get("$top"); v != "" {
		if top, err = strconv.Atoi(v); err != nil || top < 0 {
			return 0, 0, fmt.Errorf("bad $top %q", v)
		}
	}
	return skip, top, nil
}

func (s *Server) post(w http.ResponseWriter, tb *table, body map[string]any) {
	for k := range body {
		if !tb.fields[k] {
			status(w, http.StatusBadRequest)
			return
		}
	}
	row := tb.newRow(body)
	writeJSON(w, http.StatusCreated, tb.render(row, tb.defaultFields()))
}

func (s *Server) patch(w http.ResponseWriter, tb *table, id int64, hasID bool, body map[string]any) {
	if !hasID {
		status(w, http.StatusBadRequest)
		return
	}
	_, row := tb.find(id)
	if row == nil {
		status(w, http.StatusNotFound)
		return
	}
	for k := range body {
		if !tb.fields[k] || k == "id" {
			status(w, http.StatusBadRequest)
			return
		}
	}
	for k, v := range body {
		row[k] = tb.normalize(k, v)
	}
	if tb.onPatch != nil {
		tb.onPatch(row)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("OK"))
}

func (s *Server) delete(w http.ResponseWriter, tb *table, id int64, hasID bool) {
	if !hasID {
		status(w, http.StatusBadRequest)
		return
	}
	i, row := tb.find(id)
	if row == nil {
		status(w, http.StatusNotFound)
		return
	}
	tb.rows = append(tb.rows[:i], tb.rows[i+1:]...)
	w.WriteHeader(http.StatusOK)
}
