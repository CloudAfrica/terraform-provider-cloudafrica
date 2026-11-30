package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

const vpcAddr = "cloudafrica_vpc.test"

func vpcConfig(env accEnv, name, description string) string {
	desc := ""
	if description != "" {
		desc = fmt.Sprintf("  description = %q\n", description)
	}
	return env.config(fmt.Sprintf("resource \"cloudafrica_vpc\" \"test\" {\n  name = %q\n%s}\n", name, desc))
}

// captureID stores the resource's id so a later PreConfig can act on it.
func captureID(dst *string) resource.TestCheckFunc {
	return resource.TestCheckResourceAttrWith(vpcAddr, "id", func(v string) error {
		*dst = v
		return nil
	})
}

func TestAccVPC_basicUpdateAndImport(t *testing.T) {
	env := newAccEnv(t)
	name, renamed := randomName(), randomName()
	sameID := statecheck.CompareValue(compare.ValuesSame())

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: vpcConfig(env, name, "first"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(vpcAddr, "name", name),
					resource.TestCheckResourceAttr(vpcAddr, "description", "first"),
					resource.TestCheckResourceAttrSet(vpcAddr, "id"),
					resource.TestCheckResourceAttrSet(vpcAddr, "status"),
					resource.TestCheckResourceAttrSet(vpcAddr, "created_at"),
					resource.TestMatchResourceAttr(vpcAddr, "created_at", regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T[\d:]+Z$`)),
					resource.TestCheckResourceAttrSet(vpcAddr, "dns_servers.#"),
				),
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(vpcAddr, tfjsonpath.New("id")),
				},
			},
			{
				Config: vpcConfig(env, renamed, "first"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(vpcAddr, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(vpcAddr, "name", renamed),
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(vpcAddr, tfjsonpath.New("id")),
				},
			},
			{
				ResourceName:      vpcAddr,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccVPC_dnsServersAreAList(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: vpcConfig(env, randomName(), ""),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(vpcAddr, tfjsonpath.New("dns_servers"),
					knownvalue.ListExact([]knownvalue.Check{knownvalue.StringExact("10.0.0.2"), knownvalue.StringExact("10.0.0.3")})),
				statecheck.ExpectKnownValue(vpcAddr, tfjsonpath.New("search_domain"), knownvalue.StringExact("internal.example")),
			},
		}},
	})
}

func TestAccVPC_changingDescriptionIsAPlanError(t *testing.T) {
	env := newAccEnv(t)
	name := randomName()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: vpcConfig(env, name, "before")},
			{
				Config:      vpcConfig(env, name, "after"),
				ExpectError: regexp.MustCompile(`Cannot change description after creation`),
			},
			{
				Config:      vpcConfig(env, name, ""),
				ExpectError: regexp.MustCompile(`Cannot change description after creation`),
			},
		},
	})
}

// Observed with Terraform 1.14 (checked by hand, since the test framework cannot
// pass -replace): "apply -replace" with description edited fails the create-only
// check, because Terraform plans a forced replacement against the prior state
// first; a tainted resource is instead planned as a fresh create, so editing
// description in the same step rebuilds the VPC with the new value.
// Without the taint the same edit is a plan error (see the test above).
func TestAccVPC_rebuildWithTaintAndNewDescription(t *testing.T) {
	env := newAccEnv(t)
	name := randomName()
	differ := statecheck.CompareValue(compare.ValuesDiffer())
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: vpcConfig(env, name, "before"),
				ConfigStateChecks: []statecheck.StateCheck{
					differ.AddStateValue(vpcAddr, tfjsonpath.New("id")),
				},
			},
			{
				Taint:  []string{vpcAddr},
				Config: vpcConfig(env, name, "after"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(vpcAddr, plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: resource.TestCheckResourceAttr(vpcAddr, "description", "after"),
				ConfigStateChecks: []statecheck.StateCheck{
					differ.AddStateValue(vpcAddr, tfjsonpath.New("id")),
				},
			},
		},
	})
}

func TestAccVPC_importReadsDescription(t *testing.T) {
	env := newAccEnv(t)
	name := randomName()
	var id string
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() { id = env.createVPCOutOfBand(t, name, "imported") },
				Config:    env.config(""),
			},
			{
				Config:             vpcConfig(env, name, "imported"),
				ResourceName:       vpcAddr,
				ImportState:        true,
				ImportStatePersist: true,
				ImportStateIdFunc:  func(*terraform.State) (string, error) { return id, nil },
				ImportStateCheck: func(s []*terraform.InstanceState) error {
					if got := s[0].Attributes["description"]; got != "imported" {
						return fmt.Errorf("imported description = %q", got)
					}
					return nil
				},
			},
			{
				Config:   vpcConfig(env, name, "imported"),
				PlanOnly: true,
			},
			{
				Config:      vpcConfig(env, name, ""),
				ExpectError: regexp.MustCompile(`Cannot change description after creation`),
			},
		},
	})
}

func TestAccVPC_settingDescriptionLaterIsAPlanError(t *testing.T) {
	env := newAccEnv(t)
	name := randomName()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: vpcConfig(env, name, "")},
			{
				Config:      vpcConfig(env, name, "later"),
				ExpectError: regexp.MustCompile(`Cannot change description after creation`),
			},
		},
	})
}

func TestAccVPC_removedOutOfBandIsRecreated(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	name := randomName()
	var id string
	differ := statecheck.CompareValue(compare.ValuesDiffer())
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: vpcConfig(env, name, ""),
				Check:  captureID(&id),
				ConfigStateChecks: []statecheck.StateCheck{
					differ.AddStateValue(vpcAddr, tfjsonpath.New("id")),
				},
			},
			{
				PreConfig:          func() { env.fake.RemoveVPC(id) },
				Config:             vpcConfig(env, name, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: vpcConfig(env, name, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					differ.AddStateValue(vpcAddr, tfjsonpath.New("id")),
				},
			},
		},
	})
}

func TestAccVPC_deleteWhileLeasedFails(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	name := randomName()
	var id string
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: vpcConfig(env, name, ""), Check: captureID(&id)},
			{
				PreConfig:   func() { env.fake.LeaseVPC(id) },
				Config:      vpcConfig(env, name, ""),
				Destroy:     true,
				ExpectError: regexp.MustCompile(`Deleting VPC: conflict`),
			},
			{
				PreConfig: func() { env.fake.ReleaseVPC(id) },
				Config:    vpcConfig(env, name, ""),
			},
		},
	})
}

func TestAccVPC_ambiguousDelete404WithVPCStillThereFails(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	name := randomName()
	var id string
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: vpcConfig(env, name, ""), Check: captureID(&id)},
			{
				PreConfig:   func() { env.fake.FailNextVPCDeleteWith404(id) },
				Config:      vpcConfig(env, name, ""),
				Destroy:     true,
				ExpectError: regexp.MustCompile(`Deleting VPC: could not delete`),
			},
			{Config: vpcConfig(env, name, "")},
		},
	})
}

func TestAccVPC_createWithALostAnswer(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	env.fake.LoseNextAnswer("POST", "/v1/vpcs", 502, false)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config:      env.config("resource \"cloudafrica_vpc\" \"test\" {\n  name = \"lost\"\n}\n"),
			ExpectError: regexp.MustCompile(`(?s)could\s+not\s+confirm.*may\s+create\s+a\s+second\s+VPC`),
		}},
	})
}

func TestAccVPC_refusedCreate(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	config := vpcConfig(env, randomName(), "")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { env.fake.LoseNextAnswer("POST", "/v1/vpcs", 422, false) },
				Config:      config,
				ExpectError: regexp.MustCompile(`Creating\s+VPC:\s+unprocessable\s+entity`),
			},
			{Config: config},
		},
	})
}

func TestAccVPC_writeWithNoAnswerCannotBeConfirmed(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	before, after := vpcConfig(env, randomName(), ""), vpcConfig(env, randomName(), "")
	var id string
	var stop func()
	lost := func(method string) func() {
		return func() { stop = env.fake.DropRequests(method, "/v1/vpcs/"+id) }
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: before, Check: captureID(&id)},
			{
				PreConfig:   lost("PATCH"),
				Config:      after,
				ExpectError: regexp.MustCompile(`Renaming\s+VPC:\s+could\s+not\s+confirm`),
			},
			{PreConfig: func() { stop() }, Config: after},
			{
				PreConfig:   lost("DELETE"),
				Config:      after,
				Destroy:     true,
				ExpectError: regexp.MustCompile(`Deleting\s+VPC:\s+could\s+not\s+confirm`),
			},
			{PreConfig: func() { stop() }, Config: after},
		},
	})
}
