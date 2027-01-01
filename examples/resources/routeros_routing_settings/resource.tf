# A chain refuses what no rule accepts, so the last rule accepts the rest.
resource "routeros_routing_filter_rule" "dynamic_guest" {
  chain = "dynamic-in"
  rule  = "if (dst in 192.0.2.0/24) { reject }"
}

resource "routeros_routing_filter_rule" "dynamic_rest" {
  chain = routeros_routing_filter_rule.dynamic_guest.chain
  rule  = "accept"
}

resource "routeros_routing_settings" "settings" {
  dynamic_in_chain           = routeros_routing_filter_rule.dynamic_rest.chain
  check_gateway_ping_count   = 4
  check_gateway_ping_timeout = "500ms"
}
