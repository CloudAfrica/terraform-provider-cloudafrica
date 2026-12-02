// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CloudAfrica/terraform-provider-cloudafrica/internal/fakeapi"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

const vmAddr = "cloudafrica_vm.test"

// testVM is the configuration of the VM under test.
type testVM struct {
	name             string
	vcpu, ram, boot  int
	extra            []int
	image, dc, vpc   string
	sshKey           string
	attributes       string
	omitAcceptsTerms bool
}

// newTestVM takes the ids a real endpoint needs from the environment.
func newTestVM() testVM {
	return testVM{
		name: randomName(), vcpu: 2, ram: 4096, boot: 50,
		image: cmp.Or(os.Getenv("CLOUDAFRICA_TEST_OS_IMAGE_ID"), "img-1"),
		dc:    cmp.Or(os.Getenv("CLOUDAFRICA_TEST_DATACENTER"), "jb1"),
		vpc:   cmp.Or(os.Getenv("CLOUDAFRICA_TEST_VPC_ID"), "vpc-1"),
		// Most images refuse a create without a key.
		sshKey: os.Getenv("CLOUDAFRICA_TEST_SSH_KEY_ID"),
	}
}

func (v testVM) block() string {
	var b strings.Builder
	fmt.Fprintf(&b, "resource \"cloudafrica_vm\" \"test\" {\n")
	fmt.Fprintf(&b, "  name          = %q\n  vcpu          = %d\n  ram_mib       = %d\n  boot_disk_gib = %d\n",
		v.name, v.vcpu, v.ram, v.boot)
	fmt.Fprintf(&b, "  os_image_id   = %q\n  datacenter    = %q\n  vpc_id        = %q\n", v.image, v.dc, v.vpc)
	if !v.omitAcceptsTerms {
		b.WriteString("  accept_terms  = true\n")
	}
	if v.extra != nil {
		disks := make([]string, len(v.extra))
		for i, size := range v.extra {
			disks[i] = "{ size_gib = " + strconv.Itoa(size) + " }"
		}
		fmt.Fprintf(&b, "  extra_disks   = [%s]\n", strings.Join(disks, ", "))
	}
	if v.sshKey != "" && !strings.Contains(v.attributes, "ssh_key_ids") {
		fmt.Fprintf(&b, "  ssh_key_ids   = [%q]\n", v.sshKey)
	}
	b.WriteString(v.attributes)
	b.WriteString("}\n")
	return b.String()
}

func (v testVM) config(env accEnv) string { return env.config(v.block()) }

func (v testVM) with(change func(*testVM)) testVM {
	v.extra = slices.Clone(v.extra)
	change(&v)
	return v
}

// fastDeleteRetry shortens the wait between refused deletes.
func fastDeleteRetry(t *testing.T, window time.Duration) {
	t.Helper()
	old := vmDeleteRetry
	vmDeleteRetry = retryPolicy{interval: 10 * time.Millisecond, window: window}
	t.Cleanup(func() { vmDeleteRetry = old })
}

func noVMsLeft(env accEnv) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if env.fake == nil {
			return nil
		}
		if ids := env.fake.VMIDs(); len(ids) != 0 {
			return fmt.Errorf("VMs left: %v", ids)
		}
		return nil
	}
}

// writes counts the fake's write requests whose path ends in suffix.
func writes(env accEnv, method, suffix string) int {
	n := 0
	for _, w := range env.fake.Writes() {
		m, path, _ := strings.Cut(w, " ")
		if m == method && strings.HasSuffix(path, suffix) {
			n++
		}
	}
	return n
}

func wantWrites(env accEnv, method, suffix string, want int) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if got := writes(env, method, suffix); got != want {
			return fmt.Errorf("%d %s …%s requests, want %d: %v", got, method, suffix, want, env.fake.Writes())
		}
		return nil
	}
}

func onVM(env accEnv, check func(fakeapi.VM) error) resource.TestCheckFunc {
	const id = "vm-1"
	return func(*terraform.State) error {
		vm, ok := env.fake.VM(id)
		if !ok {
			return fmt.Errorf("no VM %s: %v", id, env.fake.VMIDs())
		}
		return check(vm)
	}
}

func expectAction(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(vmAddr, action)},
	}
}

func vmCase(env accEnv, steps ...resource.TestStep) resource.TestCase {
	return resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps:                    steps,
		CheckDestroy:             noVMsLeft(env),
	}
}

