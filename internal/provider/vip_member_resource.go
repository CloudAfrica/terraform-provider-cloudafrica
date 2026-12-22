// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"slices"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const memberType = "cloudafrica_vip_member"

var (
	_ resource.Resource                = &vipMemberResource{}
	_ resource.ResourceWithConfigure   = &vipMemberResource{}
	_ resource.ResourceWithImportState = &vipMemberResource{}
)

func NewVIPMemberResource() resource.Resource { return &vipMemberResource{} }

type vipMemberResource struct {
	client *providerData
}

type vipMemberModel struct {
	ID    types.String `tfsdk:"id"`
	VMID  types.String `tfsdk:"vm_id"`
	VIPID types.String `tfsdk:"vip_id"`
}

func (r *vipMemberResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vip_member"
}

func (r *vipMemberResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Declares that a virtual machine serves a VIP, and permits the VIP's traffic to it. The " +
			"guest must configure the address itself.\n\n" +
			"Adding and removing a member needs a token with the `protected:network` scope, paired if it is a " +
			"personal token, and reading it needs `read:network`.\n\nImport it with the id `<vm_id>/<vip_id>`.",
		Attributes: map[string]schema.Attribute{
			"id":     computedID("The id `<vm_id>/<vip_id>`."),
			"vm_id":  refAttribute(memberType, "vm", "VM that serves the VIP."),
			"vip_id": refAttribute(memberType, "vip", "VIP the VM serves."),
		},
	}
}

func (r *vipMemberResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = dataFromProvider(req.ProviderData, &resp.Diagnostics)
}

// isMember is false when the VIP is gone or no longer lists the VM.
func isMember(ctx context.Context, c *cloudafrica.Client, vmID, vipID string) (bool, error) {
	vip, err := findVIP(ctx, c, vipID)
	if err != nil || vip == nil || vip.ServedBy == nil {
		return false, err
	}
	return slices.ContainsFunc(*vip.ServedBy, func(m cloudafrica.Member) bool { return deref(m.ResourceId) == vmID }), nil
}

// begin takes the VM's lock and then the VIP's: the platform leases both.
func (r *vipMemberResource) begin(ctx context.Context, m vipMemberModel) (context.Context, func(), error) {
	ctx, cancel := context.WithTimeout(ctx, vipTimeout)
	unlockVM, err := r.client.vmLocks.lock(ctx, m.VMID.ValueString())
	if err != nil {
		cancel()
		return ctx, nil, err
	}
	unlockVIP, err := r.client.vipLocks.lock(ctx, m.VIPID.ValueString())
	if err != nil {
		unlockVM()
		cancel()
		return ctx, nil, err
	}
	return ctx, func() { unlockVIP(); unlockVM(); cancel() }, nil
}

func (r *vipMemberResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	const action = "Adding VM to VIP"
	var plan vipMemberModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, end, err := r.begin(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError(action, err.Error())
		return
	}
	defer end()

	vmID, vipID := plan.VMID.ValueString(), plan.VIPID.ValueString()
	res, err := r.client.API.AddVmToVipWithResponse(ctx, vmID, vipID)
	var werr *writeError
	if err != nil {
		werr = &writeError{err: err}
	} else {
		_, werr = r.client.await(ctx, res.HTTPResponse, res.Body, res.JSON202)
	}
	if werr != nil {
		r.client.addUnconfirmed(&resp.Diagnostics, action, werr, "Before applying again, check whether the VM "+
			"serves the VIP and, if it does, import it with the id <vm_id>/<vip_id>.")
		return
	}
	plan.ID = types.StringValue(vmID + "/" + vipID)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *vipMemberResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state vipMemberModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	member, err := isMember(ctx, r.client.Client, state.VMID.ValueString(), state.VIPID.ValueString())
	if err != nil {
		r.client.addAPIError(&resp.Diagnostics, "Reading VIP member", err)
		return
	}
	if !member {
		resp.State.RemoveResource(ctx)
		return
	}
	state.ID = types.StringValue(state.VMID.ValueString() + "/" + state.VIPID.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update is unreachable: every argument is create-only.
func (r *vipMemberResource) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {
}

func (r *vipMemberResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	const action = "Removing VM from VIP"
	var state vipMemberModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, end, err := r.begin(ctx, state)
	if err != nil {
		resp.Diagnostics.AddError(action, err.Error())
		return
	}
	defer end()

	vmID, vipID := state.VMID.ValueString(), state.VIPID.ValueString()
	res, err := r.client.API.RemoveVmFromVipWithResponse(ctx, vmID, vipID)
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
	member, err := isMember(ctx, r.client.Client, vmID, vipID)
	switch {
	case err != nil:
		r.client.addAPIError(&resp.Diagnostics, action, err)
	case member:
		resp.Diagnostics.AddError(action+": could not remove",
			"The platform could not remove VM "+vmID+" right now, although it still serves the VIP. Try again.")
	}
}

func (r *vipMemberResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importIDs(ctx, req, resp, "<vm_id>/<vip_id>", []string{"vm_id", "vip_id"}, []string{"vm", "vip"})
}
