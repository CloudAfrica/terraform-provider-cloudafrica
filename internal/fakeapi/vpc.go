package fakeapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

type vpc struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Status       string    `json:"status"`
	Description  *string   `json:"description,omitempty"`
	DNSServers   string    `json:"dnsServers"`
	SearchDomain string    `json:"searchDomain,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
}

type vpcStore struct {
	byID        map[string]*vpc
	byKey       map[string]string
	next        int
	leased      map[string]bool
	ghostDelete map[string]bool
	maxPageSize int
}

func newVPCStore() vpcStore {
	return vpcStore{
		byID:        map[string]*vpc{},
		byKey:       map[string]string{},
		leased:      map[string]bool{},
		ghostDelete: map[string]bool{},
	}
}

func (s *Server) registerVPCRoutes() {
	s.mux.HandleFunc("GET /v1/vpcs", s.listVPCs)
	s.mux.HandleFunc("POST /v1/vpcs", s.createVPC)
	s.mux.HandleFunc("GET /v1/vpcs/{id}", s.getVPC)
	s.mux.HandleFunc("PATCH /v1/vpcs/{id}", s.renameVPC)
	s.mux.HandleFunc("DELETE /v1/vpcs/{id}", s.deleteVPC)
}

func vpcNotFound(w http.ResponseWriter, id string) {
	problem(w, http.StatusNotFound, "not-found", "Not Found", fmt.Sprintf("VPC %s does not exist.", id))
}

func (s *Server) listVPCs(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data := make([]vpc, 0, len(s.vpcs.byID))
	for _, v := range s.vpcs.byID {
		data = append(data, *v)
	}
	sort.Slice(data, func(i, j int) bool { return data[i].ID < data[j].ID })
	writePage(w, r, data, s.vpcs.maxPageSize, func(v vpc) string { return v.ID })
}

// SetMaxPageSize serves at most n VPCs per page, whatever limit is asked for.
func (s *Server) SetMaxPageSize(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vpcs.maxPageSize = n
}

func (s *Server) createVPC(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		problem(w, http.StatusBadRequest, "validation-failed", "Bad Request", "The Idempotency-Key header is required.")
		return
	}
	var body struct {
		Name        string  `json:"name"`
		Description *string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Name) == "" {
		problem(w, http.StatusUnprocessableEntity, "validation-failed", "Unprocessable Entity", "name is required.")
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if id, ok := s.vpcs.byKey[key]; ok {
		if v, ok := s.vpcs.byID[id]; ok {
			writeJSON(w, http.StatusCreated, v)
			return
		}
	}
	s.vpcs.next++
	v := &vpc{
		ID:           fmt.Sprintf("vpc-%d", s.vpcs.next),
		Name:         body.Name,
		Status:       "active",
		Description:  body.Description,
		DNSServers:   "10.0.0.2, 10.0.0.3",
		SearchDomain: "internal.example",
		CreatedAt:    time.Now().UTC().Truncate(time.Second),
	}
	s.vpcs.byID[v.ID] = v
	s.vpcs.byKey[key] = v.ID
	writeJSON(w, http.StatusCreated, v)
}

func (s *Server) getVPC(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.vpcs.byID[r.PathValue("id")]
	if !ok {
		vpcNotFound(w, r.PathValue("id"))
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) renameVPC(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Name) == "" {
		problem(w, http.StatusUnprocessableEntity, "validation-failed", "Unprocessable Entity", "name is required.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.vpcs.byID[r.PathValue("id")]
	if !ok {
		vpcNotFound(w, r.PathValue("id"))
		return
	}
	v.Name = body.Name
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) deleteVPC(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.paired(w, r) {
		return
	}
	if _, ok := s.vpcs.byID[id]; !ok {
		vpcNotFound(w, id)
		return
	}
	if s.vpcs.ghostDelete[id] {
		delete(s.vpcs.ghostDelete, id)
		vpcNotFound(w, id)
		return
	}
	if s.vpcs.leased[id] {
		problem(w, http.StatusConflict, "resource-in-use", "Conflict", fmt.Sprintf("VPC %s still has servers attached.", id))
		return
	}
	delete(s.vpcs.byID, id)
	w.WriteHeader(http.StatusNoContent)
}

// LeaseVPC makes DELETE of id answer 409, as while a server holds a lease.
func (s *Server) LeaseVPC(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vpcs.leased[id] = true
}

// ReleaseVPC undoes LeaseVPC.
func (s *Server) ReleaseVPC(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.vpcs.leased, id)
}

// FailNextVPCDeleteWith404 makes the next DELETE of id answer 404 although the
// VPC still exists.
func (s *Server) FailNextVPCDeleteWith404(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.vpcs.ghostDelete[id] = true
}

// RemoveVPC deletes id out of band.
func (s *Server) RemoveVPC(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.vpcs.byID, id)
}

// VPCIDs returns the ids of the VPCs that exist, sorted.
func (s *Server) VPCIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0, len(s.vpcs.byID))
	for id := range s.vpcs.byID {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
