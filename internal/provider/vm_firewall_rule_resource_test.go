// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"

	cloudafrica "github.com/CloudAfrica/cloudafrica-go"
	"github.com/CloudAfrica/terraform-provider-cloudafrica/internal/fakeapi"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

const ruleAddr = "cloudafrica_vm_firewall_rule.test"

func ruleBlock(attributes string) string {
	return "resource \"cloudafrica_vm_firewall_rule\" \"test\" {\n  vm_id = cloudafrica_vm.test.id\n" +
		attributes + "}\n"
}

const sshRule = `  source    = "203.0.113.7/32"
  protocol  = "tcp"
  from_port = 22
  to_port   = 22
`

// createVMOutOfBand creates a VM behind Terraform's back and returns its id.
func (e accEnv) createVMOutOfBand(t *testing.T, vm testVM) string {
	t.Helper()
	extra := make([]int64, len(vm.extra))
	for i, size := range vm.extra {
		extra[i] = int64(size)
	}
	c := e.client(t)
	res, err := c.API.CreateVmWithResponse(context.Background(), nil, cloudafrica.PublicCreateVmRequest{
		Name: vm.name, OsImageId: vm.image, DatacenterSlug: vm.dc, VpcResourceId: vm.vpc,
		Vcpu: int32(vm.vcpu), RamMib: int64(vm.ram), BootDiskGib: int64(vm.boot), ExtraDisksGib: &extra,
		TermsAccepted: true,
	})
	if err == nil {
		err = cloudafrica.CheckResponse(res.HTTPResponse, res.Body)
	}
	if err != nil || res.JSON202 == nil || res.JSON202.OperationId == nil {
		t.Fatalf("creating VM out of band: %v", err)
	}
	op, err := c.WaitForOperation(context.Background(), cloudafrica.OperationPath(*res.JSON202.OperationId))
	if err != nil || op.CreatedResource == nil || op.CreatedResource.Id == nil {
		t.Fatalf("creating VM out of band: %v", err)
	}
	return *op.CreatedResource.Id
}

func importRuleID(s *terraform.State) (string, error) {
	rs, ok := s.RootModule().Resources[ruleAddr]
	if !ok {
		return "", fmt.Errorf("%s not in state", ruleAddr)
	}
	return rs.Primary.Attributes["vm_id"] + "/" + rs.Primary.ID, nil
}

func TestAccFirewallRule_createUpdateAndImport(t *testing.T) {
	env := newAccEnv(t)
	vm := newTestVM()
	config := func(rule string) string { return env.config(vm.block() + ruleBlock(rule)) }
	sameID := statecheck.CompareValue(compare.ValuesSame())
	resource.Test(t, vmCase(env,
		resource.TestStep{
			Config: config(sshRule),
			Check: resource.ComposeAggregateTestCheckFunc(
				// The API reads a single host back without its /32.
				resource.TestCheckResourceAttr(ruleAddr, "source", "203.0.113.7/32"),
				resource.TestCheckResourceAttr(ruleAddr, "protocol", "tcp"),
				resource.TestCheckResourceAttr(ruleAddr, "from_port", "22"),
				resource.TestCheckResourceAttr(ruleAddr, "to_port", "22"),
				resource.TestCheckNoResourceAttr(ruleAddr, "description"),
				resource.TestCheckResourceAttr(ruleAddr, "action", "accept"),
				resource.TestCheckResourceAttr(ruleAddr, "direction", "in"),
				resource.TestCheckResourceAttr(ruleAddr, "status", "active"),
				resource.TestCheckResourceAttr(ruleAddr, "is_disabled", "false"),
				resource.TestCheckResourceAttrSet(ruleAddr, "id"),
			),
			ConfigStateChecks: []statecheck.StateCheck{sameID.AddStateValue(ruleAddr, tfjsonpath.New("id"))},
		},
		resource.TestStep{Config: config(sshRule), PlanOnly: true},
		resource.TestStep{
			Config: config("  source      = \"any\"\n  protocol    = \"icmp\"\n  description = \"ping\"\n"),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(ruleAddr, plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction(vmAddr, plancheck.ResourceActionNoop),
				},
			},
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(ruleAddr, "source", "any"),
				resource.TestCheckResourceAttr(ruleAddr, "protocol", "icmp"),
				resource.TestCheckResourceAttr(ruleAddr, "description", "ping"),
				resource.TestCheckNoResourceAttr(ruleAddr, "from_port"),
			),
			ConfigStateChecks: []statecheck.StateCheck{sameID.AddStateValue(ruleAddr, tfjsonpath.New("id"))},
		},
		resource.TestStep{
			ResourceName:      ruleAddr,
			ImportState:       true,
			ImportStateVerify: true,
			ImportStateIdFunc: importRuleID,
		},
		resource.TestStep{
			Config:        config(sshRule),
			ResourceName:  ruleAddr,
			ImportState:   true,
			ImportStateId: "no-slash",
			ExpectError:   regexp.MustCompile(`<vm_id>/<rule_id>`),
		},
		resource.TestStep{
			Config:        config(sshRule),
			ResourceName:  ruleAddr,
			ImportState:   true,
			ImportStateId: "vm-1/",
			ExpectError:   regexp.MustCompile(`<vm_id>/<rule_id>`),
		},
		resource.TestStep{
			Config:        config(sshRule),
			ResourceName:  ruleAddr,
			ImportState:   true,
			ImportStateId: "/rule-1",
			ExpectError:   regexp.MustCompile(`<vm_id>/<rule_id>`),
		},
	))
}

