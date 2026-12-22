// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const groupType = "cloudafrica_placement_group"

var (
	_ resource.Resource                = &placementGroupResource{}
	_ resource.ResourceWithConfigure   = &placementGroupResource{}
	_ resource.ResourceWithImportState = &placementGroupResource{}
)

func NewPlacementGroupResource() resource.Resource { return &placementGroupResource{} }

type placementGroupResource struct {
	client *providerData
}

type placementGroupModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Strategy     types.String `tfsdk:"strategy"`
	DatacenterID types.String `tfsdk:"datacenter_id"`
}

func (m *placementGroupModel) observe(g *cloudafrica.PublicPlacementGroupDto) {
	m.ID = optionalString(g.Id)
	m.Name = optionalString(g.Name)
	m.Strategy = optionalString(g.Strategy)
	m.DatacenterID = optionalString(g.DatacenterId)
}

func (r *placementGroupResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_placement_group"
}

func (r *placementGroupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	fixed := func(description string, v ...validator.String) schema.StringAttribute {
		return schema.StringAttribute{
			MarkdownDescription: description,
			Required:            true,
			Validators:          v,
			PlanModifiers:       []planmodifier.String{createOnly(groupType)},
		}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A placement group, which constrains where its virtual machines are placed. A VM joins " +
			"one with `placement_group_id`.\n\n" +
			"Creating and deleting a group needs a token with the `write:compute` scope, and reading it needs " +
			"`read:compute`. Deleting a group leaves its VMs where they are.",
		Attributes: map[string]schema.Attribute{
			"id": computedID("Unique identifier of the placement group."),
			"name": fixed("Name of the group.",
				untrimmed, stringvalidator.LengthAtLeast(1)),
			"strategy": fixed("`spread` keeps the VMs on different hosts. `gather` keeps them on one host.",
				stringvalidator.OneOf("spread", "gather")),
			"datacenter_id": fixed("Datacenter the group is in: a slug from `GET /v1/placement-groups/datacenters`.",
				untrimmed, stringvalidator.LengthAtLeast(1)),
		},
	}
}

func (r *placementGroupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = dataFromProvider(req.ProviderData, &resp.Diagnostics)
}

// getGroup returns the group, or nil when it does not exist.
func getGroup(ctx context.Context, c *cloudafrica.Client, id string) (*cloudafrica.PublicPlacementGroupDto, error) {
	res, err := c.API.GetPlacementGroupWithResponse(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := cloudafrica.CheckResponse(res.HTTPResponse, res.Body); err != nil {
		if cloudafrica.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	if res.JSON200 == nil {
		return nil, errors.New("the API returned no placement group in its response")
	}
	return res.JSON200, nil
}

func (r *placementGroupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	const action = "Creating placement group"
	var plan placementGroupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// nil params: the transport stamps one Idempotency-Key and reuses it on retries.
	res, err := r.client.API.CreatePlacementGroupWithResponse(ctx, nil, cloudafrica.PublicPlacementGroupCreateRequest{
		Name:         plan.Name.ValueString(),
		Strategy:     plan.Strategy.ValueString(),
		DatacenterId: plan.DatacenterID.ValueString(),
	})
	if err == nil {
		err = cloudafrica.CheckResponse(res.HTTPResponse, res.Body)
	}
	if err != nil {
		r.client.addUnconfirmed(&resp.Diagnostics, action, &writeError{err: err},
			"Before applying again, look for the group and, if it exists, import it.")
		return
	}
	if res.JSON201 == nil {
		resp.Diagnostics.AddError(action+": empty response", "The API created the group but returned no details "+
			"for it. Before applying again, find the group and import it.")
		return
	}
	plan.observe(res.JSON201)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *placementGroupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state placementGroupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	group, err := getGroup(ctx, r.client.Client, state.ID.ValueString())
	if err != nil {
		r.client.addAPIError(&resp.Diagnostics, "Reading placement group", err)
		return
	}
	if group == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	state.observe(group)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update is unreachable: every argument is create-only.
func (r *placementGroupResource) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {
}

func (r *placementGroupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	const action = "Deleting placement group"
	var state placementGroupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	res, err := r.client.API.DeletePlacementGroupWithResponse(ctx, id)
	if err == nil {
		err = cloudafrica.CheckResponse(res.HTTPResponse, res.Body)
	}
	if err == nil {
		return
	}
	if !cloudafrica.IsNotFound(err) {
		r.client.addWriteError(&resp.Diagnostics, action, &writeError{err: err})
		return
	}
	group, err := getGroup(ctx, r.client.Client, id)
	switch {
	case err != nil:
		r.client.addAPIError(&resp.Diagnostics, action, err)
	case group != nil:
		resp.Diagnostics.AddError(action+": could not delete",
			"The platform could not delete group "+id+" right now, although it still exists. Try again.")
	}
}

func (r *placementGroupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importIDs(ctx, req, resp, "<placement_group_id>", []string{"id"}, []string{"pg"})
}
