// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"time"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// retryPolicy is how often, and for how long, a refused request is repeated.
type retryPolicy struct {
	interval, window time.Duration
}

// vmDeleteRetry covers the time the platform takes to see that a VM stopped.
var vmDeleteRetry = retryPolicy{interval: 5 * time.Second, window: 2 * time.Minute}

func (r *vmResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state vmModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	pending := pendingCreate(ctx, req.Private, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, diags := state.Timeouts.Delete(ctx, vmDeleteTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	id := state.ID.ValueString()
	unlock, err := r.client.vmLocks.lock(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Deleting VM", err.Error())
		return
	}
	defer unlock()

	if state.neverRead() {
		// A 404 on delete would not mean much for a VM that may still appear.
		_, err := getVM(ctx, r.client.Client, id)
		if cloudafrica.IsNotFound(err) {
			if createFailed(ctx, r.client.Client, pending) {
				return
			}
			resp.Diagnostics.AddError("Deleting VM: its create is still unresolved",
				"VM "+id+" cannot be read. "+createName(pending)+" is not known to have failed, "+
					"so the VM may still appear. Try again later, or, once CloudAfrica support confirms there is no "+
					"VM, remove it from state with `terraform state rm`.")
			return
		}
		if err != nil {
			r.client.addAPIError(&resp.Diagnostics, "Deleting VM", err)
			return
		}
	}

	final, werr := r.deleteOnce(ctx, id)
	if werr == nil || refused(werr, cloudafrica.IsNotFound) {
		warnSupport(&resp.Diagnostics, id, final)
		return
	}
	if !refused(werr, cloudafrica.IsConflict) {
		r.client.addWriteError(&resp.Diagnostics, "Deleting VM", werr)
		return
	}

	vm, err := getVM(ctx, r.client.Client, id)
	if cloudafrica.IsNotFound(err) {
		return
	}
	if err != nil {
		r.client.addAPIError(&resp.Diagnostics, "Deleting VM", err)
		return
	}
	stopped := false
	if status := deref(vm.Status); status != "stopped" && status != "unknown" {
		res, err := r.client.API.ForceStopVmWithResponse(ctx, id)
		if err != nil {
			r.client.addWriteError(&resp.Diagnostics, "Stopping VM before deleting it", &writeError{err: err})
			return
		}
		_, stopErr := r.client.await(ctx, res.HTTPResponse, res.Body, res.JSON202)
		// A conflict can mean the VM is stopping already: the delete will tell.
		if stopErr != nil && !refused(stopErr, cloudafrica.IsConflict) {
			r.client.addWriteError(&resp.Diagnostics, "Stopping VM before deleting it", stopErr)
			return
		}
		stopped = stopErr == nil
	}

	deadline := time.Now().Add(vmDeleteRetry.window)
	var gaveUp error
	for {
		final, werr = r.deleteOnce(ctx, id)
		if werr == nil || refused(werr, cloudafrica.IsNotFound) {
			warnSupport(&resp.Diagnostics, id, final)
			return
		}
		if !refused(werr, cloudafrica.IsConflict) || time.Now().After(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			gaveUp = ctx.Err()
		case <-time.After(vmDeleteRetry.interval):
			continue
		}
		break
	}
	r.client.addWriteError(&resp.Diagnostics, "Deleting VM", werr)
	outcome, note := "was not deleted", "The provider did not stop the VM."
	if stopped {
		note = "The provider stopped the VM before deleting it."
	}
	switch {
	case werr.unconfirmed():
		outcome = "may still be deleted"
	case stopped:
		note += " It is still stopped."
	}
	if gaveUp != nil {
		note += "\n\nGave up waiting to retry the delete: " + gaveUp.Error()
	}
	resp.Diagnostics.AddError("Deleting VM: VM "+id+" "+outcome, note)
}

func (r *vmResource) deleteOnce(ctx context.Context, id string) (*cloudafrica.Operation, *writeError) {
	res, err := r.client.API.DeleteVmWithResponse(ctx, id)
	if err != nil {
		return nil, &writeError{err: err}
	}
	return r.client.await(ctx, res.HTTPResponse, res.Body, res.JSON202)
}

// warnSupport passes on that a completed delete still needs attention, as one
// that did not clear the VM's billing or network records does.
func warnSupport(diags *diag.Diagnostics, id string, op *cloudafrica.Operation) {
	if op == nil {
		return
	}
	if need := deref(op.SupportNeed); need != "" && need != "none" {
		diags.AddWarning("VM "+id+" was deleted, but CloudAfrica support may be needed",
			"Operation "+deref(op.Id)+" completed with support need \""+need+"\". "+deref(op.ProgressMessage))
	}
}
