# Terraform Provider for CloudAfrica

Manage CloudAfrica virtual machines, firewall rules and VPCs with Terraform, through the CloudAfrica public API.

> **Status:** `v0.x`. The schema may change between `v0.x` releases. The provider is in the OpenTofu registry. It is not in the Terraform Registry yet, so Terraform users install it by hand.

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

Each release has a `SHA256SUMS` file and its signature, `SHA256SUMS.sig`. Check the archive against them if you want to confirm it.

## Authenticate

Create an API token in the customer portal. Set it with the `CLOUDAFRICA_TOKEN` environment variable, or with `token` in the provider block. The API `endpoint` (`CLOUDAFRICA_ENDPOINT`, without `/v1`) defaults to `https://api.cloudafrica.net`.

A personal token needs a paired secret in `elevation` (`CLOUDAFRICA_ELEVATION`) for protected actions: deleting a VM or a VPC, and attaching or releasing a public IP of an existing VM. With `CLOUDAFRICA_TOKEN` exported as the provider's token (and `CLOUDAFRICA_ENDPOINT` if you changed it), run the following command and confirm in the portal:

```shell
CLOUDAFRICA_ELEVATION=$(ca auth elevate) && export CLOUDAFRICA_ELEVATION
```

## Token scopes and CI

See the provider documentation for the [token scopes](docs/index.md#token-scopes) each action needs, and for what a personal or service-account token can do in an [unattended pipeline](docs/index.md#unattended-use-ci).

## Develop

To build and install the provider into `$GOPATH/bin`, run `go install`. To regenerate the documentation after a schema or example change, run `make generate`.

### Tests

`make testacc` runs the acceptance tests against an in-memory fake API. If `CLOUDAFRICA_ENDPOINT` is set, they run against that endpoint with `CLOUDAFRICA_TOKEN`: they then create real resources, which may cost money, tests that need the fake are skipped, and the production endpoint is refused.

`make testacc-staging` is the same run against a real non-production endpoint. It fails unless these variables are set:

| Variable | Value |
|---|---|
| `CLOUDAFRICA_ENDPOINT`, `CLOUDAFRICA_TOKEN` | the API and token under test |
| `CLOUDAFRICA_TEST_OS_IMAGE_ID` | the id of an OS image that takes SSH keys (not Windows) |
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
