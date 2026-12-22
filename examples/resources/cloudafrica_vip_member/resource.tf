resource "cloudafrica_vip_member" "api" {
  vm_id  = cloudafrica_vm.example.id
  vip_id = cloudafrica_vip.api.id
}
