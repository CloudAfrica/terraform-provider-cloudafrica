package provider

import (
	"context"
	"errors"
	"strings"
	"testing"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

const typeBase = "https://docs.cloudafrica.com/errors/"

func TestDescribeAPIError(t *testing.T) {
	cases := []struct {
		name          string
		err           error
		elevated      bool
		summary       string
		detailContain []string
	}{
		{
			name: "insufficient scope names the scope",
			err: &cloudafrica.APIError{Type: typeBase + "insufficient-scope", Status: 403, Title: "Insufficient scope",
				Detail: "This token is missing the required scope: protected:network", RequestID: "req-1"},
			summary:       "token lacks a required scope",
			detailContain: []string{"protected:network", "Request ID: req-1"},
		},
		{
			name:          "feature not enabled",
			err:           &cloudafrica.APIError{Type: typeBase + "feature-not-enabled", Status: 403, Title: "Feature not enabled"},
			summary:       "the public API is not enabled for this account",
			detailContain: []string{"support"},
		},
		{
			name: "limit reached carries figures",
			err: &cloudafrica.APIError{Type: typeBase + "limit-reached", Status: 422, Title: "Limit reached",
				Detail: "This account has reached its VPC limit.", Key: "vpcs", Limit: 5, Used: 5},
			summary:       "account limit reached",
			detailContain: []string{"limit 5, used 5, vpcs"},
		},
		{
			name: "limit reached without figures",
			err: &cloudafrica.APIError{Type: typeBase + "limit-reached", Status: 422, Title: "Limit reached",
				Detail: "This account has reached its limit."},
			summary:       "account limit reached",
			detailContain: []string{"reached its limit."},
		},
		{
			name: "resource not ready",
			err: &cloudafrica.APIError{Type: typeBase + "resource-not-ready", Status: 409, Title: "Resource not ready",
				Detail: "This virtual machine is still being set up."},
			summary:       "resource not ready",
			detailContain: []string{"still being set up", "apply again later"},
		},
		{
			name: "other 409 surfaces the detail",
			err: &cloudafrica.APIError{Type: typeBase + "conflict", Status: 409, Title: "Conflict",
				Detail: "A server still holds a lease in this VPC."},
			summary:       "conflict",
			detailContain: []string{"holds a lease"},
		},
		{
			name: "branches on type, not title",
			err: &cloudafrica.APIError{Type: typeBase + "insufficient-scope", Status: 403, Title: "Something reworded",
				Detail: "missing: read:network"},
			summary: "token lacks a required scope",
		},
		{
			name:          "other problem",
			err:           &cloudafrica.APIError{Type: typeBase + "validation-failed", Status: 400, Title: "Validation failed", Detail: "name is blank"},
			summary:       "validation failed",
			detailContain: []string{"HTTP 400", "name is blank"},
		},
		{
			name:    "problem without title",
			err:     &cloudafrica.APIError{Status: 502},
			summary: "HTTP 502",
		},
		{
			name:          "failed operation",
			err:           &cloudafrica.OperationError{ID: "temporal:default/wf-1/run-1", State: "failed", Kind: "VM_CREATE_FAILED", Message: "no capacity"},
			summary:       "operation failed",
			detailContain: []string{"temporal:default/wf-1/run-1", "VM_CREATE_FAILED: no capacity"},
		},
		{
			name: "not paired without a secret",
			err: &cloudafrica.APIError{Type: typeBase + "not-paired", Status: 403, Title: "Client not paired",
				Detail: "POST /v1/elevation-requests", RequestID: "req-2"},
			summary: "this action needs a paired token",
			detailContain: []string{"To pair, with `CLOUDAFRICA_TOKEN` exported as this provider's token (and " +
				"`CLOUDAFRICA_ENDPOINT` if `endpoint` is not the default), run " +
				"`CLOUDAFRICA_ELEVATION=$(ca auth elevate)`, confirm in the portal, run " +
				"`export CLOUDAFRICA_ELEVATION` and re-run Terraform. " +
				"Or use a service-account token (which cannot delete a VPC).", "Request ID: req-2"},
		},
		{
			name:     "not paired with a secret",
			err:      &cloudafrica.APIError{Type: typeBase + "not-paired", Status: 403, Title: "Client not paired"},
			elevated: true,
			summary:  "this action needs a paired token",
			detailContain: []string{"The secret is not paired with this token; the elevation window may have ended. " +
				"To pair it again, with `CLOUDAFRICA_TOKEN` exported as this provider's token (and " +
				"`CLOUDAFRICA_ENDPOINT` if `endpoint` is not the default) and `CLOUDAFRICA_ELEVATION` exported as " +
				"this same secret, run `ca auth elevate >/dev/null`, confirm in the portal and re-run Terraform."},
		},
		{
			name:          "transport error",
			err:           context.DeadlineExceeded,
			summary:       "request failed",
			detailContain: []string{"deadline exceeded"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			summary, detail := describeAPIError(tc.err, tc.elevated)
			if summary != tc.summary {
				t.Errorf("summary = %q, want %q", summary, tc.summary)
			}
			for _, want := range tc.detailContain {
				if !strings.Contains(detail, want) {
					t.Errorf("detail %q lacks %q", detail, want)
				}
			}
		})
	}
}

func TestAddAPIErrorWrapped(t *testing.T) {
	var diags diag.Diagnostics
	err := errors.Join(errors.New("ctx"), &cloudafrica.APIError{Type: typeBase + "feature-not-enabled", Status: 403})
	(&providerData{}).addAPIError(&diags, "Creating VPC", err)
	if got := diags.Errors()[0].Summary(); got != "Creating VPC: the public API is not enabled for this account" {
		t.Errorf("summary = %q", got)
	}
}
