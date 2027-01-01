package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceBridgeAddress = "routeros_interface_bridge.test_bridge"
const testInterfaceBridgeAddressWithSpace = "routeros_interface_bridge.test_bridge_w_space"

func TestAccInterfaceBridgeTest_spaceInName(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/bridge", "routeros_interface_bridge"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceBridgeConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceBridgeAddress),
							resource.TestCheckResourceAttr(testInterfaceBridgeAddress, "name", "test_bridge"),
						),
					},
					{
						Config: testAccInterfaceBridgeConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceBridgeAddressWithSpace),
							resource.TestCheckResourceAttr(testInterfaceBridgeAddressWithSpace, "name", "Main bridge"),
						),
					},
				},
			})

		})
	}
}

func testAccInterfaceBridgeConfig() string {
	return providerConfig + `

resource "routeros_interface_bridge" "test_bridge" {
	name   = "test_bridge"
}

resource "routeros_interface_bridge" "test_bridge_w_space" {
	name              = "Main bridge"
	ageing_time       = "300s"
	ingress_filtering = true
	protocol_mode     = "rstp"
	priority          = "0x3000"
	igmp_snooping     = true
	vlan_filtering    = true
}

`
}

const testInterfaceBridgeAgentIds = "routeros_interface_bridge.test_bridge_agent_ids"

func TestAccInterfaceBridgeTest_agentIds(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/bridge", "routeros_interface_bridge"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceBridgeAgentIdsConfig(`
	dhcp_snooping           = true
	dhcp_agent_circuit_id   = "circuit-1"
	dhcp_agent_remote_id    = "remote-1"
	dhcpv6_snooping         = true
	dhcpv6_agent_circuit_id = "circuit-6"
	dhcpv6_agent_remote_id  = "remote-6"`),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceBridgeAgentIds),
							resource.TestCheckResourceAttr(testInterfaceBridgeAgentIds, "dhcp_agent_circuit_id", "circuit-1"),
							resource.TestCheckResourceAttr(testInterfaceBridgeAgentIds, "dhcp_agent_remote_id", "remote-1"),
							resource.TestCheckResourceAttr(testInterfaceBridgeAgentIds, "dhcpv6_agent_circuit_id", "circuit-6"),
							resource.TestCheckResourceAttr(testInterfaceBridgeAgentIds, "dhcpv6_agent_remote_id", "remote-6"),
						),
					},
					{
						// Removing the IDs unsets them: RouterOS rejects an empty value.
						Config: testAccInterfaceBridgeAgentIdsConfig(`
	dhcp_snooping           = true
	dhcp_agent_remote_id    = "remote-2"
	dhcpv6_snooping         = true`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testInterfaceBridgeAgentIds, "/interface/bridge", "dhcp-agent-circuit-id", ""),
							testCheckRouterItemAttr(testInterfaceBridgeAgentIds, "/interface/bridge", "dhcp-agent-remote-id", "remote-2"),
							testCheckRouterItemAttr(testInterfaceBridgeAgentIds, "/interface/bridge", "dhcpv6-agent-circuit-id", ""),
							testCheckRouterItemAttr(testInterfaceBridgeAgentIds, "/interface/bridge", "dhcpv6-agent-remote-id", ""),
						),
					},
					{
						// RouterOS 7.26 takes dhcp_snooping_option82_policy; earlier releases do not have it.
						SkipFunc: func() (bool, error) { return !testCheckMinVersion(t, "7.26"), nil },
						Config: testAccInterfaceBridgeAgentIdsConfig(`
	dhcp_snooping                 = true
	dhcp_snooping_option82_policy = "keep"`),
						Check: resource.TestCheckResourceAttr(testInterfaceBridgeAgentIds,
							"dhcp_snooping_option82_policy", "keep"),
					},
				},
			})
		})
	}
}

func testAccInterfaceBridgeAgentIdsConfig(attrs string) string {
	return providerConfig + `
resource "routeros_interface_bridge" "test_bridge_agent_ids" {
	name = "test_bridge_agent_ids"` + attrs + `
}
`
}
