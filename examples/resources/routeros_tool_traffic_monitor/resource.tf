resource "routeros_tool_traffic_monitor" "uplink" {
  name      = "uplink-busy"
  interface = "ether1"
  traffic   = "received"
  trigger   = "above"
  threshold = 900000000
  on_event  = ":log warning \"the uplink is busy\""
}
