---
page_title: "Get started"
subcategory: ""
description: |-
  Create a VPC, a virtual machine with a public IP and two firewall rules, then destroy them.
---

# Get started

This guide creates a VPC, a virtual machine (VM) with a public IP address, and two firewall rules. It then destroys them.

## Before you start

- Install the provider. See the [README](https://github.com/CloudAfrica/terraform-provider-cloudafrica#install) for OpenTofu and Terraform.
- Add an SSH key to your account in the customer portal. The provider reads SSH keys but does not create them.
- Create a personal API token in the customer portal. A service-account token cannot create a VPC. Give it the scopes `read:compute`, `write:compute`, `read:network`, `write:network` and `read:ssh-keys`. Destroying the VM and the VPC also needs `protected:compute` and `protected:network`. A personal token must be paired for those two. See the Authenticate and Token scopes sections of the provider documentation.
- Export the token:

  ```shell
  export CLOUDAFRICA_TOKEN=cak_...
  ```

## Find an image

A VM is created from an image. List the images and note the `id` of one that takes SSH keys, which means `requires_ssh_key` is `true`. The `cloudafrica_os_images` data source has an example that prints them.

## The configuration

Save this as `main.tf`. It reads your SSH key by name, so change `admin` to the name of yours. `datacenter` takes a slug. The `cloudafrica_datacenters` data source lists them.

```terraform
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
```

## Apply

```shell
terraform init
terraform apply -var os_image_id=IMAGE_ID -var admin_cidr=YOUR_PUBLIC_IP/32
```

Replace `YOUR_PUBLIC_IP/32` with the public address you connect from, for example `198.51.100.7/32`. Only that address can reach SSH. Use the same value in the destroy command below.

Use `tofu` in place of `terraform` with OpenTofu. Creating a VM can take several minutes. The provider waits up to 60 minutes by default. See `timeouts` on the `cloudafrica_vm` page.

When the apply finishes, `public_ip` shows the address:

```shell
ssh USER@$(terraform output -raw public_ip)
```

`USER` is the login user of the image you chose.

## Change it

Edit the configuration and apply again. Some changes happen in place, some restart the VM, and some are refused. The guide "How the provider treats a VM" lists which.

## Destroy

```shell
terraform destroy -var os_image_id=IMAGE_ID -var admin_cidr=YOUR_PUBLIC_IP/32
```

Deleting a VM and a VPC are protected actions. With a personal token, pair it first or the destroy fails with "this action needs a paired token". See the "Troubleshooting" guide.
