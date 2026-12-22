// Copyright IBM Corp. 2021, 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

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
	Endpoint  types.String `tfsdk:"endpoint"`
	Token     types.String `tfsdk:"token"`
	Elevation types.String `tfsdk:"elevation"`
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
					"It must use `https`, except for `localhost` or a loopback IP address. " +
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
			"elevation": schema.StringAttribute{
				MarkdownDescription: "Pairing secret (`cae_…`) printed by `ca auth elevate`. A personal API token " +
					"needs it, paired and within the elevation window, for protected actions such as deleting a VM or a VPC. " +
					"Run `ca auth elevate` with `" + envToken + "` set to this provider's token, and `" + envEndpoint +
					"` set to `endpoint` if that is not the default. " +
					"A service-account token needs no pairing, but cannot create or delete a VPC. " +
					"May also be set with the `" + envElevation + "` environment variable.",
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
	elevation := configOrEnv(data.Elevation, envElevation)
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
	if plainHTTPToRemote(endpoint) {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Insecure CloudAfrica API endpoint",
			"Credentials are only sent over https, or over http to localhost or a loopback IP address. "+
				"Change endpoint or the "+envEndpoint+" environment variable.")
	}
	// The value is a secret: no diagnostic may repeat it.
	if data.Elevation.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("elevation"), "Unknown CloudAfrica elevation secret",
			"The elevation secret must be known when the provider is configured; it cannot depend on a value computed during apply.")
	} else if elevation != "" && !wellFormedElevation(elevation) {
		resp.Diagnostics.AddAttributeError(path.Root("elevation"), "Invalid CloudAfrica elevation secret",
			"elevation, or the "+envElevation+" environment variable, must be "+elevationPrefix+
				" followed by at least "+strconv.Itoa(elevationMinRandom)+
				" base64url characters, as `ca auth elevate` prints it.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	opts := []cloudafrica.Option{cloudafrica.WithUserAgent("terraform-provider-cloudafrica/" + p.version)}
	if elevation != "" {
		opts = append(opts, cloudafrica.WithTransport(elevationTransport{base: http.DefaultTransport, secret: elevation}))
	}
	c, err := cloudafrica.New(endpoint, cloudafrica.StaticToken(token), opts...)
	if err != nil {
		resp.Diagnostics.AddError("Invalid CloudAfrica provider configuration", err.Error())
		return
	}
	pd := &providerData{Client: c, elevated: elevation != ""}
	resp.DataSourceData = pd
	resp.ResourceData = pd
}

// plainHTTPToRemote reports whether requests to endpoint would carry
// credentials over a network unencrypted. "localhost" is matched exactly: the
// default transport may send any other spelling through an HTTP proxy.
func plainHTTPToRemote(endpoint string) bool {
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || u.Scheme != "http" {
		return false
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	return host != "localhost" && (ip == nil || !ip.IsLoopback())
}

// configOrEnv prefers a configured value and falls back to the environment.
func configOrEnv(v types.String, env string) string {
	if !v.IsNull() && !v.IsUnknown() && v.ValueString() != "" {
		return v.ValueString()
	}
	return os.Getenv(env)
}

func (p *CloudAfricaProvider) Resources(ctx context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewVMResource, NewVMFirewallRuleResource, NewVPCResource, NewPlacementGroupResource,
		NewVIPResource, NewVIPMemberResource, NewVIPPublicIPResource, NewVIPFirewallRuleResource,
	}
}

func (p *CloudAfricaProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewDatacentersDataSource,
		NewOSImagesDataSource,
		NewSSHKeyDataSource,
		NewSSHKeysDataSource,
		NewVPCDataSource,
		NewVPCsDataSource,
	}
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &CloudAfricaProvider{
			version: version,
		}
	}
}
