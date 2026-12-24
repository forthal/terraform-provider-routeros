package routeros

var lifecycleSystemRouterboardButtonMode = lifecycle{
	resource: "routeros_system_routerboard_button_mode",
	path:     "/system/routerboard/mode-button",
	settings: true,
	needs:    needs{item: "a mode button"},
	values: map[string]pair{
		"enabled":   {false, true},
		"hold_time": {"10s..30s", "20s..1m"},
		"on_event":  {"lifecycle", "lifecycle-changed"},
	},
}

var lifecycleSystemRouterboardButtonReset = lifecycle{
	resource: "routeros_system_routerboard_button_reset",
	path:     "/system/routerboard/reset-button",
	settings: true,
	needs:    needs{item: "a reset button"},
	values: map[string]pair{
		"enabled":   {false, true},
		"hold_time": {"10s..30s", "20s..1m"},
		"on_event":  {"lifecycle", "lifecycle-changed"},
	},
}

var lifecycleSystemRouterboardUsb = lifecycle{
	resource: "routeros_system_routerboard_usb",
	path:     "/system/routerboard/usb",
	settings: true,
	needs:    needs{item: "a USB port"},
	values: map[string]pair{
		"type":     {"USB-type-A", "auto"},
		"usb_mode": {"force-host", "automatic"},
	},
}
