// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccDatacentersDataSource_lists(t *testing.T) {
	env := newAccEnv(t)
	check := resource.TestMatchResourceAttr("data.cloudafrica_datacenters.all", "datacenters.#",
		regexp.MustCompile(`^[1-9]`))
	if env.fake != nil {
		check = resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr("data.cloudafrica_datacenters.all", "datacenters.#", "2"),
			resource.TestCheckResourceAttr("data.cloudafrica_datacenters.all", "datacenters.0.slug", "jb1"),
			resource.TestCheckResourceAttr("data.cloudafrica_datacenters.all", "datacenters.0.label", "Johannesburg 1"),
			resource.TestCheckResourceAttr("data.cloudafrica_datacenters.all", "datacenters.1.slug", "ct1"),
			resource.TestCheckResourceAttr("data.cloudafrica_datacenters.all", "datacenters.1.label", "Cape Town 1"),
		)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: env.config("data \"cloudafrica_datacenters\" \"all\" {}\n"),
			Check:  check,
		}},
	})
}

func TestListDatacentersRefusesABadResponse(t *testing.T) {
	for name, tc := range map[string]struct {
		status            int
		contentType, body string
	}{
		"server error": {500, "application/json", `{}`},
		"not JSON":     {200, "text/html", "<html></html>"},
		"no data":      {200, "application/json", `{}`},
		"more pages":   {200, "application/json", `{"data":[{"slug":"jb1"}],"nextCursor":"c1"}`},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", tc.contentType)
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			t.Cleanup(srv.Close)
			c, err := cloudafrica.New(srv.URL, cloudafrica.StaticToken("cak_x"))
			if err != nil {
				t.Fatal(err)
			}
			got, err := listDatacenters(context.Background(), c)
			if err == nil || got != nil {
				t.Errorf("got %v, err %v; want an error and no list", got, err)
			}
		})
	}
}
