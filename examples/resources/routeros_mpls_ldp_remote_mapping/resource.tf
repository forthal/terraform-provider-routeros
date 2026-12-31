resource "routeros_mpls_ldp_remote_mapping" "servers" {
  dst_address = "10.20.0.0/16"
  label       = "2000"
  nexthop     = "10.0.12.2"
}
