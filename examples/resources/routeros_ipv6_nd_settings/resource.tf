resource "routeros_ipv6_nd_settings" "settings" {
  router_advertisement_ignored_options = ["dns"]
  router_advertisement_route_distance  = 10
}