// Each rule write holds the VM's lease until its operation ends.
func TestAccFirewallRule_threeOnOneVM(t *testing.T) {
	env := newAccEnv(t)
	vm := newTestVM()
	var rules strings.Builder
	for _, port := range []int{22, 80, 443} {
		fmt.Fprintf(&rules, `resource "cloudafrica_vm_firewall_rule" "p%[1]d" {
  vm_id     = cloudafrica_vm.test.id
  source    = "any"
  protocol  = "tcp"
  from_port = %[1]d
  to_port   = %[1]d
}
`, port)
	}
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig: func() {
				if env.fake != nil {
					env.fake.SlowOperations(1)
				}
			},
			Config: env.config(vm.block() + rules.String()),
			Check: func(*terraform.State) error {
				if env.fake == nil {
					return nil
				}
				if got := env.fake.FirewallRules("vm-1"); len(got) != 3 {
					return fmt.Errorf("rules = %+v", got)
				}
				return nil
			},
		},
		// The three deletes share the VM too.
		resource.TestStep{Config: vm.config(env)},
	))
}

func TestAccFirewallRule_refusedValues(t *testing.T) {
	env := newAccEnv(t)
	vm := newTestVM()
	refuse := func(rule, want string) resource.TestStep {
		return resource.TestStep{
			Config:      env.config(vm.block() + ruleBlock(rule)),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(want),
		}
	}
	resource.Test(t, vmCase(env,
		refuse("  source = \"any\"\n  protocol = \"TCP\"\n", `protocol`),
		refuse("  source = \"any\"\n  protocol = \"tcp\"\n  from_port = 22\n", `to_port`),
		refuse("  source = \"any\"\n  protocol = \"tcp\"\n  to_port = 22\n", `from_port`),
		refuse("  source = \"any\"\n  protocol = \"tcp\"\n  from_port = 0\n  to_port = 22\n", `from_port`),
		refuse("  source = \"any\"\n  protocol = \"tcp\"\n  from_port = 22\n  to_port = 65536\n", `to_port`),
	))
}

func TestAccFirewallRule_goneRuleIsRecreated(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	config := env.config(vm.block() + ruleBlock(sshRule))
	var ruleID string
	create := resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttrWith(ruleAddr, "id", func(v string) error {
			ruleID = v
			return nil
		}),
	)
	recreated := resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(ruleAddr, plancheck.ResourceActionCreate)},
	}
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: config, Check: create},
		resource.TestStep{
			PreConfig:        func() { env.fake.RemoveFirewallRule("vm-1", ruleID) },
			Config:           config,
			ConfigPlanChecks: recreated,
		},
		// The whole VM gone.
		resource.TestStep{
			PreConfig:        func() { env.fake.RemoveVM("vm-1") },
			Config:           config,
			ConfigPlanChecks: recreated,
		},
	))
}

