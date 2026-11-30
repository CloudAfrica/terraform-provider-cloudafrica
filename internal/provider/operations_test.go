// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"errors"
	"net/http"
	"testing"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

func TestUnknownOutcomeAndRefused(t *testing.T) {
	answer := func(status int, slug string) error {
		return &cloudafrica.APIError{Status: status, Type: "https://docs.cloudafrica.com/errors/" + slug}
	}
	for name, tc := range map[string]struct {
		err              error
		unknown, refused bool
	}{
		"no answer":    {errors.New("connection reset"), true, false},
		"server error": {answer(http.StatusBadGateway, "error"), true, false},
		"still being processed": {
			answer(http.StatusConflict, "idempotency-in-progress"), true, false,
		},
		"conflict": {answer(http.StatusConflict, "conflict"), false, true},
		"invalid":  {answer(http.StatusUnprocessableEntity, "validation-failed"), false, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := unknownOutcome(tc.err); got != tc.unknown {
				t.Errorf("unknownOutcome = %v, want %v", got, tc.unknown)
			}
			if got := refused(&writeError{err: tc.err}, cloudafrica.IsConflict); got != tc.refused {
				t.Errorf("refused as a conflict = %v, want %v", got, tc.refused)
			}
		})
	}
}

func TestCompletedDeleteThatNeedsSupportWarns(t *testing.T) {
	for need, warns := range map[string]bool{"": false, "none": false, "fault": true, "staff": true} {
		var diags diag.Diagnostics
		warnSupport(&diags, "vm-1", &cloudafrica.Operation{SupportNeed: &need})
		if got := diags.WarningsCount() == 1; got != warns || diags.HasError() {
			t.Errorf("support need %q: %v", need, diags)
		}
	}
}
