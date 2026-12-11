terraform {
  required_providers {
    cloudafrica = {
      source = "cloudafrica/cloudafrica"
    }
  }
}

# The token comes from the CLOUDAFRICA_TOKEN environment variable.
provider "cloudafrica" {}

variable "os_image_id" {
  type        = string
  description = "An image id from the cloudafrica_os_images data source."
}

variable "admin_cidr" {
  type        = string
  description = "The network that may reach SSH, for example your public IPv4 address with /32."
}

data "cloudafrica_ssh_key" "admin" {
  name = "admin"
}

resource "cloudafrica_vpc" "main" {
  name = "getting-started"
}

resource "cloudafrica_vm" "web" {
  name          = "web-1"
  vcpu          = 2
  ram_mib       = 4096
  boot_disk_gib = 50
  os_image_id   = var.os_image_id
  datacenter    = "jb1"
  vpc_id        = cloudafrica_vpc.main.id
  ssh_key_ids   = [data.cloudafrica_ssh_key.admin.id]
  public_ip     = true
  accept_terms  = true
}

resource "cloudafrica_vm_firewall_rule" "https" {
  vm_id     = cloudafrica_vm.web.id
  source    = "any"
  protocol  = "tcp"
  from_port = 443
  to_port   = 443
}

resource "cloudafrica_vm_firewall_rule" "ssh" {
  vm_id     = cloudafrica_vm.web.id
  source    = var.admin_cidr
  protocol  = "tcp"
  from_port = 22
  to_port   = 22
}

output "public_ip" {
  value = cloudafrica_vm.web.public_ip_address
}
