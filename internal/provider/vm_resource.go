// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"time"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/boolvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	vmType = "cloudafrica_vm"

	vmCreateTimeout = 60 * time.Minute
	vmUpdateTimeout = 10 * time.Minute
	vmDeleteTimeout = 10 * time.Minute

	// The tag limits of the API, which refuses a request with any tag outside them.
	maxTags     = 50
	maxTagValue = 255
)

var (
	tagKey = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]{0,61}[a-z0-9])?$`)
	// \p{Cc} is every control character of Unicode, C1 included.
	noControlCharacters = regexp.MustCompile(`^[^\p{Cc}]*$`)
)

var (
	_ resource.Resource                = &vmResource{}
	_ resource.ResourceWithConfigure   = &vmResource{}
	_ resource.ResourceWithImportState = &vmResource{}
	_ resource.ResourceWithModifyPlan  = &vmResource{}
)

func NewVMResource() resource.Resource { return &vmResource{} }

type vmResource struct {
	client *providerData
}

func (r *vmResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vm"
}

func (r *vmResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	size := []validator.Int64{int64validator.Between(1, math.MaxInt32)}
	const rebuild = " It can only be set when the VM is created: changing it afterwards is an error. To rebuild " +
		"the VM with a new value, run `terraform taint cloudafrica_vm.<name>`, change the value, and apply."
	resp.Schema = schema.Schema{
		MarkdownDescription: "A virtual machine.\n\n" +
			"Creating, renaming and resizing a VM needs a token with the `write:compute` scope, and reading it needs `read:compute`.\n\n" +
			"Destroying a VM needs a token with the `protected:compute` scope, paired if it is a personal token. " +
			"A running VM is force-stopped before it is deleted, which also needs `write:compute`.\n\n" +
			"Changing `vcpu` or `ram_mib` of a running VM restarts it.\n\n" +
			"After an import, the first apply records the configured `os_image_id`, `datacenter`, `ssh_key_ids` " +
			"and `accept_terms` in state without checking them against the VM or changing it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Unique identifier of the VM.",
				Computed:            true,
				PlanModifiers:       keep,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "DNS-style name of the VM, unique in the account. Can be changed without rebuilding " +
					"the VM.",
				Required: true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(regexp.MustCompile(`^\S+$`), "must not be empty or contain whitespace"),
				},
			},
			"vcpu": schema.Int64Attribute{
				MarkdownDescription: "Number of vCPUs. A new value must be even.",
				Required:            true,
				Validators:          size,
			},
			"ram_mib": schema.Int64Attribute{
				MarkdownDescription: "Memory in MiB. A new value must be a multiple of 2048.",
				Required:            true,
				Validators:          size,
			},
			"boot_disk_gib": schema.Int64Attribute{
				MarkdownDescription: "Size of the boot disk in GiB. It can grow, not shrink.",
				Required:            true,
				Validators:          size,
			},
			"extra_disks": schema.ListNestedAttribute{
				MarkdownDescription: "Additional disks, matched by position. Append an entry to add a disk and raise " +
					"`size_gib` to grow one. Entries cannot be removed.",
				Optional: true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"size_gib": schema.Int64Attribute{
						MarkdownDescription: "Size of the disk in GiB.",
						Required:            true,
						Validators:          size,
					},
				}},
			},
			"ssh_key_ids": schema.SetAttribute{
				MarkdownDescription: "SSH keys to install. An image with `requires_ssh_key` set in the " +
					"`cloudafrica_os_images` data source needs at least one. Windows images accept none." + rebuild,
				Optional:    true,
				ElementType: types.StringType,
			},
			"public_ip": schema.BoolAttribute{
				MarkdownDescription: "Whether the VM has a public IP address. Attaching or releasing the address of " +
					"an existing VM needs a token with the `protected:network` scope, paired if it is a personal " +
					"token. Releasing it also needs `read:network`. Left out, the address is not changed.",
				Optional: true,
				Computed: true,
			},
			"placement_group_id": schema.StringAttribute{
				MarkdownDescription: "Placement group the VM belongs to.",
				Optional:            true,
			},
			"os_image_id": schema.StringAttribute{
				MarkdownDescription: "Image to create the VM from; see the `cloudafrica_os_images` data source." + rebuild,
				Required:            true,
			},
			"datacenter": schema.StringAttribute{
				MarkdownDescription: "Slug of the datacenter; see the `cloudafrica_datacenters` data source." + rebuild,
				Required:            true,
			},
			"vpc_id": schema.StringAttribute{
				MarkdownDescription: "VPC to attach the VM to." + rebuild,
				Required:            true,
			},
			"tags": schema.MapAttribute{
				MarkdownDescription: "Tags on the VM: labels of key and value, for example `env = \"prod\"`. A key is " +
					"1 to 63 characters of `a-z`, `0-9`, `.`, `_` and `-`, and starts and ends with a letter or " +
					"digit. A value is up to 255 UTF-16 code units (an emoji counts as 2) with no control characters, and may be empty. A VM has " +
					"at most 50 tags. The map replaces all the tags of the VM, including any set in the portal or " +
					"with the `ca` CLI. Left out, the tags are not changed. Use `tags = {}` to remove them all.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Validators: []validator.Map{
					mapvalidator.SizeAtMost(maxTags),
					// The API refuses a null value, and the validators below skip one.
					mapvalidator.NoNullValues(),
					mapvalidator.KeysAre(stringvalidator.RegexMatches(tagKey,
						"must be 1 to 63 characters of a-z, 0-9, \".\", \"_\" and \"-\", starting and ending with a "+
							"letter or digit")),
					mapvalidator.ValueStringsAre(
						utf16LengthAtMost(maxTagValue),
						stringvalidator.RegexMatches(noControlCharacters, "must not contain control characters"),
					),
				},
				PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
			},
			"accept_terms": schema.BoolAttribute{
				MarkdownDescription: "Must be `true`: you accept the CloudAfrica terms of service for this VM.",
				Required:            true,
				Validators:          []validator.Bool{boolvalidator.Equals(true)},
			},
			"slug": schema.StringAttribute{
				MarkdownDescription: "URL name of the VM. It changes when the VM is renamed.",
				Computed:            true,
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Power state of the VM, for example `running` or `stopped`.",
				Computed:            true,
			},
			"private_ip": schema.StringAttribute{
				MarkdownDescription: "Private IPv4 address of the VM.",
				Computed:            true,
				PlanModifiers:       keep,
			},
			"public_ip_address": schema.StringAttribute{
				MarkdownDescription: "Public IPv4 address of the VM, if it has one.",
				Computed:            true,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the VM was created, as an RFC 3339 timestamp.",
				Computed:            true,
				PlanModifiers:       keep,
			},
			"timeouts": timeouts.Attributes(ctx, timeouts.Opts{
				Create: true, Update: true, Delete: true,
				CreateDescription: "How long to wait for the VM to be created. Default `60m`.",
				UpdateDescription: "How long to wait for changes to the VM. Default `10m`.",
				DeleteDescription: "How long to wait for the VM to be deleted. Default `10m`.",
			}),
		},
	}
}

