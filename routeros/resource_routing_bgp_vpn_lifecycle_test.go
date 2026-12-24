package routeros

var lifecycleRoutingBgpVpn = lifecycle{
	resource: "routeros_routing_bgp_vpn",
	path:     "/routing/bgp/vpn",
	values: map[string]pair{
		"comment":  {"lifecycle", "lifecycle changed"},
		"disabled": {true, false},
		"export": {
			map[string]any{"redistribute": []string{"connected"}, "route_targets": []string{"1:1"}},
			map[string]any{"redistribute": []string{"static"}, "route_targets": []string{"1:1", "1:3"}},
		},
		"import":                  {map[string]any{"route_targets": []string{"1:2"}}, map[string]any{"route_targets": []string{"1:4"}}},
		"label_allocation_policy": {"per-vrf", "per-prefix"},
		"name":                    {"lifecycle", "lifecycle-changed"},
		"route_distinguisher":     {"1.2.3.4:1", "1.2.3.4:2"},
	},
}
