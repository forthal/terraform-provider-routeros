package routeros

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceEthernetSwitchHost = "routeros_interface_ethernet_switch_host.test"

// A static host of the switch chip of a real router. With no vlan_id set
// RouterOS reads auto, which the attribute could not hold while it was a
// number: the first step failed with strconv.Atoi: parsing "auto", and so did
// an import. It needs a chip with VLANs: an IPQ-PPE (hAP ax3) takes vlan-id
// but never shows it.
func TestAccInterfaceEthernetSwitchHost_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testRequireHardware(t, "switch-vlan")
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy: testCheckResourceDestroy("/interface/ethernet/switch/host",
					"routeros_interface_ethernet_switch_host"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceEthernetSwitchHostConfig(`"ether2"`, ""),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceEthernetSwitchHost),
							resource.TestCheckResourceAttr(testInterfaceEthernetSwitchHost, "mac_address", "02:00:00:00:01:01"),
							resource.TestCheckResourceAttr(testInterfaceEthernetSwitchHost, "vlan_id", "auto"),
							testCheckRouterItemAttr(testInterfaceEthernetSwitchHost, "/interface/ethernet/switch/host",
								"ports", "ether2"),
						),
					},
					{
						ResourceName:      testInterfaceEthernetSwitchHost,
						ImportState:       true,
						ImportStateVerify: true,
					},
					{
						Config: testAccInterfaceEthernetSwitchHostConfig(`"ether2", "ether3"`, `vlan_id = 100`),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testInterfaceEthernetSwitchHost, "vlan_id", "100"),
							testCheckRouterItemAttr(testInterfaceEthernetSwitchHost, "/interface/ethernet/switch/host",
								"ports", "ether2,ether3"),
							testCheckRouterItemAttr(testInterfaceEthernetSwitchHost, "/interface/ethernet/switch/host",
								"vlan-id", "100"),
						),
					},
					{
						// The highest value RouterOS takes, read back as written.
						Config: testAccInterfaceEthernetSwitchHostConfig(`"ether2", "ether3"`, `vlan_id = 4095`),
						Check: testCheckRouterItemAttr(testInterfaceEthernetSwitchHost, "/interface/ethernet/switch/host",
							"vlan-id", "4095"),
					},
					{
						Config: testAccInterfaceEthernetSwitchHostConfig(`"ether2", "ether3"`, `vlan_id = "auto"`),
						Check: testCheckRouterItemAttr(testInterfaceEthernetSwitchHost, "/interface/ethernet/switch/host",
							"vlan-id", "auto"),
					},
				},
			})
		})
	}
}

// A switch host created by a release in which vlan_id was a number (it could
// only be created with vlan_id set) plans no change after the upgrade, and
// vlan_id can then be set to auto.
func TestAccInterfaceEthernetSwitchHost_stateUpgrade(t *testing.T) {
	testRequireHardware(t, "switch-vlan")
	testAccStateUpgradeFromRelease(t, "/interface/ethernet/switch/host", testInterfaceEthernetSwitchHost,
		testAccInterfaceEthernetSwitchHostConfig(`"ether2"`, `vlan_id = 100`),
		testAccInterfaceEthernetSwitchHostConfig(`"ether2"`, `vlan_id = 100`), "vlan_id", "100",
		testAccInterfaceEthernetSwitchHostConfig(`"ether2"`, `vlan_id = "auto"`), "auto")
}

func testAccInterfaceEthernetSwitchHostConfig(ports, vlan string) string {
	return fmt.Sprintf(`%v

resource "routeros_interface_ethernet_switch_host" "test" {
  switch      = "switch1"
  mac_address = "02:00:00:00:01:01"
  ports       = [%s]
  %s
}
`, providerConfig, ports, vlan)
}

// vlan_id of a switch host and default_vlan_id of a switch port take the same
// values.
func TestInterfaceEthernetSwitchHostVlanId(t *testing.T) {
	for _, s := range []*schema.Schema{
		ResourceInterfaceEthernetSwitchHost().Schema[KeyVlanId],
		ResourceInterfaceEthernetSwitchPort().Schema["default_vlan_id"],
	} {
		for _, v := range []string{"auto", "0", "1", "100", "4094", "4095"} {
			if _, errs := s.ValidateFunc(v, KeyVlanId); len(errs) > 0 {
				t.Errorf("%q is rejected: %v", v, errs)
			}
		}
		// RouterOS refuses the first ones (out of range, an integer required). It
		// takes 010 and +1 but reads them back as 10 and 1, so every plan would
		// show a change: only the form it reads back is taken.
		for _, v := range []string{"", "4096", "-1", "abc", "AUTO", "1.5", "xauto", "auto1", "010", "+1"} {
			if _, errs := s.ValidateFunc(v, KeyVlanId); len(errs) == 0 {
				t.Errorf("%q is accepted", v)
			}
		}
	}
}

// A state of schema version 0, with vlan_id as a number, comes out of the
// provider server with vlan_id as a string.
func TestInterfaceEthernetSwitchHostStateUpgrade(t *testing.T) {
	const typeName = "routeros_interface_ethernet_switch_host"
	r := Provider().ResourcesMap[typeName]
	if r.SchemaVersion != 1 || len(r.StateUpgraders) != 1 {
		t.Fatalf("schema version %d, %d upgraders", r.SchemaVersion, len(r.StateUpgraders))
	}
	if ty := r.StateUpgraders[0].Type.AttributeType(KeyVlanId); !ty.Equals(cty.Number) {
		t.Errorf("vlan_id of version 0 is %s", ty.FriendlyName())
	}

	up, err := r.StateUpgraders[0].Upgrade(context.Background(),
		map[string]interface{}{"id": "*1", KeyVlanId: float64(100)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if up[KeyVlanId] != "100" {
		t.Errorf("the upgrader leaves vlan_id = %#v, want \"100\"", up[KeyVlanId])
	}

	// Through the provider server, end to end. This half passes without the
	// upgrader too, as the SDK decodes the upgraded state with the current type
	// and turns the JSON number into a string itself; the call of the upgrader
	// above is the proof that it converts.
	server := schema.NewGRPCProviderServer(Provider())
	for in, want := range map[string]string{"100": "100", "0": "0", "4094": "4094"} {
		resp, err := server.UpgradeResourceState(context.Background(), &tfprotov5.UpgradeResourceStateRequest{
			TypeName: typeName,
			Version:  0,
			RawState: &tfprotov5.RawState{JSON: []byte(`{"id":"*1","switch":"switch1","vlan_id":` + in + `}`)},
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range resp.Diagnostics {
			t.Fatalf("%s: %s", d.Summary, d.Detail)
		}
		v, err := msgpack.Unmarshal(resp.UpgradedState.MsgPack, r.CoreConfigSchema().ImpliedType())
		if err != nil {
			t.Fatal(err)
		}
		if got := v.GetAttr(KeyVlanId); got.IsNull() || got.AsString() != want {
			t.Errorf("vlan_id %s became %#v, want %q", in, got, want)
		}
		if got := v.GetAttr("switch"); got.AsString() != "switch1" {
			t.Errorf("switch became %#v", got)
		}
	}
}
