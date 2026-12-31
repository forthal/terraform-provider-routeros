resource "routeros_mpls_traffic_eng_path" "dynamic" {
  name                = "dynamic"
  use_cspf            = true
  record_route        = true
  reoptimize_interval = "1h"
}

resource "routeros_mpls_traffic_eng_path" "via_r1" {
  name     = "via-r1"
  use_cspf = false
  hops     = ["10.0.12.1/strict", "10.0.14.2/strict"]
}
