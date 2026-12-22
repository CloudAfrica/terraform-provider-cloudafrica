// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"regexp"
	"slices"
	"testing"

	"github.com/CloudAfrica/terraform-provider-cloudafrica/internal/fakeapi"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	oneVIP = `resource "cloudafrica_vip" "a" {
  vpc_id = "vpc_fake000001"
}
`
	oneMember = `resource "cloudafrica_vip_member" "one" {
  vm_id  = "vm_fake000001"
  vip_id = cloudafrica_vip.a.id
}
`
	onePublicIP = `resource "cloudafrica_vip_public_ip" "a" {
  vpc_id = cloudafrica_vip.a.vpc_id
  vip_id = cloudafrica_vip.a.id
}
`
	oneGroup = `resource "cloudafrica_placement_group" "test" {
  name          = "etcd"
  strategy      = "spread"
  datacenter_id = "jb1"
}
`
)

func oneRule(source, description string) string {
	return `resource "cloudafrica_vip_firewall_rule" "a" {
  vpc_id      = cloudafrica_vip.a.vpc_id
  vip_id      = cloudafrica_vip.a.id
  source      = "` + source + `"
  protocol    = "icmp"
  description = "` + description + `"
  depends_on  = [cloudafrica_vip_public_ip.a]
}
`
}

// fakeEnv is an environment whose failures can be scripted.
func fakeEnv(t *testing.T) accEnv {
	t.Helper()
	env := newAccEnv(t)
	if env.fake == nil {
		t.Skip("needs the fake API")
	}
	return env
}

func onlyVIP(fake *fakeapi.Server) string { return fake.VIPs()[0] }

func expect(address string, action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, action)}}
}

func TestAccVIP_driftIsRecreated(t *testing.T) {
	env := fakeEnv(t)
	config := env.config(oneVIP + oneMember + onePublicIP + oneRule("0.0.0.0/0", "ping"))
	drift := func(address string, change func(*fakeapi.VIP)) resource.TestStep {
		return resource.TestStep{
			PreConfig:        func() { env.fake.ChangeVIP(onlyVIP(env.fake), change) },
			Config:           config,
			ConfigPlanChecks: expect(address, plancheck.ResourceActionCreate),
		}
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{Config: config, PlanOnly: true},
			drift("cloudafrica_vip_member.one", (*fakeapi.VIP).RemoveMembers),
			drift("cloudafrica_vip_firewall_rule.a", (*fakeapi.VIP).RemoveRules),
			drift("cloudafrica_vip_public_ip.a", func(v *fakeapi.VIP) {
				v.PublicAddress = ""
				v.RemoveRules()
			}),
			{
				// Another spelling of the same source is not a change of rule.
				// Nothing is written for it, so a refusing API does not matter.
				PreConfig:        func() { env.fake.LoseNextAnswer("POST", "/actions/set-description", 409, false) },
				Config:           env.config(oneVIP + oneMember + onePublicIP + oneRule("any", "ping")),
				ConfigPlanChecks: expect("cloudafrica_vip_firewall_rule.a", plancheck.ResourceActionUpdate),
			},
			{
				Config:      env.config(oneVIP + onePublicIP + oneRule("any", "ping ")),
				ExpectError: regexp.MustCompile(`must not start or end with a space`),
			},
			{
				ResourceName: "cloudafrica_vip.a", ImportState: true,
				ImportStateIdFunc: func(*terraform.State) (string, error) { return "vpc_fake999999/" + onlyVIP(env.fake), nil },
				ExpectError:       regexp.MustCompile(`is in VPC`),
			},
			{
				// Dropping a member takes the VM off the VIP.
				Config: env.config(oneVIP + onePublicIP),
				Check: func(*terraform.State) error {
					if got := env.fake.VIPMembers(onlyVIP(env.fake)); !slices.Equal(got, nil) {
						t.Errorf("members = %v, want none", got)
					}
					return nil
				},
			},
		},
	})
}

func TestAccVIP_delete404IsCheckedAgain(t *testing.T) {
	env := fakeEnv(t)
	all := oneVIP + oneMember + onePublicIP + oneRule("any", "ping") + oneGroup
	ghost := func(path func() string, without, want string) resource.TestStep {
		return resource.TestStep{
			PreConfig:   func() { env.fake.LoseNextAnswer("DELETE", path(), 404, false) },
			Config:      env.config(without),
			ExpectError: regexp.MustCompile(want),
		}
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: env.config(all)},
			ghost(func() string { return "/vms/vm_fake000001/vips/" + onlyVIP(env.fake) },
				oneVIP+onePublicIP+oneRule("any", "ping")+oneGroup, `still\s+serves`),
			ghost(func() string { return "/firewall-rules/" + env.fake.VIPRules(onlyVIP(env.fake))[0] },
				oneVIP+oneMember+onePublicIP+oneGroup, `still\s+exists`),
			ghost(func() string { return "/placement-groups/" + env.fake.PlacementGroups()[0] },
				oneVIP+oneMember+onePublicIP+oneRule("any", "ping"), `still\s+exists`),
			{Config: env.config(oneVIP + onePublicIP)},
			ghost(func() string { return "/public-ip" }, oneVIP, `still\s+has\s+it`),
			{Config: env.config(oneVIP)},
			ghost(func() string { return "/vips/" + onlyVIP(env.fake) }, "", `still\s+exists`),
		},
	})
}

