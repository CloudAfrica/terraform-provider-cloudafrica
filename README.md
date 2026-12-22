# Terraform Provider for CloudAfrica

Manage CloudAfrica virtual machines, firewall rules, VPCs, VIPs and placement groups with Terraform, through the CloudAfrica public API.

> **Status:** `v0.x`. The schema may change between `v0.x` releases. The provider is in the OpenTofu registry. It is not in the Terraform Registry yet, so Terraform users install it by hand.

## What you can manage

| Resources | Data sources |
|---|---|
| `cloudafrica_vm` | `cloudafrica_datacenters`, `cloudafrica_os_images` |
| `cloudafrica_vm_firewall_rule` | `cloudafrica_ssh_key`, `cloudafrica_ssh_keys` |
| `cloudafrica_vpc` | `cloudafrica_vpc`, `cloudafrica_vpcs` |
| `cloudafrica_placement_group` | |
| `cloudafrica_vip`, `cloudafrica_vip_member` | |
| `cloudafrica_vip_public_ip`, `cloudafrica_vip_firewall_rule` | |

SSH keys are read-only: add them in the customer portal. The provider does not manage VM power state. It starts or stops a VM only to restart it after a CPU or memory change, and to delete it.

Every resource supports `terraform import`. See the [provider documentation](docs/index.md) and the [examples](https://github.com/CloudAfrica/terraform-provider-cloudafrica/tree/main/examples): one for every resource and data source, and a full configuration for the Get started guide.

## Requirements

- [Terraform](https://developer.hashicorp.com/terraform/downloads) 1.0 or later. CI tests 1.13 and 1.14.
- [Go](https://golang.org/doc/install) 1.26 or later, only to build from source.

## Install

### OpenTofu

Require the provider and run `tofu init`:

```terraform
terraform {
  required_providers {
    cloudafrica = {
      source  = "cloudafrica/cloudafrica"
      version = "~> 0.1"
    }
  }
}
```

### Terraform

Terraform downloads providers from the Terraform Registry, which does not have this one. Download the archive for your platform from this repository's [releases](https://github.com/CloudAfrica/terraform-provider-cloudafrica/releases) and unzip it into your local plugin directory. For example, on 64-bit Linux:

```shell
dir=~/.terraform.d/plugins/registry.terraform.io/cloudafrica/cloudafrica/0.1.1/linux_amd64
mkdir -p "$dir"
unzip terraform-provider-cloudafrica_0.1.1_linux_amd64.zip -d "$dir"
```

Then require that version and run `terraform init`:

```terraform
terraform {
  required_providers {
    cloudafrica = {
      source  = "cloudafrica/cloudafrica"
      version = "0.1.1"
    }
  }
}
```

Each release has a checksum file, `terraform-provider-cloudafrica_<version>_SHA256SUMS`. Check the archive against it before you unzip it.

## Guides

- [Get started](docs/guides/getting-started.md): a VPC, a VM with a public IP and two firewall rules.
- [How the provider treats a VM](docs/guides/vm-lifecycle.md): power state, what changes in place and what needs a rebuild.
- [Troubleshooting](docs/guides/troubleshooting.md): what the provider's errors mean.
- [Store state in BigStorage](docs/guides/state-in-bigstorage.md)

## Authenticate and token scopes

Create an API token in the customer portal and set it with the `CLOUDAFRICA_TOKEN` environment variable, or with `token` in the provider block. The [provider documentation](docs/index.md) explains how to [pair a personal token](docs/index.md#authenticate) for protected actions, which [token scopes](docs/index.md#token-scopes) each action needs, and what a token can do in an [unattended pipeline](docs/index.md#unattended-use-ci).

## Contribute

See [CONTRIBUTING.md](CONTRIBUTING.md) to build the provider, run its tests and change its documentation.

Report a provider bug, a documentation problem or a feature request as a [GitHub issue](https://github.com/CloudAfrica/terraform-provider-cloudafrica/issues/new/choose). For your account, a VM or a bill, write to support@cloudafrica.net. Report a security problem to the same address, as [SECURITY.md](SECURITY.md) says.

## Licence

Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd. Licensed under the [Mozilla Public License 2.0](LICENSE).
