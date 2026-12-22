// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const vipType = "cloudafrica_vip"

var (
	_ resource.Resource                = &vipResource{}
	_ resource.ResourceWithConfigure   = &vipResource{}
	_ resource.ResourceWithImportState = &vipResource{}
)

func NewVIPResource() resource.Resource { return &vipResource{} }

type vipResource struct {
	client *providerData
}

type vipModel struct {
	ID             types.String `tfsdk:"id"`
	VPCID          types.String `tfsdk:"vpc_id"`
	Name           types.String `tfsdk:"name"`
	PrivateAddress types.String `tfsdk:"private_address"`
}

func (r *vipResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vip"
}

func (r *vipResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A virtual IP (VIP): a private address in a VPC that several virtual machines can answer " +
			"for. The platform picks the address.\n\n" +
			"Creating a VIP needs a token with the `write:network` scope, reading it needs `read:network`, and " +
			"deleting it needs `protected:network`, paired if it is a personal token. A VIP with a public IP cannot " +
			"be deleted.\n\nImport it with the id `<vpc_id>/<vip_id>`.",
		Attributes: map[string]schema.Attribute{
			"id": computedID("Unique identifier of the VIP."),
			// Not refAttribute: replacing a VIP gives up its address.
			"vpc_id": schema.StringAttribute{
				MarkdownDescription: "VPC the VIP is in.",
				Required:            true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(shortIDPattern("vpc"), shortIDHint("vpc")),
				},
				PlanModifiers: []planmodifier.String{createOnly(vipType)},
			},
			"name":            computedID("Display name of the VIP, if it has one."),
			"private_address": computedID("Private address of the VIP."),
		},
	}
}

func (r *vipResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = dataFromProvider(req.ProviderData, &resp.Diagnostics)
}

func (r *vipResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	const action = "Creating VIP"
	const importFirst = "Before applying again, look for the VIP in the VPC and, once it appears, import it with " +
		"the id <vpc_id>/<vip_id>. Applying again may reserve a second address."
	var plan vipModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	vpcID := plan.VPCID.ValueString()
	ctx, cancel := context.WithTimeout(ctx, vipTimeout)
	defer cancel()
	unlock, err := r.client.vpcLocks.lock(ctx, vpcID)
	if err != nil {
		resp.Diagnostics.AddError(action, err.Error())
		return
	}
	defer unlock()

	res, err := r.client.API.CreateVpcVipWithResponse(ctx, vpcID, nil)
	if err != nil {
		r.client.addUnconfirmed(&resp.Diagnostics, action, &writeError{err: err}, importFirst)
		return
	}
	final, werr := r.client.await(ctx, res.HTTPResponse, res.Body, res.JSON202)
	if werr != nil {
		r.client.addUnconfirmed(&resp.Diagnostics, action, werr, importFirst)
		return
	}
	id := targetID(final.CreatedResource)
	if id == "" {
		resp.Diagnostics.AddError(action+": the new VIP was not named",
			"Operation "+deref(final.Id)+" completed without saying which VIP it made. "+importFirst)
		return
	}

	plan.ID = types.StringValue(id)
	plan.Name, plan.PrivateAddress = types.StringNull(), types.StringNull()
	vip, err := findVIP(ctx, r.client.Client, id)
	switch {
	case err != nil:
		resp.Diagnostics.AddWarning("VIP created, but it could not be read back", err.Error())
	case vip == nil:
		resp.Diagnostics.AddWarning("VIP created, but it is not listed yet", "The next plan reads it again.")
	default:
		plan.Name, plan.PrivateAddress = optionalString(vip.Name), optionalString(vip.PrivateAddress)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *vipResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state vipModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	vip, err := findVPCVIP(ctx, r.client.Client, state.VPCID.ValueString(), state.ID.ValueString())
	if err != nil {
		r.client.addAPIError(&resp.Diagnostics, "Reading VIP", err)
		return
	}
	if vip == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	state.Name, state.PrivateAddress = optionalString(vip.Name), optionalString(vip.PrivateAddress)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update is unreachable: the only argument is create-only.
func (r *vipResource) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {}

func (r *vipResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	const action = "Deleting VIP"
	var state vipModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	vpcID, vipID := state.VPCID.ValueString(), state.ID.ValueString()
	ctx, end, err := r.client.lockVIP(ctx, vipID)
	if err != nil {
		resp.Diagnostics.AddError(action, err.Error())
		return
	}
	defer end()

	res, err := r.client.API.DeleteVpcVipWithResponse(ctx, vpcID, vipID)
	if err != nil {
		r.client.addWriteError(&resp.Diagnostics, action, &writeError{err: err})
		return
	}
	_, werr := r.client.await(ctx, res.HTTPResponse, res.Body, res.JSON202)
	if werr == nil {
		return
	}
	if !refused(werr, cloudafrica.IsNotFound) {
		r.client.addWriteError(&resp.Diagnostics, action, werr)
		return
	}
	vip, err := findVIP(ctx, r.client.Client, vipID)
	switch {
	case err != nil:
		r.client.addAPIError(&resp.Diagnostics, action, err)
	case vip != nil:
		resp.Diagnostics.AddError(action+": could not delete",
			"The platform could not delete VIP "+vipID+" right now, although it still exists. Try again.")
	}
}

func (r *vipResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importIDs(ctx, req, resp, "<vpc_id>/<vip_id>", []string{"vpc_id", "id"}, []string{"vpc", "vip"})
}
