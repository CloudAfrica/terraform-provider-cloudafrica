data "cloudafrica_datacenters" "all" {}

output "datacenter_slugs" {
  value = [for d in data.cloudafrica_datacenters.all.datacenters : d.slug]
}
