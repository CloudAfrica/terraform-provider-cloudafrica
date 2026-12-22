// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package fakeapi

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
)

// removalReads is how many reads list a rule, before the one that applies its
// accepted removal and still lists it: the platform only queues a removal.
const removalReads = 2

type member struct {
	ResourceID string `json:"resourceId"`
	Name       string `json:"name"`
}

// VIP is a fake VIP.
type VIP struct {
	ID             string   `json:"id"`
	VPCID          string   `json:"vpcId"`
	VPCName        string   `json:"vpcName"`
	PublicAddress  string   `json:"publicAddress,omitempty"`
	PrivateAddress string   `json:"privateAddress"`
	ServedBy       []member `json:"servedBy"`

	rules    []FirewallRule
	removing map[string]int
}

type netStore struct {
	vips   map[string]*VIP
	groups map[string]*placementGroup
	byKey  map[string]string
	next   int
	// busy is the VIPs and VPCs an unfinished operation holds.
	busy map[string]bool
}

func newNetStore() netStore {
	return netStore{
		vips:   map[string]*VIP{},
		groups: map[string]*placementGroup{},
		byKey:  map[string]string{},
		busy:   map[string]bool{},
	}
}

// shortID makes the next id of a kind. The caller holds s.mu.
func (s *Server) shortID(prefix string) string {
	s.net.next++
	return fmt.Sprintf("%s_fake%06d", prefix, s.net.next)
}

func (s *Server) registerVIPRoutes() {
	s.mux.HandleFunc("GET /v1/vips", s.listVIPs)
	s.mux.HandleFunc("POST /v1/vpcs/{id}/vips", s.reserveVIP)
	s.mux.HandleFunc("DELETE /v1/vpcs/{id}/vips/{vipId}", s.vpcVIP(s.releaseVIP))
	s.mux.HandleFunc("POST /v1/vpcs/{id}/vips/{vipId}/public-ip", s.vpcVIP(s.attachVIPPublicIP))
	s.mux.HandleFunc("DELETE /v1/vpcs/{id}/vips/{vipId}/public-ip", s.vpcVIP(s.detachVIPPublicIP))
	s.mux.HandleFunc("GET /v1/vpcs/{id}/vips/{vipId}/firewall-rules", s.vpcVIP(s.listVIPRules))
	s.mux.HandleFunc("POST /v1/vpcs/{id}/vips/{vipId}/firewall-rules", s.vpcVIP(s.addVIPRule))
	s.mux.HandleFunc("DELETE /v1/vpcs/{id}/vips/{vipId}/firewall-rules/{ruleId}", s.vpcVIP(s.deleteVIPRule))
	s.mux.HandleFunc("POST /v1/vpcs/{id}/vips/{vipId}/firewall-rules/{ruleId}/actions/set-description",
		s.vpcVIP(s.describeVIPRule))
	s.mux.HandleFunc("POST /v1/vms/{id}/vips/{vipId}", s.bindVIP)
	s.mux.HandleFunc("DELETE /v1/vms/{id}/vips/{vipId}", s.unbindVIP)
}

func vipNotFound(w http.ResponseWriter) {
	problem(w, http.StatusNotFound, "not-found", "Not Found", "No such VPC, VIP or firewall rule in this account.")
}

// vpcVIP finds the VIP of a /v1/vpcs/{id}/vips/{vipId} route and holds s.mu.
func (s *Server) vpcVIP(h func(http.ResponseWriter, *http.Request, *VIP)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		v, ok := s.net.vips[r.PathValue("vipId")]
		if !ok || v.VPCID != r.PathValue("id") {
			vipNotFound(w)
			return
		}
		h(w, r, v)
	}
}

