resource "routeros_routing_filter_community_large_list" "customers" {
  list        = "customers"
  communities = ["65551:1:100", "65551:1:200"]
}

# A chain refuses every route that none of its rules accepts.
resource "routeros_routing_filter_rule" "customers" {
  chain = "bgp-in"
  rule  = "if (bgp-large-communities includes-list ${routeros_routing_filter_community_large_list.customers.list}) { accept }"
}
