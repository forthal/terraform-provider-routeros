resource "routeros_interface_bridge" "bridge" {
  name           = "bridge"
  protocol_mode  = "mstp"
  vlan_filtering = true
  region_name    = "region1"
}

resource "routeros_interface_bridge_port" "ether2" {
  bridge    = routeros_interface_bridge.bridge.name
  interface = "ether2"
}

resource "routeros_interface_bridge_msti" "servers" {
  bridge       = routeros_interface_bridge.bridge.name
  identifier   = 1
  vlan_mapping = ["10-19", "30"]
}

resource "routeros_interface_bridge_port_mst_override" "ether2" {
  interface          = routeros_interface_bridge_port.ether2.interface
  identifier         = routeros_interface_bridge_msti.servers.identifier
  priority           = "0x20"
  internal_path_cost = 100
}
