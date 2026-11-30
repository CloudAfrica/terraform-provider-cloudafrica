// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package fakeapi

import (
	"net/http"
	"sort"
	"strconv"
)

// writePage writes one cursor page of data, which must be sorted by id. The
// cursor is the last id of the previous page. limit is 1 to 200, default 50;
// maxSize, when positive, caps it further.
func writePage[T any](w http.ResponseWriter, r *http.Request, data []T, maxSize int, id func(T) string) {
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			problem(w, http.StatusBadRequest, "validation-failed", "Bad Request", "limit must be 1 to 200.")
			return
		}
		limit = n
	}
	if maxSize > 0 {
		limit = min(limit, maxSize)
	}
	if cursor := r.URL.Query().Get("cursor"); cursor != "" {
		data = data[sort.Search(len(data), func(i int) bool { return id(data[i]) > cursor }):]
	}
	body := map[string]any{"data": data}
	if len(data) > limit {
		body["data"] = data[:limit]
		body["nextCursor"] = id(data[limit-1])
	}
	writeJSON(w, http.StatusOK, body)
}
