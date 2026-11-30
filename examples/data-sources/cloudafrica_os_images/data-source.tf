data "cloudafrica_os_images" "all" {}

output "image_ids" {
  value = { for image in data.cloudafrica_os_images.all.os_images : image.name => image.id }
}
