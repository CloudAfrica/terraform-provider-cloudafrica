// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/CloudAfrica/terraform-provider-cloudafrica/internal/fakeapi"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// withTags is vm with a tags attribute, written key by key in order.
func withTags(vm testVM, tags map[string]string) testVM {
	var b strings.Builder
	b.WriteString("  tags = {\n")
	for _, k := range slices.Sorted(maps.Keys(tags)) {
		fmt.Fprintf(&b, "    %s = %s\n", hclString(k), hclString(tags[k]))
	}
	b.WriteString("  }\n")
	return vm.with(func(v *testVM) { v.attributes += b.String() })
}

// hclString quotes s for HCL, which has no \x escape: a control or non-ASCII
// character is written as \uXXXX, or \UXXXXXXXX above U+FFFF.
func hclString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '$' || r == '%':
			// Doubled, so that "${" and "%{" stay text.
			b.WriteRune(r)
			b.WriteRune(r)
		case r > 0xFFFF:
			fmt.Fprintf(&b, `\U%08X`, r)
		case r < 0x20 || r >= 0x7f:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// hasTags checks the tags the API holds for the VM, which are all of them.
func hasTags(env accEnv, want map[string]string) resource.TestCheckFunc {
	return onVM(env, func(got fakeapi.VM) error {
		if !maps.Equal(got.Tags, want) && (len(got.Tags) != 0 || len(want) != 0) {
			return fmt.Errorf("tags on the VM = %v, want %v", got.Tags, want)
		}
		return nil
	})
}

func TestAccVM_tags(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	renamed := vm.with(func(v *testVM) { v.name = randomName() })
	prod := map[string]string{"env": "prod", "role": "web", "owner": ""}

	resource.Test(t, vmCase(env,
		// Tags in the create request: no separate write.
		resource.TestStep{
			Config: withTags(vm, prod).config(env),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "tags.%", "3"),
				resource.TestCheckResourceAttr(vmAddr, "tags.env", "prod"),
				resource.TestCheckResourceAttr(vmAddr, "tags.owner", ""),
				hasTags(env, prod),
				wantWrites(env, "PUT", "/tags", 0),
			),
		},
		// The map replaces the tags: the one left out is removed.
		resource.TestStep{
			Config:           withTags(vm, map[string]string{"env": "staging"}).config(env),
			ConfigPlanChecks: expectAction(plancheck.ResourceActionUpdate),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "tags.%", "1"),
				resource.TestCheckResourceAttr(vmAddr, "tags.env", "staging"),
				hasTags(env, map[string]string{"env": "staging"}),
				wantWrites(env, "PUT", "/tags", 1),
			),
		},
		// An update of something else does not write tags that did not change.
		resource.TestStep{
			Config:           withTags(renamed, map[string]string{"env": "staging"}).config(env),
			ConfigPlanChecks: expectAction(plancheck.ResourceActionUpdate),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "name", renamed.name),
				wantWrites(env, "PUT", "/tags", 1),
			),
		},
		// Left out, the tags are not managed: no plan change and no write.
		resource.TestStep{
			Config:           renamed.config(env),
			ConfigPlanChecks: expectAction(plancheck.ResourceActionNoop),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "tags.env", "staging"),
				hasTags(env, map[string]string{"env": "staging"}),
				wantWrites(env, "PUT", "/tags", 1),
			),
		},
		// Changed by someone else: the next apply puts the configured tags back.
		resource.TestStep{
			PreConfig: func() {
				env.fake.ChangeVM("vm-1", func(v *fakeapi.VM) { v.Tags = map[string]string{"env": "dev", "extra": "x"} })
			},
			Config: withTags(vm, map[string]string{"env": "staging"}).config(env),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "tags.%", "1"),
				hasTags(env, map[string]string{"env": "staging"}),
				wantWrites(env, "PUT", "/tags", 2),
			),
		},
		// An empty map removes them all.
		resource.TestStep{
			Config:           withTags(vm, nil).config(env),
			ConfigPlanChecks: expectAction(plancheck.ResourceActionUpdate),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "tags.%", "0"),
				hasTags(env, nil),
				wantWrites(env, "PUT", "/tags", 3),
			),
		},
		resource.TestStep{
			ResourceName:            vmAddr,
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateVerifyIgnore: []string{"os_image_id", "datacenter", "accept_terms", "ssh_key_ids"},
		},
	))
}

