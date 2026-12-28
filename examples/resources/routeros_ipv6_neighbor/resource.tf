resource "routeros_ipv6_neighbor" "server" {
  address     = "2001:db8::10"
  interface   = "bridge"
  mac_address = "02:00:00:00:00:10"
}
