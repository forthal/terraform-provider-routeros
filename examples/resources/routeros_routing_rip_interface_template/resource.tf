resource "routeros_routing_rip_interface_template" "lan" {
  instance   = "rip-lan"
  interfaces = ["bridge"]
  key_chain  = "rip-lan"
}
