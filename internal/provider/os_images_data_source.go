// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = &osImagesDataSource{}
	_ datasource.DataSourceWithConfigure = &osImagesDataSource{}
)

func NewOSImagesDataSource() datasource.DataSource { return &osImagesDataSource{} }

type osImagesDataSource struct {
	client *providerData
}

type osImagesModel struct {
	OSImages []osImageModel `tfsdk:"os_images"`
}

type osImageModel struct {
	ID             types.String `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	OS             types.String `tfsdk:"os"`
	Version        types.String `tfsdk:"version"`
	Description    types.String `tfsdk:"description"`
	MinVCPUs       types.Int64  `tfsdk:"min_vcpus"`
	MinRAMMiB      types.Int64  `tfsdk:"min_ram_mib"`
	MinDiskGib     types.Int64  `tfsdk:"min_disk_gib"`
	RequiresSSHKey types.Bool   `tfsdk:"requires_ssh_key"`
}

func (d *osImagesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_os_images"
}

func (d *osImagesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(description string) schema.StringAttribute {
		return schema.StringAttribute{MarkdownDescription: description, Computed: true}
	}
	num := func(description string) schema.Int64Attribute {
		return schema.Int64Attribute{MarkdownDescription: description, Computed: true}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the operating system images that a new virtual machine can be created from.\n\n" +
			"The token needs the `read:compute` scope.",
		Attributes: map[string]schema.Attribute{
			"os_images": schema.ListNestedAttribute{
				MarkdownDescription: "The images.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":           str("Identifier of the image, as `cloudafrica_vm.os_image_id` takes it."),
					"name":         str("Name of the image."),
					"os":           str("Operating system of the image."),
					"version":      str("Operating system version."),
					"description":  str("Description of the image."),
					"min_vcpus":    num("Fewest vCPUs a virtual machine with this image can have."),
					"min_ram_mib":  num("Least memory, in MiB, a virtual machine with this image can have."),
					"min_disk_gib": num("Smallest boot disk, in GiB, a virtual machine with this image can have."),
					"requires_ssh_key": schema.BoolAttribute{
						MarkdownDescription: "Whether creating a virtual machine with this image needs `ssh_key_ids`.",
						Computed:            true,
					},
				}},
			},
		},
	}
}

func (d *osImagesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = dataFromProvider(req.ProviderData, &resp.Diagnostics)
}

func (d *osImagesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	images, err := allPages(func(cursor *string, limit int) (*[]cloudafrica.PublicOsImageDto, *string, error) {
		r, err := d.client.API.ListOsImagesWithResponse(ctx,
			&cloudafrica.ListOsImagesParams{Cursor: cursor, Limit: &limit})
		if err != nil {
			return nil, nil, err
		}
		if err := cloudafrica.CheckResponse(r.HTTPResponse, r.Body); err != nil {
			return nil, nil, err
		}
		if r.JSON200 == nil {
			return nil, nil, nil
		}
		return r.JSON200.Data, r.JSON200.NextCursor, nil
	})
	if err != nil {
		d.client.addAPIError(&resp.Diagnostics, "Listing OS images", err)
		return
	}

	state := osImagesModel{OSImages: []osImageModel{}}
	for _, i := range images {
		state.OSImages = append(state.OSImages, osImageModel{
			ID:             optionalString(i.Id),
			Name:           optionalString(i.Name),
			OS:             optionalString(i.Os),
			Version:        optionalString(i.Version),
			Description:    optionalString(i.Description),
			MinVCPUs:       optionalInt32(i.MinVcpus),
			MinRAMMiB:      optionalInt32(i.MinRamMib),
			MinDiskGib:     optionalInt32(i.MinDiskGib),
			RequiresSSHKey: types.BoolPointerValue(i.RequiresSshKey),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func optionalInt32(v *int32) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}
