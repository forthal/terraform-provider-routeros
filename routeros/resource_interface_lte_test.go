package routeros

import "testing"

func TestAccInterfaceLteTest_basic(t *testing.T) {
	modem := lookup{offline: "lte1", find: func(t *testing.T) any {
		return testRequireItem(t, "/interface/lte", "an LTE modem")[0]["name"]
	}}
	testLifecycle(t, lifecycleInterfaceLte, lifecycleOwn{
		values: map[string]ownValue{"name": {pair{modem, modem}, "the modem that is there: the menu has no add"}},
		preset: why{staysOnPlan: {"comment"}},
		fixed:  why{"the name says which modem it is": {"name"}},
		untested: why{"may take the modem off its network": {"allow_roaming", "apn_profiles", "band", "disabled",
			"modem_init", "mtu", "network_mode", "nr_band", "operator", "pin", "sms_protocol", "sms_read"}},
	})
}