// startNetOperation runs effect as an operation that holds key until it ends,
// and answers 409 while another one holds it. The caller holds s.mu.
func (s *Server) startNetOperation(w http.ResponseWriter, kind, key string, made *target, effect func()) {
	if s.net.busy[key] {
		problem(w, http.StatusConflict, "resource-in-use", "Conflict", "Another change to "+key+" is running.")
		return
	}
	s.net.busy[key] = true
	s.startOperation(w, &operation{
		Kind: kind, effect: effect, created: made,
		release: func() { delete(s.net.busy, key) },
	})
}

func (s *Server) listVIPs(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data := make([]VIP, 0, len(s.net.vips))
	for _, id := range slices.Sorted(maps.Keys(s.net.vips)) {
		data = append(data, *s.net.vips[id])
	}
	writePage(w, r, data, s.maxPageSize, func(v VIP) string { return v.ID })
}

func (s *Server) reserveVIP(w http.ResponseWriter, r *http.Request) {
	if strings.TrimSpace(r.Header.Get("Idempotency-Key")) == "" {
		problem(w, http.StatusBadRequest, "validation-failed", "Bad Request", "The Idempotency-Key header is required.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	vpcID := r.PathValue("id")
	id := s.shortID("vip")
	v := &VIP{
		ID: id, VPCID: vpcID, VPCName: "net", PrivateAddress: fmt.Sprintf("10.0.0.%d", s.net.next),
		ServedBy: []member{}, removing: map[string]int{},
	}
	s.startNetOperation(w, "vip.reserve", vpcID, &target{Type: "vip", ID: id}, func() { s.net.vips[id] = v })
}

func (s *Server) releaseVIP(w http.ResponseWriter, r *http.Request, v *VIP) {
	if !s.paired(w, r) {
		return
	}
	if v.PublicAddress != "" {
		problem(w, http.StatusConflict, "conflict", "Conflict", "Detach the public IP first.")
		return
	}
	s.startNetOperation(w, "vip.release", v.ID, nil, func() { delete(s.net.vips, v.ID) })
}

func (s *Server) attachVIPPublicIP(w http.ResponseWriter, r *http.Request, v *VIP) {
	if !s.paired(w, r) {
		return
	}
	if v.PublicAddress != "" {
		problem(w, http.StatusConflict, "conflict", "Conflict", "The VIP already has a public IP.")
		return
	}
	s.net.next++
	v.PublicAddress = fmt.Sprintf("192.0.2.%d", s.net.next)
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) detachVIPPublicIP(w http.ResponseWriter, r *http.Request, v *VIP) {
	if !s.paired(w, r) {
		return
	}
	if len(v.rules) > 0 {
		problem(w, http.StatusConflict, "conflict", "Conflict", "Remove the VIP's firewall rules first.")
		return
	}
	v.PublicAddress = ""
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) listVIPRules(w http.ResponseWriter, _ *http.Request, v *VIP) {
	rules := []FirewallRule{}
	if v.PublicAddress != "" {
		rules = append(rules, v.rules...)
	}
	// The platform reports no source for a rule open to every one.
	for i := range rules {
		if rules[i].Source == "any" || rules[i].Source == "0.0.0.0/0" {
			rules[i].Source = ""
		}
	}
	// An accepted removal is applied after a few more reads.
	for id, left := range v.removing {
		if left > 0 {
			v.removing[id] = left - 1
			continue
		}
		delete(v.removing, id)
		v.rules = slices.DeleteFunc(v.rules, func(f FirewallRule) bool { return f.ID == id })
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules, "writable": true})
}

func (s *Server) addVIPRule(w http.ResponseWriter, r *http.Request, v *VIP) {
	rule, ok := ruleFrom(w, r)
	if !ok {
		return
	}
	if v.PublicAddress == "" {
		problem(w, http.StatusConflict, "conflict", "Conflict", "The VIP has no public IP.")
		return
	}
	same := func(a, b *int) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }
	if slices.ContainsFunc(v.rules, func(f FirewallRule) bool {
		return f.Source == rule.Source && f.Protocol == rule.Protocol &&
			same(f.FromPort, rule.FromPort) && same(f.ToPort, rule.ToPort)
	}) {
		problem(w, http.StatusConflict, "conflict", "Conflict", "This address already has that firewall rule.")
		return
	}
	rule.ID = s.shortID("fw")
	s.startNetOperation(w, OpFirewallAdd, v.ID, &target{Type: "firewall_rule", ID: rule.ID},
		func() { v.rules = append(v.rules, rule) })
}

