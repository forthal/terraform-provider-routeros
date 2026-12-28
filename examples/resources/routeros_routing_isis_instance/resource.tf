resource "routeros_routing_isis_instance" "core" {
  name            = "isis-core"
  afi             = ["ip"]
  areas           = ["49.0001"]
  system_id       = "0000.0000.0001"
  l2_redistribute = ["static"]
}

resource "routeros_routing_isis_interface_template" "core" {
  instance   = routeros_routing_isis_instance.core.name
  interfaces = ["ether2"]
  levels     = ["l2"]
  ptp        = true
}

resource "routeros_routing_isis_interface_template" "loopback" {
  instance   = routeros_routing_isis_instance.core.name
  interfaces = ["lo"]
  levels     = ["l2"]
  passive    = true
}
