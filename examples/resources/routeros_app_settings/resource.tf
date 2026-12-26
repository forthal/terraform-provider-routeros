resource "routeros_app_settings" "settings" {
  disk       = "usb1-part1"
  lan_bridge = "bridge"
  router_ip  = "192.168.88.1"
}
