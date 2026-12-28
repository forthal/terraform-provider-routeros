package routeros

import (
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testIPFirewallNat = "routeros_firewall_nat.data"

func TestAccIPFirewallNatTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/firewall/nat", "routeros_firewall_nat"),
				Steps: []resource.TestStep{
					{
						Config: testAccIPFirewallNatConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testIPFirewallNat),
							resource.TestCheckResourceAttr(testIPFirewallNat, "chain", "srcnat"),
							resource.TestCheckResourceAttr(testIPFirewallNat, "action", "masquerade"),
							resource.TestCheckResourceAttr(testIPFirewallNat, "disabled", "true"),
						),
					},
				},
			})

		})
	}
}

// The rule names a service. RouterOS also takes the number of one, and keeps it when there is none with that number.
func TestAccIPFirewallNatSocksify(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("needs a router (TF_ACC)")
	}
	const rule = "routeros_ip_firewall_nat.test"
	config := func(service string) string {
		return providerConfig + `
resource "routeros_ip_firewall_nat" "test" {
  chain            = "dstnat"
  action           = "socksify"
  protocol         = "tcp"
  dst_port         = ["4599"]
  socksify_service = "` + service + `"
  disabled         = true
}
`
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testAccPreCheck(t)
			testSetTransportEnv(t, name)
			c, closeClient, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(closeClient)
			for port, service := range map[string]string{"4598": "nat-socksify", "4597": "nat socksify 2"} {
				res, err := CreateItem(t.Context(), MikrotikItem{"name": service, "port": port, "disabled": "yes"}, "/ip/socksify", c)
				if err != nil {
					t.Fatal(err)
				}
				id := &ItemId{Type: Id, Value: res.GetID(Id)}
				t.Cleanup(func() {
					if err := DeleteItem(id, "/ip/socksify", c); err != nil {
						t.Errorf("deleting the service %s: %v", service, err)
					}
				})
			}
			step := func(service string) resource.TestStep {
				return resource.TestStep{Config: config(service), Check: resource.ComposeTestCheckFunc(
					testResourcePrimaryInstanceId(rule),
					resource.TestCheckResourceAttr(rule, "action", "socksify"),
					resource.TestCheckResourceAttr(rule, "socksify_service", service),
				)}
			}
			resource.Test(t, resource.TestCase{
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/firewall/nat", "routeros_ip_firewall_nat"),
				Steps: []resource.TestStep{
					step("nat-socksify"),
					{ResourceName: rule, ImportState: true, ImportStateVerify: true},
					step("nat socksify 2"),
					step("2147483647"),
				},
			})
		})
	}
}

func testAccIPFirewallNatConfig() string {
	return providerConfig + `

resource "routeros_firewall_nat" "data" {
	chain = "srcnat"	
	action = "masquerade"
	disabled = true
	comment = "new-nat-rule"
}

`
}
