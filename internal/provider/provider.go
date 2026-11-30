// Copyright IBM Corp. 2021, 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"os"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	envToken    = "CLOUDAFRICA_TOKEN"
	envEndpoint = "CLOUDAFRICA_ENDPOINT"

	defaultEndpoint = "https://api.cloudafrica.net"
)

var _ provider.Provider = &CloudAfricaProvider{}

// CloudAfricaProvider defines the provider implementation.
type CloudAfricaProvider struct {
	// version is set to the provider version on release, "dev" when the
	// provider is built and ran locally, and "test" when running acceptance
	// testing.
	version string
}

// CloudAfricaProviderModel describes the provider data model.
type CloudAfricaProviderModel struct {
	Endpoint types.String `tfsdk:"endpoint"`
	Token    types.String `tfsdk:"token"`
}

func (p *CloudAfricaProvider) Metadata(ctx context.Context, req provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "cloudafrica"
	resp.Version = p.version
}

func (p *CloudAfricaProvider) Schema(ctx context.Context, req provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage CloudAfrica infrastructure through the CloudAfrica public API.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				MarkdownDescription: "Base URL of the CloudAfrica API, without `/v1`. " +
					"May also be set with the `" + envEndpoint + "` environment variable. " +
					"Defaults to `" + defaultEndpoint + "`.",
				Optional: true,
			},
			"token": schema.StringAttribute{
				MarkdownDescription: "API token (`cak_…`), created in the customer portal. " +
					"May also be set with the `" + envToken + "` environment variable.",
				Optional:  true,
				Sensitive: true,
			},
		},
	}
}

func (p *CloudAfricaProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var data CloudAfricaProviderModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	endpoint := configOrEnv(data.Endpoint, envEndpoint)
	token := configOrEnv(data.Token, envToken)
	if endpoint == "" {
		endpoint = defaultEndpoint
	}
	if data.Endpoint.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Unknown CloudAfrica API endpoint",
			"The endpoint must be known when the provider is configured; it cannot depend on a value computed during apply.")
	}
	if data.Token.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Unknown CloudAfrica API token",
			"The token must be known when the provider is configured; it cannot depend on a value computed during apply.")
	} else if token == "" {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Missing CloudAfrica API token",
			"Set token in the provider block or the "+envToken+" environment variable.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	c, err := cloudafrica.New(endpoint, cloudafrica.StaticToken(token),
		cloudafrica.WithUserAgent("terraform-provider-cloudafrica/"+p.version))
	if err != nil {
		resp.Diagnostics.AddError("Invalid CloudAfrica provider configuration", err.Error())
		return
	}
	resp.DataSourceData = c
	resp.ResourceData = c
}

// configOrEnv prefers a configured value and falls back to the environment.
func configOrEnv(v types.String, env string) string {
	if !v.IsNull() && !v.IsUnknown() && v.ValueString() != "" {
		return v.ValueString()
	}
	return os.Getenv(env)
}

func (p *CloudAfricaProvider) Resources(ctx context.Context) []func() resource.Resource {
	return []func() resource.Resource{NewVPCResource}
}

func (p *CloudAfricaProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{NewVPCDataSource, NewVPCsDataSource}
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &CloudAfricaProvider{
			version: version,
		}
	}
}
