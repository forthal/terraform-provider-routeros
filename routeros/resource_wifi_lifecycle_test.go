package routeros

var lifecycleWifi = lifecycle{
	resource: "routeros_wifi",
	path:     "/interface/wifi",
	needs:    needs{item: "a wifi radio"},
	values: map[string]pair{
		"arp":                   {"reply-only", "enabled"},
		"arp_timeout":           {"1m", "auto"},
		"comment":               {"lifecycle", "lifecycle changed"},
		"configuration":         {map[string]any{"ssid": "lifecycle", "hide_ssid": "false"}, map[string]any{"ssid": "lifecycle-changed", "hide_ssid": "true"}},
		"datapath":              {map[string]any{"client_isolation": "true"}, map[string]any{"client_isolation": "false"}},
		"disable_running_check": {true, false},
		"disabled":              {true, false},
		"mac_address":           {"02:00:00:00:44:01", "02:00:00:00:44:02"},
		"name":                  {"lifecycle", "lifecycle-changed"},
		"security": {
			map[string]any{"authentication_types": "wpa2-psk", "passphrase": "lifecycle-Test-1"},
			map[string]any{"authentication_types": "wpa3-psk", "passphrase": "lifecycle-Test-2"},
		},
		"steering": {map[string]any{"rrm": "true", "wnm": "false"}, map[string]any{"rrm": "false", "wnm": "true"}},
	},
}

var lifecycleWifiCapsman = lifecycle{
	resource: "routeros_wifi_capsman",
	path:     "/interface/wifi/capsman",
	settings: true,
	values: map[string]pair{
		"enabled":                  {false, true},
		"interfaces":               {[]string{"ether3", "ether4"}, []string{"ether4"}},
		"package_path":             {"/lifecycle", "/lifecycle-changed"},
		"require_peer_certificate": {true, false},
		"upgrade_policy":           {"require-same-version", "suggest-same-version"},
	},
}

var lifecycleWifiSteering = lifecycle{
	resource: "routeros_wifi_steering",
	path:     "/interface/wifi/steering",
	values: map[string]pair{
		"comment":        {"lifecycle", "lifecycle changed"},
		"disabled":       {true, false},
		"name":           {"lifecycle", "lifecycle-changed"},
		"neighbor_group": {[]string{"lifecycle-b", "lifecycle-a"}, []string{"lifecycle-a"}},
		"rrm":            {true, false},
		"wnm":            {false, true},
	},
}

var lifecycleWifiSecurity = lifecycle{
	resource: "routeros_wifi_security",
	path:     "/interface/wifi/security",
	values: map[string]pair{
		"authentication_types":        {[]string{"wpa2-psk", "wpa3-psk"}, []string{"wpa2-eap", "wpa3-eap"}},
		"comment":                     {"lifecycle", "lifecycle changed"},
		"connect_group":               {"lifecycle", "lifecycle-changed"},
		"connect_priority":            {"1", "2"},
		"dh_groups":                   {[]int{19, 20}, []int{21}},
		"disable_pmkid":               {true, false},
		"disabled":                    {true, false},
		"eap_accounting":              {true, false},
		"eap_anonymous_identity":      {"lifecycle", "lifecycle-changed"},
		"eap_certificate_mode":        {"verify-certificate", "dont-verify-certificate"},
		"eap_methods":                 {[]string{"peap"}, []string{"ttls"}},
		"eap_password":                {"lifecycle-Test-1", "lifecycle-Test-2"},
		"eap_username":                {"lifecycle", "lifecycle-changed"},
		"encryption":                  {[]string{"ccmp", "gcmp"}, []string{"ccmp"}},
		"ft":                          {true, false},
		"ft_mobility_domain":          {"0x44", "0x45"},
		"ft_nas_identifier":           {"lifecycle", "lifecycle-changed"},
		"ft_over_ds":                  {true, false},
		"ft_preserve_vlanid":          {true, false},
		"ft_r0_key_lifetime":          {"10m", "20m"},
		"ft_reassociation_deadline":   {"10s", "20s"},
		"group_encryption":            {"ccmp", "gcmp"},
		"group_key_update":            {"10m", "20m"},
		"management_encryption":       {"cmac", "gmac"},
		"management_protection":       {"allowed", "required"},
		"multi_passphrase_group":      {"lifecycle", "lifecycle-changed"},
		"name":                        {"lifecycle", "lifecycle-changed"},
		"owe_transition_interface":    {"auto", "auto"},
		"passphrase":                  {"lifecycle-Test-3", "lifecycle-Test-4"},
		"sae_anti_clogging_threshold": {"5", "disabled"},
		"sae_max_failure_rate":        {"40", "disabled"},
		"sae_pwe":                     {"both", "hash-to-element"},
		"wps":                         {"disable", "push-button"},
	},
}
