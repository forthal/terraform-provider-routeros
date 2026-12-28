resource "routeros_ip_hotspot_walled_garden" "test" {
  comment  = "blocked host"
  action   = "deny"
  dst_host = "1.2.3.4"
  dst_port = ["!80", "!443"]
}