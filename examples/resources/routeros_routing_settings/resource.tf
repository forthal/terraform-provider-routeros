# A chain refuses what no rule accepts, so the last rule accepts the rest. For another name of the chain, add rules with
# the new name next to these, name the new chain in the settings, and apply that. Then remove these in a second apply.
# A chain that a rule jumps to goes the same way: name the new one in the jump.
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