func TestAccVM_createUpdateInPlaceAndImport(t *testing.T) {
	env := newAccEnv(t)
	vm := newTestVM().with(func(v *testVM) { v.extra = []int{10} })
	grown := vm.with(func(v *testVM) {
		v.name = randomName()
		v.boot = 60
		v.extra = []int{15, 40}
	})
	sameID := statecheck.CompareValue(compare.ValuesSame())

	resource.Test(t, vmCase(env,
		resource.TestStep{
			Config: vm.config(env),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "name", vm.name),
				resource.TestCheckResourceAttr(vmAddr, "vcpu", "2"),
				resource.TestCheckResourceAttr(vmAddr, "ram_mib", "4096"),
				resource.TestCheckResourceAttr(vmAddr, "boot_disk_gib", "50"),
				resource.TestCheckResourceAttr(vmAddr, "extra_disks.#", "1"),
				resource.TestCheckResourceAttr(vmAddr, "extra_disks.0.size_gib", "10"),
				resource.TestCheckResourceAttr(vmAddr, "public_ip", "false"),
				resource.TestCheckNoResourceAttr(vmAddr, "public_ip_address"),
				resource.TestCheckResourceAttr(vmAddr, "os_image_id", vm.image),
				resource.TestCheckResourceAttr(vmAddr, "datacenter", vm.dc),
				resource.TestCheckResourceAttrSet(vmAddr, "id"),
				resource.TestCheckResourceAttrSet(vmAddr, "slug"),
				resource.TestCheckResourceAttrSet(vmAddr, "status"),
				resource.TestCheckResourceAttrSet(vmAddr, "private_ip"),
				resource.TestMatchResourceAttr(vmAddr, "created_at", regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T[\d:]+Z$`)),
			),
			ConfigStateChecks: []statecheck.StateCheck{sameID.AddStateValue(vmAddr, tfjsonpath.New("id"))},
		},
		resource.TestStep{
			Config:           grown.config(env),
			ConfigPlanChecks: expectAction(plancheck.ResourceActionUpdate),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "name", grown.name),
				resource.TestCheckResourceAttr(vmAddr, "slug", strings.ToLower(grown.name)),
				resource.TestCheckResourceAttr(vmAddr, "boot_disk_gib", "60"),
				resource.TestCheckResourceAttr(vmAddr, "extra_disks.0.size_gib", "15"),
				resource.TestCheckResourceAttr(vmAddr, "extra_disks.1.size_gib", "40"),
			),
			ConfigStateChecks: []statecheck.StateCheck{sameID.AddStateValue(vmAddr, tfjsonpath.New("id"))},
		},
		resource.TestStep{
			ResourceName:      vmAddr,
			ImportState:       true,
			ImportStateVerify: true,
			// The API does not return these.
			ImportStateVerifyIgnore: []string{"os_image_id", "datacenter", "accept_terms", "ssh_key_ids"},
		},
	))
}

func TestAccVM_diskOnlyChangeDoesNotRestart(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			Config: vm.with(func(v *testVM) { v.boot = 55 }).config(env),
			Check: resource.ComposeAggregateTestCheckFunc(
				wantWrites(env, "POST", "/actions/resize", 1),
				wantWrites(env, "POST", "/actions/apply-pending-restart", 0),
				wantWrites(env, "POST", "/actions/rename", 0),
				onVM(env, func(got fakeapi.VM) error {
					if got.Disks[0].SizeGib != 55 {
						return fmt.Errorf("boot disk = %d", got.Disks[0].SizeGib)
					}
					return nil
				}),
			),
		},
	))
}

func TestAccVM_sizeChangeRestartsARunningVM(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	bigger := vm.with(func(v *testVM) { v.vcpu = 4 })
	resource.Test(t, vmCase(env,
		resource.TestStep{
			Config: vm.config(env),
			Check: func(*terraform.State) error {
				env.fake.ChangeVM("vm-1", func(v *fakeapi.VM) { v.StagesResizes = true })
				return nil
			},
		},
		resource.TestStep{
			Config: bigger.config(env),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "vcpu", "4"),
				resource.TestCheckResourceAttr(vmAddr, "status", "running"),
				wantWrites(env, "POST", "/actions/resize", 1),
				wantWrites(env, "POST", "/actions/apply-pending-restart", 1),
			),
		},
	))
}

func TestAccVM_sizeChangeLeavesAStoppedVMStopped(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig: func() { env.fake.ChangeVM("vm-1", func(v *fakeapi.VM) { v.Status = "stopped" }) },
			Config:    vm.with(func(v *testVM) { v.ram = 8192 }).config(env),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "ram_mib", "8192"),
				resource.TestCheckResourceAttr(vmAddr, "status", "stopped"),
				wantWrites(env, "POST", "/actions/apply-pending-restart", 0),
			),
		},
	))
}

func TestAccVM_failedRestartIsRetriedByTheNextApply(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	bigger := vm.with(func(v *testVM) { v.vcpu, v.ram = 4, 8192 })
	resource.Test(t, vmCase(env,
		resource.TestStep{
			Config: vm.config(env),
			Check: func(*terraform.State) error {
				env.fake.ChangeVM("vm-1", func(v *fakeapi.VM) { v.StagesResizes = true })
				env.fake.ScriptOperation(fakeapi.OpVMRestart,
					fakeapi.Outcome{State: "failed", Message: "the guest did not shut down"})
				return nil
			},
		},
		resource.TestStep{
			Config:      bigger.config(env),
			ExpectError: regexp.MustCompile(`the\s+guest\s+did\s+not\s+shut\s+down`),
		},
		// The API still reads the old sizes: the state keeps the new ones, so
		// the next apply restarts without resizing again.
		resource.TestStep{
			Config:           bigger.config(env),
			ConfigPlanChecks: expectAction(plancheck.ResourceActionUpdate),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "vcpu", "4"),
				resource.TestCheckResourceAttr(vmAddr, "ram_mib", "8192"),
				wantWrites(env, "POST", "/actions/resize", 1),
				wantWrites(env, "POST", "/actions/apply-pending-restart", 2),
			),
		},
		resource.TestStep{Config: bigger.config(env), PlanOnly: true},
	))
}

func TestAccVM_resizeThatTimesOutIsFinishedByTheNextApply(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM().with(func(v *testVM) { v.attributes = "  timeouts = { update = \"3s\" }\n" })
	bigger := vm.with(func(v *testVM) { v.vcpu = 4 })
	resource.Test(t, vmCase(env,
		resource.TestStep{
			Config: vm.config(env),
			Check: func(*terraform.State) error {
				env.fake.ChangeVM("vm-1", func(v *fakeapi.VM) { v.StagesResizes = true })
				env.fake.ScriptOperation(fakeapi.OpVMResize, fakeapi.Outcome{State: "running"})
				return nil
			},
		},
		resource.TestStep{Config: bigger.config(env), ExpectError: regexp.MustCompile(`context\s+deadline`)},
		resource.TestStep{
			PreConfig: func() { env.fake.FinishOperations("complete") },
			Config:    bigger.config(env),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "vcpu", "4"),
				wantWrites(env, "POST", "/actions/apply-pending-restart", 1),
				onVM(env, func(got fakeapi.VM) error {
					if got.VCPU != 4 {
						return fmt.Errorf("vcpu = %d", got.VCPU)
					}
					return nil
				}),
			),
		},
	))
}

func TestAccVM_failedResizeKeepsTheOldSizes(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	bigger := vm.with(func(v *testVM) { v.name, v.vcpu = randomName(), 4 })
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig: func() {
				env.fake.ScriptOperation(fakeapi.OpVMResize, fakeapi.Outcome{State: "failed", Message: "no capacity"})
			},
			Config:      bigger.config(env),
			ExpectError: regexp.MustCompile(`no\s+capacity`),
		},
		resource.TestStep{
			RefreshState: true,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "name", bigger.name),
				resource.TestCheckResourceAttr(vmAddr, "vcpu", "2"),
				wantWrites(env, "POST", "/actions/apply-pending-restart", 0),
			),
			ExpectNonEmptyPlan: true,
		},
		resource.TestStep{
			Config: bigger.config(env),
			Check:  wantWrites(env, "POST", "/actions/rename", 1),
		},
	))
}

func TestAccVM_planRefusals(t *testing.T) {
	env := newAccEnv(t)
	vm := newTestVM().with(func(v *testVM) { v.boot, v.extra = 60, []int{20, 20} })
	refuse := func(want string, change func(*testVM)) resource.TestStep {
		return resource.TestStep{
			Config:      vm.with(change).config(env),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(want),
		}
	}
	resource.Test(t, vmCase(env,
		refuse(`vcpu\s+must\s+be\s+even`, func(v *testVM) { v.vcpu = 3 }),
		refuse(`multiple\s+of\s+2048`, func(v *testVM) { v.ram = 3072 }),
		refuse(`accept_terms`, func(v *testVM) {
			v.omitAcceptsTerms, v.attributes = true, "  accept_terms  = false\n"
		}),
		refuse(`name`, func(v *testVM) { v.name = "two words" }),
		resource.TestStep{Config: vm.config(env)},
		refuse(`vcpu\s+must\s+be\s+even`, func(v *testVM) { v.vcpu = 3 }),
		refuse(`multiple\s+of\s+2048`, func(v *testVM) { v.ram = 5000 }),
		refuse(`cannot\s+shrink`, func(v *testVM) { v.boot = 50 }),
		refuse(`cannot\s+shrink`, func(v *testVM) { v.extra = []int{20, 10} }),
		refuse(`cannot\s+be\s+removed`, func(v *testVM) { v.extra = []int{20} }),
		refuse(`cannot\s+be\s+removed`, func(v *testVM) { v.extra = nil }),
		refuse(`Cannot\s+change\s+os_image_id\s+after\s+creation`, func(v *testVM) { v.image = "another-image" }),
		refuse(`Cannot\s+change\s+datacenter\s+after\s+creation`, func(v *testVM) { v.dc = "another-dc" }),
		refuse(`Cannot\s+change\s+vpc_id\s+after\s+creation`, func(v *testVM) { v.vpc = "another-vpc" }),
		refuse(`Cannot\s+change\s+ssh_key_ids\s+after\s+creation`, func(v *testVM) {
			v.attributes = "  ssh_key_ids = [\"another-key\"]\n"
		}),
	))
}

// A size the API reports and the provider would refuse must not block other edits.
func TestAccVM_unchangedOddSizeIsAccepted(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	odd := vm.with(func(v *testVM) { v.vcpu = 3 })
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig: func() { env.fake.ChangeVM("vm-1", func(v *fakeapi.VM) { v.VCPU = 3 }) },
			Config:    odd.with(func(v *testVM) { v.name = randomName() }).config(env),
			Check:     wantWrites(env, "POST", "/actions/resize", 0),
		},
	))
}

func TestAccVM_sshKeysAreCreateOnly(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM().with(func(v *testVM) { v.sshKey, v.attributes = "", "  ssh_key_ids = [\"key-1\", \"key-2\"]\n" })
	resource.Test(t, vmCase(env,
		resource.TestStep{
			Config: vm.config(env),
			Check: onVM(env, func(got fakeapi.VM) error {
				slices.Sort(got.SSHKeyIDs)
				if !slices.Equal(got.SSHKeyIDs, []string{"key-1", "key-2"}) {
					return fmt.Errorf("ssh keys = %v", got.SSHKeyIDs)
				}
				return nil
			}),
		},
		resource.TestStep{
			Config:      vm.with(func(v *testVM) { v.attributes = "" }).config(env),
			ExpectError: regexp.MustCompile(`Cannot\s+change\s+ssh_key_ids\s+after\s+creation`),
		},
	))
}

func TestAccVM_importAcceptsConfiguredCreateOnlyValuesOnce(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM().with(func(v *testVM) { v.extra = []int{10} })
	keyed := vm.with(func(v *testVM) { v.attributes = "  ssh_key_ids = [\"key-9\"]\n" })
	var id string
	resource.Test(t, vmCase(env,
		resource.TestStep{
			PreConfig: func() { id = env.createVMOutOfBand(t, vm) },
			Config:    env.config(""),
		},
		resource.TestStep{
			Config:             keyed.config(env),
			ResourceName:       vmAddr,
			ImportState:        true,
			ImportStatePersist: true,
			ImportStateIdFunc:  func(*terraform.State) (string, error) { return id, nil },
		},
		resource.TestStep{
			Config:           keyed.config(env),
			ConfigPlanChecks: expectAction(plancheck.ResourceActionUpdate),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "os_image_id", vm.image),
				resource.TestCheckResourceAttr(vmAddr, "datacenter", vm.dc),
				resource.TestCheckResourceAttr(vmAddr, "accept_terms", "true"),
				resource.TestCheckResourceAttr(vmAddr, "ssh_key_ids.#", "1"),
				resource.TestCheckResourceAttr(vmAddr, "extra_disks.0.size_gib", "10"),
				// Only the out-of-band create wrote anything.
				wantWrites(env, "POST", "/actions/resize", 0),
				wantWrites(env, "POST", "/actions/rename", 0),
				wantWrites(env, "POST", "/actions/add-disk", 0),
			),
		},
		resource.TestStep{
			Config:      keyed.with(func(v *testVM) { v.image = "another-image" }).config(env),
			ExpectError: regexp.MustCompile(`Cannot\s+change\s+os_image_id\s+after\s+creation`),
		},
		resource.TestStep{
			Config:      vm.config(env),
			ExpectError: regexp.MustCompile(`Cannot\s+change\s+ssh_key_ids\s+after\s+creation`),
		},
	))
}

func TestAccVM_removedOutOfBandIsRecreated(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig:        func() { env.fake.RemoveVM("vm-1") },
			Config:           vm.config(env),
			ConfigPlanChecks: expectAction(plancheck.ResourceActionCreate),
			Check:            resource.TestCheckResourceAttr(vmAddr, "id", "vm-2"),
		},
	))
}

func TestAccVM_rebuildWithTaintAndNewImage(t *testing.T) {
	env := newAccEnv(t)
	vm := newTestVM()
	differ := statecheck.CompareValue(compare.ValuesDiffer())
	resource.Test(t, vmCase(env,
		resource.TestStep{
			Config:            vm.config(env),
			ConfigStateChecks: []statecheck.StateCheck{differ.AddStateValue(vmAddr, tfjsonpath.New("id"))},
		},
		resource.TestStep{
			Taint:             []string{vmAddr},
			Config:            vm.with(func(v *testVM) { v.name, v.vcpu = randomName(), 4 }).config(env),
			ConfigPlanChecks:  expectAction(plancheck.ResourceActionDestroyBeforeCreate),
			ConfigStateChecks: []statecheck.StateCheck{differ.AddStateValue(vmAddr, tfjsonpath.New("id"))},
		},
	))
}

func TestAccVM_kubernetesNodeIsRefused(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig:   func() { env.fake.ChangeVM("vm-1", func(v *fakeapi.VM) { v.ClusterID = "cluster-1" }) },
			Config:      vm.config(env),
			ExpectError: regexp.MustCompile(`Kubernetes\s+worker\s+node`),
		},
		resource.TestStep{
			ResourceName:  vmAddr,
			ImportState:   true,
			ImportStateId: "vm-1",
			Config:        vm.config(env),
			ExpectError:   regexp.MustCompile(`Kubernetes\s+worker\s+node`),
		},
		resource.TestStep{
			PreConfig: func() { env.fake.ChangeVM("vm-1", func(v *fakeapi.VM) { v.ClusterID = "" }) },
			Config:    vm.config(env),
		},
	))
}

func TestAccVM_diskAddedOutsideTerraformIsAPlanError(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig: func() {
				env.fake.ChangeVM("vm-1", func(v *fakeapi.VM) {
					v.Disks = append(v.Disks, fakeapi.Disk{ID: "disk-x", Position: 1, SizeGib: 50})
				})
			},
			Config:      vm.config(env),
			ExpectError: regexp.MustCompile(`cannot\s+be\s+removed`),
		},
		resource.TestStep{
			Config: vm.with(func(v *testVM) { v.extra = []int{50} }).config(env),
			Check:  wantWrites(env, "POST", "/actions/add-disk", 0),
		},
	))
}

// Disks are matched by boot flag and position, whatever order and page they
// come in, and a disk without a size keeps what the state holds.
func TestAccVM_disksAreMatchedByPosition(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	env.fake.SetMaxPageSize(1)
	vm := newTestVM().with(func(v *testVM) { v.extra = []int{11, 12} })
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig: func() {
				env.fake.ChangeVM("vm-1", func(v *fakeapi.VM) {
					// Ids now sort opposite to positions.
					v.Disks[1].ID, v.Disks[2].ID = "disk-z", "disk-a"
					v.Disks[2].SizeGib = 0
				})
			},
			Config:   vm.config(env),
			PlanOnly: true,
		},
		resource.TestStep{
			Config: vm.with(func(v *testVM) { v.extra = []int{21, 12} }).config(env),
			Check: onVM(env, func(got fakeapi.VM) error {
				if got.Disks[1].SizeGib != 21 || got.Disks[2].SizeGib != 0 {
					return fmt.Errorf("disks = %+v", got.Disks)
				}
				return nil
			}),
		},
	))
}

func TestAccVM_publicIP(t *testing.T) {
	env := newAccEnv(t)
	vm := newTestVM()
	with := vm.with(func(v *testVM) { v.attributes = "  public_ip = true\n" })
	without := vm.with(func(v *testVM) { v.attributes = "  public_ip = false\n" })
	hasAddress := resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttr(vmAddr, "public_ip", "true"),
		resource.TestCheckResourceAttrSet(vmAddr, "public_ip_address"),
	)
	noAddress := resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttr(vmAddr, "public_ip", "false"),
		resource.TestCheckNoResourceAttr(vmAddr, "public_ip_address"),
	)
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: with.config(env), Check: hasAddress},
		resource.TestStep{Config: without.config(env), Check: noAddress},
		resource.TestStep{Config: with.config(env), Check: hasAddress},
		// Leaving it out leaves the address alone.
		resource.TestStep{
			Config: vm.with(func(v *testVM) { v.name = randomName() }).config(env),
			Check:  hasAddress,
		},
	))
}

func TestAccVM_publicIPReportedLateIsWaitedFor(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	old := publicIPWait
	publicIPWait = retryPolicy{interval: 10 * time.Millisecond, window: time.Minute}
	t.Cleanup(func() { publicIPWait = old })
	env.fake.LagPublicIPs(2)
	vm := newTestVM()
	with := vm.with(func(v *testVM) { v.attributes = "  public_ip = true\n" })
	without := vm.with(func(v *testVM) { v.attributes = "  public_ip = false\n" })
	hasAddress := resource.TestCheckResourceAttrSet(vmAddr, "public_ip_address")
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: with.config(env), Check: hasAddress},
		resource.TestStep{Config: without.config(env)},
		resource.TestStep{Config: with.config(env), Check: hasAddress},
	))
}

func TestAccVM_publicIPReleasedLateIsWaitedFor(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	old := publicIPWait
	publicIPWait = retryPolicy{interval: 10 * time.Millisecond, window: time.Minute}
	t.Cleanup(func() { publicIPWait = old })
	env.fake.LagPublicIPRelease(2)
	vm := newTestVM()
	with := vm.with(func(v *testVM) { v.attributes = "  public_ip = true\n" })
	without := vm.with(func(v *testVM) { v.attributes = "  public_ip = false\n" })
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: with.config(env)},
		resource.TestStep{
			Config: without.config(env),
			Check:  resource.TestCheckNoResourceAttr(vmAddr, "public_ip_address"),
		},
	))
}

func TestAccVM_publicIPNeverReportedStillApplies(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	old := publicIPWait
	publicIPWait = retryPolicy{interval: 5 * time.Millisecond, window: 50 * time.Millisecond}
	t.Cleanup(func() { publicIPWait = old })
	env.fake.LagPublicIPs(1000)
	with := newTestVM().with(func(v *testVM) { v.attributes = "  public_ip = true\n" })
	resource.Test(t, vmCase(env,
		resource.TestStep{
			Config: with.config(env),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "public_ip", "true"),
				resource.TestCheckNoResourceAttr(vmAddr, "public_ip_address"),
			),
			// The next refresh still does not see the address.
			ExpectNonEmptyPlan: true,
		},
	))
}

func TestAccVM_publicIPNeverClearedStillApplies(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	old := publicIPWait
	publicIPWait = retryPolicy{interval: 5 * time.Millisecond, window: 50 * time.Millisecond}
	t.Cleanup(func() { publicIPWait = old })
	env.fake.LagPublicIPRelease(1000)
	vm := newTestVM()
	with := vm.with(func(v *testVM) { v.attributes = "  public_ip = true\n" })
	without := vm.with(func(v *testVM) { v.attributes = "  public_ip = false\n" })
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: with.config(env)},
		resource.TestStep{
			Config: without.config(env),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "public_ip", "false"),
				resource.TestCheckNoResourceAttr(vmAddr, "public_ip_address"),
			),
			// The next refresh still sees the released address.
			ExpectNonEmptyPlan: true,
		},
	))
}

func TestAccVM_severalPublicIPsAreNotReleased(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM().with(func(v *testVM) { v.attributes = "  public_ip = true\n" })
	without := vm.with(func(v *testVM) { v.attributes = "  public_ip = false\n" })
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig: func() {
				env.fake.ChangeVM("vm-1", func(v *fakeapi.VM) {
					v.PublicIPs = append(v.PublicIPs, fakeapi.PublicIP{ID: "ip-x", Address: "203.0.113.200"})
				})
			},
			Config:      without.config(env),
			ExpectError: regexp.MustCompile(`has\s+2\s+public\s+IP`),
		},
		resource.TestStep{
			Config: vm.config(env),
			Check:  wantWrites(env, "DELETE", "/public-ips/ip-x", 0),
		},
	))
}

func TestAccVM_placementGroup(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	in := func(group string) testVM {
		return vm.with(func(v *testVM) { v.attributes = fmt.Sprintf("  placement_group_id = %q\n", group) })
	}
	member := func(group string) resource.TestCheckFunc {
		return onVM(env, func(got fakeapi.VM) error {
			if got.PlacementGroupID != group {
				return fmt.Errorf("group = %q, want %q", got.PlacementGroupID, group)
			}
			return nil
		})
	}
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: in("pg-1").config(env), Check: member("pg-1")},
		resource.TestStep{Config: in("pg-2").config(env), Check: member("pg-2")},
		resource.TestStep{Config: vm.config(env), Check: resource.ComposeAggregateTestCheckFunc(
			member(""), resource.TestCheckNoResourceAttr(vmAddr, "placement_group_id"))},
		resource.TestStep{Config: in("pg-3").config(env), Check: member("pg-3")},
		// Moved by someone else: the next apply moves it back.
		resource.TestStep{
			PreConfig: func() { env.fake.ChangeVM("vm-1", func(v *fakeapi.VM) { v.PlacementGroupID = "pg-4" }) },
			Config:    in("pg-3").config(env),
			Check:     member("pg-3"),
		},
	))
}

func TestAccVM_deleteForceStopsARunningVM(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	fastDeleteRetry(t, time.Second)
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			Config: env.config(""),
			Check: func(*terraform.State) error {
				want := []string{
					"POST /v1/vms", "DELETE /v1/vms/vm-1", "POST /v1/vms/vm-1/actions/force-stop", "DELETE /v1/vms/vm-1",
				}
				if got := env.fake.Writes(); !slices.Equal(got, want) {
					return fmt.Errorf("writes = %v, want %v", got, want)
				}
				return nil
			},
		},
	))
}

func TestAccVM_deleteRetriesWhileThePowerStateLags(t *testing.T) {
	for name, tc := range map[string]struct {
		status     string
		forceStops int
	}{
		"running":         {"running", 1},
		"already stopped": {"stopped", 0},
		"power unknown":   {"unknown", 0},
	} {
		t.Run(name, func(t *testing.T) {
			env := newAccEnv(t)
			env.requireFake(t)
			fastDeleteRetry(t, 5*time.Second)
			vm := newTestVM()
			resource.Test(t, vmCase(env,
				resource.TestStep{Config: vm.config(env)},
				resource.TestStep{
					PreConfig: func() {
						env.fake.ChangeVM("vm-1", func(v *fakeapi.VM) { v.Status = tc.status })
						env.fake.LagPowerState("vm-1", 3)
					},
					Config: env.config(""),
					Check: resource.ComposeAggregateTestCheckFunc(
						wantWrites(env, "POST", "/actions/force-stop", tc.forceStops),
						wantWrites(env, "DELETE", "/vm-1", 4),
					),
				},
			))
		})
	}
}

func TestAccVM_deleteGivesUpAndSaysWhetherItStoppedTheVM(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	fastDeleteRetry(t, 100*time.Millisecond)
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig:   func() { env.fake.LagPowerState("vm-1", 1000) },
			Config:      env.config(""),
			ExpectError: regexp.MustCompile(`(?s)must\s+be\s+stopped.*was\s+not\s+deleted.*provider\s+stopped\s+the\s+VM.*still\s+stopped`),
		},
		resource.TestStep{
			Config:      env.config(""),
			ExpectError: regexp.MustCompile(`(?s)must\s+be\s+stopped.*provider\s+did\s+not\s+stop\s+the\s+VM`),
		},
		resource.TestStep{
			PreConfig: func() { env.fake.LagPowerState("vm-1", 0) },
			Config:    env.config(""),
		},
	))
}

func TestAccVM_deleteNeedsPairingAndStopsNothing(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	env.fake.RequirePairing(testSecret)
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			Config:      env.config(""),
			ExpectError: regexp.MustCompile(`CLOUDAFRICA_ELEVATION=\$\(ca\s+auth\s+elevate\)`),
		},
		resource.TestStep{
			PreConfig: func() {
				if n := writes(env, "POST", "/actions/force-stop"); n != 0 {
					t.Errorf("an unpaired delete force-stopped %d times", n)
				}
				t.Setenv(envElevation, testSecret)
			},
			Config: env.config(""),
		},
	))
}

func TestAccVM_failedCreateWithTheVMPresentTaints(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	env.fake.ScriptOperation(fakeapi.OpVMCreate,
		fakeapi.Outcome{State: "failed", Apply: true, Message: "cloud-init failed"})
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env), ExpectError: regexp.MustCompile(`cloud-init\s+failed`)},
		resource.TestStep{
			Config:           vm.config(env),
			ConfigPlanChecks: expectAction(plancheck.ResourceActionDestroyBeforeCreate),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "id", "vm-2"),
				wantWrites(env, "DELETE", "/vm-1", 2),
			),
		},
	))
}

func TestAccVM_compensatedCreateLeavesNothing(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	// The operation cannot be read again, so only the create can forget the VM.
	env.fake.ScriptOperation(fakeapi.OpVMCreate,
		fakeapi.Outcome{State: "failed", Message: "rolled back", PollStatus: 500, PollsBeforeStatus: 2})
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env), ExpectError: regexp.MustCompile(`rolled\s+back`)},
		resource.TestStep{
			Config:           vm.config(env),
			ConfigPlanChecks: expectAction(plancheck.ResourceActionCreate),
		},
	))
}

// A create whose outcome is unknown keeps the VM id, and neither forgets nor
// deletes the VM until the operation says what became of it.
func TestAccVM_createWithAnUnknownOutcome(t *testing.T) {
	shortTimeout := "  timeouts = { create = \"3s\" }\n"
	for name, tc := range map[string]struct {
		attributes string
		outcome    fakeapi.Outcome
		want       string
	}{
		"times out": {shortTimeout, fakeapi.Outcome{State: "running"}, `context\s+deadline`},
		"loses the poll": {
			"", fakeapi.Outcome{State: "running", PollStatus: 500, PollsBeforeStatus: 1}, `Scripted\s+poll\s+failure`,
		},
		"operation 404": {
			"", fakeapi.Outcome{State: "running", PollStatus: 404, PollsBeforeStatus: 1}, `No\s+such\s+operation|Not\s+Found|not\s+found`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			env := newAccEnv(t)
			env.requireFake(t)
			env.fake.ScriptOperation(fakeapi.OpVMCreate, tc.outcome)
			vm := newTestVM().with(func(v *testVM) { v.attributes = tc.attributes })
			resource.Test(t, vmCase(env,
				resource.TestStep{
					Config:      vm.config(env),
					ExpectError: regexp.MustCompile(`(?s)(` + tc.want + `).*terraform\s+untaint`),
				},
				resource.TestStep{
					RefreshState:       true,
					Check:              resource.TestCheckResourceAttr(vmAddr, "id", "vm-1"),
					ExpectNonEmptyPlan: true,
				},
				resource.TestStep{
					Config:      vm.config(env),
					ExpectError: regexp.MustCompile(`terraform\s+state\s+rm`),
				},
				// The refused delete has left no private state; the VM stays all the same.
				resource.TestStep{
					RefreshState:       true,
					Check:              resource.TestCheckResourceAttr(vmAddr, "id", "vm-1"),
					ExpectNonEmptyPlan: true,
				},
				resource.TestStep{
					PreConfig:        func() { env.fake.FinishOperations("complete") },
					Config:           vm.config(env),
					ConfigPlanChecks: expectAction(plancheck.ResourceActionDestroyBeforeCreate),
					Check:            resource.TestCheckResourceAttr(vmAddr, "id", "vm-2"),
				},
			))
		})
	}
}

func TestAccVM_createThatLaterFailsIsForgotten(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	env.fake.ScriptOperation(fakeapi.OpVMCreate, fakeapi.Outcome{State: "running"})
	vm := newTestVM().with(func(v *testVM) { v.attributes = "  timeouts = { create = \"3s\" }\n" })
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env), ExpectError: regexp.MustCompile(`terraform\s+untaint`)},
		resource.TestStep{
			PreConfig:        func() { env.fake.FinishOperations("failed") },
			Config:           vm.config(env),
			ConfigPlanChecks: expectAction(plancheck.ResourceActionCreate),
		},
	))
}

func TestAccVM_createKeepsTheOperationsLatestTarget(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	env.fake.ScriptOperation(fakeapi.OpVMCreate, fakeapi.Outcome{State: "running", Retarget: "vm-moved"})
	vm := newTestVM().with(func(v *testVM) { v.attributes = "  timeouts = { create = \"3s\" }\n" })
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env), ExpectError: regexp.MustCompile(`terraform\s+untaint`)},
		resource.TestStep{
			RefreshState:       true,
			Check:              resource.TestCheckResourceAttr(vmAddr, "id", "vm-moved"),
			ExpectNonEmptyPlan: true,
		},
		resource.TestStep{
			PreConfig: func() { env.fake.FinishOperations("complete") },
			Config:    vm.config(env),
		},
	))
}

func TestAccVM_createThatNeedsSupport(t *testing.T) {
	forget := "removed {\n  from = cloudafrica_vm.test\n  lifecycle {\n    destroy = false\n  }\n}\n"
	for name, outcome := range map[string]fakeapi.Outcome{
		"no created resource": {NoCreatedResource: true, Message: "parked for staff"},
		"staff needed":        {SupportNeed: "staff", Message: "parked for staff"},
	} {
		t.Run(name, func(t *testing.T) {
			env := newAccEnv(t)
			env.requireFake(t)
			env.fake.ScriptOperation(fakeapi.OpVMCreate, outcome)
			vm := newTestVM()
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: protoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: vm.config(env),
						ExpectError: regexp.MustCompile(
							`(?s)temporal:default/vm\.provision/run-1.*parked\s+for\s+staff.*Do\s+not\s+apply\s+again`),
					},
					{
						RefreshState:       true,
						Check:              resource.TestCheckResourceAttr(vmAddr, "id", "vm-1"),
						ExpectNonEmptyPlan: true,
					},
					{Config: env.config(forget)},
				},
			})
		})
	}
}

// A completed create whose VM never became readable cannot be deleted blind.
func TestAccVM_parkedCreateIsNotDeleted(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	env.fake.ScriptOperation(fakeapi.OpVMCreate, fakeapi.Outcome{NoCreatedResource: true, SupportNeed: "staff"})
	vm := newTestVM()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: vm.config(env), ExpectError: regexp.MustCompile(`Do\s+not\s+apply\s+again`)},
			{
				Config:      vm.config(env),
				ExpectError: regexp.MustCompile(`terraform\s+state\s+rm`),
			},
			{Config: env.config("removed {\n  from = cloudafrica_vm.test\n  lifecycle {\n    destroy = false\n  }\n}\n")},
		},
	})
}

// beforeApply runs between a step's plan and its apply.
type beforeApply func()

func (f beforeApply) CheckPlan(context.Context, plancheck.CheckPlanRequest, *plancheck.CheckPlanResponse) {
	f()
}

func between(f func()) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{beforeApply(f)}}
}

func noCollisions(env accEnv) resource.TestCheckFunc {
	return func(*terraform.State) error {
		if n := env.fake.Collisions(); n != 0 {
			return fmt.Errorf("%d writes reached a busy VM: %v", n, env.fake.Writes())
		}
		return nil
	}
}

func TestAccVM_deletedBetweenPlanAndApply(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			Config:           env.config(""),
			ConfigPlanChecks: between(func() { env.fake.RemoveVM("vm-1") }),
		},
	))
}

// The rule here names the VM by a literal id, so Terraform does not order its
// writes after the VM's and only the provider keeps them apart. The sleeps make
// each rule write start while a VM write is running.
func TestAccVM_writesToOneVMDoNotOverlap(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	renamed := vm.with(func(v *testVM) { v.name = randomName() })
	rule := strings.Replace(ruleBlock(sshRule+"  depends_on = [terraform_data.before]\n"),
		"cloudafrica_vm.test.id", `"vm-1"`, 1)
	const sleeps = `
resource "terraform_data" "before" {
  provisioner "local-exec" {
    command = "sleep 1"
  }
}

resource "terraform_data" "after" {
  depends_on = [cloudafrica_vm_firewall_rule.test]
  provisioner "local-exec" {
    when    = destroy
    command = "sleep 1"
  }
}
`
	both := renamed.config(env) + rule + sleeps
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig: func() { env.fake.SlowOperations(1) },
			Config:    both,
			Check:     noCollisions(env),
		},
		resource.TestStep{
			Config:  both,
			Destroy: true,
			Check:   noCollisions(env),
		},
	))
}

// A resize that may still happen is restarted once it has.
func TestAccVM_unconfirmedResizeIsRestartedLater(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM().with(func(v *testVM) { v.attributes = "  timeouts = { update = \"3s\" }\n" })
	bigger := vm.with(func(v *testVM) { v.vcpu = 4 })
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig:   func() { env.fake.ScriptOperation(fakeapi.OpVMResize, fakeapi.Outcome{State: "running"}) },
			Config:      bigger.config(env),
			ExpectError: regexp.MustCompile(`could\s+not\s+confirm`),
		},
		resource.TestStep{
			PreConfig: func() { env.fake.FinishOperations("complete") },
			Config:    bigger.config(env),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "vcpu", "4"),
				wantWrites(env, "POST", "/actions/apply-pending-restart", 1),
			),
		},
	))
}

func TestAccVM_publicIPRelease404IsCheckedAgain(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM().with(func(v *testVM) { v.attributes = "  public_ip = true\n" })
	without := vm.with(func(v *testVM) { v.attributes = "  public_ip = false\n" })
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig:   func() { env.fake.FailNextDetachWith404(false) },
			Config:      without.config(env),
			ExpectError: regexp.MustCompile(`Releasing\s+the\s+public\s+IP`),
		},
		resource.TestStep{
			PreConfig: func() { env.fake.FailNextDetachWith404(true) },
			Config:    without.config(env),
			Check:     resource.TestCheckResourceAttr(vmAddr, "public_ip", "false"),
		},
	))
}

func TestAccVM_leftItsPlacementGroupBetweenPlanAndApply(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	in := func(group string) testVM {
		return vm.with(func(v *testVM) { v.attributes = fmt.Sprintf("  placement_group_id = %q\n", group) })
	}
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: in("pg-1").config(env)},
		resource.TestStep{
			Config: in("pg-2").config(env),
			ConfigPlanChecks: between(func() {
				env.fake.ChangeVM("vm-1", func(v *fakeapi.VM) { v.PlacementGroupID = "" })
			}),
			Check: resource.TestCheckResourceAttr(vmAddr, "placement_group_id", "pg-2"),
		},
	))
}

func TestAccVM_createWithALostAnswer(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{
			PreConfig:   func() { env.fake.LoseNextAnswer("POST", "/v1/vms", 502, false) },
			Config:      vm.config(env),
			ExpectError: regexp.MustCompile(`(?s)could\s+not\s+confirm.*may\s+create\s+a\s+second\s+VM`),
		},
		resource.TestStep{Config: vm.config(env)},
	))
}

func TestAccVM_resizeWithALostAnswerIsRestartedLater(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	bigger := vm.with(func(v *testVM) { v.vcpu = 4 })
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig:   func() { env.fake.LoseNextAnswer("POST", "/actions/resize", 502, true) },
			Config:      bigger.config(env),
			ExpectError: regexp.MustCompile(`could\s+not\s+confirm`),
		},
		resource.TestStep{
			PreConfig: func() { env.fake.FinishOperations("complete") },
			Config:    bigger.config(env),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "vcpu", "4"),
				wantWrites(env, "POST", "/actions/apply-pending-restart", 1),
			),
		},
	))
}

func TestAccVM_unconfirmedDeleteDoesNotSayTheVMWasKept(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	fastDeleteRetry(t, time.Second)
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig: func() {
				env.fake.ScriptOperation(fakeapi.OpVMDelete, fakeapi.Outcome{PollStatus: 500})
			},
			Config: env.config(""),
			// The note ends the output: nothing says the VM is still stopped.
			ExpectError: regexp.MustCompile(`(?s)could\s+not\s+confirm.*may\s+still\s+be\s+deleted.*` +
				`stopped\s+the\s+VM\s+before\s+deleting\s+it\.\s*$`),
		},
		resource.TestStep{
			PreConfig: func() { env.fake.FinishOperations("complete") },
			Config:    env.config(""),
		},
	))
}

func TestAccVM_deleteWithALostAnswer(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig:   func() { env.fake.LoseNextAnswer("DELETE", "/v1/vms/vm-1", 502, false) },
			Config:      env.config(""),
			ExpectError: regexp.MustCompile(`Deleting\s+VM:\s+could\s+not\s+confirm`),
		},
		resource.TestStep{Config: env.config("")},
	))
}

func TestAccVM_failedDiskAddIsFinishedByTheNextApply(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	more := vm.with(func(v *testVM) { v.extra = []int{10, 20} })
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig: func() {
				env.fake.ScriptOperation(fakeapi.OpVMAddDisk, fakeapi.Outcome{})
				env.fake.ScriptOperation(fakeapi.OpVMAddDisk, fakeapi.Outcome{State: "failed", Message: "no space"})
			},
			Config:      more.config(env),
			ExpectError: regexp.MustCompile(`no\s+space`),
		},
		resource.TestStep{
			Config: more.config(env),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "extra_disks.#", "2"),
				wantWrites(env, "POST", "/actions/add-disk", 3),
			),
		},
	))
}

// Only a 404 says that something is gone.
func TestAccVM_failedReadForgetsNothing(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	config := env.config(newTestVM().block() + ruleBlock(sshRule))
	broken := func(suffix string) resource.TestStep {
		return resource.TestStep{
			PreConfig:    func() { env.fake.LoseNextAnswer("GET", suffix, 500, false) },
			RefreshState: true,
			ExpectError:  regexp.MustCompile(`Scripted\s+gateway\s+failure`),
		}
	}
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: config},
		broken("/v1/vms/vm-1"),
		broken("/disks"),
		broken("/firewall-rules"),
		resource.TestStep{
			Config: config,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "id", "vm-1"),
				wantWrites(env, "POST", "/v1/vms", 1),
				wantWrites(env, "POST", "/firewall-rules", 1),
			),
		},
	))
}

func TestAccVM_refusedChangesLeaveNoRestartPending(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig: func() {
				env.fake.ScriptOperation(fakeapi.OpVMResize, fakeapi.Outcome{State: "failed", Message: "no capacity"})
			},
			Config:      vm.with(func(v *testVM) { v.vcpu = 4 }).config(env),
			ExpectError: regexp.MustCompile(`no\s+capacity`),
		},
		resource.TestStep{
			Config: vm.config(env),
			Check:  wantWrites(env, "POST", "/actions/apply-pending-restart", 0),
		},
	))
}

func TestAccVM_unconfirmedDiskResizeDoesNotRestart(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM().with(func(v *testVM) { v.attributes = "  timeouts = { update = \"3s\" }\n" })
	bigger := vm.with(func(v *testVM) { v.boot = 55 })
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig:   func() { env.fake.ScriptOperation(fakeapi.OpVMResize, fakeapi.Outcome{State: "running"}) },
			Config:      bigger.config(env),
			ExpectError: regexp.MustCompile(`could\s+not\s+confirm`),
		},
		resource.TestStep{
			PreConfig: func() { env.fake.FinishOperations("complete") },
			Config:    bigger.config(env),
			Check:     wantWrites(env, "POST", "/actions/apply-pending-restart", 0),
		},
	))
}

func TestAccVM_restartStaysPendingUntilThePowerStateIsKnown(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	bigger := vm.with(func(v *testVM) { v.vcpu = 4 })
	status := func(s string) func() {
		return func() { env.fake.ChangeVM("vm-1", func(v *fakeapi.VM) { v.Status = s }) }
	}
	resource.Test(t, vmCase(env,
		resource.TestStep{
			Config: vm.config(env),
			Check: func(*terraform.State) error {
				env.fake.ChangeVM("vm-1", func(v *fakeapi.VM) { v.StagesResizes = true })
				env.fake.ScriptOperation(fakeapi.OpVMRestart,
					fakeapi.Outcome{State: "failed", Message: "the guest did not shut down"})
				return nil
			},
		},
		resource.TestStep{Config: bigger.config(env), ExpectError: regexp.MustCompile(`did\s+not\s+shut\s+down`)},
		resource.TestStep{
			PreConfig:   status("unknown"),
			Config:      bigger.config(env),
			ExpectError: regexp.MustCompile(`neither\s+running\s+nor\s+stopped`),
		},
		resource.TestStep{
			PreConfig: status("running"),
			Config:    bigger.config(env),
			// The change stayed pending: restart again, with no second resize.
			Check: resource.ComposeAggregateTestCheckFunc(
				wantWrites(env, "POST", "/actions/resize", 1),
				wantWrites(env, "POST", "/actions/apply-pending-restart", 2),
			),
		},
		resource.TestStep{Config: bigger.config(env), PlanOnly: true},
	))
}

func TestAccVM_refusedChangeIsRetriedByTheNextApply(t *testing.T) {
	with := func(attributes string) func(*testVM) {
		return func(v *testVM) { v.attributes = attributes }
	}
	script := func(kind string) func(accEnv) {
		return func(env accEnv) {
			env.fake.ScriptOperation(kind, fakeapi.Outcome{State: "failed", Message: "refused by the platform"})
		}
	}
	lose := func(method, suffix string, status int) func(accEnv) {
		return func(env accEnv) { env.fake.LoseNextAnswer(method, suffix, status, false) }
	}
	const inGroup = "  placement_group_id = \"pg-1\"\n"
	for name, tc := range map[string]struct {
		before, after  func(*testVM)
		fail           func(accEnv)
		want           string
		method, suffix string
	}{
		"rename": {
			with(""), func(v *testVM) { v.name += "-renamed" }, script(fakeapi.OpVMRename),
			`refused\s+by\s+the\s+platform`, "POST", "/actions/rename",
		},
		"public IP attach": {
			with(""), with("  public_ip = true\n"), script(fakeapi.OpPublicIPAttach),
			`refused\s+by\s+the\s+platform`, "POST", "/public-ips",
		},
		"placement join": {
			with(""), with(inGroup), lose("PUT", "/members/vm-1", 422),
			`Adding\s+VM\s+to\s+the\s+placement\s+group`, "PUT", "/members/vm-1",
		},
		"placement leave answering 404": {
			with(inGroup), with(""), lose("DELETE", "/members/vm-1", 404),
			`Scripted\s+gateway\s+failure`, "DELETE", "/members/vm-1",
		},
	} {
		t.Run(name, func(t *testing.T) {
			env := newAccEnv(t)
			env.requireFake(t)
			vm := newTestVM().with(tc.before)
			changed := vm.with(tc.after)
			var sent int
			resource.Test(t, vmCase(env,
				resource.TestStep{Config: vm.config(env)},
				resource.TestStep{
					PreConfig: func() {
						sent = writes(env, tc.method, tc.suffix)
						tc.fail(env)
					},
					Config:      changed.config(env),
					ExpectError: regexp.MustCompile(tc.want),
				},
				resource.TestStep{
					Config:           changed.config(env),
					ConfigPlanChecks: expectAction(plancheck.ResourceActionUpdate),
					Check: func(*terraform.State) error {
						// A request answered in front of the API is not among its writes.
						if writes(env, tc.method, tc.suffix) == sent {
							return fmt.Errorf("the change was not sent again: %v", env.fake.Writes())
						}
						return nil
					},
				},
				resource.TestStep{Config: changed.config(env), PlanOnly: true},
			))
		})
	}
}

func TestAccVM_placementLeave404ThatCannotBeCheckedSaysSo(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	grouped := vm.with(func(v *testVM) { v.attributes = "  placement_group_id = \"pg-1\"\n" })
	var stop func()
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: grouped.config(env)},
		resource.TestStep{
			Config: vm.config(env),
			ConfigPlanChecks: between(func() {
				env.fake.LoseNextAnswer("DELETE", "/members/vm-1", 404, false)
				stop = env.fake.DropRequests("GET", "/v1/vms/vm-1")
			}),
			ExpectError: regexp.MustCompile(`checking\s+whether\s+the\s+VM\s+already\s+left`),
		},
		resource.TestStep{PreConfig: func() { stop() }, Config: vm.config(env)},
	))
}

func TestAccVM_writeWithNoAnswerCannotBeConfirmed(t *testing.T) {
	attributes := func(a string) func(*testVM) { return func(v *testVM) { v.attributes = a } }
	resize := func(v *testVM) { v.vcpu = 4 }
	const inGroup = "  placement_group_id = \"pg-1\"\n"
	for name, tc := range map[string]struct {
		before, after  func(*testVM)
		method, suffix string
	}{
		"rename":           {attributes(""), func(v *testVM) { v.name += "-renamed" }, "POST", "/actions/rename"},
		"public IP attach": {attributes(""), attributes("  public_ip = true\n"), "POST", "/public-ips"},
		"public IP release": {
			attributes("  public_ip = true\n"), attributes("  public_ip = false\n"), "DELETE", "/public-ips/ip-1",
		},
		"placement join":  {attributes(""), attributes(inGroup), "PUT", "/members/vm-1"},
		"placement leave": {attributes(inGroup), attributes(""), "DELETE", "/members/vm-1"},
		"resize":          {attributes(""), resize, "POST", "/actions/resize"},
		"disk add":        {attributes(""), func(v *testVM) { v.extra = []int{10} }, "POST", "/actions/add-disk"},
		"restart":         {attributes(""), resize, "POST", "/actions/apply-pending-restart"},
	} {
		t.Run(name, func(t *testing.T) {
			env := newAccEnv(t)
			env.requireFake(t)
			vm := newTestVM().with(tc.before)
			changed := vm.with(tc.after)
			var stop func()
			suffix := tc.suffix
			resource.Test(t, vmCase(env,
				resource.TestStep{Config: vm.config(env)},
				resource.TestStep{
					PreConfig: func() {
						if got, ok := env.fake.VM("vm-1"); ok && len(got.PublicIPs) > 0 && tc.method == "DELETE" {
							suffix = "/public-ips/" + got.PublicIPs[0].ID
						}
						stop = env.fake.DropRequests(tc.method, suffix)
					},
					Config:      changed.config(env),
					ExpectError: regexp.MustCompile(`could\s+not\s+confirm`),
				},
				resource.TestStep{PreConfig: func() { stop() }, Config: changed.config(env)},
			))
		})
	}
}

func TestAccVM_forceStopWithNoAnswerCannotBeConfirmed(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	var stop func()
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig:   func() { stop = env.fake.DropRequests("POST", "/actions/force-stop") },
			Config:      env.config(""),
			ExpectError: regexp.MustCompile(`Stopping\s+VM\s+before\s+deleting\s+it:\s+could\s+not\s+confirm`),
		},
		resource.TestStep{PreConfig: func() { stop() }, Config: env.config("")},
	))
}

// A force-stop refused as a conflict may mean someone else is stopping the VM,
// so the delete is still retried.
func TestAccVM_deleteCarriesOnWhenForceStopConflicts(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	fastDeleteRetry(t, 30*time.Second)
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig: func() {
				env.fake.LoseNextAnswer("POST", "/actions/force-stop", 409, false)
				go func() {
					// The other stop lands while the delete is being retried.
					for t.Context().Err() == nil && writes(env, "DELETE", "/vm-1") < 3 {
						time.Sleep(5 * time.Millisecond)
					}
					env.fake.ChangeVM("vm-1", func(v *fakeapi.VM) { v.Status = "stopped" })
				}()
			},
			Config: env.config(""),
		},
	))
}

func TestAccVM_failedForceStopEndsTheDelete(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	fastDeleteRetry(t, time.Second)
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig: func() {
				env.fake.ScriptOperation(fakeapi.OpVMForceStop,
					fakeapi.Outcome{State: "failed", Message: "the hypervisor refused"})
			},
			Config:      env.config(""),
			ExpectError: regexp.MustCompile(`(?s)Stopping\s+VM\s+before\s+deleting\s+it.*hypervisor\s+refused`),
		},
		resource.TestStep{
			PreConfig: func() {
				if n := writes(env, "DELETE", "/vm-1"); n != 1 {
					t.Errorf("%d deletes after a failed force-stop, want 1", n)
				}
			},
			Config: env.config(""),
		},
	))
}

func TestAccVM_deleteThatRunsOutOfTimeSaysSo(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	old := vmDeleteRetry
	vmDeleteRetry = retryPolicy{interval: time.Hour, window: time.Hour}
	t.Cleanup(func() { vmDeleteRetry = old })
	vm := newTestVM().with(func(v *testVM) { v.attributes = "  timeouts = { delete = \"2s\" }\n" })
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			PreConfig: func() {
				env.fake.ChangeVM("vm-1", func(v *fakeapi.VM) { v.Status = "stopped" })
				env.fake.LagPowerState("vm-1", 1000)
			},
			Config:      env.config(""),
			ExpectError: regexp.MustCompile(`(?s)Gave\s+up\s+waiting\s+to\s+retry.*context\s+deadline`),
		},
		resource.TestStep{PreConfig: func() { env.fake.LagPowerState("vm-1", 0) }, Config: env.config("")},
	))
}

// A create the API refused started nothing, and says so plainly.
func TestAccVM_refusedCreate(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{
			PreConfig:   func() { env.fake.LoseNextAnswer("POST", "/v1/vms", 422, false) },
			Config:      vm.config(env),
			ExpectError: regexp.MustCompile(`Creating\s+VM:\s+unprocessable\s+entity`),
		},
		resource.TestStep{Config: vm.config(env)},
	))
}

func TestAccVM_createReadBackFailureKeepsTheVM(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	resource.Test(t, vmCase(env,
		resource.TestStep{
			PreConfig: func() { env.fake.LoseNextAnswer("GET", "/v1/vms/vm-1", 500, false) },
			Config:    vm.config(env),
			Check:     wantWrites(env, "POST", "/v1/vms", 1),
		},
		resource.TestStep{Config: vm.config(env), Check: resource.TestCheckResourceAttr(vmAddr, "id", "vm-1")},
	))
}

func TestAccVM_updateReadBackFailureKeepsTheChange(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	renamed := vm.with(func(v *testVM) { v.name = randomName() })
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env)},
		resource.TestStep{
			Config:           renamed.config(env),
			ConfigPlanChecks: between(func() { env.fake.LoseNextAnswer("GET", "/v1/vms/vm-1", 500, false) }),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(vmAddr, "name", renamed.name),
				wantWrites(env, "POST", "/actions/rename", 1),
			),
		},
	))
}

func TestAccVM_unresolvedCreateThatEndsBadlyCanBeDestroyed(t *testing.T) {
	for _, state := range []string{"failed", "cancelled"} {
		t.Run(state, func(t *testing.T) {
			env := newAccEnv(t)
			env.requireFake(t)
			env.fake.ScriptOperation(fakeapi.OpVMCreate, fakeapi.Outcome{State: "running"})
			vm := newTestVM().with(func(v *testVM) { v.attributes = "  timeouts = { create = \"3s\" }\n" })
			resource.Test(t, vmCase(env,
				resource.TestStep{Config: vm.config(env), ExpectError: regexp.MustCompile(`terraform\s+untaint`)},
				resource.TestStep{
					Config:           env.config(""),
					ConfigPlanChecks: between(func() { env.fake.FinishOperations(state) }),
				},
			))
		})
	}
}

func TestAccVM_emptyExtraDisks(t *testing.T) {
	env := newAccEnv(t)
	vm := newTestVM().with(func(v *testVM) { v.extra = []int{} })
	resource.Test(t, vmCase(env,
		resource.TestStep{Config: vm.config(env), Check: resource.TestCheckResourceAttr(vmAddr, "extra_disks.#", "0")},
	))
}

func TestAccVM_importChecksTheVPC(t *testing.T) {
	env := newAccEnv(t)
	env.requireFake(t)
	vm := newTestVM()
	elsewhere := vm.with(func(v *testVM) { v.vpc = "another-vpc" })
	var id string
	resource.Test(t, vmCase(env,
		resource.TestStep{
			PreConfig: func() { id = env.createVMOutOfBand(t, vm) },
			Config:    env.config(""),
		},
		resource.TestStep{
			Config:             vm.config(env),
			ResourceName:       vmAddr,
			ImportState:        true,
			ImportStatePersist: true,
			ImportStateIdFunc:  func(*terraform.State) (string, error) { return id, nil },
		},
		resource.TestStep{
			Config:      elsewhere.config(env),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`Cannot\s+change\s+vpc_id\s+after\s+creation`),
		},
		resource.TestStep{Config: vm.config(env)},
	))
}
