resource "cloudafrica_vip_firewall_rule" "https" {
  vpc_id      = cloudafrica_vip.api.vpc_id
  vip_id      = cloudafrica_vip.api.id
  source      = "any"
  protocol    = "tcp"
  from_port   = 443
  to_port     = 443
  description = "HTTPS"

  # The rule needs the public IP, and has to come off before the IP does.
  depends_on = [cloudafrica_vip_public_ip.api]
  lifecycle {
    replace_triggered_by = [cloudafrica_vip_public_ip.api.public_address]
  }
}