func TestAccVIP_unconfirmedCreateSaysToImport(t *testing.T) {
	env := fakeEnv(t)
	var stop func()
	lost := func(path func() string, config string) resource.TestStep {
		return resource.TestStep{
			PreConfig: func() {
				if stop != nil {
					stop()
				}
				stop = env.fake.DropRequests("POST", path())
			},
			Config:      env.config(config),
			ExpectError: regexp.MustCompile(`could\s+not\s+confirm\s+the\s+result(.|\n)*import`),
		}
	}
	base := func(config string) resource.TestStep {
		return resource.TestStep{PreConfig: func() { stop() }, Config: env.config(config)}
	}
	fixed := func(p string) func() string { return func() string { return p } }
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			lost(fixed("/vips"), oneVIP),
			lost(fixed("/placement-groups"), oneGroup),
			base(oneVIP),
			lost(func() string { return "/vms/vm_fake000001/vips/" + onlyVIP(env.fake) }, oneVIP+oneMember),
			lost(fixed("/public-ip"), oneVIP+onePublicIP),
			base(oneVIP + onePublicIP),
			lost(fixed("/firewall-rules"), oneVIP+onePublicIP+oneRule("any", "ping")),
			base(oneVIP),
		},
	})
}

func TestAccVIP_unnamedVIPSaysToImport(t *testing.T) {
	env := fakeEnv(t)
	env.fake.ScriptOperation("vip.reserve", fakeapi.Outcome{NoCreatedResource: true})
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: env.config(oneVIP), ExpectError: regexp.MustCompile(`was\s+not\s+named`)},
		},
	})
}

// A bind leases the VM as well as the VIP.
func TestVIPMemberTakesTheVMLock(t *testing.T) {
	data := &providerData{}
	r := &vipMemberResource{client: data}
	release, err := data.vmLocks.lock(context.Background(), "vm_a")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// Both cases of the lock's select are ready for a free VIP, so only a held VM refuses every time.
	for range 20 {
		if _, _, err := r.begin(ctx, vipMemberModel{VMID: types.StringValue("vm_a"), VIPID: types.StringValue("vip_a")}); err == nil {
			t.Fatal("began while another write held the VM")
		}
	}
}

// An unknown vpc_id must not take the public address before the VIP refuses it.
func TestAccVIP_unknownVPCKeepsThePublicIP(t *testing.T) {
	env := fakeEnv(t)
	config := func(vpc string) string {
		return env.config(`resource "terraform_data" "vpc" {
  input = "` + vpc + `"
}

resource "cloudafrica_vip" "a" {
  vpc_id = terraform_data.vpc.output
}
` + onePublicIP + `
resource "cloudafrica_vip_firewall_rule" "a" {
  vpc_id   = cloudafrica_vip.a.vpc_id
  vip_id   = cloudafrica_vip.a.id
  source   = "any"
  protocol = "icmp"

  lifecycle {
    replace_triggered_by = [cloudafrica_vip_public_ip.a.public_address]
  }
  depends_on = [cloudafrica_vip_public_ip.a]
}
`)
	}
	var before string
	var rules []string
	address := func() string {
		var got string
		env.fake.ChangeVIP(onlyVIP(env.fake), func(v *fakeapi.VIP) { got = v.PublicAddress })
		return got
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config("vpc_fake000001")},
			{
				PreConfig: func() {
					before = address()
					rules = env.fake.VIPRules(onlyVIP(env.fake))
				},
				Config:      config("vpc_fake000002"),
				ExpectError: regexp.MustCompile(`Cannot change vpc_id`),
			},
			{
				PreConfig: func() {
					if got := address(); got == "" || got != before {
						t.Errorf("public address = %q, want %q", got, before)
					}
					if got := env.fake.VIPRules(onlyVIP(env.fake)); len(rules) != 1 || !slices.Equal(got, rules) {
						t.Errorf("rules = %v, want %v", got, rules)
					}
				},
				Config: config("vpc_fake000001"),
			},
		},
	})
}
