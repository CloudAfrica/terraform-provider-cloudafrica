// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"unicode/utf16"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// utf16LengthAtMost refuses a string longer than limit UTF-16 code units, which
// is how the API counts a tag value (Java's String.length). A character
// outside the Basic Multilingual Plane, such as an emoji, counts as two.
// stringvalidator.UTF8LengthAtMost counts it as one and so lets values through
// that the API refuses.
func utf16LengthAtMost(limit int) validator.String {
	return utf16LengthAtMostValidator{limit: limit}
}

type utf16LengthAtMostValidator struct {
	limit int
}

func (v utf16LengthAtMostValidator) Description(context.Context) string {
	return fmt.Sprintf("string length must be at most %d UTF-16 code units", v.limit)
}

func (v utf16LengthAtMostValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v utf16LengthAtMostValidator) ValidateString(
	ctx context.Context, req validator.StringRequest, resp *validator.StringResponse,
) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if n := len(utf16.Encode([]rune(req.ConfigValue.ValueString()))); n > v.limit {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid Attribute Value Length",
			fmt.Sprintf("Attribute %s %s, got: %d", req.Path, v.Description(ctx), n))
	}
}
