data "cloudafrica_ssh_keys" "all" {}

output "ssh_key_ids" {
  value = [for k in data.cloudafrica_ssh_keys.all.ssh_keys : k.id]
}
