// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type sshKeyModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	PublicKey   types.String `tfsdk:"public_key"`
	Fingerprint types.String `tfsdk:"fingerprint"`
}

func (m *sshKeyModel) setFromAPI(dto *cloudafrica.PublicSshKeyDto) {
	m.ID = optionalString(dto.Id)
	m.Name = optionalString(dto.Name)
	m.PublicKey = optionalString(dto.PublicKey)
	m.Fingerprint = optionalString(dto.Fingerprint)
}

func sshKeyDataSourceAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id": schema.StringAttribute{
			MarkdownDescription: "Unique identifier of the SSH key.",
			Computed:            true,
		},
		"name": schema.StringAttribute{
			MarkdownDescription: "Display name of the SSH key.",
			Computed:            true,
		},
		"public_key": schema.StringAttribute{
			MarkdownDescription: "The public key.",
			Computed:            true,
		},
		"fingerprint": schema.StringAttribute{
			MarkdownDescription: "Fingerprint of the public key.",
			Computed:            true,
		},
	}
}

// sshKeyLimits is what both SSH key data sources say about who can read what.
const sshKeyLimits = "Only the SSH keys of the token's own user are visible, and the token needs the " +
	"`read:ssh-keys` scope. A service-account token cannot read SSH keys: paste key ids instead."

func listSSHKeys(ctx context.Context, c *cloudafrica.Client) ([]cloudafrica.PublicSshKeyDto, error) {
	return allPages(func(cursor *string, limit int) (*[]cloudafrica.PublicSshKeyDto, *string, error) {
		r, err := c.API.ListSshKeysWithResponse(ctx, &cloudafrica.ListSshKeysParams{Cursor: cursor, Limit: &limit})
		if err != nil {
			return nil, nil, err
		}
		if err := cloudafrica.CheckResponse(r.HTTPResponse, r.Body); err != nil {
			return nil, nil, err
		}
		if r.JSON200 == nil {
			return nil, nil, errors.New("the API returned no SSH key list in its response")
		}
		return r.JSON200.Data, r.JSON200.NextCursor, nil
	})
}

// addSSHKeyError is addAPIError for the SSH key list. A service-account token
// cannot hold the scope the list needs, so the usual advice to add the scope
// does not work for it and the diagnostic also says what does.
func (d *providerData) addSSHKeyError(diags *diag.Diagnostics, err error) {
	summary, detail := describeAPIError(err, d.elevated)
	var ae *cloudafrica.APIError
	if errors.As(err, &ae) && (ae.Slug() == "insufficient-scope" || ae.Slug() == "forbidden") {
		detail += "\n\nSSH keys belong to a user, so a service-account token cannot be given access to them. " +
			"With one, paste the key ids into `ssh_key_ids`, or use a personal API token."
	}
	diags.AddError("Listing SSH keys: "+summary, detail)
}
