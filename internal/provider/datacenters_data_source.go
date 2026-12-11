// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &datacentersDataSource{}
	_ datasource.DataSourceWithConfigure = &datacentersDataSource{}
)

func NewDatacentersDataSource() datasource.DataSource { return &datacentersDataSource{} }

type datacentersDataSource struct {
	client *providerData
}

type datacentersModel struct {
	Datacenters []datacenterModel `tfsdk:"datacenters"`
}

type datacenterModel struct {
	Slug  types.String `tfsdk:"slug"`
	Label types.String `tfsdk:"label"`
}

func (d *datacentersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_datacenters"
}

func (d *datacentersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the datacenters that a new virtual machine can be placed in.\n\n" +
			"The token needs the `read:compute` scope.",
		Attributes: map[string]schema.Attribute{
			"datacenters": schema.ListNestedAttribute{
				MarkdownDescription: "The datacenters.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"slug": schema.StringAttribute{
						MarkdownDescription: "Identifier of the datacenter, as the API takes it when creating a virtual machine.",
						Computed:            true,
					},
					"label": schema.StringAttribute{
						MarkdownDescription: "Human-readable name of the datacenter.",
						Computed:            true,
					},
				}},
			},
		},
	}
}

func (d *datacentersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = dataFromProvider(req.ProviderData, &resp.Diagnostics)
}

func (d *datacentersDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	dcs, err := listDatacenters(ctx, d.client.Client)
	if err != nil {
		d.client.addAPIError(&resp.Diagnostics, "Listing datacenters", err)
		return
	}

	state := datacentersModel{Datacenters: []datacenterModel{}}
	for _, dc := range dcs {
		state.Datacenters = append(state.Datacenters,
			datacenterModel{Slug: optionalString(dc.Slug), Label: optionalString(dc.Label)})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// listDatacenters reads the datacenter list, which the API serves whole: the
// route takes no cursor, so a response that names a next page is refused.
func listDatacenters(ctx context.Context, c *cloudafrica.Client) ([]cloudafrica.PublicPlacementDatacenterDto, error) {
	r, err := c.API.ListPlacementGroupDatacentersWithResponse(ctx)
	if err != nil {
		return nil, err
	}
	if err := cloudafrica.CheckResponse(r.HTTPResponse, r.Body); err != nil {
		return nil, err
	}
	if r.JSON200 == nil || r.JSON200.Data == nil {
		return nil, errors.New("the API returned no datacenter list in its response")
	}
	if next := r.JSON200.NextCursor; next != nil && *next != "" {
		return nil, errors.New("the API returned only part of the datacenter list")
	}
	return *r.JSON200.Data, nil
}
