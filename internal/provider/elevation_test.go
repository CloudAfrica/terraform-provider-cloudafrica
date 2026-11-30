// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

var testSecret = elevationPrefix + strings.Repeat("A", elevationMinRandom-2) + "-_"

// sentElevation configures the provider and reports the elevation header of one request.
func sentElevation(t *testing.T, attr *string) []string {
	t.Helper()
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Values(elevationHeader)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"vpc-1"}`))
	}))
	t.Cleanup(srv.Close)
	data := configured(t, configureElevated(t, ptr(srv.URL), ptr("cak_x"), attr))
	if _, err := getVPC(context.Background(), data.Client, "vpc-1"); err != nil {
		t.Fatal(err)
	}
	if want := len(got) > 0; data.elevated != want {
		t.Errorf("elevated = %v, but header sent = %v", data.elevated, want)
	}
	return got
}

func TestElevationHeader(t *testing.T) {
	other := elevationPrefix + strings.Repeat("b", elevationMinRandom)
	// Written out, so that a change to the alphabet constant shows.
	every := elevationPrefix + "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	for name, tc := range map[string]struct {
		attr *string
		env  string
		want string
	}{
		"unset":                  {nil, "", ""},
		"empty attribute":        {ptr(""), "", ""},
		"attribute":              {ptr(testSecret), "", testSecret},
		"environment":            {nil, testSecret, testSecret},
		"attribute over the env": {ptr(testSecret), other, testSecret},
		"longer than the least":  {ptr(other + "b"), "", other + "b"},
		"every base64url byte":   {ptr(every), "", every},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(envElevation, tc.env)
			if got := strings.Join(sentElevation(t, tc.attr), ","); got != tc.want {
				t.Errorf("header = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestElevationIsNotSentToAnotherOrigin(t *testing.T) {
	t.Setenv(envElevation, "")
	reached := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	t.Cleanup(other.Close)
	srv := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	t.Cleanup(srv.Close)
	data := configured(t, configureElevated(t, ptr(srv.URL), ptr("cak_x"), ptr(testSecret)))
	_, err := getVPC(context.Background(), data.Client, "vpc-1")
	if err == nil || !strings.Contains(err.Error(), "refusing request to") || reached {
		t.Errorf("err = %v, other origin reached = %v", err, reached)
	}
}

func TestConfigureRefusesAMalformedElevation(t *testing.T) {
	short := elevationPrefix + strings.Repeat("A", elevationMinRandom-1)
	for name, v := range map[string]string{
		"too short":        short,
		"no prefix":        strings.Repeat("A", 60),
		"another prefix":   "cak_" + strings.Repeat("A", 60),
		"bad character":    short + "+",
		"trailing newline": testSecret + "\n",
		"leading space":    " " + testSecret,
	} {
		for _, fromEnv := range []bool{false, true} {
			t.Run(name, func(t *testing.T) {
				attr := &v
				t.Setenv(envElevation, "")
				if fromEnv {
					attr = nil
					t.Setenv(envElevation, v)
				}
				resp := configureElevated(t, nil, ptr("cak_x"), attr)
				if got := errorSummaries(resp); got != "Invalid CloudAfrica elevation secret" {
					t.Fatalf("errors = %q", got)
				}
				if d := resp.Diagnostics.Errors()[0].Detail(); strings.Contains(d, strings.TrimSpace(v)) {
					t.Errorf("detail repeats the value: %q", d)
				}
				if resp.ResourceData != nil {
					t.Error("client configured despite errors")
				}
			})
		}
	}
}

func TestConfigureRefusesAnUnknownElevation(t *testing.T) {
	t.Setenv(envElevation, testSecret)
	got := errorSummaries(configure(t, nil, ptr("cak_x"), "elevation"))
	if got != "Unknown CloudAfrica elevation secret" {
		t.Errorf("errors = %q", got)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestElevationTransportDoesNotMutateTheRequest(t *testing.T) {
	var sent *http.Request
	rt := elevationTransport{secret: testSecret, base: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		sent = r
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	})}
	req := httptest.NewRequest(http.MethodGet, "https://api.example.test/v1/vpcs", nil)
	res, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if req.Header.Get(elevationHeader) != "" {
		t.Error("the caller's request was changed")
	}
	if got := sent.Header.Get(elevationHeader); got != testSecret {
		t.Errorf("sent header = %q", got)
	}
}

func TestElevationIsSensitive(t *testing.T) {
	var sr provider.SchemaResponse
	New("test")().Schema(context.Background(), provider.SchemaRequest{}, &sr)
	if !sr.Schema.Attributes["elevation"].IsSensitive() {
		t.Error("elevation attribute is not sensitive")
	}
}

func TestAccVPC_deleteNeedsPairing(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	env.fake.RequirePairing(testSecret)
	name := randomName()
	var id string
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: vpcConfig(env, name, ""), Check: captureID(&id)},
			{
				Config:      vpcConfig(env, name, ""),
				Destroy:     true,
				ExpectError: regexp.MustCompile(`CLOUDAFRICA_ELEVATION=\$\(ca\s+auth\s+elevate\)`),
			},
			{
				// A secret that is not paired, as after the window ends.
				PreConfig:   func() { t.Setenv(envElevation, elevationPrefix+strings.Repeat("z", elevationMinRandom)) },
				Config:      vpcConfig(env, name, ""),
				Destroy:     true,
				ExpectError: regexp.MustCompile(`the\s+elevation\s+window\s+may\s+have\s+ended`),
			},
			{
				PreConfig: func() {
					if ids := env.fake.VPCIDs(); len(ids) != 1 || ids[0] != id {
						t.Errorf("after refused deletes the API holds %v, want [%s]", ids, id)
					}
					t.Setenv(envElevation, testSecret)
				},
				Config: vpcConfig(env, name, ""),
			},
		},
		CheckDestroy: func(*terraform.State) error {
			if ids := env.fake.VPCIDs(); len(ids) != 0 {
				return fmt.Errorf("VPCs left: %v", ids)
			}
			return nil
		},
	})
}
