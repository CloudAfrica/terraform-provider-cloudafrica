# The token can also come from the CLOUDAFRICA_TOKEN environment variable.
# endpoint (or CLOUDAFRICA_ENDPOINT) is only needed to use an API other than
# https://api.cloudafrica.net.
# With a personal token, protected actions such as deleting a VM or a VPC also
# need a paired secret. With CLOUDAFRICA_TOKEN exported as that same token (and
# CLOUDAFRICA_ENDPOINT if you set endpoint), run:
#   CLOUDAFRICA_ELEVATION=$(ca auth elevate) && export CLOUDAFRICA_ELEVATION
provider "cloudafrica" {
  token = var.cloudafrica_token
}

variable "cloudafrica_token" {
  type      = string
  sensitive = true
}
