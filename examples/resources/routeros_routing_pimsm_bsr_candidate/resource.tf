resource "routeros_routing_pimsm_instance" "lan" {
  name = "pimsm-lan"
}

resource "routeros_routing_pimsm_bsr_candidate" "lan" {
  instance = routeros_routing_pimsm_instance.lan.name
  address  = "10.0.0.1%lo"
}

resource "routeros_routing_pimsm_bsr_rp_candidate" "lan" {
  instance = routeros_routing_pimsm_instance.lan.name
  address  = "10.0.0.1%lo"
  group    = "239.192.0.0/16"
}
