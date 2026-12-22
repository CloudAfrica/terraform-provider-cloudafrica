resource "cloudafrica_placement_group" "etcd" {
  name          = "etcd"
  strategy      = "spread"
  datacenter_id = "jb1"
}
