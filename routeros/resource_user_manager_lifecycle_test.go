package routeros

var lifecycleUserManagerSettings = lifecycle{
	resource: "routeros_user_manager_settings",
	path:     "/user-manager",
	settings: true,
	values: map[string]pair{
		"accounting_port":      {21813, 31813},
		"authentication_port":  {21812, 31812},
		"enabled":              {false, true},
		"require_message_auth": {"no", "yes-access-request"},
		"use_profiles":         {true, false},
	},
}

var lifecycleUserManagerAttribute = lifecycle{
	resource: "routeros_user_manager_attribute",
	path:     "/user-manager/attribute",
	values: map[string]pair{
		"name":         {"lifecycle", "lifecycle-changed"},
		"packet_types": {[]string{"access-accept"}, []string{"access-accept", "access-challenge"}},
		"type_id":      {244, 245},
		"value_type":   {"string", "uint32"},
		"vendor_id":    {"Mikrotik", "Cisco"},
	},
}
