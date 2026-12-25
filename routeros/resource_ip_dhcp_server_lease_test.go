package routeros

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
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
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/dhcp-server/lease", "routeros_ip_dhcp_server_lease"),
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
	routes           = ["10.0.0.0/24 192.168.88.1 1"]`),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttrWith(testIpDhcpServerLease, "agent_circuit_id", testDhcpAgentId("0A1B2C")),
							resource.TestCheckResourceAttrWith(testIpDhcpServerLease, "agent_remote_id", testDhcpAgentId("72656D")),
							resource.TestCheckResourceAttr(testIpDhcpServerLease, "parent_queue", "none"),
							resource.TestCheckResourceAttr(testIpDhcpServerLease, "queue_type", "default"),
							testCheckSet(testIpDhcpServerLease, "routes", "10.0.0.0/24 192.168.88.1 1"),
						),
					},
					{
						// Leaving them out does not change them on the router (ADR-0003, rule 8).
						Config: testAccIpDhcpServerLeaseConfig(),
						Check: resource.ComposeTestCheckFunc(
							testLeaseRouterAttr("agent-circuit-id", "0A1B2C"),
							testLeaseRouterAttr("agent-remote-id", "72656D"),
							testLeaseRouterAttr("parent-queue", "none"),
							testLeaseRouterAttr("queue-type", "default"),
							testLeaseRouterAttr("routes", "10.0.0.0/24 192.168.88.1 1"),
						),
					},
					{
						// An empty value clears them (the queues with unset: RouterOS rejects an empty queue).
						Config: testAccIpDhcpServerLeaseFieldsConfig(`
	agent_circuit_id = ""
	agent_remote_id  = ""
	parent_queue     = ""
	queue_type       = ""
	routes           = []`),
						Check: resource.ComposeTestCheckFunc(
							testLeaseRouterAttr("agent-circuit-id", ""),
							testLeaseRouterAttr("agent-remote-id", ""),
							testLeaseRouterAttr("parent-queue", ""),
							testLeaseRouterAttr("queue-type", ""),
							testLeaseRouterAttr("routes", ""),
						),
					},
					{
						// A lease with rate_limit and without the queue attributes: whatever RouterOS reports for
						// the queues, the plan stays empty.
						Config: testAccIpDhcpServerLeaseFieldsConfig(`
	rate_limit = "1M/1M"`),
						Check: resource.TestCheckResourceAttr(testIpDhcpServerLease, "rate_limit", "1M/1M"),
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
		norm := func(s string) string { return strings.TrimPrefix(strings.ToUpper(s), "0X") }
		if norm(got) != norm(want) {
			return fmt.Errorf("agent ID %q, want %q", got, want)
		}
		return nil
	}
}

// testLeaseRouterAttr reads the lease from the router and checks one attribute (RouterOS name); an empty
// want means that RouterOS reports it empty or not at all.
func testLeaseRouterAttr(attr, want string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		var item MikrotikItem
		if err := testCheckResourceExists(testIpDhcpServerLease, "/ip/dhcp-server/lease", &item)(s); err != nil {
			return err
		}
		if got := item[attr]; got != want {
			return fmt.Errorf("RouterOS reports %s = %q, want %q", attr, got, want)
		}
		return nil
	}
}

// The fields of a lease that a client holds, which no test router has. The
// names are those that "/ip/dhcp-server/lease/get value-name=" completes to on
// 7.25.3; the values are made up.
func TestDhcpServerLeaseReportedFields(t *testing.T) {
	staticTestSetVersion(t)
	r := ResourceDhcpServerLease()
	d := r.TestResourceData()
	item := MikrotikItem{".id": "*1", "active-agent-circuit-id": "6574686572", "active-agent-circuit-id-ascii": "ether",
		"active-agent-remote-id": "72656D", "active-agent-remote-id-ascii": "rem", "reconfigure-status": "sent"}
	if diags := MikrotikResourceDataToTerraform(item, r.Schema, d); len(diags) > 0 {
		t.Fatal(diags)
	}
	for name, want := range map[string]string{"active_agent_circuit_id_ascii": "ether", "active_agent_remote_id_ascii": "rem",
		"reconfigure_status": "sent"} {
		if got := d.Get(name); got != want {
			t.Errorf("%s = %v, want %s", name, got, want)
		}
	}
}
