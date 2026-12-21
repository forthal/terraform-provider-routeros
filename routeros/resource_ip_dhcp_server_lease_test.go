package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testIpDhcpServerLease = "routeros_ip_dhcp_server_lease.test_dhcp_lease"

func TestAccIpDhcpServerLeaseTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy("/ip/dhcp-server/lease", "routeros_ip_dhcp_server_lease"),
				Steps: []resource.TestStep{
					{
						Config: testAccIpDhcpServerLeaseConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testIpDhcpServerLease),
							resource.TestCheckResourceAttr(testIpDhcpServerLease, "address", "192.168.88.33"),
							resource.TestCheckResourceAttr(testIpDhcpServerLease, "mac_address", "AA:BB:CC:DD:EE:FF"),
							resource.TestCheckResourceAttr(testIpDhcpServerLease, "block_access", "true"),
						),
					},
					{
						// RouterOS reports the agent IDs in upper case without 0x; the state keeps the configured form
						// until the next refresh.
						Config: testAccIpDhcpServerLeaseFieldsConfig(`
	agent_circuit_id = "0x0a1b2c"
	agent_remote_id  = "0x72656d"
	parent_queue     = "none"
	queue_type       = "default"
	routes           = "10.0.0.0/24 192.168.88.1 1"`),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttrWith(testIpDhcpServerLease, "agent_circuit_id", testDhcpAgentId("0A1B2C")),
							resource.TestCheckResourceAttrWith(testIpDhcpServerLease, "agent_remote_id", testDhcpAgentId("72656D")),
							resource.TestCheckResourceAttr(testIpDhcpServerLease, "parent_queue", "none"),
							resource.TestCheckResourceAttr(testIpDhcpServerLease, "queue_type", "default"),
							resource.TestCheckResourceAttr(testIpDhcpServerLease, "routes", "10.0.0.0/24 192.168.88.1 1"),
						),
					},
					{
						// Removing them clears them (the queues with unset: RouterOS rejects an empty queue).
						Config: testAccIpDhcpServerLeaseFieldsConfig(`
	agent_circuit_id = "0A1B2C"
	agent_remote_id  = "72656D"`),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testIpDhcpServerLease, "parent_queue", ""),
							resource.TestCheckResourceAttr(testIpDhcpServerLease, "queue_type", ""),
							resource.TestCheckResourceAttr(testIpDhcpServerLease, "routes", ""),
						),
					},
				},
			})

		})
	}
}

func testAccIpDhcpServerLeaseConfig() string {
	return providerConfig + `

resource "routeros_ip_dhcp_server_lease" "test_dhcp_lease" {
	address 	 = "192.168.88.33"
	mac_address	 = "AA:BB:CC:DD:EE:FF"
	block_access = true
  }

`
}

func testAccIpDhcpServerLeaseFieldsConfig(attrs string) string {
	return providerConfig + `
resource "routeros_ip_dhcp_server_lease" "test_dhcp_lease" {
	address      = "192.168.88.33"
	mac_address  = "AA:BB:CC:DD:EE:FF"
	block_access = true` + attrs + `
}
`
}

// testDhcpAgentId checks a relay agent ID the way RouterOS compares it.
func testDhcpAgentId(want string) resource.CheckResourceAttrWithFunc {
	return func(got string) error {
		if !dhcpAgentIdEqual("", got, want, nil) {
			return fmt.Errorf("agent ID %q, want %q", got, want)
		}
		return nil
	}
}
