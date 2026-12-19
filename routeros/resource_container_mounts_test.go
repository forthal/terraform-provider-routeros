package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testContainerMounts = "routeros_container_mounts.test"

// Two mounts in one list, as RouterOS 7.20+ models them.
func TestAccContainerMountsTest_basic(t *testing.T) {
	t.Parallel()
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy("/container/mounts", "routeros_container_mounts"),
				Steps: []resource.TestStep{
					{
						Config: testAccContainerMountsConfig(name, "rw"),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testContainerMounts),
							resource.TestCheckResourceAttr(testContainerMounts, "name", "mounts-"+name),
							resource.TestCheckResourceAttr(testContainerMounts, "dst", "/data"),
							resource.TestCheckResourceAttr(testContainerMounts, "mode", "rw"),
							resource.TestCheckResourceAttr("routeros_container_mounts.second", "name", "mounts-"+name),
						),
					},
					{
						Config: testAccContainerMountsConfig(name, "ro"),
						Check:  resource.TestCheckResourceAttr(testContainerMounts, "mode", "ro"),
					},
				},
			})
		})
	}
}

func testAccContainerMountsConfig(name, mode string) string {
	return fmt.Sprintf(`%v

resource "routeros_container_mounts" "test" {
  name = "mounts-%[2]v"
  src  = "/disk1/%[2]v/data"
  dst  = "/data"
  mode = %[3]q
}

resource "routeros_container_mounts" "second" {
  name = "mounts-%[2]v"
  src  = "/disk1/%[2]v/config"
  dst  = "/config"
}
`, providerConfig, name, mode)
}
