// Copyright IBM Corp. 2021, 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// configure runs the provider's Configure with the given attribute values; a
// nil pointer is null and unknown marks the value unknown.
func configure(t *testing.T, endpoint, token *string, unknown ...string) *provider.ConfigureResponse {
	t.Helper()
	return configureElevated(t, endpoint, token, nil, unknown...)
}

func configureElevated(t *testing.T, endpoint, token, elevation *string, unknown ...string) *provider.ConfigureResponse {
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
		"endpoint": tftypes.String, "token": tftypes.String, "elevation": tftypes.String,
	}}, map[string]tftypes.Value{
		"endpoint": val("endpoint", endpoint), "token": val("token", token), "elevation": val("elevation", elevation),
	})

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
	if _, ok := resp.ResourceData.(*providerData); !ok {
		t.Errorf("ResourceData = %T", resp.ResourceData)
	}
	if _, ok := resp.DataSourceData.(*providerData); !ok {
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

// configured is what a successful configure handed to resources.
func configured(t *testing.T, resp *provider.ConfigureResponse) *providerData {
	t.Helper()
	if resp.Diagnostics.HasError() {
		t.Fatal(errorSummaries(resp))
	}
	d, ok := resp.ResourceData.(*providerData)
	if !ok {
		t.Fatalf("ResourceData = %T", resp.ResourceData)
	}
	return d
}

func configuredClient(t *testing.T, resp *provider.ConfigureResponse) *cloudafrica.Client {
	t.Helper()
	return configured(t, resp).Client
}

// configuredServer is the base URL the configured client sends requests to.
func configuredServer(t *testing.T, resp *provider.ConfigureResponse) string {
	t.Helper()
	c := configuredClient(t, resp)
	gen, ok := c.API.ClientInterface.(*cloudafrica.Gen)
	if !ok {
		t.Fatalf("generated client = %T", c.API.ClientInterface)
	}
	return strings.TrimRight(gen.Server, "/")
}

func TestConfigureEndpointPrecedence(t *testing.T) {
	for name, tc := range map[string]struct {
		attr *string
		env  string
		want string
	}{
		"default":                {nil, "", "https://api.cloudafrica.net"},
		"empty attribute":        {ptr(""), "", "https://api.cloudafrica.net"},
		"environment":            {nil, "https://env.example.test", "https://env.example.test"},
		"attribute over the env": {ptr("https://attr.example.test"), "https://env.example.test", "https://attr.example.test"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(envEndpoint, tc.env)
			t.Setenv(envToken, "cak_env")
			if got := configuredServer(t, configure(t, tc.attr, nil)); got != tc.want {
				t.Errorf("server = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestConfigureRequiresToken(t *testing.T) {
	t.Setenv(envEndpoint, "")
	t.Setenv(envToken, "")
	resp := configure(t, nil, nil)
	if got := errorSummaries(resp); got != "Missing CloudAfrica API token" {
		t.Errorf("errors = %q", got)
	}
	if resp.ResourceData != nil {
		t.Error("client configured despite errors")
	}
}

func TestConfiguredClientSendsTokenAndUserAgent(t *testing.T) {
	var auth, agent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, agent = r.Header.Get("Authorization"), r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"vpc-1"}`))
	}))
	defer srv.Close()
	c := configuredClient(t, configure(t, ptr(srv.URL), ptr("cak_x")))
	if _, err := getVPC(context.Background(), c, "vpc-1"); err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer cak_x" {
		t.Errorf("Authorization = %q", auth)
	}
	if !strings.HasPrefix(agent, "terraform-provider-cloudafrica/test cloudafrica-go/") {
		t.Errorf("User-Agent = %q", agent)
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

func TestConfigureRequiresTLSOffLoopback(t *testing.T) {
	t.Setenv(envElevation, "")
	for endpoint, allowed := range map[string]bool{
		"https://api.example.test":      true,
		"http://127.0.0.1:8080":         true,
		"http://[::1]:8080":             true,
		"http://localhost:8080":         true,
		"http://LocalHost:8080":         false,
		"http://api.example.test":       false,
		" http://api.example.test ":     false,
		"http://10.0.0.1":               false,
		"http://localhost.example.test": false,
		"http://127.0.0.1.example.test": false,
	} {
		t.Run(endpoint, func(t *testing.T) {
			resp := configure(t, ptr(endpoint), ptr("cak_x"))
			want := "Insecure CloudAfrica API endpoint"
			if allowed {
				want = ""
			}
			if got := errorSummaries(resp); got != want {
				t.Errorf("errors = %q, want %q", got, want)
			}
			if configured := resp.ResourceData != nil; configured != allowed {
				t.Errorf("client configured = %v", configured)
			}
		})
	}
}

func TestConfigureRequiresTLSForTheEnvironmentEndpoint(t *testing.T) {
	t.Setenv(envElevation, "")
	t.Setenv(envEndpoint, "http://api.example.test")
	resp := configure(t, nil, ptr("cak_x"))
	if got := errorSummaries(resp); got != "Insecure CloudAfrica API endpoint" {
		t.Errorf("errors = %q", got)
	}
	if resp.ResourceData != nil {
		t.Error("client configured despite errors")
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
