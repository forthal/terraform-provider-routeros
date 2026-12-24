package routeros

var lifecycleCapsManInterface = lifecycle{
	resource: "routeros_capsman_interface",
	path:     "/caps-man/interface",
	needs:    needs{pkg: "wireless"},
	values: map[string]pair{
		"arp_timeout":   {"1m", "auto"},
		"channel":       {map[string]any{"frequency": "2412"}, map[string]any{"frequency": "2437"}},
		"comment":       {"lifecycle", "lifecycle changed"},
		"configuration": {map[string]any{"ssid": "lifecycle"}, map[string]any{"ssid": "lifecycle-changed"}},
		"datapath":      {map[string]any{"client_to_client_forwarding": "true"}, map[string]any{"client_to_client_forwarding": "false"}},
		"disabled":      {true, false},
		"mac_address":   {"02:00:00:00:44:01", "02:00:00:00:44:03"},
		"name":          {"lifecycle", "lifecycle-changed"},
		"radio_mac":     {"02:00:00:00:44:02", "02:00:00:00:44:04"},
		"radio_name":    {"lifecycle", "lifecycle-changed"},
		"rates":         {map[string]any{"basic": "6Mbps,12Mbps"}, map[string]any{"basic": "24Mbps"}},
		"security": {
			map[string]any{"authentication_types": "wpa2-psk", "passphrase": "lifecycle-Test-1"},
			map[string]any{"authentication_types": "wpa2-eap", "passphrase": "lifecycle-Test-2"},
		},
	},
}
