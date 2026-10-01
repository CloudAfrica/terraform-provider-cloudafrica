package provider

import (
	"context"

	"github.com/CloudAfrica/terraform-provider-cloudafrica/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
)

var (
	_ datasource.DataSource              = &vpcsDataSource{}
	_ datasource.DataSourceWithConfigure = &vpcsDataSource{}
)

func NewVPCsDataSource() datasource.DataSource { return &vpcsDataSource{} }

type vpcsDataSource struct {
	client *client.Client
}

type vpcsModel struct {
	VPCs []vpcModel `tfsdk:"vpcs"`
}

func (d *vpcsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vpcs"
}

func (d *vpcsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the VPCs in your account.",
		Attributes: map[string]schema.Attribute{
			"vpcs": schema.ListNestedAttribute{
				MarkdownDescription: "The VPCs in your account.",
				Computed:            true,
				NestedObject:        schema.NestedAttributeObject{Attributes: vpcDataSourceAttributes()},
			},
		},
	}
}

func (d *vpcsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *vpcsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	page, err := listVPCs(ctx, d.client)
	if err != nil {
		addAPIError(&resp.Diagnostics, "Listing VPCs", err)
		return
	}
	if page.NextCursor != nil && *page.NextCursor != "" {
		resp.Diagnostics.AddWarning("The list of VPCs may be incomplete",
			"The API reported more VPCs than it returned in one response. Some VPCs may be missing from this list.")
	}

	state := vpcsModel{VPCs: []vpcModel{}}
	for _, v := range derefSlice(page.Data) {
		var m vpcModel
		m.setFromAPI(&v)
		state.VPCs = append(state.VPCs, m)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}
