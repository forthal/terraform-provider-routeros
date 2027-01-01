resource "routeros_mpls_settings" "settings" {
  dynamic_label_range = "10000-1048575"
}

resource "routeros_mpls_ldp_local_mapping" "servers" {
  dst_address = "10.20.0.0/16"
  label       = "2000"
  depends_on  = [routeros_mpls_settings.settings]
}