// A VM created with no tags in the configuration shows the ones set elsewhere
// and leaves them alone.
func TestAccVM_tagsSetElsewhereAreKeptWhenTheConfigurationHasNone(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	elsewhere := map[string]string{"team": "billing"}

	resource.Test(t, vmCase(env,
		resource.TestStep{
			Config: vm.config(env),
			Check:  resource.TestCheckResourceAttr(vmAddr, "tags.%", "0"),
		},
		resource.TestStep{
			PreConfig: func() { env.fake.ChangeVM("vm-1", func(v *fakeapi.VM) { v.Tags = elsewhere }) },
			Config:    vm.config(env),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "tags.team", "billing"),
				hasTags(env, elsewhere),
				wantWrites(env, "PUT", "/tags", 0),
			),
		},
	))
}

// The provider refuses at plan time what the API would refuse: one case for
// each rule, so that dropping a rule fails exactly its case.
func TestAccVM_tagsPlanRefusals(t *testing.T) {
	env := newAccEnv(t)
	vm := newTestVM()
	many := map[string]string{}
	for i := range 51 {
		many[fmt.Sprintf("k%d", i)] = "v"
	}
	refuse := func(want string, tags map[string]string) resource.TestStep {
		return resource.TestStep{Config: withTags(vm, tags).config(env), PlanOnly: true, ExpectError: regexp.MustCompile(want)}
	}
	resource.Test(t, vmCase(env,
		refuse(`must\s+be\s+1\s+to\s+63`, map[string]string{"Env": "prod"}),
		refuse(`must\s+be\s+1\s+to\s+63`, map[string]string{"env-": "prod"}),
		refuse(`must\s+be\s+1\s+to\s+63`, map[string]string{"-env": "prod"}),
		refuse(`must\s+be\s+1\s+to\s+63`, map[string]string{"": "prod"}),
		refuse(`must\s+be\s+1\s+to\s+63`, map[string]string{"a" + strings.Repeat("b", 63): "prod"}),
		refuse(`at\s+most\s+255`, map[string]string{"env": strings.Repeat("v", 256)}),
		// 128 emoji are 128 characters but 256 UTF-16 code units, which the API counts.
		refuse(`at\s+most\s+255`, map[string]string{"env": strings.Repeat("\U0001F600", 128)}),
		// NUL, a tab and U+0085, which only the Unicode control class names.
		refuse(`control\s+characters`, map[string]string{"env": "a\u0000b"}),
		refuse(`control\s+characters`, map[string]string{"env": "a\tb"}),
		refuse(`control\s+characters`, map[string]string{"env": "a\u0085b"}),
		refuse(`at\s+most\s+50`, many),
		// The API refuses a null value; the other validators skip one.
		resource.TestStep{
			Config:      vm.with(func(v *testVM) { v.attributes += "  tags = {\n    env = null\n  }\n" }).config(env),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`contains\s+a\s+null\s+value`),
		},
	))
}

// What the API accepts at its limits is accepted here.
func TestAccVM_tagsAtTheLimits(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	edge := map[string]string{
		"a":                                 "",
		"a" + strings.Repeat("b", 61) + "c": strings.Repeat("v", 255),
		// 255 UTF-16 code units in 510 bytes: the limit is not in bytes.
		"a.b_c-d": strings.Repeat("é", 255),
		// 255 code units: 127 emoji of two and one of one.
		"emoji": strings.Repeat("\U0001F600", 127) + "a",
	}
	for i := range 46 {
		edge[fmt.Sprintf("k%d", i)] = "v"
	}
	resource.Test(t, vmCase(env,
		resource.TestStep{
			Config: withTags(vm, edge).config(env),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "tags.%", "50"),
				hasTags(env, edge),
			),
		},
	))
}
