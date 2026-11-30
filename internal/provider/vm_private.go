// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// What a VM remembers between runs, in the resource's private state.
const (
	// createPendingKey holds the operation of a create not yet seen to succeed.
	createPendingKey = "create_pending"
	// restartPendingKey marks a size change that still needs a restart.
	restartPendingKey = "restart_pending"
)

type privateReader interface {
	GetKey(ctx context.Context, key string) ([]byte, diag.Diagnostics)
}

type privateWriter interface {
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

// createName names a VM's create in a diagnostic.
func createName(operation string) string {
	if operation == "" {
		return "Its create"
	}
	return "Its create, operation " + operation + ","
}

type createPending struct {
	Operation string `json:"operation"`
}

// pendingCreate returns the operation of the pending create, or "".
func pendingCreate(ctx context.Context, p privateReader, diags *diag.Diagnostics) string {
	raw, d := p.GetKey(ctx, createPendingKey)
	diags.Append(d...)
	if len(raw) == 0 {
		return ""
	}
	var pending createPending
	if err := json.Unmarshal(raw, &pending); err != nil || pending.Operation == "" {
		diags.AddError("Unreadable private state", "The record of this VM's pending create cannot be read.")
	}
	return pending.Operation
}

func setPendingCreate(ctx context.Context, p privateWriter, operation string, diags *diag.Diagnostics) {
	raw, err := json.Marshal(createPending{Operation: operation})
	if err != nil {
		diags.AddError("Unwritable private state", err.Error())
		return
	}
	diags.Append(p.SetKey(ctx, createPendingKey, raw)...)
}

func restartPending(ctx context.Context, p privateReader, diags *diag.Diagnostics) bool {
	raw, d := p.GetKey(ctx, restartPendingKey)
	diags.Append(d...)
	return len(raw) > 0
}

func setRestartPending(ctx context.Context, p privateWriter, pending bool, diags *diag.Diagnostics) {
	var raw []byte
	if pending {
		raw = []byte("true")
	}
	diags.Append(p.SetKey(ctx, restartPendingKey, raw)...)
}
