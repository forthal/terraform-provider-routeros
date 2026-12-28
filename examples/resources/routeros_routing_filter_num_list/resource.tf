resource "routeros_routing_filter_num_list" "private_as" {
  list  = "private-as"
  range = "64512-65534"
}

resource "routeros_routing_filter_rule" "private_as" {
  chain = "bgp-in"
  rule  = "if (bgp-as-path [[:${routeros_routing_filter_num_list.private_as.list}:]]) { reject } else { accept }"
}
