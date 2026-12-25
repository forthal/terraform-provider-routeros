package routeros

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testRoutingBgpInstance = "routeros_routing_bgp_instance.test"

func TestAccRoutingBgpInstanceTest_basic(t *testing.T) {

	t.Parallel()
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/routing/bgp/instance", "routeros_routing_bgp_instance"),
				Steps: []resource.TestStep{
					{
						Config: testAccRoutingBgpInstanceConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testRoutingBgpInstance),
							resource.TestCheckResourceAttr(testRoutingBgpInstance, "as", "65000"),
							resource.TestCheckResourceAttr(testRoutingBgpInstance, "name", "bgp-instance-1"),
							resource.TestCheckResourceAttr(testRoutingBgpInstance, "multipath", "4"),
						),
					},
					{
						// RouterOS 7.25 takes always_compare_med; earlier releases do not have it.
						SkipFunc: func() (bool, error) { return !testCheckMinVersion(t, "7.25"), nil },
						Config: strings.Replace(testAccRoutingBgpInstanceConfig(), "multipath = 4",
							"multipath = 4\n  always_compare_med = true", 1),
						Check: resource.TestCheckResourceAttr(testRoutingBgpInstance, "always_compare_med", "true"),
					},
				},
			})

		})
	}
}

func testAccRoutingBgpInstanceConfig() string {
	return fmt.Sprintf(`%v

resource "routeros_routing_bgp_instance" "test" {
  as   = "65000"
  name      = "bgp-instance-1"
  multipath = 4
}
`, providerConfig)
}
