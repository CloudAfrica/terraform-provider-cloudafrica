resource "cloudafrica_vm_firewall_rule" "https" {
  vm_id       = cloudafrica_vm.example.id
  source      = "any"
  protocol    = "tcp"
  from_port   = 443
  to_port     = 443
  description = "HTTPS"
}
