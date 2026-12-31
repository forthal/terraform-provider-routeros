package routeros

import (
	"fmt"
	"maps"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

func TestAccWifiTest_basic(t *testing.T) {
	radio := lookup{offline: "wifi1", find: func(t *testing.T) any {
		return testRequireItem(t, "/interface/wifi", "a wifi radio")[0]["name"]
	}}
	testLifecycle(t, lifecycleWifi, lifecycleOwn{
		config: ownConfig{why: "MLD interfaces that the values name", hcl: `
resource "routeros_wifi" "a" {
  name        = "lifecycle-a"
  mld_name    = "lifecycle-a"
  mac_address = "02:00:00:00:61:0a"
  disabled    = true
}
resource "routeros_wifi" "b" {
  name        = "lifecycle-b"
  mld_name    = "lifecycle-b"
  mac_address = "02:00:00:00:61:0b"
  disabled    = true
}
`},
		values: map[string]ownValue{
			"mld_interface":    {pair{ref{"routeros_wifi.a.name", "lifecycle-a"}, ref{"routeros_wifi.b.name", "lifecycle-b"}}, "an MLD interface; a router without a Wi-Fi 7 radio takes it, too"},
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
			"an MLD interface has no master interface: see TestAccWifiMld":      {"mld_name"},
		},
	})
}

func TestAccWifiAccessListTest_basic(t *testing.T) {
	own := lifecycleOwn{}
	if os.Getenv(resource.EnvTfAcc) != "" && !testHasRadio(t) {
		// Seen on 7.24.8, 7.25.3 and 7.26rc4, with owe-transition-interface=auto. It can begin in the middle of the test.
		t.Log("interface is tested with all only: without a radio RouterOS can show any as an empty value")
		own.values = map[string]ownValue{"interface": {pair{"all", "all"}, "see fixed"}}
		own.fixed = why{"RouterOS can show any as an empty value, see testTransitionInterfaceLost": {"interface"}}
	}
	testLifecycle(t, lifecycleWifiAccessList, own)
}

func TestAccWifiChannelTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleWifiChannel, lifecycleOwn{})
}

func TestAccWifiConfigurationTest_basic(t *testing.T) {
	profiles := []string{"aaa", "channel", "datapath", "interworking", "security", "steering"}
	own := lifecycleOwn{
		config:  ownConfig{why: "profiles that the values name"},
		values:  map[string]ownValue{},
		spelled: map[string]ownSpelling{"distance": {"3.250", "RouterOS leaves the zeros at the end out"}},
	}
	for _, p := range profiles {
		var values pair
		for i, label := range []string{"a", "b"} {
			own.config.hcl += fmt.Sprintf("resource \"routeros_wifi_%s\" %q {\n  name = \"lifecycle-%s\"\n}\n", p, label, label)
			values[i] = map[string]any{"config": ref{"routeros_wifi_" + p + "." + label + ".name", "lifecycle-" + label}}
		}
		own.values[p] = ownValue{values, "the name of a profile"}
	}
	testLifecycle(t, lifecycleWifiConfiguration, own)
}

func TestAccWifiDatapathTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleWifiDatapath, lifecycleOwn{
		config: ownConfig{why: "bridges that the values name", hcl: `
resource "routeros_interface_bridge" "a" {
  name = "lifecycle-a"
}
resource "routeros_interface_bridge" "b" {
  name = "lifecycle-b"
}
`},
		values: map[string]ownValue{
			"bridge":     {pair{ref{"routeros_interface_bridge.a.name", "lifecycle-a"}, ref{"routeros_interface_bridge.b.name", "lifecycle-b"}}, "a bridge"},
			"batman_adv": {pair{"none", "none"}, "see fixed"},
		},
		fixed: why{"every other value is a batman-adv interface, which no resource of the provider makes": {"batman_adv"}},
		untested: why{
			"no resource of the provider makes an OpenFlow switch": {"openflow_switch"},
		},
	})
}

func TestAccWifiProvisioningTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleWifiProvisioning, lifecycleOwn{
		config: ownConfig{why: "configurations that the values name", hcl: `
resource "routeros_wifi_configuration" "a" {
  name = "lifecycle-a"
}
resource "routeros_wifi_configuration" "b" {
  name = "lifecycle-b"
}
`},
		values: map[string]ownValue{
			"master_configuration": {pair{ref{"routeros_wifi_configuration.a.name", "lifecycle-a"}, ref{"routeros_wifi_configuration.b.name", "lifecycle-b"}}, "a configuration"},
			"slave_configurations": {pair{
				ref{"[routeros_wifi_configuration.a.name]", "lifecycle-a"},
				ref{"[routeros_wifi_configuration.b.name, routeros_wifi_configuration.a.name]", "lifecycle-b,lifecycle-a"},
			}, "configurations, in an order that is kept"},
		},
		required: why{"RouterOS refuses an item without it": {"action"}},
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
	if testWifiWordsLost(t) {
		t.Log("owe_transition_interface is not tested: RouterOS does not show it any more, as this router had a MACsec interface since its start")
		values := lifecycleWifiSecurity.values
		defer func() { lifecycleWifiSecurity.values = values }()
		lifecycleWifiSecurity.values = maps.Clone(values)
		delete(lifecycleWifiSecurity.values, "owe_transition_interface")
		own.fixed, own.untested = nil, why{"RouterOS does not show it any more, see testTransitionInterfaceLost": {"owe_transition_interface"}}
	}
	testLifecycle(t, lifecycleWifiSecurity, own)
}

// testHasRadio tells whether the router has a Wi-Fi interface.
func testHasRadio(t *testing.T) bool {
	t.Helper()
	testRequireTestRouter(t)
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	defer closeClient()
	items, err := ReadItems(nil, "/interface/wifi", c)
	return err == nil && len(*items) > 0
}

// testWifiWordsLost is testTransitionInterfaceLost for a test that has no client yet.
func testWifiWordsLost(t *testing.T) bool {
	t.Helper()
	if os.Getenv(resource.EnvTfAcc) == "" {
		return false
	}
	testRequireTestRouter(t)
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	defer closeClient()
	return testTransitionInterfaceLost(t, c)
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

// An MLD interface has no radio, so a router without Wi-Fi has one, too. What its links do is not
// tested: no test router has a Wi-Fi 7 radio.
func TestAccWifiMld(t *testing.T) {
	for i, name := range testNames {
		t.Run(name, func(t *testing.T) {
			const address = "routeros_wifi.mld"
			// What the documentation says about the removal: only a radio can be the master interface, not an MLD interface.
			radio, noRadio := "wifi1", regexp.MustCompile(`master-interface`)
			if os.Getenv(resource.EnvTfAcc) != "" && testHasRadio(t) {
				radio, noRadio = testRequireItem(t, "/interface/wifi", "a wifi radio")[0]["name"], nil
			}
			replaced := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(address, plancheck.ResourceActionReplace),
			}}
			config := func(mld string) string {
				return fmt.Sprintf(`%s
resource "routeros_wifi" "mld" {
  name        = "mld-%s"
  mac_address = "02:00:00:00:61:0%d"
  disabled    = true
  %s
}
`, providerConfig, name, i+1, mld)
			}
			first, second := fmt.Sprintf(`mld_name = "first-%s"`, name), fmt.Sprintf(`mld_name = "second-%s"`, name)
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/wifi", "routeros_wifi"),
				Steps: []resource.TestStep{
					{
						Config: config(first),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(address),
							resource.TestCheckResourceAttr(address, "mld_name", "first-"+name),
						),
					},
					{
						Config: config(second),
						Check:  resource.TestCheckResourceAttr(address, "mld_name", "second-"+name),
					},
					{ResourceName: address, ImportState: true, ImportStateVerify: true},
					{
						// RouterOS wants a radio, a master interface or an MLD name.
						Config:      config(""),
						ExpectError: regexp.MustCompile(`RouterOS\s+has\s+no\s+way\s+to\s+clear\s+it`),
					},
					{
						Taint:       []string{address},
						Config:      config(""),
						ExpectError: regexp.MustCompile(`must\s+specify\s+exactly\s+one\s+of\s+radio-mac`),
					},
					{Config: config(first)},
					{
						Taint:            []string{address},
						Config:           config(fmt.Sprintf("master_interface = %q", radio)),
						ConfigPlanChecks: replaced,
						ExpectError:      noRadio,
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(address, "master_interface", radio),
							resource.TestCheckResourceAttr(address, "mld_name", ""),
						),
					},
				},
			})
		})
	}
}

