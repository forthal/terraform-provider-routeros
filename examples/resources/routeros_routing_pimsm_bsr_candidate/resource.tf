resource "routeros_routing_pimsm_bsr_candidate" "lan" {
  instance = "pimsm-lan"
  address  = "10.0.0.1%lo"
}

resource "routeros_routing_pimsm_bsr_rp_candidate" "lan" {
  instance = "pimsm-lan"
  address  = "10.0.0.1%lo"
  group    = "239.192.0.0/16"
}
