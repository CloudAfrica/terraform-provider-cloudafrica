# Leave token out and set CLOUDAFRICA_TOKEN to keep it out of the configuration.
# Set endpoint (or CLOUDAFRICA_ENDPOINT) only to use an API other than
# https://api.cloudafrica.net.
provider "cloudafrica" {
  token = var.cloudafrica_token
}

variable "cloudafrica_token" {
  type      = string
  sensitive = true
}
