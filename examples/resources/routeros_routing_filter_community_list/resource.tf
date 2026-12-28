resource "routeros_routing_filter_community_list" "customers" {
  list        = "customers"
  communities = ["65001:100", "65001:200"]
}

# A chain refuses every route that none of its rules accepts.
resource "routeros_routing_filter_rule" "customers" {
  chain = "bgp-in"
  rule  = "if (bgp-communities includes-list ${routeros_routing_filter_community_list.customers.list}) { accept }"
}
