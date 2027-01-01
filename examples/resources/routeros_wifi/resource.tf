# If you need to add a reference to an existing configuration, each inline section contains a `config` parameter 
# where you can specify the name of the actual resource.
# configuration = {
#   config = routeros_wifi_configuration.my-config.name
# }
resource "routeros_wifi" "wifi1" {
  configuration = {
    manager = "capsman"
  }
  name = "wifi1"
}

# Wi-Fi 7: an MLD interface without a radio of its own, and the interface of a radio as its link.
resource "routeros_wifi" "mld" {
  name        = "mld1"
  mld_name    = "home"
  mac_address = "02:00:00:00:00:01"
  configuration = {
    ssid = "home"
  }
}

resource "routeros_wifi" "wifi2" {
  name          = "wifi2"
  mld_interface = routeros_wifi.mld.name
  configuration = {
    ssid = "home"
  }
}
