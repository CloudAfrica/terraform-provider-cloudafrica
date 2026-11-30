// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestUnknownOutcomeAndRefused(t *testing.T) {
	answer := func(status int, slug string) error {
		return &cloudafrica.APIError{Status: status, Type: "https://docs.cloudafrica.com/errors/" + slug}
	}
	for name, tc := range map[string]struct {
		err              error
		unknown, refused bool
	}{
		"no answer":    {errors.New("connection reset"), true, false},
		"server error": {answer(http.StatusBadGateway, "error"), true, false},
		"still being processed": {
			answer(http.StatusConflict, "idempotency-in-progress"), true, false,
		},
		"conflict": {answer(http.StatusConflict, "conflict"), false, true},
		"invalid":  {answer(http.StatusUnprocessableEntity, "validation-failed"), false, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := unknownOutcome(tc.err); got != tc.unknown {
				t.Errorf("unknownOutcome = %v, want %v", got, tc.unknown)
			}
			if got := refused(&writeError{err: tc.err}, cloudafrica.IsConflict); got != tc.refused {
				t.Errorf("refused as a conflict = %v, want %v", got, tc.refused)
			}
		})
	}
}

func TestCompletedDeleteThatNeedsSupportWarns(t *testing.T) {
	for need, warns := range map[string]bool{"": false, "none": false, "fault": true, "staff": true} {
		var diags diag.Diagnostics
		warnSupport(&diags, "vm-1", &cloudafrica.Operation{SupportNeed: &need})
		if got := diags.WarningsCount() == 1; got != warns || diags.HasError() {
			t.Errorf("support need %q: %v", need, diags)
		}
	}
}

// The acceptance harness cannot see apply warnings, so this calls Delete.
func TestVMDeleteWarnsOfSupportNeed(t *testing.T) {
	for name, conflicts := range map[string]int{"first delete": 0, "after a force stop": 1} {
		t.Run(name, func(t *testing.T) {
			left := conflicts
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == http.MethodDelete && left > 0:
					left--
					w.WriteHeader(http.StatusConflict)
					_, _ = fmt.Fprint(w, `{}`)
				case r.Method == http.MethodDelete, r.Method == http.MethodPost:
					w.Header().Set("Location", "/v1/operations/op-1")
					w.WriteHeader(http.StatusAccepted)
					_, _ = fmt.Fprint(w, `{"operationId":"op-1"}`)
				case r.URL.Path == "/v1/operations/op-1":
					_, _ = fmt.Fprint(w, `{"id":"op-1","state":"complete","supportNeed":"fault"}`)
				default:
					_, _ = fmt.Fprint(w, `{"id":"vm-1","status":"running"}`)
				}
			}))
			t.Cleanup(srv.Close)
			c, err := cloudafrica.New(srv.URL, cloudafrica.StaticToken("cak_x"))
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			var s fwresource.SchemaResponse
			NewVMResource().Schema(ctx, fwresource.SchemaRequest{}, &s)
			state := tfsdk.State{Schema: s.Schema}
			model := planModel("running")
			model.CreatedAt = types.StringValue("2026-01-01T00:00:00Z")
			if diags := state.Set(ctx, model); diags.HasError() {
				t.Fatal(diags)
			}
			resp := &fwresource.DeleteResponse{State: state}

			(&vmResource{client: &providerData{Client: c}}).Delete(ctx, fwresource.DeleteRequest{State: state}, resp)

			if resp.Diagnostics.HasError() || resp.Diagnostics.WarningsCount() != 1 || left != 0 {
				t.Errorf("conflicts left %d, diagnostics %v", left, resp.Diagnostics)
			}
		})
	}
}
