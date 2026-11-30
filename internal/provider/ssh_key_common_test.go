// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"strings"
	"testing"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

func TestSSHKeyErrorAddsTheServiceAccountHintOnlyToARefusal(t *testing.T) {
	const base = "https://api.cloudafrica.net/errors/"
	for name, tc := range map[string]struct {
		err  error
		hint bool
	}{
		"forbidden": {&cloudafrica.APIError{
			Status: 403, Type: base + "forbidden", Detail: "api detail", RequestID: "req-1",
		}, true},
		"missing scope": {&cloudafrica.APIError{
			Status: 403, Type: base + "insufficient-scope", Detail: "api detail", RequestID: "req-1",
		}, true},
		"feature off":  {&cloudafrica.APIError{Status: 403, Type: base + "feature-not-enabled"}, false},
		"server error": {&cloudafrica.APIError{Status: 500}, false},
		"transport":    {errors.New("connection refused"), false},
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
			// The hint adds to what the API said and does not replace it.
			var ae *cloudafrica.APIError
			if errors.As(tc.err, &ae) && ae.Detail != "" {
				for _, want := range []string{ae.Detail, ae.RequestID} {
					if !strings.Contains(diags[0].Detail(), want) {
						t.Errorf("detail lacks %q: %s", want, diags[0].Detail())
					}
				}
			}
		})
	}
}

func TestListSSHKeysRefusesAResponseWithoutAList(t *testing.T) {
	for name, tc := range map[string]struct{ contentType, body string }{
		"not JSON": {"text/html", "<html></html>"},
		"no data":  {"application/json", `{}`},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := listSSHKeys(context.Background(), clientAnswering(t, 200, tc.contentType, tc.body))
			if err == nil || got != nil {
				t.Errorf("got %v, err %v; want an error and no list", got, err)
			}
		})
	}
}

func TestListSSHKeysReturnsATransportError(t *testing.T) {
	c := clientAnswering(t, 200, "application/json", `{"data":[]}`)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err := listSSHKeys(ctx, c)
	if !errors.Is(err, context.Canceled) || got != nil {
		t.Errorf("got %v, err %v; want the cancelled request's error and no list", got, err)
	}
}
