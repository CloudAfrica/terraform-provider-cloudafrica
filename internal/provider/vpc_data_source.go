package provider

import (
	"context"
	"fmt"

	"github.com/CloudAfrica/terraform-provider-cloudafrica/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource                     = &vpcDataSource{}
	_ datasource.DataSourceWithConfigure        = &vpcDataSource{}
	_ datasource.DataSourceWithConfigValidators = &vpcDataSource{}
)

func NewVPCDataSource() datasource.DataSource { return &vpcDataSource{} }

type vpcDataSource struct {
	client *client.Client
}

func (d *vpcDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vpc"
}

func vpcDataSourceAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": schema.StringAttribute{
			MarkdownDescription: "Unique identifier of the VPC.",
			Computed:            true,
		},
		"name": schema.StringAttribute{
			MarkdownDescription: "Display name of the VPC.",
			Computed:            true,
		},
		"description": schema.StringAttribute{
			MarkdownDescription: "Description of the VPC, if one was set.",
			Computed:            true,
		},
		"status": schema.StringAttribute{
			MarkdownDescription: "Lifecycle status of the VPC, for example `active`.",
			Computed:            true,
		},
		"dns_servers": schema.ListAttribute{
			MarkdownDescription: "IPv4 addresses of the DNS servers that servers in this VPC use.",
			Computed:            true,
			ElementType:         types.StringType,
		},
		"search_domain": schema.StringAttribute{
			MarkdownDescription: "DNS search domain that servers in this VPC use, if one is set.",
			Computed:            true,
		},
		"created_at": schema.StringAttribute{
			MarkdownDescription: "When the VPC was created, as an RFC 3339 timestamp.",
			Computed:            true,
		},
	}
}

func (d *vpcDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := vpcDataSourceAttributes()
	attrs["id"] = schema.StringAttribute{
		MarkdownDescription: "Unique identifier of the VPC. Set exactly one of `id` or `name`.",
		Optional:            true,
		Computed:            true,
	}
	attrs["name"] = schema.StringAttribute{
		MarkdownDescription: "Display name of the VPC, matched exactly. Set exactly one of `id` or `name`. " +
			"If more than one VPC has this name, look it up by `id` instead.",
		Optional: true,
		Computed: true,
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up a single VPC by `id` or by `name`.",
		Attributes:          attrs,
	}
}

func (d *vpcDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *vpcDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFromProviderData(req.ProviderData, &resp.Diagnostics)
}

func (d *vpcDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg vpcModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var dto *client.PublicVpcDto
	if !cfg.ID.IsNull() {
		got, err := getVPC(ctx, d.client, cfg.ID.ValueString())
		if err != nil {
			addAPIError(&resp.Diagnostics, "Reading VPC", err)
			return
		}
		dto = got
	} else {
		page, err := listVPCs(ctx, d.client)
		if err != nil {
			addAPIError(&resp.Diagnostics, "Listing VPCs", err)
			return
		}
		name := cfg.Name.ValueString()
		var matches []client.PublicVpcDto
		for _, v := range derefSlice(page.Data) {
			if v.Name != nil && *v.Name == name {
				matches = append(matches, v)
			}
		}
		switch len(matches) {
		case 0:
			summary := fmt.Sprintf("No VPC named %q", name)
			detail := "No VPC with exactly this name exists in your account."
			if page.NextCursor != nil && *page.NextCursor != "" {
				detail += " The list of VPCs returned by the API may be incomplete, so look the VPC up by `id` instead."
			}
			resp.Diagnostics.AddAttributeError(path.Root("name"), summary, detail)
			return
		case 1:
			dto = &matches[0]
		default:
			resp.Diagnostics.AddAttributeError(path.Root("name"), fmt.Sprintf("More than one VPC named %q", name),
				fmt.Sprintf("%d VPCs have this name. Look the VPC up by `id` instead.", len(matches)))
			return
		}
	}

	var state vpcModel
	state.setFromAPI(dto)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func derefSlice[T any](s *[]T) []T {
	if s == nil {
		return nil
	}
	return *s
}
