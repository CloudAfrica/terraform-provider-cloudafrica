// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"net/http"
	"strings"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// acceptedOp is the operation an asynchronous write started.
type acceptedOp struct {
	id, location string
}

// accepted reads the operation a write's response names. A response without
// one is an error, as is a refused write.
func accepted(res *http.Response, body []byte, acc *cloudafrica.OperationAccepted) (acceptedOp, error) {
	var op acceptedOp
	if err := cloudafrica.CheckResponse(res, body); err != nil {
		return op, err
	}
	if acc != nil {
		op.id = deref(acc.OperationId)
	}
	op.location = res.Header.Get("Location")
	if op.location == "" && op.id != "" {
		op.location = cloudafrica.OperationPath(op.id)
	}
	if op.id == "" {
		op.id = strings.TrimPrefix(op.location, cloudafrica.OperationPath(""))
	}
	if op.location == "" {
		return op, errors.New("the API accepted the request but named no operation to follow; " +
			"check the portal before applying again")
	}
	return op, nil
}

// writeError is why an asynchronous write did not succeed.
type writeError struct {
	// opID is empty when there is no operation to follow.
	opID string
	err  error
}

func (e *writeError) Error() string { return e.err.Error() }

func (e *writeError) Unwrap() error { return e.err }

// unconfirmed is true when the write may still take effect.
func (e *writeError) unconfirmed() bool {
	var oe *cloudafrica.OperationError
	if errors.As(e.err, &oe) {
		return false
	}
	return e.opID != "" || unknownOutcome(e.err)
}

// describe is the error, with the operation it came from.
func (e *writeError) describe() string {
	if e.opID == "" {
		return e.err.Error()
	}
	return "Operation " + e.opID + ": " + e.err.Error()
}

// unknownOutcome is true for an error that leaves open whether the API started
// the write: no answer, a server error, or an earlier send of the same request
// that is still being processed.
func unknownOutcome(err error) bool {
	var ae *cloudafrica.APIError
	return !errors.As(err, &ae) || ae.Status >= http.StatusInternalServerError ||
		ae.Slug() == "idempotency-in-progress"
}

// refused is true when err is a write the API did not start, with an error
// that matches.
func refused(err *writeError, matches func(error) bool) bool {
	return err != nil && err.opID == "" && !unknownOutcome(err.err) && matches(err.err)
}

// await follows the write whose response these are to the end of its operation.
func (d *providerData) await(ctx context.Context, res *http.Response, body []byte,
	acc *cloudafrica.OperationAccepted) (*cloudafrica.Operation, *writeError) {
	op, err := accepted(res, body, acc)
	if err != nil {
		return nil, &writeError{err: err}
	}
	final, err := d.WaitForOperation(ctx, op.location)
	if err != nil {
		return final, &writeError{opID: op.id, err: err}
	}
	return final, nil
}

// addWriteError appends a diagnostic for a write that failed while doing action.
func (d *providerData) addWriteError(diags *diag.Diagnostics, action string, err *writeError) {
	if !err.unconfirmed() {
		d.addAPIError(diags, action, err.err)
		return
	}
	diags.AddError(action+": could not confirm the result",
		err.describe()+"\n\nThe change may still take effect. The next plan reads what the platform then reports.")
}

// readOperation reads an operation once.
func readOperation(ctx context.Context, c *cloudafrica.Client, id string) (*cloudafrica.Operation, error) {
	r, err := c.API.GetOperationWithResponse(ctx, id, func(_ context.Context, req *http.Request) error {
		// Ids contain "/", which the API refuses escaped.
		req.URL.RawPath = ""
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := cloudafrica.CheckResponse(r.HTTPResponse, r.Body); err != nil {
		return nil, err
	}
	if r.JSON200 == nil {
		return nil, errors.New("the API returned no operation in its response")
	}
	return r.JSON200, nil
}

// endedWithoutSuccess is true for an operation that failed or was cancelled.
func endedWithoutSuccess(op *cloudafrica.Operation) bool {
	state := strings.ToLower(deref(op.State))
	return state == "failed" || state == "cancelled"
}

func targetID(t *cloudafrica.Target) string {
	if t == nil {
		return ""
	}
	return deref(t.Id)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
