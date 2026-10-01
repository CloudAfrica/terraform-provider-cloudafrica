# Configuration can also come from the CLOUDAFRICA_ENDPOINT and
# CLOUDAFRICA_TOKEN environment variables.
provider "cloudafrica" {
  endpoint = "https://api.example.com"
  token    = var.cloudafrica_token
}

variable "cloudafrica_token" {
  type      = string
  sensitive = true
}
