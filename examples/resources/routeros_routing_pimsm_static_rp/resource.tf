resource "routeros_routing_pimsm_static_rp" "lan" {
  instance = "pimsm-lan"
  address  = "10.0.0.1"
  group    = "239.192.0.0/16"
}
