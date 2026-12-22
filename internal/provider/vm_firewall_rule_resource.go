// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	ruleType    = "cloudafrica_vm_firewall_rule"
	ruleTimeout = 10 * time.Minute
)

var (
	_ resource.Resource                = &firewallRuleResource{}
	_ resource.ResourceWithConfigure   = &firewallRuleResource{}
	_ resource.ResourceWithImportState = &firewallRuleResource{}
)

func NewVMFirewallRuleResource() resource.Resource { return &firewallRuleResource{} }

type firewallRuleResource struct {
	client *providerData
}

type firewallRuleModel struct {
	ID          types.String `tfsdk:"id"`
	VMID        types.String `tfsdk:"vm_id"`
	Source      types.String `tfsdk:"source"`
	Protocol    types.String `tfsdk:"protocol"`
	FromPort    types.Int64  `tfsdk:"from_port"`
	ToPort      types.Int64  `tfsdk:"to_port"`
	Description types.String `tfsdk:"description"`
	Action      types.String `tfsdk:"action"`
	Direction   types.String `tfsdk:"direction"`
	Status      types.String `tfsdk:"status"`
	IsDisabled  types.Bool   `tfsdk:"is_disabled"`
	PublicIPID  types.String `tfsdk:"public_ip_id"`
}

// ruleVMID is the plan modifier of an argument naming another resource: vm_id
// here, and the VIP resources' references. A change to a known id is an error.
// An id not known until apply replaces the resource: the other one is being
// rebuilt, or the argument now names one not yet created.
type ruleVMID struct{ createOnlyString }

func (m ruleVMID) PlanModifyString(ctx context.Context, req planmodifier.StringRequest,
	resp *planmodifier.StringResponse) {
	if !req.State.Raw.IsNull() && !req.Plan.Raw.IsNull() && req.PlanValue.IsUnknown() {
		resp.RequiresReplace = true
		return
	}
	m.createOnlyString.PlanModifyString(ctx, req, resp)
}

func (r *firewallRuleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vm_firewall_rule"
}

func (r *firewallRuleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	computed := func(description string) schema.StringAttribute {
		return schema.StringAttribute{MarkdownDescription: description, Computed: true}
	}
	port := func(description, other string) schema.Int64Attribute {
		return schema.Int64Attribute{
			MarkdownDescription: description,
			Optional:            true,
			Validators: []validator.Int64{
				int64validator.Between(1, 65535),
				int64validator.AlsoRequires(path.MatchRoot(other)),
			},
		}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "An inbound firewall rule of a virtual machine.\n\n" +
			"Creating, changing and deleting a rule needs a token with the `write:network` scope, and reading it needs `read:network`.\n\n" +
			"A VM cannot have two rules with the same source, protocol and ports. A different `description` " +
			"does not make a rule different.\n\n" +
			"Import it with the id `<vm_id>/<rule_id>`. Rules that the platform manages cannot be imported.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Unique identifier of the rule.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"vm_id": schema.StringAttribute{
				MarkdownDescription: "VM the rule applies to. Changing it to the id of another existing VM is an " +
					"error. The rule is replaced when the id is not known until apply, for example when the VM is " +
					"rebuilt or when `vm_id` now refers to a VM that does not exist yet.",
				Required:      true,
				PlanModifiers: []planmodifier.String{ruleVMID{createOnlyString{resourceType: ruleType}}},
			},
			"source": schema.StringAttribute{
				MarkdownDescription: "Where traffic may come from: an IPv4 address, a CIDR network, or `any`.",
				Required:            true,
			},
			"protocol": schema.StringAttribute{
				MarkdownDescription: "`tcp`, `udp` or `icmp`.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.OneOf("tcp", "udp", "icmp")},
			},
			"from_port": port("First port of the range. Set it together with `to_port`.", "to_port"),
			"to_port":   port("Last port of the range.", "from_port"),
			"description": schema.StringAttribute{
				MarkdownDescription: "Note about the rule.",
				Optional:            true,
				Validators:          []validator.String{stringvalidator.UTF8LengthAtMost(255)},
			},
			"action":    computed("What the rule does with matching traffic, for example `accept`."),
			"direction": computed("Direction of the traffic the rule matches, for example `in`."),
			"status":    computed("Lifecycle status of the rule."),
			"is_disabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the rule is disabled.",
				Computed:            true,
			},
			"public_ip_id": computed("Public IP the rule is limited to, if it is limited to one."),
		},
	}
}

func (r *firewallRuleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = dataFromProvider(req.ProviderData, &resp.Diagnostics)
}