func TestAccFirewallRule_rebuildingTheVMRecreatesTheRule(t *testing.T) {
	env := newAccEnv(t)
	config := env.config(newTestVM().block() + ruleBlock(sshRule))
	differ := statecheck.CompareValue(compare.ValuesDiffer())
	resource.Test(t, vmCase(env,
		resource.TestStep{
			Config:            config,
			ConfigStateChecks: []statecheck.StateCheck{differ.AddStateValue(ruleAddr, tfjsonpath.New("vm_id"))},
		},
		resource.TestStep{
			Taint:  []string{vmAddr},
			Config: config,
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(vmAddr, plancheck.ResourceActionDestroyBeforeCreate),
				plancheck.ExpectResourceAction(ruleAddr, plancheck.ResourceActionDestroyBeforeCreate),
			}},
			ConfigStateChecks: []statecheck.StateCheck{differ.AddStateValue(ruleAddr, tfjsonpath.New("vm_id"))},
		},
	))
}

func TestAccFirewallRule_cannotMoveToAnotherVM(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	onOther := strings.Replace(ruleBlock(sshRule), "cloudafrica_vm.test.id", `"vm-other"`, 1)
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: env.config(vm.block() + ruleBlock(sshRule))},
		resource.TestStep{
			Config:      env.config(vm.block() + onOther),
			ExpectError: regexp.MustCompile(`Cannot\s+change\s+vm_id\s+after\s+creation`),
		},
	))
}

func TestAccFirewallRule_delete404IsCheckedAgain(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	config := env.config(vm.block() + ruleBlock(sshRule))
	var ruleID string
	resource.Test(t, vmCase(env,
		resource.TestStep{
			Config: config,
			Check: resource.TestCheckResourceAttrWith(ruleAddr, "id", func(v string) error {
				ruleID = v
				return nil
			}),
		},
		resource.TestStep{
			PreConfig:   func() { env.fake.FailNextRuleDeleteWith404(ruleID) },
			Config:      vm.config(env),
			ExpectError: regexp.MustCompile(`still\s+exists`),
		},
		resource.TestStep{Config: vm.config(env)},
	))
}

func TestAccFirewallRule_systemRuleIsNotImported(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	var ruleID string
	resource.Test(t, vmCase(env,
		resource.TestStep{
			Config: vm.config(env),
			Check: func(*terraform.State) error {
				ruleID = env.fake.AddSystemFirewallRule("vm-1")
				return nil
			},
		},
		resource.TestStep{
			Config:            env.config(vm.block() + ruleBlock(sshRule)),
			ResourceName:      ruleAddr,
			ImportState:       true,
			ImportStateIdFunc: func(*terraform.State) (string, error) { return "vm-1/" + ruleID, nil },
			ExpectError:       regexp.MustCompile(`managed\s+by\s+the\s+platform`),
		},
	))
}

func TestAccFirewallRule_addThatTimesOutSaysToImport(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig: func() {
				env.fake.ScriptOperation(fakeapi.OpFirewallAdd,
					fakeapi.Outcome{State: "running", PollStatus: 500})
			},
			Config:      env.config(vm.block() + ruleBlock(sshRule)),
			ExpectError: regexp.MustCompile(`(?s)temporal:default/vm\.firewall\.add.*import\s+the\s+rule`),
		},
		resource.TestStep{
			PreConfig: func() { env.fake.FinishOperations("failed") },
			Config:    vm.config(env),
		},
	))
}

func TestAccFirewallRule_failedAddSaysWhy(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	env.fake.ScriptOperation(fakeapi.OpFirewallAdd, fakeapi.Outcome{State: "failed", Message: "agent unreachable"})
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{
			Config:      env.config(vm.block() + ruleBlock(sshRule)),
			ExpectError: regexp.MustCompile(`agent\s+unreachable`),
		},
		resource.TestStep{Config: env.config(vm.block() + ruleBlock(sshRule))},
	))
}

func TestCanonicalSource(t *testing.T) {
	for a, b := range map[string]string{
		" 10.0.0.1/32 ": "10.0.0.1",
		"10.0.0.0/24":   "10.0.0.0/24",
		"any":           "any",
	} {
		if got := canonicalSource(a); got != b {
			t.Errorf("canonicalSource(%q) = %q, want %q", a, got, b)
		}
	}
}

