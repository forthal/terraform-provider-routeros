resource "routeros_routing_filter_rule" "own" {
  chain = "own-routes"
  rule  = "if (bgp-network) { accept }"
}

resource "routeros_routing_filter_select_rule" "own" {
  chain    = "bgp-select"
  do_where = routeros_routing_filter_rule.own.chain
}
