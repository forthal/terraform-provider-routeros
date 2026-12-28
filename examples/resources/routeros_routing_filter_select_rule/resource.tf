resource "routeros_routing_filter_rule" "own" {
  chain = "own-routes"
  rule  = "if (bgp-path-len == 0) { accept }"
}

resource "routeros_routing_filter_select_rule" "own" {
  chain    = "bgp-select"
  do_where = routeros_routing_filter_rule.own.chain
}

resource "routeros_routing_filter_select_rule" "two" {
  chain   = "bgp-select"
  do_take = 2
}

resource "routeros_move_items" "bgp_select" {
  resource_path = "/routing/filter/select-rule"
  sequence = [
    routeros_routing_filter_select_rule.own.id,
    routeros_routing_filter_select_rule.two.id,
  ]
}
