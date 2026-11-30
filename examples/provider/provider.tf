# The token can also come from the CLOUDAFRICA_TOKEN environment variable.
# endpoint (or CLOUDAFRICA_ENDPOINT) is only needed to use an API other than
# https://api.cloudafrica.net.
provider "cloudafrica" {
  token = var.cloudafrica_token
}

variable "cloudafrica_token" {
  type      = string
  sensitive = true
}
