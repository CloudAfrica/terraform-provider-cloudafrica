// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"time"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// finalReadTimeout bounds the reads made after the create's own timeout.
const finalReadTimeout = 30 * time.Second

func (r *vmResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan vmModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, diags := plan.Timeouts.Create(ctx, vmCreateTimeout)
	resp.Diagnostics.Append(diags...)
	body := cloudafrica.PublicCreateVmRequest{
		Name:           plan.Name.ValueString(),
		OsImageId:      plan.OSImageID.ValueString(),
		DatacenterSlug: plan.Datacenter.ValueString(),
		VpcResourceId:  plan.VPCID.ValueString(),
		Vcpu:           int32(plan.VCPU.ValueInt64()),
		RamMib:         plan.RAMMiB.ValueInt64(),
		BootDiskGib:    plan.BootDiskGib.ValueInt64(),
		// Unknown, when not configured, reads as false.
		PublicIp:         plan.PublicIP.ValueBoolPointer(),
		PlacementGroupId: plan.PlacementGroupID.ValueStringPointer(),
		TermsAccepted:    plan.AcceptTerms.ValueBool(),
	}
	if plan.PublicIP.IsUnknown() {
		body.PublicIp = new(bool)
	}
	if sizes, _ := extraSizes(plan.ExtraDisks); len(sizes) > 0 {
		extra := make([]int64, len(sizes))
		for i, size := range sizes {
			extra[i] = size.ValueInt64()
		}
		body.ExtraDisksGib = &extra
	}
	if !plan.SSHKeyIDs.IsNull() {
		var keys []string
		resp.Diagnostics.Append(plan.SSHKeyIDs.ElementsAs(ctx, &keys, false)...)
		body.SshKeyIds = &keys
	}
	tags, set, diags := tagsMap(ctx, plan.Tags)
	resp.Diagnostics.Append(diags...)
	if set {
		body.Tags = &tags
	}
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// nil params: the transport stamps one Idempotency-Key and reuses it on retries.
	res, err := r.client.API.CreateVmWithResponse(ctx, nil, body)
	var op acceptedOp
	if err == nil {
		op, err = accepted(res.HTTPResponse, res.Body, res.JSON202)
	}
	const lookFirst = "The provider does not know the new VM's id, so applying again may create a second VM. " +
		"Look for it in the portal first."
	if err != nil {
		if unknownOutcome(err) {
			resp.Diagnostics.AddError("Creating VM: could not confirm the result", err.Error()+"\n\n"+lookFirst)
			return
		}
		r.client.addAPIError(&resp.Diagnostics, "Creating VM", err)
		return
	}

	// Record the id before the wait when the operation already names it, so that
	// a cancelled or timed-out wait keeps the VM in state.
	var id string
	record := func(newID string) {
		if newID == "" {
			return
		}
		id = newID
		partial := plan
		partial.ID = optionalString(&id)
		partial.fillUnknowns(vmModel{})
		resp.Diagnostics.Append(resp.State.Set(ctx, partial)...)
		setPendingCreate(ctx, resp.Private, op.id, &resp.Diagnostics)
	}
	if first, err := readOperation(ctx, r.client.Client, op.id); err == nil {
		record(targetID(first.Target))
	}

	final, err := r.client.WaitForOperation(ctx, op.location)
	// The create's timeout may be spent; what follows still has to run.
	after, cancelAfter := context.WithTimeout(context.WithoutCancel(ctx), finalReadTimeout)
	defer cancelAfter()

	var failed *cloudafrica.OperationError
	switch {
	case errors.As(err, &failed):
		if final != nil {
			record(targetID(final.Target))
		}
		// A compensated create leaves no VM; one that is still there is kept,
		// tainted, so that the next apply replaces it.
		if id != "" {
			if _, err := getVM(after, r.client.Client, id); cloudafrica.IsNotFound(err) {
				resp.State.RemoveResource(ctx)
			}
		}
		r.client.addAPIError(&resp.Diagnostics, "Creating VM", failed)
		return
	case err != nil:
		if again, readErr := readOperation(after, r.client.Client, op.id); readErr == nil {
			record(targetID(again.Target))
		}
		guidance := lookFirst
		if id != "" {
			guidance = "VM " + id + " is recorded in state as tainted. Once the operation completes, run " +
				"`terraform untaint " + vmType + ".<name>` to keep it; otherwise the next apply replaces it."
		}
		resp.Diagnostics.AddError("Creating VM: could not confirm that the operation finished",
			"Operation "+op.id+": "+err.Error()+"\n\n"+guidance)
		return
	}

	created := targetID(final.CreatedResource)
	if created == "" || deref(final.SupportNeed) == "staff" {
		record(created)
		if id == "" {
			record(targetID(final.Target))
		}
		resp.Diagnostics.AddError("Creating VM: CloudAfrica support has to finish it",
			"Operation "+op.id+" completed, but the VM needs CloudAfrica support: "+
				deref(final.ProgressMessage)+"\n\nDo not apply again until CloudAfrica support has replied.")
		return
	}
	record(created)

	vm, err := getVM(after, r.client.Client, created)
	var disks []cloudafrica.PublicVmDiskDto
	if err == nil {
		disks, err = listVMDisks(after, r.client.Client, created)
	}
	if err == nil && plan.PublicIP.ValueBool() {
		// The wait has its own budget: `after` is spent on the reads before it.
		waitCtx, cancelWait := context.WithTimeout(context.WithoutCancel(ctx), publicIPWait.window+finalReadTimeout)
		defer cancelWait()
		var waitErr error
		vm, waitErr = awaitPublicIP(waitCtx, r.client.Client, created, vm)
		warnPublicIPWait(&resp.Diagnostics, created, waitErr)
	}
	if err != nil {
		resp.Diagnostics.AddWarning("VM created, but it could not be read back",
			"The next plan reads VM "+created+" again. "+err.Error())
		return
	}
	if plan.PublicIP.ValueBool() {
		warnNoPublicIP(&resp.Diagnostics, created, vm)
	}
	observed := plan
	observed.observe(vm, disks)
	plan.ID = optionalString(&created)
	plan.fillUnknowns(observed)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(resp.Private.SetKey(ctx, createPendingKey, nil)...)
}
