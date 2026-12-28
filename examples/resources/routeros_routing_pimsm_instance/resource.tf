resource "routeros_routing_pimsm_instance" "lan" {
  name = "pimsm-lan"
}

resource "routeros_routing_pimsm_interface_template" "lan" {
  instance   = routeros_routing_pimsm_instance.lan.name
  interfaces = ["bridge", "ether2"]
}

resource "routeros_routing_pimsm_static_rp" "lan" {
  instance = routeros_routing_pimsm_instance.lan.name
  address  = "10.0.0.1"
  group    = "239.192.0.0/16"
}
