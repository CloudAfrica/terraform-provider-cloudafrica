// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// providerData is what Configure hands every resource and data source.
type providerData struct {
	*cloudafrica.Client
	// elevated is true when requests carry a pairing secret. It picks the
	// remedy for a not-paired refusal.
	elevated bool
	// vmLocks serialises writes per VM: the API runs one at a time on each.
	vmLocks keyedLock
	// vipLocks serialises writes per VIP, which the platform leases. A caller
	// needing both takes the VM's lock first.
	vipLocks keyedLock
	// vpcLocks serialises VIP reserves: the platform runs one per VPC.
	vpcLocks keyedLock
}

// dataFromProvider extracts the configured provider data, or reports why it is
// missing. A nil value is normal before the provider is configured.
func dataFromProvider(data any, diags *diag.Diagnostics) *providerData {
	if data == nil {
		return nil
	}
	d, ok := data.(*providerData)
	if !ok {
		diags.AddError("Unexpected provider data type", "Expected *providerData; this is a bug in the provider.")
	}
	return d
}
