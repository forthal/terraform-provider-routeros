resource "routeros_routing_rpki" "validator" {
  group   = "validators"
  address = "192.0.2.10"
  port    = 3323
}

resource "routeros_routing_filter_rule" "verify" {
  chain = "bgp-in"
  rule  = "rpki-verify ${routeros_routing_rpki.validator.group}"
}

resource "routeros_routing_filter_rule" "invalid" {
  chain      = "bgp-in"
  rule       = "if (rpki invalid) { reject } else { accept }"
  depends_on = [routeros_routing_filter_rule.verify]
}
