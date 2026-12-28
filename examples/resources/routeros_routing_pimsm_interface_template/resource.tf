resource "routeros_routing_pimsm_instance" "lan" {
  name = "pimsm-lan"
}

resource "routeros_routing_pimsm_interface_template" "lan" {
  instance   = routeros_routing_pimsm_instance.lan.name
  interfaces = ["bridge", "ether2"]
  priority   = 10
}
