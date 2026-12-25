package routeros

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testInterfaceIPv6AddressAddress = "routeros_ipv6_address.test_v6_address"

func TestAccInterfaceIPv6AddressTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ipv6/address", "routeros_ipv6_address"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceIPv6AddressConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceIPv6AddressAddress),
							resource.TestCheckResourceAttrWith(testInterfaceIPv6AddressAddress, "address",
								func(value string) error {
									if value[:7] != "fc00:3:" {
										return fmt.Errorf(`Attribute 'address' expected "fc00:3:", got "%s"`, value)
									}
									return nil
								}),
						),
					},
				},
			})

		})
	}
}

func testAccInterfaceIPv6AddressConfig() string {
	return providerConfig + `

resource "routeros_ipv6_address" "test_v6_address" {
	interface	= "bridge"
	address		= "fc00:3::/64"
	advertise   = true
	eui_64		= true
	no_dad		= true
	// address		= "::1/64"
	// from_pool 	= "pool1"
}

resource "routeros_ip_route" "d2_rmark_isp22" {
	distance      = 2
	gateway       = "10.10.10.1"
	routing_table = "main"
	target_scope  = 12
}
`
}

const testIPv6AddressFromPoolPolicy = "routeros_ipv6_address.test_from_pool_policy"

func TestAccInterfaceIPv6AddressTest_fromPoolPolicy(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ipv6/address", "routeros_ipv6_address"),
				Steps: []resource.TestStep{
					{
						Config: testAccIPv6AddressFromPoolPolicyConfig(`from_pool_policy = "strict"`),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testIPv6AddressFromPoolPolicy),
							resource.TestCheckResourceAttr(testIPv6AddressFromPoolPolicy, "from_pool_policy", "strict"),
						),
					},
					{
						Config: testAccIPv6AddressFromPoolPolicyConfig(`from_pool_policy = "without-acquire"`),
						Check: resource.TestCheckResourceAttr(testIPv6AddressFromPoolPolicy, "from_pool_policy",
							"without-acquire"),
					},
					{
						// RouterOS does not report the default.
						Config: testAccIPv6AddressFromPoolPolicyConfig(`from_pool_policy = "recommended"`),
						Check: resource.TestCheckResourceAttr(testIPv6AddressFromPoolPolicy, "from_pool_policy",
							"recommended"),
					},
				},
			})
		})
	}
}

func testAccIPv6AddressFromPoolPolicyConfig(policy string) string {
	return providerConfig + `
resource "routeros_interface_bridge" "test_from_pool_policy" {
	name = "test_from_pool_policy"
}

resource "routeros_ipv6_address" "test_from_pool_policy" {
	interface = routeros_interface_bridge.test_from_pool_policy.name
	address   = "fd00:18::1/64"
	advertise = true
	` + policy + `
}
`
}

// What clears advertise depends on the prefix length: RouterOS refuses a yes for any
// other than 64.
func TestAccIPv6AddressAdvertise(t *testing.T) {
	const address, bridge = "routeros_ipv6_address.advertise", "t075-advertise"
	config := func(ip, args string) string {
		return providerConfig + fmt.Sprintf(`
resource "routeros_interface_bridge" "advertise" {
  name = %q
}

resource "routeros_ipv6_address" "advertise" {
  interface = routeros_interface_bridge.advertise.name
  address   = %q
  %s
}
`, bridge, ip, args)
	}
	const other, own = "2001:db8:75::1/128", "2001:db8:75::1/64"
	step := func(ip, args, want string) resource.TestStep {
		return resource.TestStep{Config: config(ip, args), Check: testCheckRouterItemAttr(address, "/ipv6/address", "advertise", want)}
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ipv6/address", "routeros_ipv6_address"),
				Steps: []resource.TestStep{
					step(own, "advertise = false", "false"),
					step(own, "", "true"),
					step(other, "", "false"), // Refused without an advertise=no.
					step(own, "", "false"),   // Nobody asked for a yes.
					step(own, "advertise = true", "true"),
					step(own, "", "true"),
					step("2001:db8:75::1/127", "", "false"),
					step(own, "advertise = false", "false"),
					step(other, "", "false"),
					step(other, "advertise = false", "false"),
					step(other, "", "false"),
					step(other, "advertise = false", "false"),
					step(own, "", "true"),
					step(own, "advertise = true", "true"),
					step(other, "", "false"),
					{Config: config(other, "advertise = true"), ExpectError: regexp.MustCompile(`prefix\s+length`)},
				},
			})
		})
	}
}
