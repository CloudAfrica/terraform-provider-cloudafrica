// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The acceptance harness cannot see plan warnings, so this calls ModifyPlan.
func TestVMPlanWarnsOfARestart(t *testing.T) {
	ctx := context.Background()
	var s fwresource.SchemaResponse
	NewVMResource().Schema(ctx, fwresource.SchemaRequest{}, &s)

	for name, tc := range map[string]struct {
		status string
		vcpu   int64
		warns  bool
	}{
		"running, resized": {"running", 4, true},
		"unknown, resized": {"unknown", 4, true},
		"stopped, resized": {"stopped", 4, false},
		"running, as is":   {"running", 2, false},
	} {
		t.Run(name, func(t *testing.T) {
			model := vmModel{
				ID: types.StringValue("vm-1"), Status: types.StringValue(tc.status),
				VCPU: types.Int64Value(2), AcceptTerms: types.BoolValue(true),
				ExtraDisks: types.ListNull(extraDiskType), SSHKeyIDs: types.SetNull(types.StringType),
				Timeouts: timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{
					"create": types.StringType, "update": types.StringType, "delete": types.StringType,
				})},
			}
			state := tfsdk.State{Schema: s.Schema}
			if diags := state.Set(ctx, model); diags.HasError() {
				t.Fatal(diags)
			}
			model.VCPU = types.Int64Value(tc.vcpu)
			plan := tfsdk.Plan{Schema: s.Schema}
			if diags := plan.Set(ctx, model); diags.HasError() {
				t.Fatal(diags)
			}

			resp := &fwresource.ModifyPlanResponse{Plan: plan}
			(&vmResource{}).ModifyPlan(ctx, fwresource.ModifyPlanRequest{State: state, Plan: plan}, resp)

			if resp.Diagnostics.HasError() {
				t.Fatal(resp.Diagnostics)
			}
			if got := resp.Diagnostics.WarningsCount() > 0; got != tc.warns {
				t.Errorf("warned = %v, want %v", got, tc.warns)
			}
		})
	}
}
