## 0.3.1 (December 22, 2026)

BUG FIXES:

* `cloudafrica_vm_firewall_rule`: an imported rule that is open to every source now reads as `source = "any"`. A configuration that says `any` no longer plans an update for it.

## 0.3.0 (December 22, 2026)

FEATURES:

* **New resources:** `cloudafrica_placement_group`, `cloudafrica_vip`, `cloudafrica_vip_member`, `cloudafrica_vip_public_ip`, `cloudafrica_vip_firewall_rule`

## 0.2.0 (December 19, 2026)

FEATURES:

* `cloudafrica_vm`: new `tags` attribute, a map of labels on the VM. It can be set when the VM is created and changed afterwards without rebuilding it.

BUG FIXES:

* `cloudafrica_vm_firewall_rule`: a rule with `source = "any"` no longer plans an update on every run. Once the platform has synced the rule, the API reports it with no source, and the provider now keeps the configured `any`.

NOTES:

* Documentation: guides to get started, to how the provider treats a VM, and to troubleshooting; the pages name the token scopes they need; the README installs from the OpenTofu registry.

## 0.1.1 (December 2, 2026)

NOTES:

* Releases are signed, so the Terraform Registry can verify them. v0.1.0 was not signed.

## 0.1.0 (December 2, 2026)

FEATURES:

* **New resources:** `cloudafrica_vm`, `cloudafrica_vm_firewall_rule`, `cloudafrica_vpc`
* **New data sources:** `cloudafrica_datacenters`, `cloudafrica_os_images`, `cloudafrica_ssh_key`, `cloudafrica_ssh_keys`, `cloudafrica_vpc`, `cloudafrica_vpcs`
