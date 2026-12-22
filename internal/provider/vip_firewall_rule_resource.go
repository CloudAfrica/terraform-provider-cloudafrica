// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"slices"
	"time"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	vipRuleType = "cloudafrica_vip_firewall_rule"
	// A removal is queued for the edge, which usually applies it within seconds.
	ruleGonePoll = 500 * time.Millisecond
)

var (
	_ resource.Resource                = &vipRuleResource{}
	_ resource.ResourceWithConfigure   = &vipRuleResource{}
	_ resource.ResourceWithImportState = &vipRuleResource{}
)

func NewVIPFirewallRuleResource() resource.Resource { return &vipRuleResource{} }

type vipRuleResource struct {
	client *providerData
}

type vipRuleModel struct {
	ID          types.String `tfsdk:"id"`
	VPCID       types.String `tfsdk:"vpc_id"`
	VIPID       types.String `tfsdk:"vip_id"`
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

// rule is m as a VM rule, which has the same request and observation.
func (m vipRuleModel) rule() firewallRuleModel {
	return firewallRuleModel{
		ID: m.ID, Source: m.Source, Protocol: m.Protocol, FromPort: m.FromPort, ToPort: m.ToPort,
		Description: m.Description, Action: m.Action, Direction: m.Direction, Status: m.Status,
		IsDisabled: m.IsDisabled, PublicIPID: m.PublicIPID,
	}
}

func (m *vipRuleModel) set(r firewallRuleModel) {
	m.Source, m.Protocol, m.FromPort, m.ToPort = r.Source, r.Protocol, r.FromPort, r.ToPort
	m.Description, m.Action, m.Direction, m.Status = r.Description, r.Action, r.Direction, r.Status
	m.IsDisabled, m.PublicIPID = r.IsDisabled, r.PublicIPID
}

func (r *vipRuleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vip_firewall_rule"
}

func (r *vipRuleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	computed := func(description string) schema.StringAttribute {
		return schema.StringAttribute{MarkdownDescription: description, Computed: true}
	}
	fixed := func(description string, v ...validator.String) schema.StringAttribute {
		return schema.StringAttribute{
			MarkdownDescription: description,
			Required:            true,
			Validators:          v,
			PlanModifiers:       []planmodifier.String{createOnly(vipRuleType)},
		}
	}
	port := func(description, other string) schema.Int64Attribute {
		return schema.Int64Attribute{
			MarkdownDescription: description,
			Optional:            true,
			Validators: []validator.Int64{
				int64validator.Between(1, 65535),
				int64validator.AlsoRequires(path.MatchRoot(other)),
			},
			PlanModifiers: []planmodifier.Int64{createOnlyInt64{resourceType: vipRuleType}},
		}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "An inbound firewall rule on a VIP's public IP.\n\n" +
			"Creating, changing and deleting a rule needs a token with the `write:network` scope, and reading it needs " +
			"`read:network`. The VIP needs a public IP first: give the rule `depends_on` and `replace_triggered_by` on the `public_address` of " +
			"its `cloudafrica_vip_public_ip`.\n\nOnly `description` can be changed in place.\n\n" +
			"Import it with the id `<vpc_id>/<vip_id>/<rule_id>`.",
		Attributes: map[string]schema.Attribute{
			"id":     computedID("Unique identifier of the rule."),
			"vpc_id": vpcAttribute(vipRuleType),
			"vip_id": refAttribute(vipRuleType, "vip", "VIP the rule applies to."),
			"source": schema.StringAttribute{
				MarkdownDescription: "Where traffic may come from: an IPv4 address, a CIDR network, or `any`.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{createOnlySource{createOnlyString{resourceType: vipRuleType}}},
			},
			"protocol":  fixed("`tcp`, `udp` or `icmp`.", stringvalidator.OneOf("tcp", "udp", "icmp")),
			"from_port": port("First port of the range. Set it together with `to_port`.", "to_port"),
			"to_port":   port("Last port of the range.", "from_port"),
			"description": schema.StringAttribute{
				MarkdownDescription: "Note about the rule.",
				Optional:            true,
				Validators: []validator.String{
					stringvalidator.UTF8LengthAtMost(255), untrimmed,
				},
			},
			"action":    computed("What the rule does with matching traffic, for example `accept`."),
			"direction": computed("Direction of the traffic the rule matches, for example `in`."),
			"status":    computed("Lifecycle status of the rule."),
			"is_disabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the rule is disabled.",
				Computed:            true,
			},
			"public_ip_id": computed("Public IP the rule is addressed to."),
		},
	}
}

