package routeros

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// Attributes that may be left out: RouterOS picks the value, and the plan
// after the apply is empty.
func TestAccComputedAttributes(t *testing.T) {
	const config = `
resource "routeros_interface_wireguard" "t049" {
  name = "t049c"
}

resource "routeros_routing_table" "t049" {
  fib     = false
  comment = "%s"
}

resource "routeros_system_logging" "t049" {
  disabled = true
  topics   = ["ntp"]
  prefix   = "%[1]s"
}

resource "routeros_tool_graphing_queue" "t049" {
  disabled = true
  comment  = "%[1]s"
}
`
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/wireguard", "routeros_interface_wireguard"),
				Steps: []resource.TestStep{
					{
						Config: providerConfig + fmt.Sprintf(config, "t049"),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttrSet("routeros_interface_wireguard.t049", "listen_port"),
							resource.TestCheckResourceAttrSet("routeros_routing_table.t049", "name"),
							resource.TestCheckResourceAttr("routeros_system_logging.t049", "action", "memory"),
							resource.TestCheckResourceAttr("routeros_tool_graphing_queue.t049", "simple_queue", "all"),
						),
					},
					// A change of another attribute keeps them.
					{Config: providerConfig + fmt.Sprintf(config, "t049 changed")},
				},
			})
		})
	}
}

// RouterOS refuses another interface or queue for a rule of these menus.
func TestAccGraphingReplaced(t *testing.T) {
	config := func(key string) string {
		return fmt.Sprintf(`%s
resource "routeros_interface_bridge" "a" {
  name = "t049a"
}

resource "routeros_queue_simple" "a" {
  name     = "t049a"
  target   = ["192.0.2.0/24"]
  disabled = true
}

resource "routeros_interface_bridge" "b" {
  name = "t049b"
}

resource "routeros_queue_simple" "b" {
  name     = "t049b"
  target   = ["192.0.2.0/24"]
  disabled = true
}

resource "routeros_tool_graphing_interface" "t049" {
  disabled  = true
  interface = routeros_interface_bridge.%[2]s.name
}

resource "routeros_tool_graphing_queue" "t049" {
  disabled     = true
  simple_queue = routeros_queue_simple.%[2]s.name
}
`, providerConfig, key)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy: resource.ComposeTestCheckFunc(
					testCheckResourceDestroy("/tool/graphing/interface", "routeros_tool_graphing_interface"),
					testCheckResourceDestroy("/tool/graphing/queue", "routeros_tool_graphing_queue"),
				),
				Steps: []resource.TestStep{
					{Config: config("a")},
					{
						Config: config("b"),
						ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
							plancheck.ExpectResourceAction("routeros_tool_graphing_interface.t049", plancheck.ResourceActionReplace),
							plancheck.ExpectResourceAction("routeros_tool_graphing_queue.t049", plancheck.ResourceActionReplace),
						}},
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr("routeros_tool_graphing_interface.t049", "interface", "t049b"),
							resource.TestCheckResourceAttr("routeros_tool_graphing_queue.t049", "simple_queue", "t049b"),
						),
					},
				},
			})
		})
	}
}

// The network of an address that leaves it out follows the address, and one
// step gives what a new address would have. The comment of the bridge uses it.
func TestAccIPAddressNetworkFollows(t *testing.T) {
	const address = "routeros_ip_address.t049"
	step := func(attrs, wantAddress, wantNetwork string) resource.TestStep {
		return resource.TestStep{
			Config: fmt.Sprintf(`%s
resource "routeros_interface_bridge" "t049" {
  name = "t049n"
}

resource "routeros_ip_address" "t049" {
  interface = routeros_interface_bridge.t049.name
  disabled  = true
  %s
}

resource "routeros_interface_bridge" "other" {
  name    = "t049o"
  comment = routeros_ip_address.t049.network
}
`, providerConfig, attrs),
			Check: resource.ComposeTestCheckFunc(
				testCheckRouterItemAttr(address, "/ip/address", "address", wantAddress),
				testCheckRouterItemAttr(address, "/ip/address", "network", wantNetwork),
			),
		}
	}
	refused := func(attrs string) resource.TestStep {
		s := step(attrs, "", "")
		s.Check, s.ExpectError = nil, regexp.MustCompile(`has no prefix length\s+and\s+the\s+router\s+has\s+/24`)
		return s
	}
	// The address is not known in the plan when the input changes.
	input := func(address string) string {
		return fmt.Sprintf("address = terraform_data.t049.output\n}\nresource \"terraform_data\" \"t049\" {\n  input = %q", address)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/address", "routeros_ip_address"),
				Steps: []resource.TestStep{
					step(`address = "192.0.2.1"`, "192.0.2.1/32", "192.0.2.1"),
					step(`address = "192.0.2.2"`, "192.0.2.2/32", "192.0.2.2"),
					step(`address = "192.0.2.2/24"`, "192.0.2.2/24", "192.0.2.0"),
					step(`address = "198.51.100.1/24"`, "198.51.100.1/24", "198.51.100.0"),
					// Without a prefix length: refused, and nothing changes, also if it is known only in the apply.
					refused(`address = "198.51.100.1"`),
					step(input("198.51.100.1/24"), "198.51.100.1/24", "198.51.100.0"),
					refused(input("198.51.100.1")),
					step(`address = "198.51.100.1/24"`, "198.51.100.1/24", "198.51.100.0"),
					step(`address = "198.51.100.1/32"`, "198.51.100.1/32", "198.51.100.1"),
					step(`address = "198.51.100.1"`, "198.51.100.1/32", "198.51.100.1"),
					step("address = \"198.51.100.1\"\n  network = \"203.0.113.1\"", "198.51.100.1/32", "203.0.113.1"),
					// Left out, the other end of a point-to-point link stays.
					step(`address = "198.51.100.2"`, "198.51.100.2/32", "203.0.113.1"),
					step("address = \"198.51.100.2\"\n  comment = \"t049\"", "198.51.100.2/32", "203.0.113.1"),
					// A /24 has none.
					step(`address = "198.51.100.2/24"`, "198.51.100.2/24", "198.51.100.0"),
				},
			})
		})
	}
}

// Only a /32 has a network of its own: RouterOS gives every other address the
// one that belongs to it, whatever is sent. ipAddressUpdate relies on it.
func TestAccIPAddressForeignNetwork(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	testSetTransportEnv(t, "API")
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeClient)
	for address, want := range map[string]string{
		"192.0.2.2/32": "203.0.113.1", "192.0.2.2/31": "192.0.2.2", "192.0.2.2/30": "192.0.2.0", "192.0.2.2/24": "192.0.2.0",
	} {
		t.Run(address, func(t *testing.T) {
			u := addUnsettableItem(t, c, "/ip/address", unsettableMenu{item: MikrotikItem{"address": address,
				"network": "203.0.113.1", "interface": "ether4", "disabled": "yes"}})
			if got := u.read()["network"]; got != want {
				t.Errorf("sent 203.0.113.1, the network is %s, want %s", got, want)
			}
		})
	}
}
