package routeros

var lifecycleWifiProvisioning = lifecycle{
	resource: "routeros_wifi_provisioning",
	path:     "/interface/wifi/provisioning",
	values: map[string]pair{
		"action":             {"create-disabled", "create-dynamic-enabled"},
		"address_ranges":     {[]string{"192.0.2.1-192.0.2.10"}, []string{"192.0.2.20-192.0.2.30"}},
		"comment":            {"lifecycle", "lifecycle changed"},
		"common_name_regexp": {"lifecycle", "lifecycle-changed"},
		"disabled":           {false, true},
		"identity_regexp":    {"lifecycle", "lifecycle-changed"},
		"multi_link_mode":    {"all", "master"},
		"name_format":        {"lifecycle-%I", "lifecycle-changed-%I"},
		"radio_mac":          {"02:00:00:00:01:01", "02:00:00:00:01:02"},
		"slave_name_format":  {"lifecycle-%I", "lifecycle-changed-%I"},
		"supported_bands":    {[]string{"2ghz-ax"}, []string{"2ghz-be"}},
		"supported_hw_caps":  {[]string{"mlo", "sniffer"}, []string{"spectral"}},
	},
}
