// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type vmModel struct {
	ID               types.String   `tfsdk:"id"`
	Name             types.String   `tfsdk:"name"`
	VCPU             types.Int64    `tfsdk:"vcpu"`
	RAMMiB           types.Int64    `tfsdk:"ram_mib"`
	BootDiskGib      types.Int64    `tfsdk:"boot_disk_gib"`
	ExtraDisks       types.List     `tfsdk:"extra_disks"`
	SSHKeyIDs        types.Set      `tfsdk:"ssh_key_ids"`
	PublicIP         types.Bool     `tfsdk:"public_ip"`
	PlacementGroupID types.String   `tfsdk:"placement_group_id"`
	OSImageID        types.String   `tfsdk:"os_image_id"`
	Datacenter       types.String   `tfsdk:"datacenter"`
	VPCID            types.String   `tfsdk:"vpc_id"`
	Tags             types.Map      `tfsdk:"tags"`
	AcceptTerms      types.Bool     `tfsdk:"accept_terms"`
	Slug             types.String   `tfsdk:"slug"`
	Status           types.String   `tfsdk:"status"`
	PrivateIP        types.String   `tfsdk:"private_ip"`
	PublicIPAddress  types.String   `tfsdk:"public_ip_address"`
	CreatedAt        types.String   `tfsdk:"created_at"`
	Timeouts         timeouts.Value `tfsdk:"timeouts"`
}

// neverRead is true for a VM that was created here and has not been read since,
// so that its create is unresolved. It comes from state, because Terraform
// withholds private state when it replaces a tainted resource. An import, which
// has no accept_terms, is not a create.
func (m *vmModel) neverRead() bool {
	return m.CreatedAt.IsNull() && !m.AcceptTerms.IsNull()
}

// createFailed is true when operation is known to have come to nothing.
func createFailed(ctx context.Context, c *cloudafrica.Client, operation string) bool {
	if operation == "" {
		return false
	}
	op, err := readOperation(ctx, c, operation)
	return err == nil && endedWithoutSuccess(op)
}

var extraDiskType = types.ObjectType{AttrTypes: map[string]attr.Type{"size_gib": types.Int64Type}}

// extraSizes returns the size of each entry of an extra_disks value, unknown
// where it is not yet known. A null list has no entries; known is false when
// the list itself is unknown.
func extraSizes(list types.List) (sizes []types.Int64, known bool) {
	if list.IsUnknown() {
		return nil, false
	}
	for _, e := range list.Elements() {
		size := types.Int64Unknown()
		if o, ok := e.(types.Object); ok {
			if v, ok := o.Attributes()["size_gib"].(types.Int64); ok {
				size = v
			}
		}
		sizes = append(sizes, size)
	}
	return sizes, true
}

func extraList(sizes []types.Int64) types.List {
	elements := make([]attr.Value, len(sizes))
	for i, size := range sizes {
		elements[i] = types.ObjectValueMust(extraDiskType.AttrTypes, map[string]attr.Value{"size_gib": size})
	}
	return types.ListValueMust(extraDiskType, elements)
}

// orderedDisks returns the boot disk, which may be missing, and the other
// disks in the order extra_disks lists them.
func orderedDisks(disks []cloudafrica.PublicVmDiskDto) (boot *cloudafrica.PublicVmDiskDto,
	extra []cloudafrica.PublicVmDiskDto) {
	for _, d := range disks {
		if boot == nil && d.Boot != nil && *d.Boot {
			boot = &d
			continue
		}
		extra = append(extra, d)
	}
	position := func(d cloudafrica.PublicVmDiskDto) int32 {
		if d.Position == nil {
			return 0
		}
		return *d.Position
	}
	slices.SortStableFunc(extra, func(a, b cloudafrica.PublicVmDiskDto) int {
		return cmp.Or(cmp.Compare(position(a), position(b)),
			cmp.Compare(deref(a.InterfaceType), deref(b.InterfaceType)))
	})
	return boot, extra
}

