// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"net/http"
	"strings"
)

const (
	envElevation    = "CLOUDAFRICA_ELEVATION"
	elevationHeader = "X-CloudAfrica-Elevation"
	elevationPrefix = "cae_"
	// elevationMinRandom is the shortest random part accepted: 32 bytes,
	// base64url, unpadded.
	elevationMinRandom = 43
	base64URLAlphabet  = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
)

func wellFormedElevation(v string) bool {
	rest, ok := strings.CutPrefix(v, elevationPrefix)
	return ok && len(rest) >= elevationMinRandom && strings.Trim(rest, base64URLAlphabet) == ""
}

// elevationTransport adds the pairing secret to every request. It is only the
// API client's base transport, which the SDK reaches after refusing any other
// origin, so the secret never leaves the endpoint.
type elevationTransport struct {
	base   http.RoundTripper
	secret string
}

func (t elevationTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.Header.Set(elevationHeader, t.secret)
	return t.base.RoundTrip(r)
}