func (r *vipRuleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = dataFromProvider(req.ProviderData, &resp.Diagnostics)
}

// sameSource writes a VIP rule's source so that two spellings of one compare
// equal. The platform reports no source for a rule open to every one.
func sameSource(s string) string {
	switch c := canonicalSource(s); c {
	case "", "0.0.0.0/0":
		return "any"
	default:
		return c
	}
}

// createOnlySource is createOnlyString, allowing another spelling of the same source.
type createOnlySource struct{ createOnlyString }

func (m createOnlySource) PlanModifyString(ctx context.Context, req planmodifier.StringRequest,
	resp *planmodifier.StringResponse) {
	if !req.StateValue.IsNull() && !req.PlanValue.IsUnknown() &&
		sameSource(req.StateValue.ValueString()) == sameSource(req.PlanValue.ValueString()) {
		return
	}
	m.createOnlyString.PlanModifyString(ctx, req, resp)
}

// observe overwrites m with the rule the API reports, keeping a configured
// source that means the same.
func (m *vipRuleModel) observe(rule *cloudafrica.PublicFirewallRuleDto) {
	source := m.Source
	observed := m.rule()
	observed.observe(rule)
	m.set(observed)
	switch {
	case !source.IsNull() && sameSource(source.ValueString()) == sameSource(deref(rule.Source)):
		m.Source = source
	case deref(rule.Source) == "":
		m.Source = types.StringValue("any")
	}
}

