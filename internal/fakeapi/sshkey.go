// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package fakeapi

import (
	"fmt"
	"net/http"
	"sort"
)

type sshKey struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	PublicKey   string `json:"publicKey"`
	Fingerprint string `json:"fingerprint"`
}

type sshKeyStore struct {
	keys    []sshKey
	next    int
	refused bool
}

func (s *Server) registerSSHKeyRoutes() {
	s.mux.HandleFunc("GET /v1/ssh-keys", s.listSSHKeys)
}

func (s *Server) listSSHKeys(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sshKeys.refused {
		problem(w, http.StatusForbidden, "insufficient-scope", "Insufficient scope",
			"This token is missing the required scope: read:ssh-keys")
		return
	}
	data := append([]sshKey{}, s.sshKeys.keys...)
	sort.Slice(data, func(i, j int) bool { return data[i].ID < data[j].ID })
	writePage(w, r, data, s.maxPageSize, func(k sshKey) string { return k.ID })
}

// AddSSHKey registers a key for the caller and returns its id.
func (s *Server) AddSSHKey(name, publicKey, fingerprint string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sshKeys.next++
	k := sshKey{
		ID:          fmt.Sprintf("key-%d", s.sshKeys.next),
		Name:        name,
		PublicKey:   publicKey,
		Fingerprint: fingerprint,
	}
	s.sshKeys.keys = append(s.sshKeys.keys, k)
	return k.ID
}

// RefuseSSHKeys makes the SSH key list answer as it does for a service-account
// token, which cannot be given the route's scope.
func (s *Server) RefuseSSHKeys() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sshKeys.refused = true
}