func (s *Server) deleteVIPRule(w http.ResponseWriter, r *http.Request, v *VIP) {
	id := r.PathValue("ruleId")
	if !slices.ContainsFunc(v.rules, func(f FirewallRule) bool { return f.ID == id }) {
		vipNotFound(w)
		return
	}
	s.startNetOperation(w, OpFirewallDelete, v.ID, nil, func() { v.removing[id] = removalReads })
}

func (s *Server) describeVIPRule(w http.ResponseWriter, r *http.Request, v *VIP) {
	var body struct {
		Description string `json:"description"`
	}
	id := r.PathValue("ruleId")
	i := slices.IndexFunc(v.rules, func(f FirewallRule) bool { return f.ID == id })
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || i < 0 {
		vipNotFound(w)
		return
	}
	s.startNetOperation(w, "vip.firewall.describe", v.ID, nil, func() { v.rules[i].Description = body.Description })
}

func (s *Server) bindVIP(w http.ResponseWriter, r *http.Request) {
	s.changeMembers(w, r, "vm.vip.bind", func(v *VIP, vmID string) {
		if !slices.ContainsFunc(v.ServedBy, func(m member) bool { return m.ResourceID == vmID }) {
			v.ServedBy = append(v.ServedBy, member{ResourceID: vmID, Name: vmID})
		}
	})
}

func (s *Server) unbindVIP(w http.ResponseWriter, r *http.Request) {
	s.changeMembers(w, r, "vm.vip.unbind", func(v *VIP, vmID string) {
		v.ServedBy = slices.DeleteFunc(v.ServedBy, func(m member) bool { return m.ResourceID == vmID })
	})
}

func (s *Server) changeMembers(w http.ResponseWriter, r *http.Request, kind string, change func(*VIP, string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.paired(w, r) {
		return
	}
	v, ok := s.net.vips[r.PathValue("vipId")]
	if !ok {
		vipNotFound(w)
		return
	}
	vmID := r.PathValue("id")
	s.startNetOperation(w, kind, v.ID, nil, func() { change(v, vmID) })
}

// VIPs returns the ids of the VIPs that exist, sorted.
func (s *Server) VIPs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Sorted(maps.Keys(s.net.vips))
}

// RemoveVIP deletes a VIP out of band.
func (s *Server) RemoveVIP(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.net.vips, id)
}

// VIPMembers returns the VMs serving a VIP, sorted.
func (s *Server) VIPMembers(vipID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []string
	if v, ok := s.net.vips[vipID]; ok {
		for _, m := range v.ServedBy {
			ids = append(ids, m.ResourceID)
		}
	}
	slices.Sort(ids)
	return ids
}

// VIPWithPublicIP returns the id of the first VIP that has a public IP.
func (s *Server) VIPWithPublicIP() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range slices.Sorted(maps.Keys(s.net.vips)) {
		if s.net.vips[id].PublicAddress != "" {
			return id
		}
	}
	return ""
}

// VIPRules returns the ids of a VIP's firewall rules.
func (s *Server) VIPRules(vipID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []string
	if v, ok := s.net.vips[vipID]; ok {
		for _, f := range v.rules {
			ids = append(ids, f.ID)
		}
	}
	return ids
}

// ChangeVIP edits a VIP out of band.
func (s *Server) ChangeVIP(id string, change func(*VIP)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.net.vips[id]; ok {
		change(v)
	}
}

// RemoveMembers drops every member of a VIP out of band.
func (v *VIP) RemoveMembers() { v.ServedBy = []member{} }

// RemoveRules drops every firewall rule of a VIP out of band.
func (v *VIP) RemoveRules() { v.rules = nil }
