// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccSSHKeyDataSource_byIDAndByName(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	env.fake.AddSSHKey("other", "ssh-ed25519 AAAAother", "SHA256:other")
	id := env.fake.AddSSHKey("laptop", "ssh-ed25519 AAAAlaptop", "SHA256:laptop")
	check := func(addr string) resource.TestCheckFunc {
		return resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(addr, "id", id),
			resource.TestCheckResourceAttr(addr, "name", "laptop"),
			resource.TestCheckResourceAttr(addr, "public_key", "ssh-ed25519 AAAAlaptop"),
			resource.TestCheckResourceAttr(addr, "fingerprint", "SHA256:laptop"),
		)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: env.config(fmt.Sprintf(`
data "cloudafrica_ssh_key" "by_id" {
  id = %q
}

data "cloudafrica_ssh_key" "by_name" {
  name = "laptop"
}
`, id)),
			Check: resource.ComposeAggregateTestCheckFunc(
				check("data.cloudafrica_ssh_key.by_id"),
				check("data.cloudafrica_ssh_key.by_name"),
			),
		}},
	})
}

func TestAccSSHKeyDataSource_lookupFailures(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	env.fake.AddSSHKey("twin", "ssh-ed25519 AAAA1", "SHA256:1")
	env.fake.AddSSHKey("twin", "ssh-ed25519 AAAA2", "SHA256:2")
	step := func(body, want string) resource.TestStep {
		return resource.TestStep{
			Config:      env.config("data \"cloudafrica_ssh_key\" \"k\" {\n" + body + "}\n"),
			ExpectError: regexp.MustCompile(want),
		}
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			step("  name = \"absent\"\n", `No SSH key named "absent"`),
			step("  id = \"absent\"\n", `No SSH key with id "absent"`),
			step("  name = \"twin\"\n", `More than one SSH key named "twin"`),
			step("", `Missing Attribute Configuration`),
			step("  id   = \"a\"\n  name = \"b\"\n", `Invalid Attribute Combination`),
		},
	})
}

func TestAccSSHKeyDataSources_readPastTheFirstPage(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	env.fake.SetMaxPageSize(1)
	env.fake.AddSSHKey("first", "ssh-ed25519 AAAA1", "SHA256:1")
	second := env.fake.AddSSHKey("second", "ssh-ed25519 AAAA2", "SHA256:2")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: env.config(`
data "cloudafrica_ssh_key" "second" {
  name = "second"
}

data "cloudafrica_ssh_keys" "all" {}
`),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("data.cloudafrica_ssh_key.second", "id", second),
				resource.TestCheckResourceAttr("data.cloudafrica_ssh_keys.all", "ssh_keys.#", "2"),
				resource.TestCheckResourceAttr("data.cloudafrica_ssh_keys.all", "ssh_keys.1.id", second),
				resource.TestCheckResourceAttr("data.cloudafrica_ssh_keys.all", "ssh_keys.1.name", "second"),
				resource.TestCheckResourceAttr("data.cloudafrica_ssh_keys.all", "ssh_keys.1.public_key", "ssh-ed25519 AAAA2"),
				resource.TestCheckResourceAttr("data.cloudafrica_ssh_keys.all", "ssh_keys.1.fingerprint", "SHA256:2"),
			),
		}},
	})
}

func TestAccSSHKeysDataSource_noKeysIsAnEmptyList(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: env.config("data \"cloudafrica_ssh_keys\" \"all\" {}\n"),
			Check:  resource.TestCheckResourceAttr("data.cloudafrica_ssh_keys.all", "ssh_keys.#", "0"),
		}},
	})
}

func TestAccSSHKeyDataSources_refusedCredentialSaysToPasteIDs(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	env.fake.RefuseSSHKeys()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      env.config("data \"cloudafrica_ssh_keys\" \"all\" {}\n"),
				ExpectError: regexp.MustCompile(`(?s)service-account.*ssh_key_ids`),
			},
			{
				Config:      env.config("data \"cloudafrica_ssh_key\" \"k\" {\n  name = \"x\"\n}\n"),
				ExpectError: regexp.MustCompile(`(?s)service-account.*ssh_key_ids`),
			},
		},
	})
}
