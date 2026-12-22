// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package fakeapi

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
)

type placementGroup struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Strategy     string `json:"strategy"`
	DatacenterID string `json:"datacenterId"`
}

func (s *Server) registerPlacementGroupRoutes() {
	s.mux.HandleFunc("POST /v1/placement-groups", s.createPlacementGroup)
	s.mux.HandleFunc("GET /v1/placement-groups/{id}", s.getPlacementGroup)
	s.mux.HandleFunc("DELETE /v1/placement-groups/{id}", s.deletePlacementGroup)
}

func (s *Server) createPlacementGroup(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	var g placementGroup
	if err := json.NewDecoder(r.Body).Decode(&g); key == "" || err != nil || g.Name == "" || g.DatacenterID == "" {
		problem(w, http.StatusBadRequest, "validation-failed", "Bad Request", "Invalid placement group.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.net.groups[s.net.byKey[key]]; ok {
		writeJSON(w, http.StatusCreated, old)
		return
	}
	g.ID = s.shortID("pg")
	s.net.groups[g.ID], s.net.byKey[key] = &g, g.ID
	writeJSON(w, http.StatusCreated, g)
}

func (s *Server) getPlacementGroup(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g, ok := s.net.groups[r.PathValue("id")]
	if !ok {
		problem(w, http.StatusNotFound, "not-found", "Not Found", "No such placement group.")
		return
	}
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) deletePlacementGroup(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.net.groups[r.PathValue("id")]; !ok {
		problem(w, http.StatusNotFound, "not-found", "Not Found", "No such placement group.")
		return
	}
	delete(s.net.groups, r.PathValue("id"))
	w.WriteHeader(http.StatusNoContent)
}

// PlacementGroups returns the ids of the groups that exist, sorted.
func (s *Server) PlacementGroups() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Sorted(maps.Keys(s.net.groups))
}

// RemovePlacementGroup deletes a group out of band.
func (s *Server) RemovePlacementGroup(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.net.groups, id)
}
