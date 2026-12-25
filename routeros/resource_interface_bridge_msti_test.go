package routeros

import (
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceBridgeMsti = "routeros_interface_bridge_msti.test"

func TestAccInterfaceBridgeMstiTest_basic(t *testing.T) {
	const path = "/interface/bridge/msti"
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy(path, "routeros_interface_bridge_msti"),
				Steps: []resource.TestStep{
					{
						// RouterOS joins the VLAN IDs and writes the priority in hexadecimal digits.
						Config: testAccInterfaceBridgeMstiConfig(`identifier = 1
priority = "4096"
vlan_mapping = ["14", "10", "11", "12"]
comment = "t028"`),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceBridgeMsti),
							testCheckRouterItemAttr(testInterfaceBridgeMsti, path, "bridge", "t028"),
							testCheckRouterItemAttr(testInterfaceBridgeMsti, path, "identifier", "1"),
							testCheckRouterItemAttr(testInterfaceBridgeMsti, path, "priority", "0x1000"),
							testCheckRouterItemAttr(testInterfaceBridgeMsti, path, "vlan-mapping", "10-12,14"),
						),
					},
					{
						// The same VLAN IDs and priority written differently.
						Config: testAccInterfaceBridgeMstiConfig(`identifier = 1
priority = "0x1000"
vlan_mapping = ["10-11", "12", "14"]
comment = "t028"`),
						PlanOnly: true,
					},
					{
						Config: testAccInterfaceBridgeMstiConfig(`identifier = 2
priority = "0xf000"
vlan_mapping = ["10-12", "20-29"]
comment = "t028"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceBridgeMsti, path, "identifier", "2"),
							testCheckRouterItemAttr(testInterfaceBridgeMsti, path, "priority", "0xf000"),
							testCheckRouterItemAttr(testInterfaceBridgeMsti, path, "vlan-mapping", "10-12,20-29"),
						),
					},
					{
						// No priority: the one on the router stays.
						Config: testAccInterfaceBridgeMstiConfig(`identifier = 2
vlan_mapping = ["10-12", "20-29"]
comment = "t028"`),
						PlanOnly: true,
					},
					{
						// The state keeps the VLAN IDs as configured, here the way RouterOS writes them.
						ResourceName:      testInterfaceBridgeMsti,
						ImportState:       true,
						ImportStateId:     "comment=t028",
						ImportStateVerify: true,
					},
				},
			})
		})
	}
}

func testAccInterfaceBridgeMstiConfig(attributes string) string {
	return providerConfig + `
resource "routeros_interface_bridge" "test" {
  name           = "t028"
  protocol_mode  = "mstp"
  vlan_filtering = true
}

resource "routeros_interface_bridge_msti" "test" {
bridge = routeros_interface_bridge.test.name
` + attributes + `
}
`
}

func TestVlanIDs(t *testing.T) {
	for _, tc := range []struct {
		ranges []string
		want   []int
		ok     bool
	}{
		{nil, nil, true},
		{[]string{"14", "10-12", "11"}, []int{10, 11, 12, 14}, true},
		{[]string{"4094", "1"}, []int{1, 4094}, true},
		{[]string{"0"}, nil, false},
		{[]string{"4095"}, nil, false},
		{[]string{"12-10"}, nil, false},
		{[]string{"10-"}, nil, false},
		{[]string{"any"}, nil, false},
		{[]string{"+10"}, nil, false},
		{[]string{"010"}, nil, false},
		{[]string{"10-012"}, nil, false},
	} {
		if got, ok := vlanIDs(tc.ranges); ok != tc.ok || !slices.Equal(got, tc.want) {
			t.Errorf("%v: got %v, %v, want %v, %v", tc.ranges, got, ok, tc.want, tc.ok)
		}
	}
}

func TestValidateMstiPriority(t *testing.T) {
	for value, valid := range map[string]bool{
		"0": true, "0x0000": true, "4096": true, "0xf000": true, "61440": true, "0xF000": true,
		"": false, "1": false, "0x1001": false, "65535": false, "65536": false, "-4096": false,
		"010000": false, "0b1000000000000": false, "0x1_000": false, "0XF000": false, "+4096": false,
	} {
		if _, errs := validateMstiPriority(value, "priority"); (len(errs) == 0) != valid {
			t.Errorf("%q: errors %v, want valid %v", value, errs, valid)
		}
	}
}
