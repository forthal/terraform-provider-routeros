resource "routeros_ipv6_nd_proxy" "server" {
  address   = "2001:db8::10"
  interface = "ether1"
}
