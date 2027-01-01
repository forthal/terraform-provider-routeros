resource "routeros_mpls_ldp_advertise_filter" "loopbacks" {
  prefix    = "10.255.255.0/24"
  advertise = true
}

resource "routeros_mpls_ldp_advertise_filter" "rest" {
  advertise  = false
  depends_on = [routeros_mpls_ldp_advertise_filter.loopbacks]
}
