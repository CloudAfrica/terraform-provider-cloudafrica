data "cloudafrica_vpcs" "all" {}

output "vpc_names" {
  value = [for v in data.cloudafrica_vpcs.all.vpcs : v.name]
}
