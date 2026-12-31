resource "routeros_mpls_ldp" "core" {
  lsr_id              = "10.255.255.1"
  transport_addresses = ["10.255.255.1"]
}

resource "routeros_mpls_ldp_interface" "core" {
  interface = "ether2"
  comment   = "to the next MPLS router"
}
