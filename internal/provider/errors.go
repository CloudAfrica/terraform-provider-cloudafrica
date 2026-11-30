package provider

import (
	"errors"
	"fmt"
	"strings"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// addAPIError appends a diagnostic for err, which failed while doing action
// (e.g. "Creating VPC"). It branches on the problem type slug, never on the
// title or detail, which are prose the API may reword.
func (d *providerData) addAPIError(diags *diag.Diagnostics, action string, err error) {
	summary, detail := describeAPIError(err, d.elevated)
	diags.AddError(action+": "+summary, detail)
}

func describeAPIError(err error, elevated bool) (summary, detail string) {
	var oe *cloudafrica.OperationError
	if errors.As(err, &oe) {
		msg := oe.Message
		if oe.Kind != "" {
			msg = oe.Kind + ": " + msg
		}
		return "operation " + oe.State, fmt.Sprintf("Operation %s %s. %s", oe.ID, oe.State, msg)
	}

	var ae *cloudafrica.APIError
	if !errors.As(err, &ae) {
		return "request failed", err.Error()
	}
	switch ae.Slug() {
	case "insufficient-scope":
		return "token lacks a required scope", withRequest(ae,
			ae.Detail+". Create a token with the missing scope in the customer portal and configure the provider with it.")
	case "feature-not-enabled":
		return "the public API is not enabled for this account", withRequest(ae,
			"Contact CloudAfrica support to enable API access. "+ae.Detail)
	case "not-paired":
		// The API's detail names routes and not the fix. `ca auth elevate` pairs
		// the token and endpoint found in its own environment.
		sameCaller := "with `" + envToken + "` exported as this provider's token (and `" + envEndpoint +
			"` if `endpoint` is not the default)"
		remedy := "To pair, " + sameCaller + ", run `" + envElevation + "=$(ca auth elevate)`, confirm in the " +
			"portal, run `export " + envElevation + "` and re-run Terraform. " +
			"Or use a service-account token (which cannot delete a VPC)."
		if elevated {
			remedy = "The secret is not paired with this token; the elevation window may have ended. To pair it " +
				"again, " + sameCaller + " and `" + envElevation + "` exported as this same secret, run " +
				"`ca auth elevate >/dev/null`, confirm in the portal and re-run Terraform."
		}
		return "this action needs a paired token", withRequest(ae, remedy)
	case "limit-reached":
		d := ae.Detail
		if ae.Limit > 0 {
			d += fmt.Sprintf(" (limit %d, used %d", ae.Limit, ae.Used)
			if ae.Key != "" {
				d += ", " + ae.Key
			}
			d += ")"
		}
		return "account limit reached", withRequest(ae, d)
	case "resource-not-ready":
		return "resource not ready", withRequest(ae,
			ae.Detail+" The provider retried several times and gave up; apply again later.")
	}
	if ae.Status == 409 {
		return "conflict", withRequest(ae, ae.Detail)
	}
	if ae.Title == "" {
		return fmt.Sprintf("HTTP %d", ae.Status), ae.Error()
	}
	return strings.ToLower(ae.Title), ae.Error()
}

func withRequest(ae *cloudafrica.APIError, detail string) string {
	detail = strings.TrimSpace(detail)
	if ae.RequestID != "" {
		detail += "\n\nRequest ID: " + ae.RequestID
	}
	return detail
}
