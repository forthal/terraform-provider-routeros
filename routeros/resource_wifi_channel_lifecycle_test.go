package routeros

var lifecycleWifiChannel = lifecycle{
	resource: "routeros_wifi_channel",
	path:     "/interface/wifi/channel",
	values: map[string]pair{
		"afc":                   {false, true},
		"band":                  {"2ghz-ax", "2ghz-be"},
		"comment":               {"lifecycle", "lifecycle changed"},
		"deprioritize_unii_3_4": {false, true},
		"disabled":              {false, true},
		"frequency":             {[]string{"2412"}, []string{"2437"}},
		"name":                  {"lifecycle", "lifecycle-changed"},
		"preamble_puncturing":   {false, true},
		"reselect_interval":     {"10s", "20s"},
		"reselect_time":         {"01:00:00..01:30:00", "02:00:00..02:30:00"},
		"secondary_frequency":   {[]string{"1"}, []string{"2"}},
		"skip_dfs_channels":     {"10min-cac", "all"},
		"width":                 {"1/2/4/8mhz", "1/2/4mhz"},
	},
}
