// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
)

var (
	_ datasource.DataSource              = &sshKeysDataSource{}
	_ datasource.DataSourceWithConfigure = &sshKeysDataSource{}
)

func NewSSHKeysDataSource() datasource.DataSource { return &sshKeysDataSource{} }

type sshKeysDataSource struct {
	client *providerData
}

type sshKeysModel struct {
	SSHKeys []sshKeyModel `tfsdk:"ssh_keys"`
}

func (d *sshKeysDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ssh_keys"
}

func (d *sshKeysDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists SSH keys.\n\n" + sshKeyLimits,
		Attributes: map[string]schema.Attribute{
			"ssh_keys": schema.ListNestedAttribute{
				MarkdownDescription: "The SSH keys of the token's own user.",
				Computed:            true,
				NestedObject:        schema.NestedAttributeObject{Attributes: sshKeyDataSourceAttributes()},
			},
		},
	}
}

func (d *sshKeysDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = dataFromProvider(req.ProviderData, &resp.Diagnostics)
}

func (d *sshKeysDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	keys, err := listSSHKeys(ctx, d.client.Client)
	if err != nil {
		d.client.addSSHKeyError(&resp.Diagnostics, err)
		return
	}

	state := sshKeysModel{SSHKeys: []sshKeyModel{}}
	for _, k := range keys {
		var m sshKeyModel
		m.setFromAPI(&k)
		state.SSHKeys = append(state.SSHKeys, m)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}
