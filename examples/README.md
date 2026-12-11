# Examples

`make generate` copies these files into the pages in `docs/`. Other `*.tf` files here are ignored by the documentation tool, so you can keep examples that are not meant for the documentation, such as the ones guides embed.

| File | Used on |
|---|---|
| `provider/provider.tf` | the provider index page |
| `data-sources/<data source name>/data-source.tf` | the page of that data source |
| `resources/<resource name>/resource.tf` | the page of that resource |
| `resources/<resource name>/import.sh` | the Import section of that resource's page |
| `guides/*.tf` | the guide that embeds it with `tffile` |

`make generate` runs `terraform fmt` over this directory. Use short ids that look like real ones, such as `vm_4ieopygwn6`.
