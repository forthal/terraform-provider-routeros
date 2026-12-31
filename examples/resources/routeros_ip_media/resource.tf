resource "routeros_ip_media" "living_room" {
  interface     = "bridge"
  path          = "usb1/media"
  friendly_name = "Living room"
}
