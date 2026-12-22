// Package fakeapi is an in-memory stand-in for the CloudAfrica public API,
// used by offline acceptance tests. Routes live in one file per area and are
// registered in New. It deliberately imports nothing from terraform-plugin-*.
package fakeapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
)

const problemBase = "https://docs.cloudafrica.com/errors/"

// Server is an http.Handler implementing the fake API. Its exported methods
// are test hooks for states the public API cannot be driven into.
type Server struct {
	mu  sync.Mutex
	mux *http.ServeMux

	vpcs    vpcStore
	sshKeys sshKeyStore
	vms     vmStore
	ops     operationStore
	net     netStore
	// rules holds each VM's firewall rules, by VM id.
	rules      map[string][]FirewallRule
	ghostRules map[string]bool
	// maxPageSize, when positive, caps the page size of every paginated list.
	maxPageSize int
	// pairing, when set, is the only elevation secret protected routes accept.
	pairing string
	// lost, when set, is the next request answered by a failing gateway.
	lost *lostAnswer
	// dropped, when set, picks the requests whose connection is closed.
	dropped *requestMatch
}

func New() *Server {
	s := &Server{
		mux:        http.NewServeMux(),
		vpcs:       newVPCStore(),
		vms:        newVMStore(),
		ops:        newOperationStore(),
		net:        newNetStore(),
		rules:      map[string][]FirewallRule{},
		ghostRules: map[string]bool{},
	}
	s.registerVPCRoutes()
	s.registerSSHKeyRoutes()
	s.registerDatacenterRoutes()
	s.registerVMRoutes()
	s.registerFirewallRoutes()
	s.registerOperationRoutes()
	s.registerOSImageRoutes()
	s.registerVIPRoutes()
	s.registerPlacementGroupRoutes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || strings.TrimSpace(token) == "" {
		problem(w, http.StatusUnauthorized, "unauthorized", "Unauthorized", "A bearer token is required.")
		return
	}
	if s.drops(r) {
		panic(http.ErrAbortHandler)
	}
	if lost, ok := s.takeLost(r); ok {
		if lost.apply {
			s.mux.ServeHTTP(httptest.NewRecorder(), r)
		}
		problem(w, lost.status, "error", http.StatusText(lost.status), "Scripted gateway failure.")
		return
	}
	s.mux.ServeHTTP(w, r)
}

// requestMatch picks requests by method and the end of their path.
type requestMatch struct {
	method, suffix string
}

func (m requestMatch) matches(r *http.Request) bool {
	return r.Method == m.method && strings.HasSuffix(r.URL.Path, m.suffix)
}

// lostAnswer is a scripted failure in front of the API.
type lostAnswer struct {
	requestMatch
	status int
	apply  bool
}

// LoseNextAnswer answers the next request with this method and path ending with
// status, as a gateway that lost the API's answer does. With apply set the
// request still reaches the API.
func (s *Server) LoseNextAnswer(method, suffix string, status int, apply bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lost = &lostAnswer{requestMatch{method, suffix}, status, apply}
}

func (s *Server) takeLost(r *http.Request) (lostAnswer, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.lost
	if l == nil || !l.matches(r) {
		return lostAnswer{}, false
	}
	s.lost = nil
	return *l, true
}

// DropRequests closes the connection of every request with this method and path
// ending, without an answer and before the API sees it, until stop is called.
func (s *Server) DropRequests(method, suffix string) (stop func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropped = &requestMatch{method, suffix}
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.dropped = nil
	}
}

func (s *Server) drops(r *http.Request) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dropped != nil && s.dropped.matches(r)
}

// SetMaxPageSize serves at most n items per page, whatever limit is asked for.
func (s *Server) SetMaxPageSize(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.maxPageSize = n
}

// RequirePairing makes protected actions answer not-paired unless the request
// carries secret.
func (s *Server) RequirePairing(secret string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pairing = secret
}

// paired reports whether r may do a protected action, and answers it if not.
// The caller holds s.mu.
func (s *Server) paired(w http.ResponseWriter, r *http.Request) bool {
	if s.pairing == "" || r.Header.Get("X-CloudAfrica-Elevation") == s.pairing {
		return true
	}
	problem(w, http.StatusForbidden, "not-paired", "Client not paired", r.Method+" "+r.URL.Path)
	return false
}

func problem(w http.ResponseWriter, status int, slug, title, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type":   problemBase + slug,
		"title":  title,
		"status": status,
		"detail": detail,
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
