package routeros

import (
	"context"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceBridgeVlanAddress = "routeros_interface_bridge_vlan.test_vlan"

func TestAccInterfaceBridgeVlanTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy("/interface/bridge/vlan", "routeros_interface_bridge_vlan"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceBridgeVlanConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceBridgeVlanAddress),
							resource.TestCheckResourceAttr(testInterfaceBridgeVlanAddress, "bridge", "bridge"),
							resource.TestCheckResourceAttrSet(testInterfaceBridgeVlanAddress, "current_tagged.#"),
							resource.TestCheckResourceAttrSet(testInterfaceBridgeVlanAddress, "current_untagged.#"),
						),
					},
				},
			})

		})
	}

}

func testAccInterfaceBridgeVlanConfig() string {
	return providerConfig + `

resource "routeros_interface_bridge_vlan" "test_vlan" {
	bridge   = "bridge"
	untagged = ["ether1"]
	tagged	 = ["bridge"]
	vlan_ids = [200]
  }

`
}

// RouterOS lists current-tagged and current-untagged in link-up order; the
// provider sorts them so that a port flap does not change the attribute.
func TestInterfaceBridgeVlanSortCurrent(t *testing.T) {
	res := ResourceInterfaceBridgeVlan()
	d := res.TestResourceData()
	d.SetId("*1")

	read := bridgeVlanSortCurrent(func(_ context.Context, d *schema.ResourceData, _ interface{}) diag.Diagnostics {
		// What MikrotikResourceDataToTerraform sets from
		// "current-tagged": "sfp2,bond-a,ether3", "current-untagged": "ether5,ether4".
		_ = d.Set("current_tagged", []string{"sfp2", "bond-a", "ether3"})
		_ = d.Set("current_untagged", []string{"ether5", "ether4"})
		return nil
	})
	if diags := read(context.Background(), d, nil); diags.HasError() {
		t.Fatalf("read: %v", diags)
	}

	for key, want := range map[string][]interface{}{
		"current_tagged":   {"bond-a", "ether3", "sfp2"},
		"current_untagged": {"ether4", "ether5"},
	} {
		if got := d.Get(key).([]interface{}); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %v, want %v", key, got, want)
		}
	}
}
