resource "routeros_interface_w60g_station" "test" {
  name           = "wlan60-station-1"
  parent         = "wlan60-1"
  mac_address    = "BB:BB:BB:BB:BB:BB"
  remote_address = "AA:AA:AA:AA:AA:AA"
  put_in_bridge  = "parent"
}
