data "routeros_routing_ospf_areas" "backbone" {
  filter = { area_id = "0.0.0.0" }
}
