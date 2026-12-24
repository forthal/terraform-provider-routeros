package routeros

var lifecycleSystemLed = lifecycle{
	resource: "routeros_system_led",
	path:     "/system/leds",
	needs:    needs{item: "LEDs"},
	values: map[string]pair{
		"disabled":  {false, true},
		"interface": {[]string{"ether3"}, []string{"ether4", "ether3"}},
		"type":      {"interface-activity", "interface-status"},
	},
}

var lifecycleSystemLedSettings = lifecycle{
	resource: "routeros_system_led_settings",
	path:     "/system/leds/settings",
	settings: true,
	needs:    needs{item: "LEDs", menu: "/system/leds"},
	values: map[string]pair{
		"all_leds_off": {"after-1h", "after-1min"},
	},
}