func (r *vmResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = dataFromProvider(req.ProviderData, &resp.Diagnostics)
}

func (r *vmResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state vmModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	pending := pendingCreate(ctx, req.Private, &resp.Diagnostics)
	restart := restartPending(ctx, req.Private, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()

	vm, err := getVM(ctx, r.client.Client, id)
	if cloudafrica.IsNotFound(err) {
		// A VM still being created is not readable yet. Forget it only once
		// its create is known to have come to nothing.
		if state.neverRead() && !createFailed(ctx, r.client.Client, pending) {
			resp.Diagnostics.AddWarning("VM "+id+" cannot be read yet",
				createName(pending)+" is not known to have failed, so the VM stays in state.")
			return
		}
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		r.client.addAPIError(&resp.Diagnostics, "Reading VM", err)
		return
	}
	if cluster := deref(vm.KubernetesClusterId); cluster != "" {
		resp.Diagnostics.AddError("VM "+id+" is a Kubernetes worker node",
			"It belongs to Managed Kubernetes cluster "+cluster+", which manages it. "+
				vmType+" cannot manage it.")
		return
	}
	disks, err := listVMDisks(ctx, r.client.Client, id)
	if err != nil {
		r.client.addAPIError(&resp.Diagnostics, "Reading VM disks", err)
		return
	}

	vcpu, ram := state.VCPU, state.RAMMiB
	state.observe(vm, disks)
	if restart {
		// The API reports the old sizes until the restart.
		state.VCPU, state.RAMMiB = vcpu, ram
	}
	if pending != "" {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, createPendingKey, nil)...)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *vmResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var plan vmModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var state *vmModel
	if !req.State.Raw.IsNull() {
		state = &vmModel{}
		resp.Diagnostics.Append(req.State.Get(ctx, state)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	// A size the API reports is accepted as it is; only a new one is checked.
	changes := func(planned types.Int64, current func(*vmModel) types.Int64) bool {
		return !planned.IsUnknown() && (state == nil || !planned.Equal(current(state)))
	}
	vcpuChanges := changes(plan.VCPU, func(m *vmModel) types.Int64 { return m.VCPU })
	ramChanges := changes(plan.RAMMiB, func(m *vmModel) types.Int64 { return m.RAMMiB })
	if vcpuChanges && plan.VCPU.ValueInt64()%2 != 0 {
		resp.Diagnostics.AddAttributeError(path.Root("vcpu"), "Invalid vcpu", "vcpu must be even.")
	}
	if ramChanges && plan.RAMMiB.ValueInt64()%2048 != 0 {
		resp.Diagnostics.AddAttributeError(path.Root("ram_mib"), "Invalid ram_mib",
			"ram_mib must be a multiple of 2048.")
	}
	if state == nil {
		return
	}

	checkCreateOnly(ctx, plan, *state, resp)
	checkDisks(plan, *state, resp)

	pending := restartPending(ctx, req.Private, &resp.Diagnostics)
	if (vcpuChanges || ramChanges || pending) && state.Status.ValueString() != "stopped" {
		resp.Diagnostics.AddWarning("The VM will restart",
			"A new number of vCPUs or amount of memory takes effect when a running VM is restarted. "+
				"Applying this plan restarts VM "+state.ID.ValueString()+".")
	}
	if pending {
		// Gives the plan a change, so that apply runs the restart.
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("status"), types.StringUnknown())...)
	}
}

