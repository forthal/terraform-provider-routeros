resource "routeros_mpls_traffic_eng_interface" "core" {
  interface = "ether2"
  bandwidth = 100000000
  te_metric = 10
}
