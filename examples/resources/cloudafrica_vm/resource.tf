data "cloudafrica_os_images" "all" {}

data "cloudafrica_ssh_key" "admin" {
  name = "admin"
}

resource "cloudafrica_vm" "example" {
  name          = "web-1"
  vcpu          = 2
  ram_mib       = 4096
  boot_disk_gib = 50
  extra_disks = [
    { size_gib = 100 },
  ]

  # Pick an image from data.cloudafrica_os_images.all.
  os_image_id = var.os_image_id
  datacenter  = "jb1"
  vpc_id      = cloudafrica_vpc.example.id
  ssh_key_ids = [data.cloudafrica_ssh_key.admin.id]
  public_ip   = true

  # The map replaces all the tags of the VM. Left out, the tags are not changed.
  tags = {
    env  = "production"
    role = "web"
  }

  accept_terms = true

  timeouts = {
    create = "90m"
  }
}

variable "os_image_id" {
  type = string
}

resource "cloudafrica_vpc" "example" {
  name = "production"
}
