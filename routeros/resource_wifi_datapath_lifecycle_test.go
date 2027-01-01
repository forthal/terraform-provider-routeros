package routeros

var lifecycleWifiDatapath = lifecycle{
	resource: "routeros_wifi_datapath",
	path:     "/interface/wifi/datapath",
	values: map[string]pair{
		"bridge_cost":        {"1", "2"},
		"bridge_horizon":     {"none", "10"},
		"client_isolation":   {false, true},
		"comment":            {"lifecycle", "lifecycle changed"},
		"disabled":           {false, true},
		"interface_list":     {"all", "dynamic"},
		"name":               {"lifecycle", "lifecycle-changed"},
		"traffic_processing": {"on-cap", "on-capsman"},
		"vlan_id":            {"3", "4"},
	},
}
