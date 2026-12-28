resource "routeros_routing_filter_community_ext_list" "customers" {
  list        = "customers"
  communities = ["rt:65001:100", "soo:192.0.2.1:2"]
}

# A chain refuses every route that none of its rules accepts.
resource "routeros_routing_filter_rule" "customers" {
  chain = "bgp-in"
  rule  = "if (bgp-ext-communities includes-list ${routeros_routing_filter_community_ext_list.customers.list}) { accept }"
}
