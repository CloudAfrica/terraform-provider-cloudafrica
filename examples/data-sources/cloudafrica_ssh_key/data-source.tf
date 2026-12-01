# Look an SSH key up by name...
data "cloudafrica_ssh_key" "by_name" {
  name = "laptop"
}

# ...or by id.
data "cloudafrica_ssh_key" "by_id" {
  id = "sshk_4ieopygwn6"
}
