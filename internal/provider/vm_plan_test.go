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

// planModel is a VM as state holds it, for calling ModifyPlan directly.
func planModel(status string) vmModel {
	return vmModel{
		ID: types.StringValue("vm-1"), Status: types.StringValue(status),
		VCPU: types.Int64Value(2), AcceptTerms: types.BoolValue(true),
		ExtraDisks: types.ListNull(extraDiskType), SSHKeyIDs: types.SetNull(types.StringType),
		Tags: types.MapNull(types.StringType),
		Timeouts: timeouts.Value{Object: types.ObjectNull(map[string]attr.Type{
			"create": types.StringType, "update": types.StringType, "delete": types.StringType,
		})},
	}
}

func modifyPlan(t *testing.T, current, planned vmModel) *fwresource.ModifyPlanResponse {
	t.Helper()
	ctx := context.Background()
	var s fwresource.SchemaResponse
	NewVMResource().Schema(ctx, fwresource.SchemaRequest{}, &s)
	state := tfsdk.State{Schema: s.Schema}
	if diags := state.Set(ctx, current); diags.HasError() {
		t.Fatal(diags)
	}
	plan := tfsdk.Plan{Schema: s.Schema}
	if diags := plan.Set(ctx, planned); diags.HasError() {
		t.Fatal(diags)
	}
	resp := &fwresource.ModifyPlanResponse{Plan: plan}
	(&vmResource{}).ModifyPlan(ctx, fwresource.ModifyPlanRequest{State: state, Plan: plan}, resp)
	return resp
}

// The acceptance harness cannot see plan warnings, so this calls ModifyPlan.
func TestVMPlanWarnsOfARestart(t *testing.T) {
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
			planned := planModel(tc.status)
			planned.VCPU = types.Int64Value(tc.vcpu)
			resp := modifyPlan(t, planModel(tc.status), planned)

			if resp.Diagnostics.HasError() {
				t.Fatal(resp.Diagnostics)
			}
			if got := resp.Diagnostics.WarningsCount() > 0; got != tc.warns {
				t.Errorf("warned = %v, want %v", got, tc.warns)
			}
		})
	}
}

func TestVMPlanChecksSSHKeysOnceTheyAreKnown(t *testing.T) {
	keys := func(ids ...attr.Value) types.Set { return types.SetValueMust(types.StringType, ids) }
	for name, tc := range map[string]struct {
		planned types.Set
		refused bool
	}{
		"same key":       {keys(types.StringValue("key-1")), false},
		"unknown id":     {keys(types.StringUnknown()), false},
		"one id unknown": {keys(types.StringValue("key-1"), types.StringUnknown()), false},
		"unknown set":    {types.SetUnknown(types.StringType), false},
		"another key":    {keys(types.StringValue("key-2")), true},
	} {
		t.Run(name, func(t *testing.T) {
			current := planModel("stopped")
			current.SSHKeyIDs = keys(types.StringValue("key-1"))
			planned := current
			planned.SSHKeyIDs = tc.planned
			resp := modifyPlan(t, current, planned)

			if got := resp.Diagnostics.HasError(); got != tc.refused {
				t.Errorf("refused = %v, want %v: %v", got, tc.refused, resp.Diagnostics)
			}
		})
	}
}
