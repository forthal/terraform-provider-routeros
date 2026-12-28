resource "routeros_routing_isis_interface_template" "core" {
  instance      = "isis-core"
  interfaces    = ["ether2"]
  levels        = ["l2"]
  ptp           = true
  ptp_l2_metric = 10
}
