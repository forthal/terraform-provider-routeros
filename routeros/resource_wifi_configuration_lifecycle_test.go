package routeros

var lifecycleWifiConfiguration = lifecycle{
	resource: "routeros_wifi_configuration",
	path:     "/interface/wifi/configuration",
	values: map[string]pair{
		"antenna_gain":       {1, 2},
		"beacon_interval":    {"200ms", "300ms"},
		"chains":             {[]int{0}, []int{0, 1}},
		"comment":            {"lifecycle", "lifecycle changed"},
		"country":            {"Afghanistan", "Aland Islands"},
		"disabled":           {false, true},
		"distance":           {"2.5", "3.25"},
		"dtim_period":        {2, 3},
		"hide_ssid":          {false, true},
		"hw_protection_mode": {"cts-to-self", "rts-cts"},
		"installation":       {"indoor", "outdoor"},
		"manager":            {"capsman", "capsman-or-local"},
		"max_clients":        {10, 20},
		"mode":               {"ap", "station"},
		"multicast_enhance":  {"disabled", "enabled"},
		"name":               {"lifecycle", "lifecycle-changed"},
		"qos_classifier":     {"dscp-high-3-bits", "priority"},
		"ssid":               {"lifecycle", "lifecycle-changed"},
		"station_roaming":    {false, true},
		"tx_chains":          {[]int{0}, []int{0, 1}},
		"tx_power":           {10, 12},
	},
}
