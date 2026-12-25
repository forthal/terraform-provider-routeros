data "routeros_interfaces" "interfaces" {}

# The interfaces with one of these names, of those that are running.
data "routeros_interfaces" "uplinks" {
  filter = {
    running = true
  }

  match {
    property = "name"
    values   = ["ether1", "ether2"]
  }
}
