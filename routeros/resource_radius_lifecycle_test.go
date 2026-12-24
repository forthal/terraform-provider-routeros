package routeros

var lifecycleRadius = lifecycle{
	resource: "routeros_radius",
	path:     "/radius",
	values: map[string]pair{
		"accounting_backup":    {true, false},
		"accounting_port":      {21813, 31813},
		"address":              {"192.0.2.44", "192.0.2.45"},
		"authentication_port":  {21812, 31812},
		"called_id":            {"lifecycle", "lifecycle-changed"},
		"comment":              {"lifecycle", "lifecycle changed"},
		"disabled":             {true, false},
		"domain":               {"lifecycle", "lifecycle-changed"},
		"protocol":             {"udp", "radsec"},
		"radsec_timeout":       {"4s", "5s"},
		"realm":                {"lifecycle", "lifecycle-changed"},
		"require_message_auth": {"no", "yes-for-request-resp"},
		"secret":               {"lifecycle-Test-1", "lifecycle-Test-2"},
		"service":              {[]string{"ppp", "dhcp"}, []string{"hotspot"}},
		"src_address":          {"192.0.2.1", "192.0.2.2"},
		"timeout":              {"500ms", "1s"},
	},
}

var lifecycleRadiusIncoming = lifecycle{
	resource: "routeros_radius_incoming",
	path:     "/radius/incoming",
	settings: true,
	values: map[string]pair{
		"accept": {true, false},
		"port":   {23799, 33799},
	},
}
