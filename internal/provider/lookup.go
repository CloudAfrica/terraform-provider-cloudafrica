// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
)

// oneByName returns the only item named exactly name. With none or several it
// adds a diagnostic on the name attribute and returns nil. kind is how the
// diagnostic names an item, e.g. "VPC".
func oneByName[T any](diags *diag.Diagnostics, kind, name string, items []T, nameOf func(T) *string) *T {
	var matches []T
	for _, item := range items {
		if n := nameOf(item); n != nil && *n == name {
			matches = append(matches, item)
		}
	}
	switch len(matches) {
	case 0:
		diags.AddAttributeError(path.Root("name"), fmt.Sprintf("No %s named %q", kind, name),
			fmt.Sprintf("No %s visible to this token has exactly this name.", kind))
	case 1:
		return &matches[0]
	default:
		diags.AddAttributeError(path.Root("name"), fmt.Sprintf("More than one %s named %q", kind, name),
			fmt.Sprintf("%d have this name. Use `id` instead.", len(matches)))
	}
	return nil
}
