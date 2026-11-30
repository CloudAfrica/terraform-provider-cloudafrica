# Terraform Provider for CloudAfrica

Manage CloudAfrica virtual machines, firewall rules and VPCs with Terraform, through the CloudAfrica public API.

> **Status:** `v0.x` releases are private. The provider is not in the Terraform Registry yet, and its schema may change between `v0.x` releases.

## What you can manage

| Resources | Data sources |
|---|---|
| `cloudafrica_vm` | `cloudafrica_datacenters`, `cloudafrica_os_images` |
| `cloudafrica_vm_firewall_rule` | `cloudafrica_ssh_key`, `cloudafrica_ssh_keys` |
| `cloudafrica_vpc` | `cloudafrica_vpc`, `cloudafrica_vpcs` |

SSH keys are read-only: add them in the customer portal. The provider does not manage VM power state. It starts or stops a VM only to restart it after a CPU or memory change, and to delete it.

Every resource supports `terraform import`. See the [provider documentation](docs/index.md) and [examples](examples).

## Requirements

- [Terraform](https://developer.hashicorp.com/terraform/downloads) 1.0 or later. CI tests 1.13 and 1.14.
- [Go](https://golang.org/doc/install) 1.26 or later, only to build from source.

## Install

Download the archive for your platform from this repository's releases. Unzip it into your local plugin directory, for example on 64-bit Linux:

```shell
dir=~/.terraform.d/plugins/registry.terraform.io/cloudafrica/cloudafrica/0.1.0/linux_amd64
mkdir -p "$dir"
unzip terraform-provider-cloudafrica_0.1.0_linux_amd64.zip -d "$dir"
```

Then require it and run `terraform init`:

```terraform
terraform {
  required_providers {
    cloudafrica = {
      source  = "cloudafrica/cloudafrica"
      version = "0.1.0"
    }
  }
}
```

## Authenticate

Create an API token in the customer portal. Set it with the `CLOUDAFRICA_TOKEN` environment variable, or with `token` in the provider block. The API `endpoint` (`CLOUDAFRICA_ENDPOINT`, without `/v1`) defaults to `https://api.cloudafrica.net`.

A personal token needs a paired secret in `elevation` (`CLOUDAFRICA_ELEVATION`) for protected actions: deleting a VM or a VPC, and attaching or releasing a public IP of an existing VM. With `CLOUDAFRICA_TOKEN` exported as the provider's token (and `CLOUDAFRICA_ENDPOINT` if you changed it), run the following command and confirm in the portal:

```shell
CLOUDAFRICA_ELEVATION=$(ca auth elevate) && export CLOUDAFRICA_ELEVATION
```

## Token scopes

Give the token the scopes for what your configuration does.

| What the provider does | Scope |
|---|---|
| Read VPCs, public IPs and firewall rules | `read:network` |
| Create and rename a VPC; create, change and delete firewall rules | `write:network` |
| Delete a VPC | `protected:network` |
| Attach or release a public IP of an existing VM | `protected:network` |
| Read VMs, disks, OS images and datacenters | `read:compute` |
| Create a VM (with or without a public IP), rename, resize, add a disk, change its placement group | `write:compute` |
| Delete a VM (destroy, or a rebuild) | `protected:compute`, and `write:compute` to stop a running VM |
| Read SSH keys (`cloudafrica_ssh_key`, `cloudafrica_ssh_keys`) | `read:ssh-keys` |

## Unattended use (CI)

| | Personal token | Service-account token |
|---|---|---|
| Long-lived | yes, up to "Never" expiry | yes, up to "Never" expiry |
| `write:` actions | no pairing | no pairing; changing resources needs Admin access |
| Create a VM | needs Admin access | needs Admin access |
| `protected:` actions | a person pairs the token, for the elevation window (1 hour by default) | no pairing; deleting needs Admin access |
| Create or delete a VPC | yes (deleting is protected) | no |
| SSH key data sources | yes | no (put the key ids in the configuration) |

A fully unattended pipeline, destroy included, uses a service-account token. It manages VMs and firewall rules, reads the VPC through a data source and takes `ssh_key_ids` as literal ids. A configuration that creates a VPC needs a personal token, and a person to pair that token before the VPC is destroyed.

## Develop

To build and install the provider into `$GOPATH/bin`, run `go install`. To regenerate the documentation after a schema or example change, run `make generate`.

### Tests

`make testacc` runs the acceptance tests against an in-memory fake API. If `CLOUDAFRICA_ENDPOINT` is set, they run against that endpoint with `CLOUDAFRICA_TOKEN`: they then create real resources, which may cost money, tests that need the fake are skipped, and the production endpoint is refused.

`make testacc-staging` is the same run against a real non-production endpoint. It fails unless these variables are set:

| Variable | Value |
|---|---|
| `CLOUDAFRICA_ENDPOINT`, `CLOUDAFRICA_TOKEN` | the API and token under test |
| `CLOUDAFRICA_TEST_OS_IMAGE_ID` | an OS image id |
| `CLOUDAFRICA_TEST_DATACENTER` | a datacenter slug |
| `CLOUDAFRICA_TEST_VPC_ID` | an existing VPC |
| `CLOUDAFRICA_TEST_SSH_KEY_ID` | an SSH key of the account |

A personal token must be paired for the whole run. A service-account token cannot create VPCs, so run it with `make testacc-staging RUN='^TestAcc(VM|FirewallRule)_'`.

### Adding dependencies

```shell
go get github.com/author/dependency
go mod tidy
```

## Licence

Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd. Licensed under the [Mozilla Public License 2.0](LICENSE).

New source files carry this header:

```go
// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0
```

Files derived from HashiCorp's `terraform-provider-scaffolding-framework` template keep their original `Copyright IBM Corp.` notice, as MPL-2.0 requires.