func checkCreateOnly(ctx context.Context, plan, state vmModel, resp *resource.ModifyPlanResponse) {
	// State has no accept_terms only between an import and the first apply,
	// when the values the API does not report are still to be filled in.
	imported := state.AcceptTerms.IsNull()
	check := func(name string, planned, current attr.Value) {
		if planned.Equal(current) || (imported && current.IsNull()) {
			return
		}
		// A set can be known while an id in it is not. Apply plans again.
		if v, err := planned.ToTerraformValue(ctx); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Reading the planned value", err.Error())
			return
		} else if !v.IsFullyKnown() {
			return
		}
		createOnlyError(&resp.Diagnostics, path.Root(name), vmType, current)
	}
	check("os_image_id", plan.OSImageID, state.OSImageID)
	check("datacenter", plan.Datacenter, state.Datacenter)
	check("vpc_id", plan.VPCID, state.VPCID)
	check("ssh_key_ids", plan.SSHKeyIDs, state.SSHKeyIDs)
	check("accept_terms", plan.AcceptTerms, state.AcceptTerms)
}

// checkDisks refuses what the API cannot do to disks: shrink or remove one.
func checkDisks(plan, state vmModel, resp *resource.ModifyPlanResponse) {
	shrinks := func(planned, current types.Int64) bool {
		return !planned.IsUnknown() && !current.IsUnknown() && !current.IsNull() &&
			planned.ValueInt64() < current.ValueInt64()
	}
	if shrinks(plan.BootDiskGib, state.BootDiskGib) {
		resp.Diagnostics.AddAttributeError(path.Root("boot_disk_gib"), "A disk cannot shrink",
			fmt.Sprintf("The boot disk is %d GiB and cannot shrink.", state.BootDiskGib.ValueInt64()))
	}
	planned, known := extraSizes(plan.ExtraDisks)
	if !known {
		return
	}
	current, _ := extraSizes(state.ExtraDisks)
	if len(planned) < len(current) {
		resp.Diagnostics.AddAttributeError(path.Root("extra_disks"), "A disk cannot be removed",
			fmt.Sprintf("The VM has %d extra disks and the configuration lists %d. Disks cannot be removed: "+
				"list every disk of the VM, including any added outside Terraform.", len(current), len(planned)))
	}
	for i := range min(len(planned), len(current)) {
		if shrinks(planned[i], current[i]) {
			resp.Diagnostics.AddAttributeError(path.Root("extra_disks").AtListIndex(i), "A disk cannot shrink",
				fmt.Sprintf("Extra disk %d is %d GiB and cannot shrink.", i, current[i].ValueInt64()))
		}
	}
}

func (r *vmResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
