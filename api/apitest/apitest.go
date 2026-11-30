// Package apitest is an httptest-based fake Home Assistant REST server for testing
// code that uses homeassistant-go/api.
//
// It fakes at the HTTP level, so a test sees what Home Assistant would: start a
// Server, point a real api.Client at it with Server.Client, script the answers
// with Handle or HandleJSON, and assert on what the client sent with Requests. To
// fake above the wire instead, implement entity.Transport, which every domain
// package accepts.
package apitest

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/taumatix/homeassistant-go/api"
)

// Token is the bearer token Server.Client authenticates with and the Server
// requires.
const Token = "apitest-token"

// Request is one request the Server received.
type Request struct {
	Method string
	Path   string
	Query  string
	Body   []byte
}

type route struct {
	status int
	body   []byte
}

// Server is a fake Home Assistant REST API.
type Server struct {
	*httptest.Server

	mu       sync.Mutex
	routes   map[string]route
	requests []Request
}

// New starts a Server and closes it when the test ends. Every request must carry
// "Authorization: Bearer "+Token, otherwise it gets 401, as Home Assistant does.
// A request with no scripted route gets 404.
func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{routes: map[string]route{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if len(body) == 0 {
		body = nil
	}
	s.mu.Lock()
	s.requests = append(s.requests, Request{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Body: body})
	rt, ok := s.routes[r.Method+" "+r.URL.Path]
	s.mu.Unlock()

	if r.Header.Get("Authorization") != "Bearer "+Token {
		http.Error(w, "401: Unauthorized", http.StatusUnauthorized)
		return
	}
	if !ok {
		http.Error(w, "404: Not Found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(rt.status)
	_, _ = w.Write(rt.body)
}

// Handle scripts the answer to method and path (for example "GET", "/api/states").
// A later Handle for the same route replaces the earlier one.
func (s *Server) Handle(method, path string, status int, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.routes[method+" "+path] = route{status: status, body: []byte(body)}
}

// HandleJSON scripts a 200 answer whose body is v marshalled to JSON.
func (s *Server) HandleJSON(t testing.TB, method, path string, v any) {
	t.Helper()
	body, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("apitest: cannot marshal the answer for %s %s: %v", method, path, err)
	}
	s.Handle(method, path, http.StatusOK, string(body))
}

// Requests returns a copy of every request received so far, oldest first.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

// Client returns a real api.Client aimed at the Server and authenticated with
// Token. Extra options are applied after those.
func (s *Server) Client(options ...api.ClientOption) *api.Client {
	base := []api.ClientOption{api.WithBaseURL(s.URL), api.WithAuthToken(Token)}
	return api.NewClient(append(base, options...)...)
}
