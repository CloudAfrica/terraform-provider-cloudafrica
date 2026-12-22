package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
)

// createOnlyString rejects, at plan time, a change to an attribute the API
// cannot modify after creation. It errors instead of forcing replacement so a
// stray edit can never silently destroy and rebuild infrastructure; the user
// opts in by tainting (-replace cannot carry the new value: Terraform plans it
// against the prior state first, where this check fires).
type createOnlyString struct {
	resourceType string
}

func createOnly(resourceType string) planmodifier.String {
	return createOnlyString{resourceType: resourceType}
}

func (m createOnlyString) Description(context.Context) string {
	return "Cannot be changed after the resource is created."
}

func (m createOnlyString) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m createOnlyString) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || req.PlanValue.IsUnknown() {
		return
	}
	if req.PlanValue.Equal(req.StateValue) {
		return
	}
	createOnlyError(&resp.Diagnostics, req.Path, m.resourceType, req.StateValue)
}

// createOnlyError refuses a change to a create-only attribute whose value in
// state is current.
func createOnlyError(diags *diag.Diagnostics, p path.Path, resourceType string, current attr.Value) {
	revert := current.String()
	if current.IsNull() {
		revert = "unset (remove it)"
	}
	diags.AddAttributeError(p, "Cannot change "+p.String()+" after creation",
		fmt.Sprintf("%s is fixed when the resource is created and the API cannot change it. "+
			"Revert the configuration to %s, or rebuild the resource with the new value: run "+
			"`terraform taint %s.<name>`, then apply again (this destroys and recreates it).",
			p, revert, resourceType))
}

// createOnlyInt64 is createOnlyString for a number.
type createOnlyInt64 struct {
	resourceType string
}

func (m createOnlyInt64) Description(context.Context) string {
	return "Cannot be changed after the resource is created."
}

func (m createOnlyInt64) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m createOnlyInt64) PlanModifyInt64(_ context.Context, req planmodifier.Int64Request,
	resp *planmodifier.Int64Response) {
	if req.State.Raw.IsNull() || req.PlanValue.IsUnknown() || req.PlanValue.Equal(req.StateValue) {
		return
	}
	createOnlyError(&resp.Diagnostics, req.Path, m.resourceType, req.StateValue)
}
