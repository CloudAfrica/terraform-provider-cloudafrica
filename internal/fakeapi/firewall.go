// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package fakeapi

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
)

// FirewallRule is one rule of a fake VM.
type FirewallRule struct {
	ID          string `json:"id"`
	Source      string `json:"source,omitempty"`
	FromPort    *int   `json:"fromPort,omitempty"`
	ToPort      *int   `json:"toPort,omitempty"`
	Protocol    string `json:"protocol"`
	Action      string `json:"action"`
	Direction   string `json:"direction"`
	Status      string `json:"status"`
	IsSystem    bool   `json:"isSystem"`
	IsDisabled  bool   `json:"isDisabled"`
	Description string `json:"description,omitempty"`
}

func (s *Server) registerFirewallRoutes() {
	s.mux.HandleFunc("GET /v1/vms/{id}/firewall-rules", s.listFirewallRules)
	s.mux.HandleFunc("POST /v1/vms/{id}/firewall-rules", s.vmWrite(s.addFirewallRule))
	s.mux.HandleFunc("PUT /v1/vms/{id}/firewall-rules/{ruleId}", s.vmWrite(s.updateFirewallRule))
	s.mux.HandleFunc("DELETE /v1/vms/{id}/firewall-rules/{ruleId}", s.vmWrite(s.deleteFirewallRule))
}

func ruleNotFound(w http.ResponseWriter) {
	problem(w, http.StatusNotFound, "not-found", "Not Found", "No such VM or firewall rule in this account.")
}

// ruleFrom reads a rule body the way the platform stores it.
func ruleFrom(w http.ResponseWriter, r *http.Request) (FirewallRule, bool) {
	var rule FirewallRule
	if err := json.NewDecoder(r.Body).Decode(&rule); err != nil || strings.TrimSpace(rule.Source) == "" ||
		rule.Protocol == "" || (rule.FromPort == nil) != (rule.ToPort == nil) {
		problem(w, http.StatusBadRequest, "validation-failed", "Bad Request", "Invalid firewall rule.")
		return rule, false
	}
	// A single host is stored as the bare address.
	rule.Source = strings.TrimSuffix(strings.TrimSpace(rule.Source), "/32")
	rule.Action, rule.Direction, rule.Status = "accept", "in", "active"
	return rule, true
}

func (s *Server) listFirewallRules(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := r.PathValue("id")
	if _, ok := s.vms.byID[id]; !ok {
		vmNotFound(w, id)
		return
	}
	// The real route takes no cursor; a page limit shows how a short list is met.
	data := append([]FirewallRule{}, s.rules[id]...)
	hideOpenSources(data)
	writePage(w, r, data, s.maxPageSize, func(f FirewallRule) string { return f.ID })
}

// hideOpenSources reports no source for a rule open to every one, as the platform does.
func hideOpenSources(rules []FirewallRule) {
	for i := range rules {
		if rules[i].Source == "any" || rules[i].Source == "0.0.0.0/0" {
			rules[i].Source = ""
		}
	}
}

func (s *Server) addFirewallRule(w http.ResponseWriter, r *http.Request, vm *VM) {
	if strings.TrimSpace(r.Header.Get("Idempotency-Key")) == "" {
		problem(w, http.StatusBadRequest, "validation-failed", "Bad Request", "The Idempotency-Key header is required.")
		return
	}
	rule, ok := ruleFrom(w, r)
	if !ok {
		return
	}
	if s.enforced(w, vm.ID, "", rule) {
		return
	}
	rule.ID = s.newPartID("rule")
	s.startVMOperation(w, vm, OpFirewallAdd, &target{Type: "firewall-rule", ID: rule.ID},
		func() { s.rules[vm.ID] = append(s.rules[vm.ID], rule) })
}

func (s *Server) ruleIndex(vmID, ruleID string) int {
	return slices.IndexFunc(s.rules[vmID], func(f FirewallRule) bool { return f.ID == ruleID })
}

func (s *Server) updateFirewallRule(w http.ResponseWriter, r *http.Request, vm *VM) {
	ruleID := r.PathValue("ruleId")
	if s.ruleIndex(vm.ID, ruleID) < 0 {
		ruleNotFound(w)
		return
	}
	rule, ok := ruleFrom(w, r)
	if !ok {
		return
	}
	if s.enforced(w, vm.ID, ruleID, rule) {
		return
	}
	rule.ID = ruleID
	s.startVMOperation(w, vm, OpFirewallEdit, nil, func() {
		if i := s.ruleIndex(vm.ID, ruleID); i >= 0 {
			s.rules[vm.ID][i] = rule
		}
	})
}

func (s *Server) deleteFirewallRule(w http.ResponseWriter, r *http.Request, vm *VM) {
	ruleID := r.PathValue("ruleId")
	if s.ghostRules[ruleID] {
		delete(s.ghostRules, ruleID)
		ruleNotFound(w)
		return
	}
	if s.ruleIndex(vm.ID, ruleID) < 0 {
		ruleNotFound(w)
		return
	}
	s.startVMOperation(w, vm, OpFirewallDelete, nil, func() {
		s.rules[vm.ID] = slices.DeleteFunc(s.rules[vm.ID], func(f FirewallRule) bool { return f.ID == ruleID })
	})
}

// enforced answers a conflict, and reports true, when a rule of the VM other
// than except already matches the same traffic. The description does not count.
func (s *Server) enforced(w http.ResponseWriter, vmID, except string, rule FirewallRule) bool {
	same := func(a, b *int) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }
	if !slices.ContainsFunc(s.rules[vmID], func(f FirewallRule) bool {
		return f.ID != except && strings.EqualFold(f.Source, rule.Source) && strings.EqualFold(f.Protocol, rule.Protocol) &&
			same(f.FromPort, rule.FromPort) && same(f.ToPort, rule.ToPort)
	}) {
		return false
	}
	problem(w, http.StatusConflict, "conflict", "Conflict", "This VM already has that firewall rule.")
	return true
}

// FirewallRules returns the rules of a VM.
func (s *Server) FirewallRules(vmID string) []FirewallRule {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.rules[vmID])
}

// AddSystemFirewallRule adds a platform-managed rule and returns its id.
func (s *Server) AddSystemFirewallRule(vmID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	rule := FirewallRule{
		ID: s.newPartID("rule"), Source: "any", Protocol: "icmp",
		Action: "accept", Direction: "in", Status: "active", IsSystem: true,
	}
	s.rules[vmID] = append(s.rules[vmID], rule)
	return rule.ID
}

// RemoveFirewallRule deletes a rule out of band.
func (s *Server) RemoveFirewallRule(vmID, ruleID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rules[vmID] = slices.DeleteFunc(s.rules[vmID], func(f FirewallRule) bool { return f.ID == ruleID })
}

// ChangeFirewallRule edits a rule out of band.
func (s *Server) ChangeFirewallRule(vmID, ruleID string, change func(*FirewallRule)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.ruleIndex(vmID, ruleID); i >= 0 {
		change(&s.rules[vmID][i])
	}
}

// FailNextRuleDeleteWith404 makes the next DELETE of ruleID answer 404 although
// the rule still exists.
func (s *Server) FailNextRuleDeleteWith404(ruleID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ghostRules[ruleID] = true
}
