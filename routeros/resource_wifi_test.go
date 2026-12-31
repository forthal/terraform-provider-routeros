package routeros

import (
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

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

func TestAccWifiSecurityTest_basic(t *testing.T) {
	own := lifecycleOwn{
		config: lifecycleCertificates,
		values: map[string]ownValue{"eap_tls_certificate": lifecycleCertificate},
		fixed:  why{"every other value is an interface": {"owe_transition_interface"}},
	}
	if os.Getenv(resource.EnvTfAcc) != "" {
		testRequireTestRouter(t)
		c, closeClient, err := testRouterClient()
		if err != nil {
			t.Fatal(err)
		}
		lost := testTransitionInterfaceLost(t, c)
		closeClient()
		if lost {
			t.Log("owe_transition_interface is not tested: RouterOS does not show it any more, as this router had a MACsec interface since its start")
			own.fixed, own.untested = nil, why{"RouterOS does not show it any more, see testTransitionInterfaceLost": {"owe_transition_interface"}}
		}
	}
	testLifecycle(t, lifecycleWifiSecurity, own)
}

// testTransitionInterfaceLost tells whether RouterOS takes owe-transition-interface=auto and shows an empty value. Once a
// MACsec interface was there, also one that was off and is gone, a write to the WiFi menus can bring that about, until the
// router starts again. Without a MACsec interface it did not happen in 90 rounds of the interface menus, and with one it
// did within 6 rounds on five of six routers (7.24.8, 7.25.3 and 7.26rc4, without a radio, where auto is the only value).
// The provider reads the empty value as auto (interfaceWords). A test that compares the reply of RouterOS itself, as
// testLifecycle does, has to leave the field out there.
func testTransitionInterfaceLost(t *testing.T, c Client) bool {
	t.Helper()
	const menu, field = "/interface/wifi/security", "owe-transition-interface"
	items, err := ReadItems(nil, "/interface/wifi", c)
	if err != nil || len(*items) > 0 { // no such menu, or a radio
		return false
	}
	res, err := CreateItem(t.Context(), MikrotikItem{"name": "transition", "disabled": "yes", field: "auto"}, menu, c)
	if err != nil {
		t.Fatalf("adding %s: %v", menu, err)
	}
	id := &ItemId{Id, res.GetID(Id)}
	items, err = ReadItems(id, menu, c)
	if err := DeleteItem(id, menu, c); err != nil {
		t.Errorf("removing %s: %v", menu, err)
	}
	if err != nil || len(*items) != 1 {
		t.Fatalf("reading %s: %v", menu, err)
	}
	v, reported := (*items)[0][field]
	return reported && v == ""
}
