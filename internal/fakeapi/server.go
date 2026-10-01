// Package fakeapi is an in-memory stand-in for the CloudAfrica public API,
// used by offline acceptance tests. Routes live in one file per area and are
// registered in New. It deliberately imports nothing from terraform-plugin-*.
package fakeapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
)

const problemBase = "https://docs.cloudafrica.com/errors/"

// Server is an http.Handler implementing the fake API. Its exported methods
// are test hooks for states the public API cannot be driven into.
type Server struct {
	mu  sync.Mutex
	mux *http.ServeMux

	vpcs vpcStore
}

func New() *Server {
	s := &Server{mux: http.NewServeMux(), vpcs: newVPCStore()}
	s.registerVPCRoutes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || strings.TrimSpace(token) == "" {
		problem(w, http.StatusUnauthorized, "unauthorized", "Unauthorized", "A bearer token is required.")
		return
	}
	s.mux.ServeHTTP(w, r)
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
