package routeros

var lifecycleIpUpnp = lifecycle{
	resource: "routeros_ip_upnp",
	path:     "/ip/upnp",
	settings: true,
	values: map[string]pair{
		"allow_disable_external_interface": {true, false},
		"enabled":                          {true, false},
		"show_dummy_rule":                  {true, false},
	},
}
