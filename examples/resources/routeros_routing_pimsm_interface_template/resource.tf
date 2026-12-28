resource "routeros_routing_pimsm_interface_template" "lan" {
  instance   = "pimsm-lan"
  interfaces = ["bridge", "ether2"]
  priority   = 10
}
