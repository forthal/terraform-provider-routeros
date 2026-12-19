resource "routeros_routing_bgp_instance" "main" {
  name      = "bgp-instance-1"
  as        = "65550"
  router_id = "10.0.0.1"
}

resource "routeros_routing_bgp_connection" "test" {
  name         = "neighbor-test"
  instance     = routeros_routing_bgp_instance.main.name
  as           = "65550"
  add_path_out = "none"
  remote {
    address = "172.17.0.1"
    as      = "12345"
  }
  local {
    role = "ebgp"
  }
  output {
    as_override = true
  }
}
