// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
)

var (
	_ datasource.DataSource                     = &sshKeyDataSource{}
	_ datasource.DataSourceWithConfigure        = &sshKeyDataSource{}
	_ datasource.DataSourceWithConfigValidators = &sshKeyDataSource{}
)

func NewSSHKeyDataSource() datasource.DataSource { return &sshKeyDataSource{} }

type sshKeyDataSource struct {
	client *providerData
}

func (d *sshKeyDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ssh_key"
}

func (d *sshKeyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := sshKeyDataSourceAttributes()
	attrs["id"] = schema.StringAttribute{
		MarkdownDescription: "Unique identifier of the SSH key. Set exactly one of `id` or `name`.",
		Optional:            true,
		Computed:            true,
	}
	attrs["name"] = schema.StringAttribute{
		MarkdownDescription: "Display name of the SSH key, matched exactly. Set exactly one of `id` or `name`. " +
			"If more than one key has this name, look it up by `id` instead.",
		Optional: true,
		Computed: true,
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up a single SSH key by `id` or by `name`.\n\n" + sshKeyLimits,
		Attributes:          attrs,
	}
}

func (d *sshKeyDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *sshKeyDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = dataFromProvider(req.ProviderData, &resp.Diagnostics)
}

func (d *sshKeyDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg sshKeyModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The API has no route for a single key.
	keys, err := listSSHKeys(ctx, d.client.Client)
	if err != nil {
		d.client.addSSHKeyError(&resp.Diagnostics, err)
		return
	}

	var dto *cloudafrica.PublicSshKeyDto
	if !cfg.ID.IsNull() {
		id := cfg.ID.ValueString()
		for _, k := range keys {
			if k.Id != nil && *k.Id == id {
				dto = &k
				break
			}
		}
		if dto == nil {
			resp.Diagnostics.AddAttributeError(path.Root("id"), fmt.Sprintf("No SSH key with id %q", id),
				"No SSH key visible to this token has this id.")
		}
	} else {
		dto = oneByName(&resp.Diagnostics, "SSH key", cfg.Name.ValueString(), keys,
			func(k cloudafrica.PublicSshKeyDto) *string { return k.Name })
	}
	if dto == nil {
		return
	}

	var state sshKeyModel
	state.setFromAPI(dto)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}
