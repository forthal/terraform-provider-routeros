resource "routeros_interface_bridge" "customer" {
  name = "customer-a"
}

resource "routeros_interface_vpls" "r3" {
  name           = "customer-a-r3"
  peer           = "10.255.255.3"
  vpls_id        = "65000:10"
  bridge         = routeros_interface_bridge.customer.name
  bridge_horizon = "1"
}
