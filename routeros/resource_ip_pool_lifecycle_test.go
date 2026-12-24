package routeros

var lifecycleIpPool = lifecycle{
	resource: "routeros_ip_pool",
	path:     "/ip/pool",
	values: map[string]pair{
		"comment": {"lifecycle", "lifecycle changed"},
		"name":    {"lifecycle", "lifecycle-changed"},
		"ranges":  {[]string{"192.0.2.10-192.0.2.20"}, []string{"192.0.2.10-192.0.2.20", "192.0.2.30-192.0.2.40"}},
	},
}
