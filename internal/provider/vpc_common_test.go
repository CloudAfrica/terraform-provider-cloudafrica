package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestSplitDNSServers(t *testing.T) {
	for name, tc := range map[string]struct {
		in   *string
		want []string
	}{
		"nil":       {nil, nil},
		"empty":     {ptr(""), nil},
		"one":       {ptr("10.0.0.2"), []string{"10.0.0.2"}},
		"trimmed":   {ptr(" 10.0.0.2 ,10.0.0.3,  "), []string{"10.0.0.2", "10.0.0.3"}},
		"only dots": {ptr(" , "), nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := splitDNSServers(tc.in)
			var want []attr.Value
			for _, w := range tc.want {
				want = append(want, types.StringValue(w))
			}
			if len(got) != len(want) {
				t.Fatalf("got %v, want %v", got, want)
			}
			for i := range got {
				if !got[i].Equal(want[i]) {
					t.Errorf("[%d] = %v, want %v", i, got[i], want[i])
				}
			}
		})
	}
}

func TestCreateOnlyModifier(t *testing.T) {
	obj := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"d": tftypes.String}}
	noResource := tfsdk.State{Raw: tftypes.NewValue(obj, nil)}
	state := func(v *string) tfsdk.State {
		d := tftypes.NewValue(tftypes.String, nil)
		if v != nil {
			d = tftypes.NewValue(tftypes.String, *v)
		}
		return tfsdk.State{Raw: tftypes.NewValue(obj, map[string]tftypes.Value{"d": d})}
	}
	str := func(v *string) types.String {
		if v == nil {
			return types.StringNull()
		}
		return types.StringValue(*v)
	}
	for name, tc := range map[string]struct {
		state    tfsdk.State
		prior    *string
		plan     types.String
		wantFail bool
	}{
		"create":         {noResource, nil, types.StringValue("a"), false},
		"unchanged":      {state(ptr("a")), ptr("a"), types.StringValue("a"), false},
		"changed":        {state(ptr("a")), ptr("a"), types.StringValue("b"), true},
		"removed":        {state(ptr("a")), ptr("a"), types.StringNull(), true},
		"set after":      {state(nil), nil, types.StringValue("a"), true},
		"still unset":    {state(nil), nil, types.StringNull(), false},
		"unknown config": {state(ptr("a")), ptr("a"), types.StringUnknown(), false},
	} {
		t.Run(name, func(t *testing.T) {
			var resp planmodifier.StringResponse
			createOnly("cloudafrica_vpc").PlanModifyString(context.Background(), planmodifier.StringRequest{
				Path: path.Root("description"), State: tc.state, StateValue: str(tc.prior), PlanValue: tc.plan,
			}, &resp)
			if got := resp.Diagnostics.HasError(); got != tc.wantFail {
				t.Errorf("error = %v, want %v: %v", got, tc.wantFail, resp.Diagnostics)
			}
		})
	}
}
