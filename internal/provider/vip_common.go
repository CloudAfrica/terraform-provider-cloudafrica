// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

const vipTimeout = 10 * time.Minute

// untrimmed refuses outer space, which the platform strips.
var untrimmed = stringvalidator.RegexMatches(regexp.MustCompile(`(?s)^(\S(.*\S)?)?$`),
	"must not start or end with a space")

// shortIDPattern matches a public short id with prefix.
func shortIDPattern(prefix string) *regexp.Regexp {
	return regexp.MustCompile("^" + prefix + "_[a-z0-9]+$")
}

func shortIDHint(prefix string) string {
	return "must be a short id such as " + prefix + "_..., as the API reports it. For a VM imported by " +
		"its long id, remove it from state and import it by the short id"
}

// vpcAttribute is the VPC of a VIP, or of something on one. It is create-only
// without the replace on an unknown id that refAttribute has: a VIP refuses the
// change only at apply, by which time its public IP would be gone.
func vpcAttribute(resourceType string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: "VPC the VIP is in.",
		Required:            true,
		Validators: []validator.String{
			stringvalidator.RegexMatches(shortIDPattern("vpc"), shortIDHint("vpc")),
		},
		PlanModifiers: []planmodifier.String{createOnly(resourceType)},
	}
}

// refAttribute is a create-only argument holding the short id of another
// resource. An id unknown until apply replaces this one.
func refAttribute(resourceType, prefix, description string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: description,
		Required:            true,
		Validators: []validator.String{
			stringvalidator.RegexMatches(shortIDPattern(prefix), shortIDHint(prefix)),
		},
		PlanModifiers: []planmodifier.String{ruleVMID{createOnlyString{resourceType: resourceType}}},
	}
}

func computedID(description string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: description,
		Computed:            true,
		PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

// importIDs splits an import id into one attribute per prefix, in order.
func importIDs(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
	format string, attributes, prefixes []string) {
	parts := strings.Split(req.ID, "/")
	valid := len(parts) == len(attributes)
	for i := 0; valid && i < len(parts); i++ {
		valid = shortIDPattern(prefixes[i]).MatchString(parts[i])
	}
	if !valid {
		resp.Diagnostics.AddError("Invalid import id", "Use "+format+", with short ids.")
		return
	}
	for i, name := range attributes {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), parts[i])...)
	}
}

// findVIP returns the VIP, or nil when it is not listed.
func findVIP(ctx context.Context, c *cloudafrica.Client, vipID string) (*cloudafrica.PublicVipDto, error) {
	vips, err := allPages(func(cursor *string, limit int) (*[]cloudafrica.PublicVipDto, *string, error) {
		r, err := c.API.ListVipsWithResponse(ctx, &cloudafrica.ListVipsParams{Cursor: cursor, Limit: &limit})
		if err != nil {
			return nil, nil, err
		}
		if err := cloudafrica.CheckResponse(r.HTTPResponse, r.Body); err != nil {
			return nil, nil, err
		}
		if r.JSON200 == nil {
			return nil, nil, errors.New("the API returned no list of VIPs")
		}
		return r.JSON200.Data, r.JSON200.NextCursor, nil
	})
	if err != nil {
		return nil, err
	}
	for i := range vips {
		if deref(vips[i].Id) == vipID {
			return &vips[i], nil
		}
	}
	return nil, nil
}

// findVPCVIP is findVIP, refusing a VIP that is not in vpcID. The VIP's own
// write routes name the VPC, so a wrong one would fail each of them.
func findVPCVIP(ctx context.Context, c *cloudafrica.Client, vpcID, vipID string) (*cloudafrica.PublicVipDto, error) {
	vip, err := findVIP(ctx, c, vipID)
	if err == nil && vip != nil && deref(vip.VpcId) != vpcID {
		return nil, errors.New("VIP " + vipID + " is in VPC " + deref(vip.VpcId) + ", not " + vpcID)
	}
	return vip, err
}

// lockVIP bounds a write and takes the VIP's lock for it.
func (d *providerData) lockVIP(ctx context.Context, vipID string) (context.Context, func(), error) {
	ctx, cancel := context.WithTimeout(ctx, vipTimeout)
	unlock, err := d.vipLocks.lock(ctx, vipID)
	if err != nil {
		cancel()
		return ctx, nil, err
	}
	return ctx, func() { unlock(); cancel() }, nil
}

// addUnconfirmed reports a failed create, saying to import first when the write
// may still take effect.
func (d *providerData) addUnconfirmed(diags *diag.Diagnostics, action string, err *writeError, importFirst string) {
	if !err.unconfirmed() {
		d.addAPIError(diags, action, err.err)
		return
	}
	diags.AddError(action+": could not confirm the result", err.describe()+"\n\n"+importFirst)
}
