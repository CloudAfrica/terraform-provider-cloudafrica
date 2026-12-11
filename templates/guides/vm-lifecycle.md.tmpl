---
page_title: "How the provider treats a VM"
subcategory: ""
description: |-
  Which changes to a cloudafrica_vm happen in place, which restart it, and which need a rebuild.
---

# How the provider treats a VM

## Power state

The provider does not manage power state. `status` is read-only: it shows the state the VM is in, and the provider never starts or stops a VM because you changed `status`. It stops or restarts a VM in two cases only:

- After a change to `vcpu` or `ram_mib` of a running VM, it restarts the VM so the new size takes effect. A stopped VM takes the new size the next time it is started. If the VM is in any other state, the provider reports an error and the change stays pending until you apply again.
- To delete a running VM, it force-stops the VM first.

## Changes made in place

| Attribute | What happens |
|---|---|
| `name` | The VM is renamed. `slug` changes with it. |
| `tags` | The map replaces all the tags of the VM. |
| `vcpu`, `ram_mib` | A running VM restarts. `vcpu` must be even and `ram_mib` a multiple of 2048. |
| `boot_disk_gib` | The disk grows. It cannot shrink. |
| `extra_disks` | Append an entry to add a disk, and raise `size_gib` to grow one. You cannot remove an entry. |
| `placement_group_id` | The VM moves to that placement group. |
| `public_ip` | The address is attached or released. This needs `protected:network`. |

## Changes that need a rebuild

`os_image_id`, `datacenter`, `vpc_id` and `ssh_key_ids` are fixed when the VM is created. Changing one gives the error "Cannot change ... after creation". The provider does not rebuild the VM for you, so a stray edit cannot destroy it.

To rebuild the VM with a new value:

1. Run `terraform taint cloudafrica_vm.NAME` (or `tofu taint`).
2. Change the value in the configuration.
3. Apply. The provider deletes the VM and creates a new one.

`apply -replace=cloudafrica_vm.NAME` does not work for this. Terraform checks the new value against the old VM first, and the provider refuses it. A VPC's `description` works the same way.

## A create that does not finish

If a create fails and leaves a VM behind, or the provider cannot confirm that it finished, state records the VM as tainted, so the next apply replaces it. If the VM is fine once the operation completes, run `terraform untaint cloudafrica_vm.NAME` to keep it.

If the provider never learned the id of the VM, the error says so. Applying again may then create a second VM, so look for the VM in the customer portal first.

If the error says CloudAfrica support has to finish the VM, do not apply again until support has replied.

## Import

Import a VM with its id, for example `terraform import cloudafrica_vm.web vm_4ieopygwn6`. The first apply after an import records the `os_image_id`, `datacenter`, `ssh_key_ids` and `accept_terms` from your configuration in state. It does not check them against the VM and does not change the VM.
