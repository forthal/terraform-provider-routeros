package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testWifiCap = "routeros_wifi_cap.test"

func TestAccWifiCapTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			// The datapath of mld_datapath is deleted with the test.
			testRestoreItem(t, "/interface/wifi/cap", nil, "enabled", "!mld-static", "!mld-datapath")
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: testAccWifiCapConfig(name, true),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testWifiCap),
							resource.TestCheckResourceAttr(testWifiCap, "mld_static", "true"),
							resource.TestCheckResourceAttr(testWifiCap, "mld_datapath", "mld-"+name),
						),
					},
					{
						// Leaves the CAP as a fresh router has it.
						Config: testAccWifiCapConfig(name, false),
						Check:  resource.TestCheckResourceAttr(testWifiCap, "mld_static", "false"),
					},
				},
			})
		})
	}
}

func testAccWifiCapConfig(name string, mldStatic bool) string {
	return fmt.Sprintf(`%v

resource "routeros_wifi_datapath" "mld" {
  name = "mld-%[2]v"
}

resource "routeros_wifi_cap" "test" {
  enabled      = false
  mld_static   = %[3]v
  mld_datapath = routeros_wifi_datapath.mld.name
}
`, providerConfig, name, mldStatic)
}
