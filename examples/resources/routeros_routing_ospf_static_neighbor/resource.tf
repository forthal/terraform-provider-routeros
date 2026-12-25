resource "routeros_routing_ospf_instance" "ospf" {
  name = "ospf"
}

resource "routeros_routing_ospf_area" "backbone" {
  name     = "backbone"
  instance = routeros_routing_ospf_instance.ospf.name
}

resource "routeros_routing_ospf_static_neighbor" "neighbor" {
  area    = routeros_routing_ospf_area.backbone.name
  address = "192.0.2.2%ether1"
}
