package routeros

var lifecycleIpDhcpServerConfig = lifecycle{
	resource: "routeros_ip_dhcp_server_config",
	path:     "/ip/dhcp-server/config",
	settings: true,
	values: map[string]pair{
		"accounting":        {false, true},
		"interim_update":    {"1m30s", "2m"},
		"radius_password":   {"same-as-user", "empty"},
		"store_leases_disk": {"10m", "never"},
	},
}
