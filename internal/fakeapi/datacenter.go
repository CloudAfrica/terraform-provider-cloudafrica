// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package fakeapi

import "net/http"

func (s *Server) registerDatacenterRoutes() {
	s.mux.HandleFunc("GET /v1/placement-groups/datacenters", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"data": []map[string]string{
			{"slug": "jb1", "label": "Johannesburg 1"},
			{"slug": "ct1", "label": "Cape Town 1"},
		}})
	})
}