func TestObserveKeepsConfiguredAnyWhenAPIReportsNoSource(t *testing.T) {
	for name, tc := range map[string]struct {
		configured types.String
		reported   *string
		want       types.String
	}{
		"any with no source": {types.StringValue("any"), nil, types.StringValue("any")},
		// An imported open rule, and one imported before this was read as `any`.
		"nothing with no source":   {types.StringNull(), nil, types.StringValue("any")},
		"0.0.0.0/0 with no source": {types.StringValue("0.0.0.0/0"), nil, types.StringValue("0.0.0.0/0")},
		"any with empty source":    {types.StringValue(" any "), ptr(""), types.StringValue(" any ")},
		"cidr with no source":      {types.StringValue("10.0.0.0/24"), nil, types.StringValue("any")},
		"any but a source is real": {types.StringValue("any"), ptr("10.0.0.1"), types.StringValue("10.0.0.1")},
	} {
		t.Run(name, func(t *testing.T) {
			m := firewallRuleModel{Source: tc.configured}
			m.observe(&cloudafrica.PublicFirewallRuleDto{Source: tc.reported})
			if !m.Source.Equal(tc.want) {
				t.Errorf("source = %s, want %s", m.Source, tc.want)
			}
		})
	}
}

func TestAccFirewallRule_emptyDescriptionIsKept(t *testing.T) {
	env := newAccEnv(t)
	vm := newTestVM()
	resource.Test(t, vmCase(env, resource.TestStep{
		Config: env.config(vm.block() + ruleBlock(sshRule+"  description = \"\"\n")),
		Check:  resource.TestCheckResourceAttr(ruleAddr, "description", ""),
	}))
}

func TestAccFirewallRule_partialListIsNotTrusted(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	config := env.config(newTestVM().block() + ruleBlock(sshRule))
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: config},
		resource.TestStep{
			PreConfig: func() {
				env.fake.AddSystemFirewallRule("vm-1")
				env.fake.SetMaxPageSize(1)
			},
			Config:      config,
			ExpectError: regexp.MustCompile(`whole\s+list`),
		},
		resource.TestStep{
			PreConfig: func() { env.fake.SetMaxPageSize(200) },
			Config:    config,
		},
	))
}

func TestAccFirewallRule_lostAnswerThenDuplicateIsRefused(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	withRule := env.config(vm.block() + ruleBlock(sshRule))
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig:   func() { env.fake.LoseNextAnswer("POST", "/firewall-rules", 502, true) },
			Config:      withRule,
			ExpectError: regexp.MustCompile(`(?s)could\s+not\s+confirm.*import\s+the\s+rule`),
		},
		resource.TestStep{
			PreConfig:   func() { env.fake.FinishOperations("complete") },
			Config:      withRule,
			ExpectError: regexp.MustCompile(`already\s+has\s+that\s+firewall\s+rule`),
		},
		resource.TestStep{Config: vm.config(env)},
	))
}

func TestAccFirewallRule_refusedEditAndDeleteKeepTheRule(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	ssh := env.config(vm.block() + ruleBlock(sshRule))
	https := env.config(vm.block() + ruleBlock(strings.ReplaceAll(sshRule, "= 22", "= 443")))
	var ruleID string
	resource.Test(t, vmCase(env,
		resource.TestStep{
			Config: ssh,
			Check: resource.TestCheckResourceAttrWith(ruleAddr, "id", func(v string) error {
				ruleID = v
				return nil
			}),
		},
		resource.TestStep{
			PreConfig: func() {
				env.fake.ScriptOperation(fakeapi.OpFirewallEdit,
					fakeapi.Outcome{State: "failed", Message: "agent unreachable"})
			},
			Config:      https,
			ExpectError: regexp.MustCompile(`agent\s+unreachable`),
		},
		resource.TestStep{
			RefreshState:       true,
			Check:              resource.TestCheckResourceAttr(ruleAddr, "from_port", "22"),
			ExpectNonEmptyPlan: true,
		},
		resource.TestStep{
			PreConfig: func() {
				env.fake.ScriptOperation(fakeapi.OpFirewallDelete,
					fakeapi.Outcome{State: "failed", Message: "agent unreachable"})
			},
			Config:      vm.config(env),
			ExpectError: regexp.MustCompile(`agent\s+unreachable`),
		},
		resource.TestStep{
			PreConfig:   func() { env.fake.LoseNextAnswer("DELETE", "/"+ruleID, 409, false) },
			Config:      vm.config(env),
			ExpectError: regexp.MustCompile(`Scripted\s+gateway\s+failure`),
		},
		resource.TestStep{
			Config: vm.config(env),
			Check: func(s *terraform.State) error {
				if got := env.fake.FirewallRules("vm-1"); len(got) != 0 {
					return fmt.Errorf("rules left: %+v", got)
				}
				return wantWrites(env, "DELETE", "/"+ruleID, 2)(s)
			},
		},
	))
}

