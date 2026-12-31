resource "routeros_interface_bridge" "customer" {
  name = "customer-a"
}

resource "routeros_routing_bgp_vpls" "customer" {
  name                 = "customer-a"
  site_id              = 2
  rd                   = "65000:10"
  import_route_targets = ["65000:10"]
  export_route_targets = ["65000:10"]
  bridge               = routeros_interface_bridge.customer.name
  bridge_horizon       = "1"
}
