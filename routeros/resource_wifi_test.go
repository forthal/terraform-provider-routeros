package routeros

import "testing"

func TestAccWifiTest_basic(t *testing.T) {
	radio := lookup{offline: "wifi1", find: func(t *testing.T) any {
		return testRequireItem(t, "/interface/wifi", "a wifi radio")[0]["name"]
	}}
	testLifecycle(t, lifecycleWifi, lifecycleOwn{
		values: map[string]ownValue{
			"disabled":         {pair{true, true}, "see fixed"},
			"master_interface": {pair{radio, radio}, "a virtual access point on the first radio, which stays as it is"},
		},
		fixed: why{
			"enabled, the access point would be on the air": {"disabled"},
			"without it, the item is no access point":       {"master_interface"},
		},
		untested: why{
			"a virtual access point has the one of its radio":                   {"l2mtu", "mtu"},
			"the profiles of these menus have resources and tests of their own": {"aaa", "channel", "interworking"},
		},
	})
}

func TestAccWifiCapsmanTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleWifiCapsman, lifecycleOwn{
		config: lifecycleCertificates,
		values: map[string]ownValue{
			"ca_certificate": lifecycleCertificate,
			"certificate":    lifecycleCertificate,
			"enabled":        {pair{false, false}, "see fixed"},
		},
		fixed: why{"enabled, the CAPsMAN would make certificates of its own": {"enabled"}},
	})
}

func TestAccWifiSteeringTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleWifiSteering)
}

func TestAccWifiSecurityTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleWifiSecurity, lifecycleOwn{
		config: lifecycleCertificates,
		values: map[string]ownValue{"eap_tls_certificate": lifecycleCertificate},
		fixed:  why{"every other value is an interface": {"owe_transition_interface"}},
	})
}
