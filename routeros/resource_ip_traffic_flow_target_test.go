package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testIpTrafficFlowTarget = "routeros_ip_traffic_flow_target.test"

func TestAccIpTrafficFlowTargetTest_basic(t *testing.T) {
	t.Parallel()
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/traffic-flow/target", "routeros_ip_traffic_flow_target"),
				Steps: []resource.TestStep{
					{
						Config: testAccIpTrafficFlowTargetConfig("192.168.0.2", ""),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testIpTrafficFlowTarget),
							resource.TestCheckResourceAttr(testIpTrafficFlowTarget, "dst_address", "192.168.0.2"),
							resource.TestCheckResourceAttr(testIpTrafficFlowTarget, "port", "2055"),
							resource.TestCheckResourceAttr(testIpTrafficFlowTarget, "version", "9"),
						),
					},
					// RouterOS writes the short form: no change in the next plan.
					{
						Config: testAccIpTrafficFlowTargetConfig("2001:DB8:0:0:0:0:0:35", `src_address = "2001:0db8::0036"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testIpTrafficFlowTarget, "/ip/traffic-flow/target", "dst-address", "2001:db8::35"),
							testCheckRouterItemAttr(testIpTrafficFlowTarget, "/ip/traffic-flow/target", "src-address", "2001:db8::36"),
						),
					},
					// Kept apart from the IPv4 address.
					{
						Config: testAccIpTrafficFlowTargetConfig("::ffff:192.0.2.35", `src_address = "::ffff:192.0.2.36"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testIpTrafficFlowTarget, "/ip/traffic-flow/target", "dst-address", "::ffff:192.0.2.35"),
							testCheckRouterItemAttr(testIpTrafficFlowTarget, "/ip/traffic-flow/target", "src-address", "::ffff:192.0.2.36"),
						),
					},
				},
			})

		})
	}
}

func testAccIpTrafficFlowTargetConfig(dst, attrs string) string {
	return fmt.Sprintf(`%v

resource "routeros_ip_traffic_flow_target" "test" {
  dst_address = %q
  port        = 2055
  version     = "9"
  %s
}
`, providerConfig, dst, attrs)
}
