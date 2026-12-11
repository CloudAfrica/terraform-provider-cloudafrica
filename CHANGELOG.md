## 0.2.0 (Unreleased)

FEATURES:

* `cloudafrica_vm`: new `tags` attribute, a map of labels on the VM. It can be set when the VM is created and changed afterwards without rebuilding it.

NOTES:

* Documentation: guides to get started, to how the provider treats a VM, and to troubleshooting; the pages name the token scopes they need; the README installs from the OpenTofu registry.

## 0.1.1 (December 2, 2026)

NOTES:

* Releases are signed, so the Terraform Registry can verify them. v0.1.0 was not signed.

## 0.1.0 (December 2, 2026)

FEATURES:

* **New resources:** `cloudafrica_vm`, `cloudafrica_vm_firewall_rule`, `cloudafrica_vpc`
* **New data sources:** `cloudafrica_datacenters`, `cloudafrica_os_images`, `cloudafrica_ssh_key`, `cloudafrica_ssh_keys`, `cloudafrica_vpc`, `cloudafrica_vpcs`
