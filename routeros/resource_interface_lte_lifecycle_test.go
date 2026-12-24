package routeros

var lifecycleInterfaceLte = lifecycle{
	resource: "routeros_interface_lte",
	path:     "/interface/lte",
	settings: true,
	needs:    needs{item: "an LTE modem"},
	values: map[string]pair{
		"comment": {"lifecycle", "lifecycle changed"},
	},
}
