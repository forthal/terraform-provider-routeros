resource "routeros_mpls_settings" "settings" {
  dynamic_label_range = "10000-1048575"
  propagate_ttl       = false
}
