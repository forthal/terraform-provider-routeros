resource "routeros_routing_filter_community_list" "customers" {
  list        = "customers"
  communities = ["65001:100", "65001:200"]
}

resource "routeros_routing_filter_rule" "customers" {
  chain = "bgp-in"
  rule  = "if (bgp-communities includes-list ${routeros_routing_filter_community_list.customers.list}) { accept }"
}
