resource "routeros_ip_kid_control" "anna" {
  name = "anna"
}

resource "routeros_ip_kid_control_device" "tablet" {
  name        = "tablet"
  mac_address = "02:00:00:00:00:01"
  user        = routeros_ip_kid_control.anna.name
}
