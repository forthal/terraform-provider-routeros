resource "routeros_routing_ospf_instance" "ospf-instance-1" {
  name    = "ospf-instance-1"
  version = 3
}

resource "routeros_routing_ospf_area" "ospf-area-1" {
  name     = "ospf-area-1"
  instance = routeros_routing_ospf_instance.ospf-instance-1.name
}

resource "routeros_routing_ospf_area_range" "test" {
  comment   = "branches"
  area      = routeros_routing_ospf_area.ospf-area-1.name
  advertise = true
  prefix    = "::/64"
  disabled  = true
}
