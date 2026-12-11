# Contributing

Report a provider bug, a documentation problem or a feature request as a [GitHub issue](https://github.com/CloudAfrica/terraform-provider-cloudafrica/issues/new/choose). For your account, a VM or a bill, write to support@cloudafrica.net. Report a security problem by email, as `SECURITY.md` says.

Build the provider and install it into `$GOPATH/bin`:

```shell
go install
```

You need [Go](https://golang.org/doc/install) 1.26 or later.

## Documentation

The pages in `docs/` are generated. Do not edit them by hand. Change the source, then run `make generate` and commit the result:

| To change | Edit |
|---|---|
| The text of an attribute, or the summary at the top of a resource page | `MarkdownDescription` in `internal/provider` |
| The index page, the guides | `templates/` |
| The layout of every resource or data source page | `templates/resources.md.tmpl`, `templates/data-sources.md.tmpl` |
| An example, or an import command | `examples/` |

The first paragraph of a resource or data source description becomes the summary that the registry shows, so keep it to one sentence. See [examples/README.md](examples/README.md) for the example layout.

## Tests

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

## Adding dependencies

```shell
go get github.com/author/dependency
go mod tidy
```

## Licence header

New source files carry this header:

```go
// Copyright (c) 2026 CloudAfrica Hosting (Pty) Ltd
// SPDX-License-Identifier: MPL-2.0
```

Files derived from HashiCorp's `terraform-provider-scaffolding-framework` template keep their original `Copyright IBM Corp.` notice, as MPL-2.0 requires.
