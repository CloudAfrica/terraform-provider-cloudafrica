resource "cloudafrica_vip" "api" {
  vpc_id = cloudafrica_vpc.example.id
}
