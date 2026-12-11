data "cloudafrica_os_images" "all" {}

output "images" {
  value = {
    for image in data.cloudafrica_os_images.all.os_images :
    image.name => { id = image.id, requires_ssh_key = image.requires_ssh_key }
  }
}
