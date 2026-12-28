resource "routeros_routing_isis_instance" "core" {
  name      = "isis-core"
  afi       = ["ip"]
  areas     = ["49.0001"]
  system_id = "0000.0000.0001"
}

resource "routeros_routing_isis_interface_template" "core" {
  instance      = routeros_routing_isis_instance.core.name
  interfaces    = ["ether2"]
  levels        = ["l2"]
  ptp           = true
  ptp_l2_metric = 10
}
