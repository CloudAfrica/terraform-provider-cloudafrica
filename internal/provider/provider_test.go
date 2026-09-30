// Copyright IBM Corp. 2021, 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/CloudAfrica/terraform-provider-cloudafrica/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// configure runs the provider's Configure with the given attribute values; a
// nil pointer is null and unknown marks the value unknown.
func configure(t *testing.T, endpoint, token *string, unknown ...string) *provider.ConfigureResponse {
	t.Helper()
	p := New("test")()
	var sr provider.SchemaResponse
	p.Schema(context.Background(), provider.SchemaRequest{}, &sr)

	val := func(name string, s *string) tftypes.Value {
		for _, u := range unknown {
			if u == name {
				return tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
			}
		}
		if s == nil {
			return tftypes.NewValue(tftypes.String, nil)
		}
		return tftypes.NewValue(tftypes.String, *s)
	}
	raw := tftypes.NewValue(tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"endpoint": tftypes.String, "token": tftypes.String,
	}}, map[string]tftypes.Value{"endpoint": val("endpoint", endpoint), "token": val("token", token)})

	var resp provider.ConfigureResponse
	p.Configure(context.Background(), provider.ConfigureRequest{
		Config: tfsdk.Config{Schema: sr.Schema, Raw: raw},
	}, &resp)
	return &resp
}

func ptr(s string) *string { return &s }

func errorSummaries(resp *provider.ConfigureResponse) string {
	var s []string
	for _, d := range resp.Diagnostics.Errors() {
		s = append(s, d.Summary())
	}
	return strings.Join(s, "; ")
}

func TestConfigureFromAttributes(t *testing.T) {
	t.Setenv(envEndpoint, "")
	t.Setenv(envToken, "")
	resp := configure(t, ptr("https://api.example.test"), ptr("cak_x"))
	if resp.Diagnostics.HasError() {
		t.Fatal(errorSummaries(resp))
	}
	if _, ok := resp.ResourceData.(*client.Client); !ok {
		t.Errorf("ResourceData = %T", resp.ResourceData)
	}
	if _, ok := resp.DataSourceData.(*client.Client); !ok {
		t.Errorf("DataSourceData = %T", resp.DataSourceData)
	}
}

func TestConfigureFallsBackToEnvironment(t *testing.T) {
	t.Setenv(envEndpoint, "https://api.example.test")
	t.Setenv(envToken, "cak_env")
	if resp := configure(t, nil, nil); resp.Diagnostics.HasError() {
		t.Fatal(errorSummaries(resp))
	}
}

func TestConfigureRequiresEndpointAndTokenWithNoDefault(t *testing.T) {
	t.Setenv(envEndpoint, "")
	t.Setenv(envToken, "")
	resp := configure(t, nil, nil)
	got := errorSummaries(resp)
	if !strings.Contains(got, "Missing CloudAfrica API endpoint") || !strings.Contains(got, "Missing CloudAfrica API token") {
		t.Errorf("errors = %q", got)
	}
	if resp.ResourceData != nil {
		t.Error("client configured despite errors")
	}
}

func TestConfigureRefusesUnknownValues(t *testing.T) {
	t.Setenv(envEndpoint, "https://api.example.test")
	t.Setenv(envToken, "cak_env")
	got := errorSummaries(configure(t, nil, nil, "endpoint", "token"))
	if !strings.Contains(got, "Unknown CloudAfrica API endpoint") || !strings.Contains(got, "Unknown CloudAfrica API token") {
		t.Errorf("errors = %q", got)
	}
}

func TestConfigureRejectsMalformedEndpoint(t *testing.T) {
	got := errorSummaries(configure(t, ptr("api.example.test"), ptr("cak_x")))
	if !strings.Contains(got, "Invalid CloudAfrica provider configuration") {
		t.Errorf("errors = %q", got)
	}
}

func TestTokenIsSensitive(t *testing.T) {
	var sr provider.SchemaResponse
	New("test")().Schema(context.Background(), provider.SchemaRequest{}, &sr)
	if !sr.Schema.Attributes["token"].IsSensitive() {
		t.Error("token attribute is not sensitive")
	}
}
