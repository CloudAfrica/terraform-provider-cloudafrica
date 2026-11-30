// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"errors"
	"fmt"
)

// maxPageSize is the largest page the API serves.
const maxPageSize = 200

// allPages reads a cursor-paginated list to its end. fetch returns one page:
// its items and the cursor of the next one. Any failure returns no items, so a
// partial list is never mistaken for the whole one.
func allPages[T any](fetch func(cursor *string, limit int) (*[]T, *string, error)) ([]T, error) {
	var all []T
	var cursor *string
	seen := map[string]bool{}
	for {
		data, next, err := fetch(cursor, maxPageSize)
		if err != nil {
			return nil, err
		}
		if data == nil {
			return nil, errors.New("the API returned a list response without its items")
		}
		all = append(all, *data...)
		if next == nil || *next == "" {
			return all, nil
		}
		if seen[*next] {
			return nil, fmt.Errorf("the API repeated the list cursor %q", *next)
		}
		seen[*next] = true
		cursor = next
	}
}
