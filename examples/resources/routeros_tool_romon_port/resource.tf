# Keep RoMON off the uplink.
resource "routeros_tool_romon_port" "wan" {
  interface = "ether1"
  forbid    = true
}

resource "routeros_tool_romon_port" "backup" {
  interface = "ether2"
  cost      = 200
}

# The entry for all other interfaces exists on every router: import it.
resource "routeros_tool_romon_port" "all" {
  interface = "all"
  cost      = 100
}
