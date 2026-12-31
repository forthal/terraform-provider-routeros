resource "routeros_routing_igmp_proxy" "proxy" {
  query_interval          = "1m"
  query_response_interval = "5s"
}
