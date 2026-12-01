# Look a VPC up by name...
data "cloudafrica_vpc" "by_name" {
  name = "production"
}

# ...or by id.
data "cloudafrica_vpc" "by_id" {
  id = "vpc_4ieopygwn6"
}