// canonicalSource writes a source the way the platform reads it back, as far as
// the two spellings of one host go.
func canonicalSource(s string) string {
	return strings.TrimSuffix(strings.TrimSpace(s), "/32")
}

// sameSource writes a firewall rule's source so that two spellings of one compare
// equal. The platform reports no source for a rule open to every one.
func sameSource(s string) string {
	switch c := canonicalSource(s); c {
	case "", "0.0.0.0/0":
		return "any"
	default:
		return c
	}
}

// observe overwrites m with the rule the API reports. A configured source or
// empty description that means the same is kept.
func (m *firewallRuleModel) observe(rule *cloudafrica.PublicFirewallRuleDto) {
	// Once the platform has synced a rule open to every source, the API reports no source. That reads
	// as `any`, also for a rule with no source in state, such as an imported one.
	if source := deref(rule.Source); m.Source.IsNull() || sameSource(m.Source.ValueString()) != sameSource(source) {
		if source == "" {
			source = "any"
		}
		m.Source = types.StringValue(source)
	}
	if deref(rule.Description) != "" || m.Description.ValueString() != "" {
		m.Description = optionalString(rule.Description)
	}
	m.Protocol = optionalString((*string)(rule.Protocol))
	m.FromPort = optionalInt32(rule.FromPort)
	m.ToPort = optionalInt32(rule.ToPort)
	m.Action = optionalString((*string)(rule.Action))
	m.Direction = optionalString((*string)(rule.Direction))
	m.Status = optionalString((*string)(rule.Status))
	m.IsDisabled = types.BoolPointerValue(rule.IsDisabled)
	m.PublicIPID = optionalString(rule.PublicIpId)
}

// fillUnknowns replaces each computed value still unknown with the one in from.
func (m *firewallRuleModel) fillUnknowns(from firewallRuleModel) {
	for _, f := range []struct {
		v    *types.String
		with types.String
	}{
		{&m.Action, from.Action}, {&m.Direction, from.Direction}, {&m.Status, from.Status},
		{&m.PublicIPID, from.PublicIPID},
	} {
		if f.v.IsUnknown() {
			*f.v = f.with
		}
	}
	if m.IsDisabled.IsUnknown() {
		m.IsDisabled = from.IsDisabled
	}
}

func (m firewallRuleModel) request() cloudafrica.PublicFirewallRuleRequest {
	port := func(v types.Int64) *int32 {
		if v.IsNull() {
			return nil
		}
		n := int32(v.ValueInt64())
		return &n
	}
	return cloudafrica.PublicFirewallRuleRequest{
		Source:      m.Source.ValueString(),
		Protocol:    m.Protocol.ValueString(),
		FromPort:    port(m.FromPort),
		ToPort:      port(m.ToPort),
		Description: m.Description.ValueStringPointer(),
	}
}

