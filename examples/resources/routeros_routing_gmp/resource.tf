resource "routeros_routing_gmp" "stream" {
  interfaces = ["ether2"]
  groups     = ["239.192.0.1"]
  sources    = ["192.0.2.10"]
}
