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

var lifecycleUserManagerAdvanced = lifecycle{
	resource: "routeros_user_manager_advanced",
	path:     "/user-manager/advanced",
	settings: true,
	values: map[string]pair{
		"paypal_allow":         {false, true},
		"paypal_currency":      {"EUR", "PLN"},
		"paypal_password":      {"lifecycle-Test-1", "lifecycle-Test-2"},
		"paypal_signature":     {"lifecycle-Test-3", "lifecycle-Test-4"},
		"paypal_use_sandbox":   {true, false},
		"paypal_user":          {"lifecycle", "lifecycle-changed"},
		"web_private_password": {"lifecycle-Test-5", "lifecycle-Test-6"},
		"web_private_username": {"lifecycle", "lifecycle-changed"},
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

var lifecycleUserManagerDatabase = lifecycle{
	resource: "routeros_user_manager_database",
	path:     "/user-manager/database",
	settings: true,
	values: map[string]pair{
		"db_path": {"/lifecycle-um-a", "/lifecycle-um-b"},
	},
}

var lifecycleUserManagerUserProfile = lifecycle{
	resource: "routeros_user_manager_user_profile",
	path:     "/user-manager/user-profile",
}
