// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const vipPublicIPType = "cloudafrica_vip_public_ip"

var (
	_ resource.Resource                = &vipPublicIPResource{}
	_ resource.ResourceWithConfigure   = &vipPublicIPResource{}
	_ resource.ResourceWithImportState = &vipPublicIPResource{}
)

func NewVIPPublicIPResource() resource.Resource { return &vipPublicIPResource{} }

type vipPublicIPResource struct {
	client *providerData
}

type vipPublicIPModel struct {
	ID            types.String `tfsdk:"id"`
	VPCID         types.String `tfsdk:"vpc_id"`
	VIPID         types.String `tfsdk:"vip_id"`
	PublicAddress types.String `tfsdk:"public_address"`
}

func (r *vipPublicIPResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vip_public_ip"
}

func (r *vipPublicIPResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The public IP of a VIP. The platform picks the address.\n\n" +
			"Attaching and detaching need a token with the `protected:network` scope, paired if it is a personal " +
			"token, and reading it needs `read:network`. The IP cannot be detached while the VIP has firewall rules: " +
			"give each rule `depends_on` and `replace_triggered_by` on this resource.\n\n" +
			"Import it with the id `<vpc_id>/<vip_id>`.",
		Attributes: map[string]schema.Attribute{
			"id":             computedID("The id `<vpc_id>/<vip_id>`."),
			"vpc_id":         refAttribute(vipPublicIPType, "vpc", "VPC the VIP is in."),
			"vip_id":         refAttribute(vipPublicIPType, "vip", "VIP the public IP is attached to."),
			"public_address": computedID("The public address."),
		},
	}
}

func (r *vipPublicIPResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = dataFromProvider(req.ProviderData, &resp.Diagnostics)
}

func (r *vipPublicIPResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	const action = "Attaching public IP to VIP"
	var plan vipPublicIPModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	vpcID, vipID := plan.VPCID.ValueString(), plan.VIPID.ValueString()
	ctx, end, err := r.client.lockVIP(ctx, vipID)
	if err != nil {
		resp.Diagnostics.AddError(action, err.Error())
		return
	}
	defer end()

	// nil params: the transport stamps one Idempotency-Key and reuses it on retries.
	res, err := r.client.API.AttachVpcVipPublicIpWithResponse(ctx, vpcID, vipID, nil)
	if err == nil {
		err = cloudafrica.CheckResponse(res.HTTPResponse, res.Body)
	}
	if err != nil {
		r.client.addUnconfirmed(&resp.Diagnostics, action, &writeError{err: err},
			"Before applying again, check the VIP and, if it has a public IP, import it with the id <vpc_id>/<vip_id>.")
		return
	}
	if res.JSON200 == nil || deref(res.JSON200.PublicAddress) == "" {
		resp.Diagnostics.AddError(action+": empty response", "The API answered without the public address. "+
			"Before applying again, check the VIP and import it with the id <vpc_id>/<vip_id>.")
		return
	}
	plan.ID = types.StringValue(vpcID + "/" + vipID)
	plan.PublicAddress = optionalString(res.JSON200.PublicAddress)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *vipPublicIPResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state vipPublicIPModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	vip, err := findVPCVIP(ctx, r.client.Client, state.VPCID.ValueString(), state.VIPID.ValueString())
	if err != nil {
		r.client.addAPIError(&resp.Diagnostics, "Reading VIP public IP", err)
		return
	}
	if vip == nil || deref(vip.PublicAddress) == "" {
		resp.State.RemoveResource(ctx)
		return
	}
	state.ID = types.StringValue(state.VPCID.ValueString() + "/" + state.VIPID.ValueString())
	state.PublicAddress = optionalString(vip.PublicAddress)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update is unreachable: every argument is create-only.
func (r *vipPublicIPResource) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {
}

func (r *vipPublicIPResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	const action = "Detaching public IP from VIP"
	var state vipPublicIPModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	vpcID, vipID := state.VPCID.ValueString(), state.VIPID.ValueString()
	ctx, end, err := r.client.lockVIP(ctx, vipID)
	if err != nil {
		resp.Diagnostics.AddError(action, err.Error())
		return
	}
	defer end()

	res, err := r.client.API.DetachVpcVipPublicIpWithResponse(ctx, vpcID, vipID)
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
	vip, err := findVIP(ctx, r.client.Client, vipID)
	switch {
	case err != nil:
		r.client.addAPIError(&resp.Diagnostics, action, err)
	case vip != nil && deref(vip.PublicAddress) != "":
		resp.Diagnostics.AddError(action+": could not detach",
			"The platform could not detach the public IP right now, although the VIP still has it. Try again.")
	}
}

func (r *vipPublicIPResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importIDs(ctx, req, resp, "<vpc_id>/<vip_id>", []string{"vpc_id", "vip_id"}, []string{"vpc", "vip"})
}
