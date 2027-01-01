package routeros

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceBridgePortAddress = "routeros_interface_bridge_port.test_port"

func TestAccInterfaceBridgePortTest_pathCost(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/bridge/port", "routeros_interface_bridge_port"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceBridgePortConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceBridgePortAddress),
							resource.TestCheckResourceAttr(testInterfaceBridgePortAddress, "bridge", "bridge"),
							// Only an enabled port with link reports actual_path_cost:
							// every port of a CHR, on a real router only one with a cable.
							testOnCHR(resource.TestCheckResourceAttrSet("routeros_interface_bridge_port.enabled", "actual_path_cost")),
						),
					},
				},
			})

		})
	}
}

func testAccInterfaceBridgePortConfig() string {
	return providerConfig + `
resource "routeros_interface_bridge_port" "test_port" {
	bridge    = "bridge"
	interface = "ether1"
	pvid 	  = 200
	disabled  = true
	priority  = "80"
  }

resource "routeros_interface_bridge_port" "enabled" {
	bridge    = "bridge"
	interface = "ether3"
  }

`
}

// last-topology-change is the time since the last topology change, so it
// grows every second; the provider does not read it. CHR reports it only after
// a topology change, so this is a unit test.
func TestInterfaceBridgePortSkipsLastTopologyChange(t *testing.T) {
	res := ResourceInterfaceBridgePort()
	d := res.TestResourceData()
	item := MikrotikItem{
		".id":                  "*1",
		"bridge":               "bridge",
		"interface":            "ether1",
		"last-topology-change": "6d9h2m17s",
	}
	if diags := MikrotikResourceDataToTerraform(item, res.Schema, d); diags.HasError() {
		t.Fatalf("read: %v", diags)
	}
	if v := d.Get("last_topology_change").(string); v != "" {
		t.Errorf("last_topology_change = %q, want it not read", v)
	}
}

// State written by an older version keeps a last_topology_change that never
// changes again; a read empties it.
func TestInterfaceBridgePortClearsLastTopologyChange(t *testing.T) {
	res := ResourceInterfaceBridgePort()
	d := res.TestResourceData()
	d.SetId("*1")
	_ = d.Set("last_topology_change", "6d9h2m17s")

	read := bridgePortClearLastTopologyChange(func(context.Context, *schema.ResourceData, interface{}) diag.Diagnostics {
		return nil
	})
	if diags := read(context.Background(), d, nil); diags.HasError() {
		t.Fatalf("read: %v", diags)
	}
	if v := d.Get("last_topology_change").(string); v != "" {
		t.Errorf("last_topology_change = %q, want it empty", v)
	}
}