// observe overwrites m with what the API reports about the VM. It leaves what
// the API cannot report: the create-only inputs, except a reported VPC, and a
// size or disk size missing from the response.
func (m *vmModel) observe(vm *cloudafrica.PublicVmDto, disks []cloudafrica.PublicVmDiskDto) {
	m.Name = optionalString(vm.Name)
	m.Slug = optionalString(vm.Slug)
	m.Status = optionalString(vm.Status)
	m.PrivateIP = optionalString(vm.PrivateIp)
	m.PublicIP = types.BoolValue(deref(vm.PublicIp) != "")
	m.PublicIPAddress = types.StringNull()
	if m.PublicIP.ValueBool() {
		m.PublicIPAddress = optionalString(vm.PublicIp)
	}
	m.PlacementGroupID = types.StringNull()
	if deref(vm.PlacementGroupId) != "" {
		m.PlacementGroupID = optionalString(vm.PlacementGroupId)
	}
	if deref(vm.VpcId) != "" {
		m.VPCID = optionalString(vm.VpcId)
	}
	if vm.Tags != nil {
		m.Tags = tagsValue(*vm.Tags)
	}
	m.CreatedAt = types.StringNull()
	if vm.CreatedAt != nil {
		m.CreatedAt = types.StringValue(vm.CreatedAt.UTC().Format(time.RFC3339))
	}
	if vm.Cpu != nil && vm.Cpu.Cores != nil {
		m.VCPU = optionalInt32(vm.Cpu.Cores)
	}
	if vm.Memory != nil && vm.Memory.TotalMb != nil {
		m.RAMMiB = optionalInt32(vm.Memory.TotalMb)
	}

	boot, extra := orderedDisks(disks)
	if boot != nil && boot.SizeGib != nil {
		m.BootDiskGib = optionalInt32(boot.SizeGib)
	}
	prior, _ := extraSizes(m.ExtraDisks)
	if len(extra) == 0 {
		// An empty list in state stays as it is; otherwise there are none.
		if m.ExtraDisks.IsNull() || len(prior) > 0 {
			m.ExtraDisks = types.ListNull(extraDiskType)
		}
		return
	}
	sizes := make([]types.Int64, len(extra))
	for i, d := range extra {
		sizes[i] = optionalInt32(d.SizeGib)
		if d.SizeGib == nil && i < len(prior) {
			sizes[i] = prior[i]
		}
	}
	m.ExtraDisks = extraList(sizes)
}

// fillUnknowns replaces each computed value Terraform left unknown with the one
// in from. Values the plan fixed are kept.
func (m *vmModel) fillUnknowns(from vmModel) {
	str := func(v *types.String, with types.String) {
		if !v.IsUnknown() {
			return
		}
		if with.IsUnknown() {
			with = types.StringNull()
		}
		*v = with
	}
	str(&m.ID, from.ID)
	str(&m.Slug, from.Slug)
	str(&m.Status, from.Status)
	str(&m.PrivateIP, from.PrivateIP)
	str(&m.PublicIPAddress, from.PublicIPAddress)
	str(&m.CreatedAt, from.CreatedAt)
	if m.Tags.IsUnknown() {
		m.Tags = from.Tags
		// A zero map, from the empty model, has no element type to send.
		if m.Tags.IsUnknown() || m.Tags.ElementType(context.Background()) == nil {
			m.Tags = types.MapNull(types.StringType)
		}
	}
	if m.PublicIP.IsUnknown() {
		m.PublicIP = from.PublicIP
		if m.PublicIP.IsUnknown() {
			m.PublicIP = types.BoolNull()
		}
	}
}

// tagsValue is the Terraform value of the tags the API reports. No tags is an
// empty map, as the API reports it, not null.
func tagsValue(tags map[string]string) types.Map {
	elements := make(map[string]attr.Value, len(tags))
	for k, v := range tags {
		elements[k] = types.StringValue(v)
	}
	return types.MapValueMust(types.StringType, elements)
}

// tagsMap is the planned tags as the API takes them. ok is false while the map
// is null or unknown, when the configuration leaves the tags as they are.
func tagsMap(ctx context.Context, tags types.Map) (m map[string]string, ok bool, diags diag.Diagnostics) {
	if tags.IsNull() || tags.IsUnknown() {
		return nil, false, nil
	}
	m = make(map[string]string, len(tags.Elements()))
	diags = tags.ElementsAs(ctx, &m, false)
	return m, !diags.HasError(), diags
}

func getVM(ctx context.Context, c *cloudafrica.Client, id string) (*cloudafrica.PublicVmDto, error) {
	r, err := c.API.GetVmWithResponse(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := cloudafrica.CheckResponse(r.HTTPResponse, r.Body); err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, errors.New("the API returned no VM in its response")
	}
	return r.JSON200, nil
}

// publicIPWait covers the time the platform takes to report a public IP, or to
// stop reporting one, after the operation that assigned or released it has
// finished.
var publicIPWait = retryPolicy{interval: 5 * time.Second, window: 3 * time.Minute}