// Each attribute drifts on its own, so that none can ride on another's refresh.
func TestAccFirewallRule_driftIsPutBack(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	config := env.config(newTestVM().block() + ruleBlock(sshRule+"  description = \"ssh\"\n"))
	var ruleID string
	var want fakeapi.FirewallRule
	only := func() fakeapi.FirewallRule {
		rules := env.fake.FirewallRules("vm-1")
		if len(rules) != 1 {
			t.Fatalf("rules = %+v", rules)
		}
		return rules[0]
	}
	steps := []resource.TestStep{{
		Config: config,
		Check: resource.TestCheckResourceAttrWith(ruleAddr, "id", func(v string) error {
			ruleID, want = v, only()
			return nil
		}),
	}}
	for _, drift := range []func(*fakeapi.FirewallRule){
		func(r *fakeapi.FirewallRule) { r.Source = "198.51.100.1" },
		func(r *fakeapi.FirewallRule) { r.Protocol = "udp" },
		func(r *fakeapi.FirewallRule) { port := 21; r.FromPort = &port },
		func(r *fakeapi.FirewallRule) { port := 23; r.ToPort = &port },
		func(r *fakeapi.FirewallRule) { r.Description = "changed" },
	} {
		steps = append(steps, resource.TestStep{
			PreConfig: func() { env.fake.ChangeFirewallRule("vm-1", ruleID, drift) },
			Config:    config,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(ruleAddr, plancheck.ResourceActionUpdate)},
			},
			Check: func(*terraform.State) error {
				if got := only(); !reflect.DeepEqual(got, want) {
					return fmt.Errorf("rule = %+v, want %+v", got, want)
				}
				return nil
			},
		})
	}
	resource.Test(t, vmCase(env, steps...))
}

func TestAccFirewallRule_writeWithNoAnswerCannotBeConfirmed(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	ssh := env.config(vm.block() + ruleBlock(sshRule))
	https := env.config(vm.block() + ruleBlock(strings.ReplaceAll(sshRule, "= 22", "= 443")))
	var ruleID string
	var stop func()
	lost := func(method, config string) resource.TestStep {
		return resource.TestStep{
			PreConfig:   func() { stop = env.fake.DropRequests(method, "/"+ruleID) },
			Config:      config,
			ExpectError: regexp.MustCompile(`could\s+not\s+confirm`),
		}
	}
	restored := func(config string) resource.TestStep {
		return resource.TestStep{PreConfig: func() { stop() }, Config: config}
	}
	resource.Test(t, vmCase(env,
		resource.TestStep{
			Config: ssh,
			Check: resource.TestCheckResourceAttrWith(ruleAddr, "id", func(v string) error {
				ruleID = v
				return nil
			}),
		},
		lost("PUT", https), restored(https),
		lost("DELETE", vm.config(env)), restored(vm.config(env)),
	))
}

func TestAccFirewallRule_readBackFailureKeepsTheRule(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	config := env.config(vm.block() + ruleBlock(sshRule))
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			Config:           config,
			ConfigPlanChecks: between(func() { env.fake.LoseNextAnswer("GET", "/firewall-rules", 500, false) }),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrSet(ruleAddr, "id"),
				wantWrites(env, "POST", "/firewall-rules", 1),
			),
		},
		resource.TestStep{Config: config, PlanOnly: true},
	))
}

func TestAccFirewallRule_addThatNamesNoRule(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	env.fake.ScriptOperation(fakeapi.OpFirewallAdd, fakeapi.Outcome{NoCreatedResource: true})
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{
			Config:      env.config(vm.block() + ruleBlock(sshRule)),
			ExpectError: regexp.MustCompile(`the\s+new\s+rule\s+was\s+not\s+named`),
		},
		resource.TestStep{Config: vm.config(env)},
	))
}
