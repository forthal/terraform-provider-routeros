package routeros

var lifecycleWifiAccessList = lifecycle{
	resource: "routeros_wifi_access_list",
	path:     "/interface/wifi/access-list",
	values: map[string]pair{
		"action":                    {"accept", "query-radius"},
		"allow_signal_out_of_range": {"always", "10s"},
		"client_isolation":          {false, true},
		"comment":                   {"lifecycle", "lifecycle changed"},
		"days":                      {[]string{"mon", "tue"}, []string{"sat", "sun"}},
		"disabled":                  {false, true},
		"interface":                 {"all", "any"},
		"mac_address":               {"02:00:00:00:01:01", "02:00:00:00:01:02"},
		"mac_address_mask":          {"02:00:00:00:01:01", "02:00:00:00:01:02"},
		"multi_passphrase_group":    {"lifecycle", "lifecycle-changed"},
		"passphrase":                {"lifecycle-Test-1", "lifecycle-Test-2"},
		"radius_accounting":         {false, true},
		"signal_range":              {"1", "2"},
		"ssid_regexp":               {"lifecycle", "lifecycle-changed"},
		"time":                      {"1h-2h", "3h-4h"},
		"vlan_id":                   {"3", "4"},
	},
}
