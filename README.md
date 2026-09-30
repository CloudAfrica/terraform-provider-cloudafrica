# Terraform Provider for CloudAfrica

Terraform provider for the CloudAfrica Nebula platform, built on the [Terraform Plugin Framework](https://github.com/hashicorp/terraform-plugin-framework).

> **Status:** freshly scaffolded from HashiCorp's `terraform-provider-scaffolding-framework` template. The `example` resource, data source, ephemeral resource, function and action are template placeholders still to be replaced with real Nebula resources.


## Requirements

- [Terraform](https://developer.hashicorp.com/terraform/downloads) >= 1.0
- [Go](https://golang.org/doc/install) >= 1.24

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

Fill this in for each provider

## Developing the Provider

If you wish to work on the provider, you'll first need [Go](http://www.golang.org) installed on your machine (see [Requirements](#requirements) above).

To compile the provider, run `go install`. This will build the provider and put the provider binary in the `$GOPATH/bin` directory.

To generate or update documentation, run `make generate`.

In order to run the full suite of Acceptance tests, run `make testacc`.

*Note:* Acceptance tests create real resources, and often cost money to run.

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
