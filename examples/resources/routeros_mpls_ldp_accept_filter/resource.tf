resource "routeros_mpls_ldp_accept_filter" "loopbacks" {
  prefix = "10.255.255.0/24"
  accept = true
}

resource "routeros_mpls_ldp_accept_filter" "rest" {
  accept     = false
  depends_on = [routeros_mpls_ldp_accept_filter.loopbacks]
}
