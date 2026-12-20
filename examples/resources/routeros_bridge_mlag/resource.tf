# routeros_bridge_mlag works only on RouterOS before 7.22, which this provider
# no longer supports:
#
#   resource "routeros_bridge_mlag" "mlag" {
#     bridge    = "bridge1"
#     peer_port = "stack-link"
#   }
#
# RouterOS 7.22 and later keep the MLAG settings on the bridge:
resource "routeros_interface_bridge" "mlag" {
  name           = "bridge1"
  vlan_filtering = true
  mlag_peer_port = "stack-link"
  mlag_heartbeat = "5s"
  mlag_priority  = 100
}
