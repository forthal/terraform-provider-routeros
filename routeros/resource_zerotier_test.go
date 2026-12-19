package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const (
	testZerotier           = "routeros_zerotier.test"
	testZerotierInterface  = "routeros_zerotier_interface.test"
	testZerotierController = "routeros_zerotier_controller.test"
)

// The instance stays disabled: nothing leaves the router.
func TestAccZerotierTest_arm64(t *testing.T) {
	testRequireArch(t, "arm64")
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy: resource.ComposeTestCheckFunc(
					testCheckResourceDestroy("/zerotier", "routeros_zerotier"),
					testCheckResourceDestroy("/zerotier/interface", "routeros_zerotier_interface"),
					testCheckResourceDestroy("/zerotier/controller", "routeros_zerotier_controller"),
				),
				Steps: []resource.TestStep{
					{
						Config: testAccZerotierConfig(name, 9994, false),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testZerotier),
							resource.TestCheckResourceAttr(testZerotier, "name", "zt-"+name),
							resource.TestCheckResourceAttr(testZerotier, "port", "9994"),
							resource.TestCheckResourceAttr(testZerotier, "disabled", "true"),
							resource.TestCheckResourceAttr(testZerotier, "backup_priorities", "ether1:1"),
							testResourcePrimaryInstanceId(testZerotierInterface),
							resource.TestCheckResourceAttr(testZerotierInterface, "instance", "zt-"+name),
							resource.TestCheckResourceAttr(testZerotierInterface, "network", "8056c2e21c000001"),
							resource.TestCheckResourceAttr(testZerotierInterface, "allow_managed", "false"),
							testResourcePrimaryInstanceId(testZerotierController),
							resource.TestCheckResourceAttr(testZerotierController, "network", "1234567812345678"),
							resource.TestCheckResourceAttr(testZerotierController, "private", "false"),
						),
					},
					{
						Config: testAccZerotierConfig(name, 9995, true),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testZerotier, "port", "9995"),
							resource.TestCheckResourceAttr(testZerotierInterface, "allow_managed", "true"),
							resource.TestCheckResourceAttr(testZerotierController, "private", "true"),
						),
					},
				},
			})
		})
	}
}

func testAccZerotierConfig(name string, port int, allowManaged bool) string {
	return fmt.Sprintf(`%v

resource "routeros_zerotier" "test" {
  name     = "zt-%[2]v"
  port              = %[3]v
  backup_priorities = "ether1:1"
  disabled          = true
}

resource "routeros_zerotier_interface" "test" {
  name          = "zerotier-%[2]v"
  instance      = routeros_zerotier.test.name
  network       = "8056c2e21c000001"
  allow_managed = %[4]v
  disabled      = true
}

resource "routeros_zerotier_controller" "test" {
  name     = "controller-%[2]v"
  instance = routeros_zerotier.test.name
  network  = "1234567812345678"
  ip_range = "172.27.0.10-172.27.0.200"
  private  = %[4]v
}
`, providerConfig, name, port, allowManaged)
}
