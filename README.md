# Terraform Provider for CloudAfrica

Terraform provider for the CloudAfrica Nebula platform, built on the [Terraform Plugin Framework](https://github.com/hashicorp/terraform-plugin-framework).

> **Status (2026-11-30):** in development, with no release yet. The provider has the resources `cloudafrica_vm`, `cloudafrica_vm_firewall_rule` and `cloudafrica_vpc`, and the data sources `cloudafrica_datacenters`, `cloudafrica_os_images`, `cloudafrica_ssh_key`, `cloudafrica_ssh_keys`, `cloudafrica_vpc` and `cloudafrica_vpcs`. It was scaffolded from HashiCorp's `terraform-provider-scaffolding-framework` template.


## Requirements

- [Terraform](https://developer.hashicorp.com/terraform/downloads) >= 1.0
- [Go](https://golang.org/doc/install) >= 1.25.8

## Building the Provider

1. Clone the repository
1. Enter the repository directory
1. Build the provider using the Go `install` command:

```shell
go install
```

## Adding Dependencies

This provider uses [Go modules](https://github.com/golang/go/wiki/Modules).
Please see the Go documentation for the most up to date information about using Go modules.

To add a new dependency `github.com/author/dependency` to your Terraform provider:

```shell
go get github.com/author/dependency
go mod tidy
```

Then commit the changes to `go.mod` and `go.sum`.

## Using the Provider

Set an API `token` in the provider block, or through the `CLOUDAFRICA_TOKEN` environment variable. The API `endpoint` (`CLOUDAFRICA_ENDPOINT`, without `/v1`) defaults to `https://api.cloudafrica.net`. A personal token needs a paired secret in `elevation` (`CLOUDAFRICA_ELEVATION`) for protected actions such as deleting a VM or a VPC, or attaching or releasing the public IP of an existing VM. Get it from `ca auth elevate`, run with `CLOUDAFRICA_TOKEN` set to the provider's token, and `CLOUDAFRICA_ENDPOINT` set to its endpoint if that is not the default. See [docs](docs/index.md) and [examples](examples).

## Developing the Provider

If you wish to work on the provider, you'll first need [Go](http://www.golang.org) installed on your machine (see [Requirements](#requirements) above).

To compile the provider, run `go install`. This will build the provider and put the provider binary in the `$GOPATH/bin` directory.

To generate or update documentation, run `make generate`.

In order to run the full suite of Acceptance tests, run `make testacc`.

*Note:* Acceptance tests run against an in-memory fake API by default. If `CLOUDAFRICA_ENDPOINT` is set, they run against that endpoint with `CLOUDAFRICA_TOKEN`: they then create real resources, which may cost money, tests that need the fake are skipped, and the production endpoint is refused.

```shell
make testacc
```

## Licence

Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd. Licensed under the [Mozilla Public License 2.0](LICENSE).

New source files carry this header:

```go
// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0
```

Files derived from HashiCorp's `terraform-provider-scaffolding-framework` template keep their original `Copyright IBM Corp.` notice, as MPL-2.0 requires.
