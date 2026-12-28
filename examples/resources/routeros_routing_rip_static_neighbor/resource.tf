resource "routeros_routing_rip_instance" "lan" {
  name = "rip-lan"
}

resource "routeros_routing_rip_static_neighbor" "branch" {
  instance = routeros_routing_rip_instance.lan.name
  address  = "192.0.2.2%ether1"
}
