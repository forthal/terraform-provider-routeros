resource "routeros_routing_rip_static_neighbor" "branch" {
  instance = "rip-lan"
  address  = "192.0.2.2%ether1"
}
