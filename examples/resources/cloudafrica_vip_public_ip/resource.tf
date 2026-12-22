resource "cloudafrica_vip_public_ip" "api" {
  vpc_id = cloudafrica_vip.api.vpc_id
  vip_id = cloudafrica_vip.api.id
}
