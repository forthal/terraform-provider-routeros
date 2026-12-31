resource "routeros_mpls_interface" "core" {
  interface = "ether2"
  mpls_mtu  = 1526
  comment   = "to the next MPLS router"
}
