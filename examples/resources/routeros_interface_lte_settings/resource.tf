resource "routeros_interface_lte_settings" "settings" {
  mode                = "mbim"
  link_recovery_timer = 300
}
