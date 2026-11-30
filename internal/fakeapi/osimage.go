// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package fakeapi

import "net/http"

type osImage struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	OS             string `json:"os,omitempty"`
	Version        string `json:"version,omitempty"`
	Description    string `json:"description,omitempty"`
	MinVCPUs       int    `json:"minVcpus,omitempty"`
	MinRAMMiB      int    `json:"minRamMib,omitempty"`
	MinDiskGib     int    `json:"minDiskGib,omitempty"`
	RequiresSSHKey bool   `json:"requiresSshKey"`
}

func (s *Server) registerOSImageRoutes() {
	s.mux.HandleFunc("GET /v1/os-images", s.listOSImages)
}

func (s *Server) listOSImages(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data := []osImage{
		{
			ID: "img-1", Name: "Ubuntu 24.04", OS: "ubuntu", Version: "24.04", Description: "Ubuntu LTS",
			MinVCPUs: 1, MinRAMMiB: 2048, MinDiskGib: 20, RequiresSSHKey: true,
		},
		{ID: "img-2", Name: "Windows Server 2025"},
	}
	writePage(w, r, data, s.maxPageSize, func(i osImage) string { return i.ID })
}
