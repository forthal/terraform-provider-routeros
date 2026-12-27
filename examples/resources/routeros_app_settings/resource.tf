resource "routeros_app_settings" "settings" {
  disk       = "usb1" # The slot in /disk: usb1-part1 for a partition.
  lan_bridge = "bridge"
  router_ip  = "192.168.88.1"
}
