// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import "fmt"

// maxPageSize is the largest page the API serves.
const maxPageSize = 200

// allPages reads a cursor-paginated list to its end. fetch returns one page:
// its items and the cursor of the next one. Any failure returns no items, so a
// partial list is never mistaken for the whole one.
func allPages[T any](fetch func(cursor *string, limit int) (*[]T, *string, error)) ([]T, error) {
	var all []T
	var cursor *string
	for {
		data, next, err := fetch(cursor, maxPageSize)
		if err != nil {
			return nil, err
		}
		if data != nil {
			all = append(all, *data...)
		}
		if next == nil || *next == "" {
			return all, nil
		}
		if cursor != nil && *next == *cursor {
			return nil, fmt.Errorf("the API repeated the list cursor %q", *next)
		}
		cursor = next
	}
}
