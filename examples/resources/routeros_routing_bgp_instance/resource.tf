resource "routeros_routing_bgp_instance" "test" {
  name = "bgp-instance-1"
  as   = "65000"
}
