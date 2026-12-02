// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

func TestPublicIPWarnings(t *testing.T) {
	withIP := &cloudafrica.PublicVmDto{PublicIp: ptr("203.0.113.7")}
	withoutIP := &cloudafrica.PublicVmDto{}
	tests := []struct {
		name string
		warn func(*diag.Diagnostics)
		want int
	}{
		{"assigned and reported", func(d *diag.Diagnostics) { warnNoPublicIP(d, "vm-1", withIP) }, 0},
		{"assigned and not reported", func(d *diag.Diagnostics) { warnNoPublicIP(d, "vm-1", withoutIP) }, 1},
		{"released and gone", func(d *diag.Diagnostics) { warnPublicIPNotReleased(d, "vm-1", withoutIP) }, 0},
		{"released and still reported", func(d *diag.Diagnostics) { warnPublicIPNotReleased(d, "vm-1", withIP) }, 1},
		{"wait read worked", func(d *diag.Diagnostics) { warnPublicIPWait(d, "vm-1", nil) }, 0},
		{"wait read failed", func(d *diag.Diagnostics) { warnPublicIPWait(d, "vm-1", errors.New("boom")) }, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var diags diag.Diagnostics
			tc.warn(&diags)
			if diags.HasError() || len(diags) != tc.want || diags.WarningsCount() != tc.want {
				t.Fatalf("want %d warnings and no error, got %v", tc.want, diags)
			}
		})
	}
}

func TestAwaitPublicIPKeepsTheLastReadWhenARereadFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	c, err := cloudafrica.New(srv.URL, cloudafrica.StaticToken("cak_x"))
	if err != nil {
		t.Fatal(err)
	}
	old := publicIPWait
	publicIPWait = retryPolicy{interval: time.Millisecond, window: time.Second}
	t.Cleanup(func() { publicIPWait = old })

	last := &cloudafrica.PublicVmDto{Id: ptr("vm-1")}
	got, err := awaitPublicIP(context.Background(), c, "vm-1", last)
	if err == nil {
		t.Fatal("want the failed read as an error")
	}
	if got != last {
		t.Errorf("got %v, want the VM read before the failure", got)
	}
}
