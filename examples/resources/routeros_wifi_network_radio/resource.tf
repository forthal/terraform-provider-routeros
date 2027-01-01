resource "routeros_wifi_network_radio" "all" {
  comment               = "Every radio"
  configuration_country = "Latvia"
}

# The networks with the label upstairs run on the radio with this MAC address.
resource "routeros_wifi_network_radio" "upstairs" {
  comment                   = "Upstairs"
  labels                    = ["02:00:00:00:01:01"]
  extra_labels              = ["upstairs"]
  channel_width             = "20/40/80mhz"
  channel_skip_dfs_channels = "all"
}
