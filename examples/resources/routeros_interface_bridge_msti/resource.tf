resource "routeros_interface_bridge" "bridge" {
  name           = "bridge"
  protocol_mode  = "mstp"
  vlan_filtering = true
  region_name    = "region1"
}

resource "routeros_interface_bridge_msti" "servers" {
  bridge       = routeros_interface_bridge.bridge.name
  identifier   = 1
  priority     = "0x1000"
  vlan_mapping = ["10-19", "30"]
}
