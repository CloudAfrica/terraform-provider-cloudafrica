// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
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
			got, err := listDatacenters(context.Background(), clientAnswering(t, tc.status, tc.contentType, tc.body))
			if err == nil || got != nil {
				t.Errorf("got %v, err %v; want an error and no list", got, err)
			}
		})
	}
}

func TestListDatacentersReturnsTheAPIsRefusal(t *testing.T) {
	c := clientAnswering(t, http.StatusForbidden, "application/problem+json",
		`{"type":"https://api.cloudafrica.net/errors/insufficient-scope","status":403}`)
	got, err := listDatacenters(context.Background(), c)
	var ae *cloudafrica.APIError
	if !errors.As(err, &ae) || ae.Status != http.StatusForbidden || ae.Slug() != "insufficient-scope" || got != nil {
		t.Errorf("got %v, err %v; want the API's insufficient-scope refusal and no list", got, err)
	}
}

// clientAnswering is a client for a server that gives every request this answer.
func clientAnswering(t *testing.T, status int, contentType, body string) *cloudafrica.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	c, err := cloudafrica.New(srv.URL, cloudafrica.StaticToken("cak_x"))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestListDatacentersReturnsATransportError(t *testing.T) {
	c := clientAnswering(t, 200, "application/json", `{"data":[]}`)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err := listDatacenters(ctx, c)
	if !errors.Is(err, context.Canceled) || got != nil {
		t.Errorf("got %v, err %v; want the cancelled request's error and no list", got, err)
	}
}
