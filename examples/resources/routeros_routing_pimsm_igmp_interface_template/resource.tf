resource "routeros_routing_pimsm_igmp_interface_template" "lan" {
  instance   = "pimsm-lan"
  interfaces = ["bridge"]
}