// findVIPRule returns the rule, or nil when the VIP or the rule is gone.
func findVIPRule(ctx context.Context, c *cloudafrica.Client, vpcID, vipID, ruleID string) (*cloudafrica.PublicFirewallRuleDto, error) {
	r, err := c.API.ListVpcVipFirewallRulesWithResponse(ctx, vpcID, vipID)
	if err != nil {
		return nil, err
	}
	if err := cloudafrica.CheckResponse(r.HTTPResponse, r.Body); err != nil {
		if cloudafrica.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	if r.JSON200 == nil || r.JSON200.Rules == nil {
		return nil, errors.New("the API returned no list of firewall rules")
	}
	rules := *r.JSON200.Rules
	i := slices.IndexFunc(rules, func(f cloudafrica.PublicFirewallRuleDto) bool { return deref(f.Id) == ruleID })
	if i < 0 {
		return nil, nil
	}
	return &rules[i], nil
}

// readBack fills the computed values after a write. The write succeeded, so a
// failure here only warns.
func (r *vipRuleResource) readBack(ctx context.Context, plan *vipRuleModel, diags *diag.Diagnostics) {
	var observed firewallRuleModel
	rule, err := findVIPRule(ctx, r.client.Client, plan.VPCID.ValueString(), plan.VIPID.ValueString(), plan.ID.ValueString())
	switch {
	case err != nil:
		diags.AddWarning("Firewall rule written, but it could not be read back", err.Error())
	case rule == nil:
		diags.AddWarning("Firewall rule written, but it is not listed yet", "The next plan reads it again.")
	default:
		seen := *plan
		seen.observe(rule)
		observed = seen.rule()
	}
	merged := plan.rule()
	merged.fillUnknowns(observed)
	plan.set(merged)
}

func (r *vipRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	const action = "Adding VIP firewall rule"
	const importFirst = "Before applying again, look for the rule on the VIP and, once it appears, import the rule " +
		"with the id <vpc_id>/<vip_id>/<rule_id>. The API refuses to add the same rule twice."
	var plan vipRuleModel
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

	res, err := r.client.API.CreateVpcVipFirewallRuleWithResponse(ctx, vpcID, vipID, plan.rule().request())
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
		resp.Diagnostics.AddError(action+": the new rule was not named",
			"Operation "+deref(final.Id)+" completed without saying which rule it made. "+importFirst)
		return
	}
	plan.ID = types.StringValue(id)
	r.readBack(ctx, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *vipRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state vipRuleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	rule, err := findVIPRule(ctx, r.client.Client, state.VPCID.ValueString(), state.VIPID.ValueString(), state.ID.ValueString())
	if err != nil {
		r.client.addAPIError(&resp.Diagnostics, "Reading VIP firewall rule", err)
		return
	}
	if rule == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	if rule.IsSystem != nil && *rule.IsSystem {
		resp.Diagnostics.AddError("Firewall rule "+state.ID.ValueString()+" is managed by the platform",
			"It cannot be changed or removed, so "+vipRuleType+" cannot manage it.")
		return
	}
	state.observe(rule)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update changes the description, the only argument the API can change.
func (r *vipRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	const action = "Updating VIP firewall rule"
	var plan, state vipRuleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Another spelling of the source changes nothing on the platform.
	if plan.Description.Equal(state.Description) {
		merged := plan.rule()
		merged.fillUnknowns(state.rule())
		plan.set(merged)
		resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
		return
	}
	vipID := plan.VIPID.ValueString()
	ctx, end, err := r.client.lockVIP(ctx, vipID)
	if err != nil {
		resp.Diagnostics.AddError(action, err.Error())
		return
	}
	defer end()

	description := plan.Description.ValueString()
	res, err := r.client.API.SetVpcVipFirewallRuleDescriptionWithResponse(ctx, plan.VPCID.ValueString(), vipID,
		plan.ID.ValueString(), cloudafrica.PublicFirewallDescriptionRequest{Description: &description})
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

// Delete returns only once the rule is no longer listed. Until then the public
// IP cannot be detached, and the same rule cannot be added again.
func (r *vipRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	const action = "Deleting VIP firewall rule"
	var state vipRuleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	vpcID, vipID, ruleID := state.VPCID.ValueString(), state.VIPID.ValueString(), state.ID.ValueString()
	ctx, end, err := r.client.lockVIP(ctx, vipID)
	if err != nil {
		resp.Diagnostics.AddError(action, err.Error())
		return
	}
	defer end()

	res, err := r.client.API.DeleteVpcVipFirewallRuleWithResponse(ctx, vpcID, vipID, ruleID)
	if err != nil {
		r.client.addWriteError(&resp.Diagnostics, action, &writeError{err: err})
		return
	}
	_, werr := r.client.await(ctx, res.HTTPResponse, res.Body, res.JSON202)
	if werr != nil && !refused(werr, cloudafrica.IsNotFound) {
		r.client.addWriteError(&resp.Diagnostics, action, werr)
		return
	}
	for {
		rule, err := findVIPRule(ctx, r.client.Client, vpcID, vipID, ruleID)
		switch {
		case err != nil && werr == nil:
			r.client.addAPIError(&resp.Diagnostics, action+
				": the removal was accepted but could not be confirmed, so apply again", err)
			return
		case err != nil:
			r.client.addAPIError(&resp.Diagnostics, action, err)
			return
		case rule == nil:
			return
		case werr != nil:
			// The delete answered 404, so no removal is queued.
			resp.Diagnostics.AddError(action+": could not delete",
				"The platform could not delete rule "+ruleID+" right now, although it still exists. Try again.")
			return
		}
		select {
		case <-ctx.Done():
			resp.Diagnostics.AddError(action+": the rule is still listed",
				"The removal of rule "+ruleID+" was accepted but has not been applied yet. Apply again later.")
			return
		case <-time.After(ruleGonePoll):
		}
	}
}

func (r *vipRuleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importIDs(ctx, req, resp, "<vpc_id>/<vip_id>/<rule_id>",
		[]string{"vpc_id", "vip_id", "id"}, []string{"vpc", "vip", "fw"})
}