// awaitPublicIP reads VM id again until it reports a public IP, the wait ends
// or ctx is done, and returns the last VM it read. When a read fails it returns
// the last VM it read with the error.
func awaitPublicIP(ctx context.Context, c *cloudafrica.Client, id string,
	vm *cloudafrica.PublicVmDto) (*cloudafrica.PublicVmDto, error) {
	return awaitVM(ctx, c, id, vm, func(vm *cloudafrica.PublicVmDto) bool { return deref(vm.PublicIp) != "" })
}

// awaitNoPublicIP reads VM id again until it reports no public IP, the wait
// ends or ctx is done, and returns the last VM it read. When a read fails it
// returns the last VM it read with the error.
func awaitNoPublicIP(ctx context.Context, c *cloudafrica.Client, id string,
	vm *cloudafrica.PublicVmDto) (*cloudafrica.PublicVmDto, error) {
	return awaitVM(ctx, c, id, vm, func(vm *cloudafrica.PublicVmDto) bool { return deref(vm.PublicIp) == "" })
}

func awaitVM(ctx context.Context, c *cloudafrica.Client, id string, vm *cloudafrica.PublicVmDto,
	done func(*cloudafrica.PublicVmDto) bool) (*cloudafrica.PublicVmDto, error) {
	deadline := time.Now().Add(publicIPWait.window)
	for !done(vm) && time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return vm, nil
		case <-time.After(publicIPWait.interval):
		}
		next, err := getVM(ctx, c, id)
		if err != nil && ctx.Err() == nil {
			return vm, err
		}
		if err == nil {
			vm = next
		}
	}
	return vm, nil
}

// warnPublicIPWait warns when a read failed while waiting for the public IP.
func warnPublicIPWait(diags *diag.Diagnostics, id string, err error) {
	if err != nil {
		diags.AddWarning("Waiting for the VM's public IP failed",
			"VM "+id+" was read again to see its public IP, and a read failed. The next refresh reads it. "+
				err.Error())
	}
}

// warnPublicIPNotReleased warns when vm, whose public IP was released, still reports one.
func warnPublicIPNotReleased(diags *diag.Diagnostics, id string, vm *cloudafrica.PublicVmDto) {
	if deref(vm.PublicIp) != "" {
		diags.AddWarning("The VM still reports a public IP",
			"The public IP of VM "+id+" was released, but the API still reports "+deref(vm.PublicIp)+". "+
				"The next refresh reads it again.")
	}
}

// warnNoPublicIP warns when vm, which should have a public IP, reports none.
func warnNoPublicIP(diags *diag.Diagnostics, id string, vm *cloudafrica.PublicVmDto) {
	if deref(vm.PublicIp) == "" {
		diags.AddWarning("The VM's public IP is not reported yet",
			"VM "+id+" was given a public IP, but the API does not report its address yet. "+
				"The next refresh reads it.")
	}
}

func listVMDisks(ctx context.Context, c *cloudafrica.Client, id string) ([]cloudafrica.PublicVmDiskDto, error) {
	return allPages(func(cursor *string, limit int) (*[]cloudafrica.PublicVmDiskDto, *string, error) {
		r, err := c.API.ListVmDisksWithResponse(ctx, id,
			&cloudafrica.ListVmDisksParams{Cursor: cursor, Limit: &limit})
		if err != nil {
			return nil, nil, err
		}
		if err := cloudafrica.CheckResponse(r.HTTPResponse, r.Body); err != nil {
			return nil, nil, err
		}
		if r.JSON200 == nil {
			return nil, nil, nil
		}
		return r.JSON200.Data, r.JSON200.NextCursor, nil
	})
}

func listVMPublicIPs(ctx context.Context, c *cloudafrica.Client, id string) ([]cloudafrica.PublicVmPublicIpDto, error) {
	return allPages(func(cursor *string, limit int) (*[]cloudafrica.PublicVmPublicIpDto, *string, error) {
		r, err := c.API.ListVmPublicIpsWithResponse(ctx, id,
			&cloudafrica.ListVmPublicIpsParams{Cursor: cursor, Limit: &limit})
		if err != nil {
			return nil, nil, err
		}
		if err := cloudafrica.CheckResponse(r.HTTPResponse, r.Body); err != nil {
			return nil, nil, err
		}
		if r.JSON200 == nil {
			return nil, nil, nil
		}
		return r.JSON200.Data, r.JSON200.NextCursor, nil
	})
}