// The limits that the plan checks are the ones of RouterOS: it takes the values that pass, and refuses the others.
func TestAccWifiLimits(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("needs a router (TF_ACC)")
	}
	testAccPreCheck(t)
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeClient)
	for _, menu := range []struct {
		resource string
		values   map[string][]string
	}{
		{"routeros_wifi_network", map[string][]string{
			"interworking.operational-classes": {"0", "4294967295", "4294967296"},
			"beacon-interval":                  {"99ms", "100ms", "1s", "1001ms", "2s"},
			"security.connect-priority":        {"0", "4294967295", "4294967296", "0/1", "0/4294967295", "0/4294967296"},
			"security.dh-groups":               {"18", "19", "20", "21", "22"},
			"security.group-key-update":        {"29s", "30s", "7101w3d6h28m15s", "7101w3d6h28m16s"},
		}},
		{"routeros_wifi_network_radio", map[string][]string{
			"channel.reselect-interval": {"0s", "1s", "42w6d", "42w6d1s", "1s..42w6d", "0s..1h", "1h..43w"},
			"configuration.chains":      {"0", "7", "8"},
			"configuration.tx-chains":   {"0", "7", "8"},
		}},
	} {
		r := Provider().ResourcesMap[menu.resource]
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		res, err := CreateItem(t.Context(), MikrotikItem{"disabled": "yes"}, path, c)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		id := &ItemId{Type: Id, Value: res.GetID(Id)}
		t.Cleanup(func() {
			if err := DeleteItem(id, path, c); err != nil {
				t.Errorf("deleting the item %s of %s: %v", id.Value, path, err)
			}
		})
		for argument, values := range menu.values {
			attribute := strings.NewReplacer(".", "_", "-", "_").Replace(argument)
			if since := minVersionAttributes[path][attribute]; since != "" && !testCheckMinVersion(t, since) {
				continue
			}
			for _, value := range values {
				var errs []error
				if s := r.Schema[attribute]; s.Elem == nil {
					_, errs = s.ValidateFunc(value, attribute)
				} else if n, err := strconv.Atoi(value); err != nil {
					t.Fatal(err)
				} else {
					_, errs = s.Elem.(*schema.Schema).ValidateFunc(n, attribute)
				}
				_, err := UpdateItem(id, path, MikrotikItem{argument: value}, c)
				switch {
				case err != nil && !reRefusedValue.MatchString(err.Error()):
					t.Errorf("%s %s=%s: %v", path, argument, value, err)
				case (err == nil) != (errs == nil):
					t.Errorf("%s %s=%s: RouterOS says %v, the plan %v", path, argument, value, err, errs)
				case err == nil && r.Schema[attribute].Elem != nil:
					// hasNumbers takes a 0 that RouterOS does not report for one that somebody cleared.
					items, err := ReadItems(id, path, c)
					if err != nil || len(*items) != 1 {
						t.Fatalf("reading %s: %v", path, err)
					}
					if got := (*items)[0][argument]; got != value {
						t.Errorf("%s %s=%s: RouterOS reports %q", path, argument, value, got)
					}
				}
			}
		}
	}
}

// The words that the documentation gives to RouterOS 7.26 and newer: an older one refuses them.
func TestAccWifiNewerWords(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("needs a router (TF_ACC)")
	}
	testAccPreCheck(t)
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeClient)
	for _, tt := range []struct{ path, argument, value string }{
		{"/interface/wifi/network", "mode", "meshpoint"},
		{"/interface/wifi/network", "security.authentication-types", "wpa3-psk-gd"},
		{"/interface/wifi/network/radio", "security.authentication-types", "wpa3-psk-gd"},
		{"/interface/wifi/network/radio", "channel.width", "1080mhz"},
	} {
		res, err := CreateItem(t.Context(), MikrotikItem{"disabled": "yes", tt.argument: tt.value}, tt.path, c)
		if err == nil {
			if err := DeleteItem(&ItemId{Type: Id, Value: res.GetID(Id)}, tt.path, c); err != nil {
				t.Errorf("deleting the item of %s: %v", tt.path, err)
			}
		} else if !reRefusedValue.MatchString(err.Error()) {
			t.Errorf("%s %s=%s: %v", tt.path, tt.argument, tt.value, err)
			continue
		}
		if newer := testCheckMinVersion(t, "7.26"); (err == nil) != newer {
			t.Errorf("%s %s=%s on %s: RouterOS says %v", tt.path, tt.argument, tt.value, RouterOSVersion, err)
		}
	}
}
