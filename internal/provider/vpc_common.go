package provider

import (
	"context"
	"errors"
	"strings"
	"time"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// vpcModel is the state of a VPC in the resource and in both data sources.
type vpcModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Description  types.String `tfsdk:"description"`
	Status       types.String `tfsdk:"status"`
	DNSServers   types.List   `tfsdk:"dns_servers"`
	SearchDomain types.String `tfsdk:"search_domain"`
	CreatedAt    types.String `tfsdk:"created_at"`
}

func (m *vpcModel) setFromAPI(dto *cloudafrica.PublicVpcDto) {
	m.ID = optionalString(dto.Id)
	m.Name = optionalString(dto.Name)
	m.Description = optionalString(dto.Description)
	m.Status = optionalString(dto.Status)
	m.SearchDomain = optionalString(dto.SearchDomain)
	m.DNSServers = types.ListValueMust(types.StringType, splitDNSServers(dto.DnsServers))
	m.CreatedAt = types.StringNull()
	if dto.CreatedAt != nil {
		m.CreatedAt = types.StringValue(dto.CreatedAt.UTC().Format(time.RFC3339))
	}
}

func optionalString(s *string) types.String {
	if s == nil || *s == "" {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// splitDNSServers turns the API's comma-separated list into list elements.
func splitDNSServers(s *string) []attr.Value {
	out := []attr.Value{}
	if s == nil {
		return out
	}
	for _, part := range strings.Split(*s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, types.StringValue(part))
		}
	}
	return out
}

func getVPC(ctx context.Context, c *cloudafrica.Client, id string) (*cloudafrica.PublicVpcDto, error) {
	r, err := c.API.GetVpcWithResponse(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := cloudafrica.CheckResponse(r.HTTPResponse, r.Body); err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, errors.New("the API returned no VPC in its response")
	}
	return r.JSON200, nil
}

func listVPCs(ctx context.Context, c *cloudafrica.Client) ([]cloudafrica.PublicVpcDto, error) {
	return allPages(func(cursor *string, limit int) (*[]cloudafrica.PublicVpcDto, *string, error) {
		r, err := c.API.ListVpcsWithResponse(ctx, &cloudafrica.ListVpcsParams{Cursor: cursor, Limit: &limit})
		if err != nil {
			return nil, nil, err
		}
		if err := cloudafrica.CheckResponse(r.HTTPResponse, r.Body); err != nil {
			return nil, nil, err
		}
		if r.JSON200 == nil {
			return nil, nil, errors.New("the API returned no VPC list in its response")
		}
		return r.JSON200.Data, r.JSON200.NextCursor, nil
	})
}

// clientFromProviderData extracts the configured client, or reports why it is
// missing. A nil value is normal before the provider is configured.
func clientFromProviderData(data any, diags *diag.Diagnostics) *cloudafrica.Client {
	if data == nil {
		return nil
	}
	c, ok := data.(*cloudafrica.Client)
	if !ok {
		diags.AddError("Unexpected provider data type", "Expected *cloudafrica.Client; this is a bug in the provider.")
	}
	return c
}
