// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// vmUpdate carries out the changes between two VM values, one write at a time.
type vmUpdate struct {
	client *providerData
	id     string
	plan   vmModel
	// cur is the VM as far as the writes so far have changed it. It is saved
	// after each one, so a failure keeps what was done.
	cur  vmModel
	resp *resource.UpdateResponse
}

func (r *vmResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	u := &vmUpdate{client: r.client, resp: resp}
	resp.Diagnostics.Append(req.Plan.Get(ctx, &u.plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &u.cur)...)
	if resp.Diagnostics.HasError() {
		return
	}
	u.id = u.cur.ID.ValueString()
	// These have no write: after an import they are first filled in here.
	u.cur.OSImageID, u.cur.Datacenter, u.cur.VPCID = u.plan.OSImageID, u.plan.Datacenter, u.plan.VPCID
	u.cur.SSHKeyIDs, u.cur.AcceptTerms, u.cur.Timeouts = u.plan.SSHKeyIDs, u.plan.AcceptTerms, u.plan.Timeouts
	u.save(ctx)

	timeout, diags := u.plan.Timeouts.Update(ctx, vmUpdateTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	unlock, err := r.client.vmLocks.lock(ctx, u.id)
	if err != nil {
		resp.Diagnostics.AddError("Updating VM", err.Error())
		return
	}
	defer unlock()

	for _, step := range []func(context.Context) bool{
		u.rename, u.setTags, u.move, u.changePublicIP, u.resize, u.addDisks, u.restart,
	} {
		if !step(ctx) || resp.Diagnostics.HasError() {
			return
		}
	}

	vm, err := getVM(ctx, r.client.Client, u.id)
	var disks []cloudafrica.PublicVmDiskDto
	if err == nil {
		disks, err = listVMDisks(ctx, r.client.Client, u.id)
	}
	if err == nil && u.plan.PublicIP.ValueBool() {
		var waitErr error
		vm, waitErr = awaitPublicIP(ctx, r.client.Client, u.id, vm)
		warnPublicIPWait(&resp.Diagnostics, u.id, waitErr)
	}
	if err == nil && !u.plan.PublicIP.IsNull() && !u.plan.PublicIP.IsUnknown() && !u.plan.PublicIP.ValueBool() {
		var waitErr error
		vm, waitErr = awaitNoPublicIP(ctx, r.client.Client, u.id, vm)
		warnPublicIPWait(&resp.Diagnostics, u.id, waitErr)
	}
	observed := u.cur
	if err != nil {
		resp.Diagnostics.AddWarning("VM changed, but it could not be read back",
			"The next plan reads VM "+u.id+" again. "+err.Error())
		observed = vmModel{}
	} else {
		observed.observe(vm, disks)
		switch {
		case u.plan.PublicIP.ValueBool():
			warnNoPublicIP(&resp.Diagnostics, u.id, vm)
		case !u.plan.PublicIP.IsNull() && !u.plan.PublicIP.IsUnknown():
			warnPublicIPNotReleased(&resp.Diagnostics, u.id, vm)
			observed.PublicIPAddress = types.StringNull()
		}
	}
	u.plan.fillUnknowns(observed)
	resp.Diagnostics.Append(resp.State.Set(ctx, u.plan)...)
}

// save records cur, with nothing left unknown.
func (u *vmUpdate) save(ctx context.Context) {
	u.resp.Diagnostics.Append(u.resp.State.Set(ctx, u.cur)...)
}

func (u *vmUpdate) fail(action string, err error) bool {
	u.client.addAPIError(&u.resp.Diagnostics, action, err)
	return false
}

func (u *vmUpdate) failWrite(action string, err *writeError) bool {
	u.client.addWriteError(&u.resp.Diagnostics, action, err)
	return false
}

func (u *vmUpdate) rename(ctx context.Context) bool {
	if u.plan.Name.Equal(u.cur.Name) {
		return true
	}
	const action = "Renaming VM"
	res, err := u.client.API.RenameVmWithResponse(ctx, u.id,
		cloudafrica.PublicRenameRequest{Name: u.plan.Name.ValueString()})
	if err != nil {
		return u.failWrite(action, &writeError{err: err})
	}
	if _, werr := u.client.await(ctx, res.HTTPResponse, res.Body, res.JSON202); werr != nil {
		return u.failWrite(action, werr)
	}
	u.cur.Name = u.plan.Name
	u.save(ctx)
	return true
}

// setTags replaces the tags of the VM with the planned ones.
func (u *vmUpdate) setTags(ctx context.Context) bool {
	const action = "Setting the tags of the VM"
	tags, set, diags := tagsMap(ctx, u.plan.Tags)
	u.resp.Diagnostics.Append(diags...)
	if !set || u.plan.Tags.Equal(u.cur.Tags) {
		return !u.resp.Diagnostics.HasError()
	}
	res, err := u.client.API.SetVmTagsWithResponse(ctx, u.id, cloudafrica.PublicVmTagsRequest{Tags: tags})
	if err == nil {
		err = cloudafrica.CheckResponse(res.HTTPResponse, res.Body)
	}
	if err != nil {
		return u.failWrite(action, &writeError{err: err})
	}
	u.cur.Tags = u.plan.Tags
	u.save(ctx)
	return true
}

// move takes the VM out of its placement group and into the planned one.
func (u *vmUpdate) move(ctx context.Context) bool {
	if u.plan.PlacementGroupID.Equal(u.cur.PlacementGroupID) {
		return true
	}
	if old := u.cur.PlacementGroupID.ValueString(); !u.cur.PlacementGroupID.IsNull() {
		const action = "Removing VM from its placement group"
		res, err := u.client.API.RemovePlacementGroupMemberWithResponse(ctx, old, u.id)
		if err == nil {
			err = cloudafrica.CheckResponse(res.HTTPResponse, res.Body)
		}
		if cloudafrica.IsNotFound(err) {
			// Fine if the VM has left the group already.
			vm, readErr := getVM(ctx, u.client.Client, u.id)
			if readErr != nil {
				return u.fail(action+": checking whether the VM already left the group", readErr)
			}
			if deref(vm.PlacementGroupId) != old {
				err = nil
			}
		}
		if err != nil {
			return u.failWrite(action, &writeError{err: err})
		}
		u.cur.PlacementGroupID = types.StringNull()
		u.save(ctx)
	}
	if !u.plan.PlacementGroupID.IsNull() {
		res, err := u.client.API.AddPlacementGroupMemberWithResponse(ctx, u.plan.PlacementGroupID.ValueString(), u.id)
		if err == nil {
			err = cloudafrica.CheckResponse(res.HTTPResponse, res.Body)
		}
		if err != nil {
			return u.failWrite("Adding VM to the placement group", &writeError{err: err})
		}
		u.cur.PlacementGroupID = u.plan.PlacementGroupID
		u.save(ctx)
	}
	return true
}

func (u *vmUpdate) changePublicIP(ctx context.Context) bool {
	if u.plan.PublicIP.IsUnknown() || u.plan.PublicIP.Equal(u.cur.PublicIP) {
		return true
	}
	if u.plan.PublicIP.ValueBool() {
		const action = "Attaching a public IP"
		res, err := u.client.API.AttachVmPublicIpWithResponse(ctx, u.id, nil)
		if err != nil {
			return u.failWrite(action, &writeError{err: err})
		}
		if _, werr := u.client.await(ctx, res.HTTPResponse, res.Body, res.JSON202); werr != nil {
			return u.failWrite(action, werr)
		}
		u.cur.PublicIP = u.plan.PublicIP
		u.save(ctx)
		return true
	}

	const action = "Releasing the public IP"
	ips, err := listVMPublicIPs(ctx, u.client.Client, u.id)
	if err != nil {
		return u.fail(action, err)
	}
	if len(ips) > 1 {
		u.resp.Diagnostics.AddError(action+": more than one address",
			fmt.Sprintf("VM %s has %d public IP addresses, and public_ip = false releases a single one. "+
				"Release the others in the portal first.", u.id, len(ips)))
		return false
	}
	if len(ips) == 1 {
		address := deref(ips[0].Id)
		res, err := u.client.API.DetachVmPublicIpWithResponse(ctx, u.id, address)
		if err != nil {
			return u.failWrite(action, &writeError{err: err})
		}
		_, werr := u.client.await(ctx, res.HTTPResponse, res.Body, res.JSON202)
		if refused(werr, cloudafrica.IsNotFound) {
			// A 404 on a delete does not prove the address is gone.
			ips, err = listVMPublicIPs(ctx, u.client.Client, u.id)
			if err != nil {
				return u.fail(action, err)
			}
			if !slices.ContainsFunc(ips, func(ip cloudafrica.PublicVmPublicIpDto) bool {
				return deref(ip.Id) == address
			}) {
				werr = nil
			}
		}
		if werr != nil {
			return u.failWrite(action, werr)
		}
	}
	u.cur.PublicIP, u.cur.PublicIPAddress = u.plan.PublicIP, types.StringNull()
	u.save(ctx)
	return true
}

// resize changes the vCPUs, the memory and the sizes of existing disks.
func (u *vmUpdate) resize(ctx context.Context) bool {
	const action = "Resizing VM"
	var body cloudafrica.PublicResizeRequest
	int32Of := func(v types.Int64) *int32 {
		n := int32(min(v.ValueInt64(), math.MaxInt32))
		return &n
	}
	if !u.plan.VCPU.Equal(u.cur.VCPU) {
		body.Cpus = int32Of(u.plan.VCPU)
	}
	if !u.plan.RAMMiB.Equal(u.cur.RAMMiB) {
		body.RamMib = int32Of(u.plan.RAMMiB)
	}
	planned, _ := extraSizes(u.plan.ExtraDisks)
	current, _ := extraSizes(u.cur.ExtraDisks)
	var grown []int
	for i := range min(len(planned), len(current)) {
		if !planned[i].Equal(current[i]) {
			grown = append(grown, i)
		}
	}
	bootGrows := !u.plan.BootDiskGib.Equal(u.cur.BootDiskGib)
	if bootGrows || len(grown) > 0 {
		disks, err := listVMDisks(ctx, u.client.Client, u.id)
		if err != nil {
			return u.fail(action, err)
		}
		boot, extra := orderedDisks(disks)
		var changes []cloudafrica.Disk
		if bootGrows {
			if boot == nil {
				return u.fail(action, errors.New("the API lists no boot disk for this VM"))
			}
			changes = append(changes, cloudafrica.Disk{Id: boot.Id, SizeGib: int32Of(u.plan.BootDiskGib)})
		}
		for _, i := range grown {
			if i >= len(extra) {
				return u.fail(action, fmt.Errorf("the API no longer lists extra disk %d of this VM", i))
			}
			changes = append(changes, cloudafrica.Disk{Id: extra[i].Id, SizeGib: int32Of(planned[i])})
		}
		body.Disks = &changes
	}
	shape := body.Cpus != nil || body.RamMib != nil
	if !shape && body.Disks == nil {
		return true
	}

	res, err := u.client.API.ResizeVmWithResponse(ctx, u.id, nil, body)
	var werr *writeError
	if err != nil {
		werr = &writeError{err: err}
	} else {
		_, werr = u.client.await(ctx, res.HTTPResponse, res.Body, res.JSON202)
	}
	if werr != nil {
		// A resize that may still happen keeps the old sizes in state, so that
		// the next apply sends it again, and is marked for a restart.
		if shape && werr.unconfirmed() {
			setRestartPending(ctx, u.resp.Private, true, &u.resp.Diagnostics)
		}
		return u.failWrite(action, werr)
	}
	if shape {
		setRestartPending(ctx, u.resp.Private, true, &u.resp.Diagnostics)
	}
	u.cur.VCPU, u.cur.RAMMiB, u.cur.BootDiskGib = u.plan.VCPU, u.plan.RAMMiB, u.plan.BootDiskGib
	for _, i := range grown {
		current[i] = planned[i]
	}
	if len(grown) > 0 {
		u.cur.ExtraDisks = extraList(current)
	}
	u.save(ctx)
	return true
}

// addDisks adds the disks appended to extra_disks.
func (u *vmUpdate) addDisks(ctx context.Context) bool {
	const action = "Adding a disk"
	planned, _ := extraSizes(u.plan.ExtraDisks)
	current, _ := extraSizes(u.cur.ExtraDisks)
	for i := len(current); i < len(planned); i++ {
		size := int32(min(planned[i].ValueInt64(), math.MaxInt32))
		res, err := u.client.API.AddVmDiskWithResponse(ctx, u.id, nil,
			cloudafrica.PublicAddDiskRequest{SizeGib: &size})
		if err != nil {
			return u.failWrite(action, &writeError{err: err})
		}
		if _, werr := u.client.await(ctx, res.HTTPResponse, res.Body, res.JSON202); werr != nil {
			return u.failWrite(action, werr)
		}
		current = append(current, planned[i])
		u.cur.ExtraDisks = extraList(current)
		u.save(ctx)
	}
	return true
}

// restart applies a pending size change to a running VM. A stopped one takes
// it up when it is next started. In any other state the change stays pending.
func (u *vmUpdate) restart(ctx context.Context) bool {
	const action = "Restarting VM to apply its new size"
	if !restartPending(ctx, u.resp.Private, &u.resp.Diagnostics) {
		return true
	}
	vm, err := getVM(ctx, u.client.Client, u.id)
	if err != nil {
		return u.fail(action, err)
	}
	switch status := cmp.Or(deref(vm.Status), "unknown"); status {
	case "running":
		res, err := u.client.API.ApplyVmPendingRestartWithResponse(ctx, u.id, nil)
		if err != nil {
			return u.failWrite(action, &writeError{err: err})
		}
		if _, werr := u.client.await(ctx, res.HTTPResponse, res.Body, res.JSON202); werr != nil {
			return u.failWrite(action, werr)
		}
	case "stopped":
	default:
		u.resp.Diagnostics.AddError(action+": the VM is neither running nor stopped",
			fmt.Sprintf("VM %s reads %q, so it was not restarted and its new size may not be in effect. "+
				"Apply again once it reads running or stopped.", u.id, status))
		return false
	}
	setRestartPending(ctx, u.resp.Private, false, &u.resp.Diagnostics)
	return true
}
