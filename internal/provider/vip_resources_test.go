// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"errors"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The new resources take short ids, which the fake's VPCs and VMs do not have.
const testVPC = "vpc_fake000001"

func netBlocks(rules string) string {
	return `resource "cloudafrica_vip" "a" {
  vpc_id = "` + testVPC + `"
}

resource "cloudafrica_vip" "b" {
  vpc_id = "` + testVPC + `"
}

resource "cloudafrica_vip_member" "one" {
  vm_id  = "vm_fake000001"
  vip_id = cloudafrica_vip.a.id
}

resource "cloudafrica_vip_member" "two" {
  vm_id  = "vm_fake000002"
  vip_id = cloudafrica_vip.a.id
}

resource "cloudafrica_vip_public_ip" "a" {
  vpc_id = cloudafrica_vip.a.vpc_id
  vip_id = cloudafrica_vip.a.id
}
` + rules
}

func vipRuleBlock(name, port, description string) string {
	return fmt.Sprintf(`
resource "cloudafrica_vip_firewall_rule" %q {
  vpc_id      = cloudafrica_vip.a.vpc_id
  vip_id      = cloudafrica_vip.a.id
  source      = "any"
  protocol    = "tcp"
  from_port   = %s
  to_port     = %s
  description = %q

  depends_on = [cloudafrica_vip_public_ip.a]
  lifecycle {
    replace_triggered_by = [cloudafrica_vip_public_ip.a.public_address]
  }
}
`, name, port, port, description)
}

func importBy(address string, attributes ...string) resource.ImportStateIdFunc {
	return func(s *terraform.State) (string, error) {
		rs, ok := s.RootModule().Resources[address]
		if !ok {
			return "", fmt.Errorf("%s not in state", address)
		}
		id := ""
		for i, a := range attributes {
			if i > 0 {
				id += "/"
			}
			id += rs.Primary.Attributes[a]
		}
		return id, nil
	}
}

func TestAccVIP_lifecycle(t *testing.T) {
	env := newAccEnv(t)
	if env.fake == nil {
		t.Skip("needs the fake API")
	}
	env.fake.SlowOperations(1)
	// Every list is read to its end.
	env.fake.SetMaxPageSize(1)
	rules := vipRuleBlock("https", "443", "web") + vipRuleBlock("ssh", "22", "admin")
	imported := func(address string, attributes ...string) resource.TestStep {
		return resource.TestStep{
			ResourceName: address, ImportState: true, ImportStateVerify: true,
			ImportStateIdFunc: importBy(address, attributes...),
		}
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			if left := env.fake.VIPs(); len(left) > 0 {
				return errors.New("VIPs left: " + fmt.Sprint(left))
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				// Two VIPs of one VPC, and two members and two rules of one VIP,
				// which the API refuses when they overlap.
				Config: env.config(netBlocks(rules)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("cloudafrica_vip.a", "private_address"),
					resource.TestCheckResourceAttrSet("cloudafrica_vip_public_ip.a", "public_address"),
					resource.TestCheckResourceAttr("cloudafrica_vip_firewall_rule.https", "source", "any"),
				),
			},
			{Config: env.config(netBlocks(rules)), PlanOnly: true},
			imported("cloudafrica_vip.a", "vpc_id", "id"),
			imported("cloudafrica_vip_member.one", "vm_id", "vip_id"),
			imported("cloudafrica_vip_public_ip.a", "vpc_id", "vip_id"),
			imported("cloudafrica_vip_firewall_rule.https", "vpc_id", "vip_id", "id"),
			{
				Config: env.config(netBlocks(vipRuleBlock("https", "443", "") + vipRuleBlock("ssh", "22", "admin"))),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("cloudafrica_vip_firewall_rule.https", plancheck.ResourceActionUpdate),
				}},
			},
			{
				// Replacing the public IP takes the rules off first.
				Config: env.config(netBlocks(rules)),
				Taint:  []string{"cloudafrica_vip_public_ip.a"},
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("cloudafrica_vip_firewall_rule.ssh",
						plancheck.ResourceActionDestroyBeforeCreate),
				}},
			},
			{
				Config:      env.config(netBlocks(vipRuleBlock("https", "8443", "web"))),
				ExpectError: regexp.MustCompile(`Cannot change (from|to)_port after creation`),
			},
			{
				PreConfig: func() {
					for _, id := range env.fake.VIPs() {
						env.fake.RemoveVIP(id)
					}
				},
				Config:             env.config(netBlocks(rules)),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestAccPlacementGroup_lifecycle(t *testing.T) {
	env := newAccEnv(t)
	if env.fake == nil {
		t.Skip("needs the fake API")
	}
	const address = "cloudafrica_placement_group.test"
	config := env.config(`resource "cloudafrica_placement_group" "test" {
  name          = "etcd"
  strategy      = "spread"
  datacenter_id = "jb1"
}
`)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			if left := env.fake.PlacementGroups(); len(left) > 0 {
				return errors.New("groups left: " + fmt.Sprint(left))
			}
			return nil
		},
		Steps: []resource.TestStep{
			{Config: config, Check: resource.TestMatchResourceAttr(address, "id", regexp.MustCompile(`^pg_`))},
			{ResourceName: address, ImportState: true, ImportStateVerify: true},
			{
				PreConfig: func() {
					for _, id := range env.fake.PlacementGroups() {
						env.fake.RemovePlacementGroup(id)
					}
				},
				Config: config, PlanOnly: true, ExpectNonEmptyPlan: true,
			},
			{Config: config},
		},
	})
}

func TestAccVIP_longIDsAreRefused(t *testing.T) {
	env := newAccEnv(t)
	const long = "2026352a8b1b233fadd11f1a9aebaae3353dcca"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      env.config(`resource "cloudafrica_vip" "a" {` + "\n" + `  vpc_id = "` + long + `"` + "\n}\n"),
				ExpectError: regexp.MustCompile(`must be a short id`),
			},
			{
				Config:        env.config(`resource "cloudafrica_vip" "a" {` + "\n" + `  vpc_id = "` + testVPC + `"` + "\n}\n"),
				ResourceName:  "cloudafrica_vip.a",
				ImportState:   true,
				ImportStateId: testVPC + "/" + long,
				ExpectError:   regexp.MustCompile(`with short ids`),
			},
		},
	})
}
