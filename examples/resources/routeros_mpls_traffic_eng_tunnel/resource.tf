resource "routeros_mpls_traffic_eng_path" "dynamic" {
  name     = "dynamic"
  use_cspf = true
}

resource "routeros_mpls_traffic_eng_path" "via_r1" {
  name     = "via-r1"
  use_cspf = false
  hops     = ["10.0.12.1/strict", "10.0.14.2/strict"]
}

resource "routeros_mpls_traffic_eng_tunnel" "r4" {
  name            = "te-r4"
  from_address    = "10.255.255.2"
  to_address      = "10.255.255.4"
  bandwidth       = 1000000
  primary_path    = routeros_mpls_traffic_eng_path.dynamic.name
  secondary_paths = [routeros_mpls_traffic_eng_path.via_r1.name]
}
