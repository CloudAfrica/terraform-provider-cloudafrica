// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"errors"
	"strings"
	"testing"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

func TestSSHKeyErrorAddsTheServiceAccountHintOnlyWhenForbidden(t *testing.T) {
	const base = "https://api.cloudafrica.net/errors/"
	for name, tc := range map[string]struct {
		err  error
		hint bool
	}{
		"forbidden":     {&cloudafrica.APIError{Status: 403, Type: base + "forbidden"}, true},
		"missing scope": {&cloudafrica.APIError{Status: 403, Type: base + "insufficient-scope"}, false},
		"feature off":   {&cloudafrica.APIError{Status: 403, Type: base + "feature-not-enabled"}, false},
		"server error":  {&cloudafrica.APIError{Status: 500}, false},
		"transport":     {errors.New("connection refused"), false},
	} {
		t.Run(name, func(t *testing.T) {
			var diags diag.Diagnostics
			(&providerData{}).addSSHKeyError(&diags, tc.err)
			if len(diags) != 1 {
				t.Fatalf("diagnostics = %v, want one", diags)
			}
			if got := strings.Contains(diags[0].Detail(), "ssh_key_ids"); got != tc.hint {
				t.Errorf("hint = %v, want %v: %s", got, tc.hint, diags[0].Detail())
			}
		})
	}
}