// findRule returns the rule, or nil when the VM or the rule is gone.
func findRule(ctx context.Context, c *cloudafrica.Client, vmID, ruleID string) (*cloudafrica.PublicFirewallRuleDto, error) {
	r, err := c.API.ListVmFirewallRulesWithResponse(ctx, vmID)
	if err != nil {
		return nil, err
	}
	if err := cloudafrica.CheckResponse(r.HTTPResponse, r.Body); err != nil {
		if cloudafrica.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	// The route takes no cursor, so a partial list could hide the rule.
	if r.JSON200 == nil || r.JSON200.Data == nil || deref(r.JSON200.NextCursor) != "" {
		return nil, errors.New("the API did not return the whole list of firewall rules")
	}
	rules := *r.JSON200.Data
	i := slices.IndexFunc(rules, func(f cloudafrica.PublicFirewallRuleDto) bool { return deref(f.Id) == ruleID })
	if i < 0 {
		return nil, nil
	}
	return &rules[i], nil
}

// begin bounds a write and takes the VM's lock for it.
func (r *firewallRuleResource) begin(ctx context.Context, vmID string) (context.Context, func(), error) {
	ctx, cancel := context.WithTimeout(ctx, ruleTimeout)
	unlock, err := r.client.vmLocks.lock(ctx, vmID)
	if err != nil {
		cancel()
		return ctx, nil, err
	}
	return ctx, func() { unlock(); cancel() }, nil
}

func (r *firewallRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	const action = "Adding firewall rule"
	var plan firewallRuleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	vmID := plan.VMID.ValueString()
	ctx, end, err := r.begin(ctx, vmID)
	if err != nil {
		resp.Diagnostics.AddError(action, err.Error())
		return
	}
	defer end()

	res, err := r.client.API.CreateVmFirewallRuleWithResponse(ctx, vmID, nil, plan.request())
	var final *cloudafrica.Operation
	var werr *writeError
	if err != nil {
		werr = &writeError{err: err}
	} else {
		final, werr = r.client.await(ctx, res.HTTPResponse, res.Body, res.JSON202)
	}
	const importFirst = "Before applying again, look for the rule on the VM and, once it appears, import the rule " +
		"with the id <vm_id>/<rule_id>. The API refuses to add the same rule twice."
	if werr != nil {
		if !werr.unconfirmed() {
			r.client.addWriteError(&resp.Diagnostics, action, werr)
			return
		}
		resp.Diagnostics.AddError(action+": could not confirm the result", werr.describe()+"\n\n"+importFirst)
		return
	}
	ruleID := targetID(final.CreatedResource)
	if ruleID == "" {
		resp.Diagnostics.AddError(action+": the new rule was not named",
			"Operation "+deref(final.Id)+" completed without saying which rule it made. "+
				deref(final.ProgressMessage)+"\n\n"+importFirst)
		return
	}

	plan.ID = types.StringValue(ruleID)
	r.readBack(ctx, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// readBack fills the computed values after a write. The write succeeded, so a
// failure here only warns.
func (r *firewallRuleResource) readBack(ctx context.Context, plan *firewallRuleModel, diags *diag.Diagnostics) {
	var observed firewallRuleModel
	rule, err := findRule(ctx, r.client.Client, plan.VMID.ValueString(), plan.ID.ValueString())
	switch {
	case err != nil:
		diags.AddWarning("Firewall rule written, but it could not be read back", err.Error())
	case rule == nil:
		diags.AddWarning("Firewall rule written, but it is not listed yet", "The next plan reads it again.")
	default:
		observed = *plan
		observed.observe(rule)
	}
	plan.fillUnknowns(observed)
}

func (r *firewallRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state firewallRuleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	rule, err := findRule(ctx, r.client.Client, state.VMID.ValueString(), state.ID.ValueString())
	if err != nil {
		r.client.addAPIError(&resp.Diagnostics, "Reading firewall rule", err)
		return
	}
	if rule == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	if rule.IsSystem != nil && *rule.IsSystem {
		resp.Diagnostics.AddError("Firewall rule "+state.ID.ValueString()+" is managed by the platform",
			"It cannot be changed or removed, so "+ruleType+" cannot manage it.")
		return
	}
	state.observe(rule)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *firewallRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	const action = "Updating firewall rule"
	var plan firewallRuleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	vmID := plan.VMID.ValueString()
	ctx, end, err := r.begin(ctx, vmID)
	if err != nil {
		resp.Diagnostics.AddError(action, err.Error())
		return
	}
	defer end()

	res, err := r.client.API.UpdateVmFirewallRuleWithResponse(ctx, vmID, plan.ID.ValueString(), plan.request())
	if err != nil {
		r.client.addWriteError(&resp.Diagnostics, action, &writeError{err: err})
		return
	}
	if _, werr := r.client.await(ctx, res.HTTPResponse, res.Body, res.JSON202); werr != nil {
		r.client.addWriteError(&resp.Diagnostics, action, werr)
		return
	}
	r.readBack(ctx, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *firewallRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	const action = "Deleting firewall rule"
	var state firewallRuleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	vmID, ruleID := state.VMID.ValueString(), state.ID.ValueString()
	ctx, end, err := r.begin(ctx, vmID)
	if err != nil {
		resp.Diagnostics.AddError(action, err.Error())
		return
	}
	defer end()

	res, err := r.client.API.DeleteVmFirewallRuleWithResponse(ctx, vmID, ruleID)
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
	// A 404 on delete does not prove the rule is gone, so look again.
	rule, err := findRule(ctx, r.client.Client, vmID, ruleID)
	switch {
	case err != nil:
		r.client.addAPIError(&resp.Diagnostics, action, err)
	case rule != nil:
		resp.Diagnostics.AddError(action+": could not delete",
			"The platform could not delete rule "+ruleID+" right now, although it still exists. Try again.")
	}
}

func (r *firewallRuleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	vmID, ruleID, ok := strings.Cut(req.ID, "/")
	if !ok || vmID == "" || ruleID == "" {
		resp.Diagnostics.AddError("Invalid import id", "Use <vm_id>/<rule_id>.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("vm_id"), vmID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), ruleID)...)
}
