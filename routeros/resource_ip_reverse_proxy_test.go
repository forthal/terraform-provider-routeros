package routeros

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// A rule that is on, as in the example: the common test keeps its rules off, as the first one
// that is on opens the port of the service, which can be the one of www-ssl. Here the service
// has a port of its own first. Nobody has the address of the web server (RFC 5737).
func TestAccIpReverseProxyRunning(t *testing.T) {
	const proxy = "routeros_ip_reverse_proxy.test"
	service := []string{"name=reverse-proxy", "dynamic=false"} // The others are connections, also those to www-ssl on the same port.
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testRequireCHR(t, "the router listens for clients then")
			testSetTransportEnv(t, name)
			testRestoreItem(t, "/ip/service", service, "port", "address", "available-from")
			testSetPort(t, service, "18443")
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/reverse-proxy", "routeros_ip_reverse_proxy"),
				Steps: []resource.TestStep{
					{
						Config: providerConfig + `
resource "routeros_ip_reverse_proxy" "test" {
  sni        = "t068.example.com"
  ip_address = "2001:db8::1"
  port       = 8080
}
`,
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(proxy, "/ip/reverse-proxy", "disabled", "false"),
							testCheckRouterItemAttr(proxy, "/ip/reverse-proxy", "certificate", "none"),
						),
					},
					{
						// The same address, as somebody else can write it.
						Config: providerConfig + `
resource "routeros_ip_reverse_proxy" "test" {
  sni        = "t068.example.com"
  ip_address = "2001:0DB8:0::1"
  port       = 8080
}
`,
						PlanOnly: true,
					},
					{ // with the service, as in the example: only the address of the documentation gets in
						Config: providerConfig + `
resource "routeros_ip_service" "reverse_proxy" {
  numbers = "reverse-proxy"
  port    = 18443
  address = ["192.0.2.0/24"]
}

resource "routeros_ip_reverse_proxy" "test" {
  sni        = "t068.example.com"
  ip_address = "2001:db8::1"
  port       = 8080
  depends_on = [routeros_ip_service.reverse_proxy]
}
`,
						Check: resource.TestCheckResourceAttr("routeros_ip_service.reverse_proxy", "address.#", "1"),
					},
				},
			})
		})
	}
}

// testSetPort changes the port of a service of the router.
func testSetPort(t *testing.T, service []string, port string) {
	t.Helper()
	item, err := testReadItem("/ip/service", service)
	if err != nil {
		t.Fatal(err)
	}
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	defer closeClient()
	url := "/ip/service"
	if c.GetTransport() == TransportREST {
		url += "/set"
	}
	if err := c.SendRequest(crudPost, &URL{Path: url}, MikrotikItem{".id": item[".id"], "port": port}, nil); err != nil {
		t.Fatal(err)
	}
}

// RouterOS takes an IPv4 address in place of an IPv6 one, and keeps the IPv6 one. The answer says
// so for a request without the provider, which replaces the rule then.
func TestAccIpReverseProxyAddressFamily(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	const path, proxy = "/ip/reverse-proxy", "routeros_ip_reverse_proxy.test"
	testWithClients(t, func(t *testing.T, c Client) {
		id := &ItemId{Id, testAddItem(t, c, path, MikrotikItem{"disabled": "yes", "sni": "t068-asked.example.com",
			"ip-address": "2001:db8::1", "port": "8080"})}
		_, err := UpdateItem(id, path, MikrotikItem{"ip-address": "192.0.2.1"}, c)
		items, readErr := ReadItems(id, path, c)
		if readErr != nil || len(*items) != 1 {
			t.Fatalf("%v, %v", items, readErr)
		}
		testAnswer(t, "192.0.2.1 written over 2001:db8::1: %v; then ip-address shows %q", err, (*items)[0]["ip-address"])
	})
	for _, name := range testNames {
		t.Run(name+" with Terraform", func(t *testing.T) {
			testSetTransportEnv(t, name)
			step := func(address string, action plancheck.ResourceActionType) resource.TestStep {
				return resource.TestStep{
					Config: providerConfig + fmt.Sprintf(`
resource "routeros_ip_reverse_proxy" "test" {
  disabled   = true
  sni        = "t068.example.com"
  ip_address = %q
  port       = 8080
}
`, address),
					ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(proxy, action)}},
					Check:            testCheckRouterItemAttr(proxy, path, "ip-address", address),
				}
			}
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy(path, "routeros_ip_reverse_proxy"),
				Steps: []resource.TestStep{
					step("192.0.2.1", plancheck.ResourceActionCreate),
					step("2001:db8::1", plancheck.ResourceActionUpdate),
					step("2001:db8::2", plancheck.ResourceActionUpdate),
					step("192.0.2.2", plancheck.ResourceActionReplace),
				},
			})
		})
	}
}

func TestReverseProxyAddressDiff(t *testing.T) {
	staticTestSetVersion(t)
	for _, tt := range []struct {
		from, to string
		replaced bool
	}{
		{"192.0.2.1", "192.0.2.2", false},
		{"192.0.2.1", "2001:db8::1", false},
		{"2001:db8::1", "2001:db8::2", false},
		{"2001:db8::1", "192.0.2.1", true},
		{"::ffff:192.0.2.1", "192.0.2.1", true}, // RouterOS keeps it apart from the IPv4 address.
	} {
		diff, err := staticTestDiff(ResourceIpReverseProxy(), &terraform.InstanceState{ID: "*1",
			Attributes: map[string]string{"ip_address": tt.from, "port": "8080", "sni": "a.example.com"}},
			map[string]cty.Value{"ip_address": cty.StringVal(tt.to), "port": cty.NumberIntVal(8080), "sni": cty.StringVal("a.example.com")})
		if err != nil || diff == nil {
			t.Fatalf("%s to %s: %v, %v", tt.from, tt.to, diff, err)
		}
		if diff.RequiresNew() != tt.replaced {
			t.Errorf("%s to %s: replaced is %v", tt.from, tt.to, diff.RequiresNew())
		}
	}
}

// An address that the plan does not know yet, in place of an IPv6 one, can be an IPv4 one: the rule is replaced, as the
// apply cannot do what the plan did not say. In place of an IPv4 address it changes the rule.
func TestReverseProxyAddressUnknown(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	testFakeRouter(t, &lifecycleRun{lifecycle: lifecycleIpReverseProxy})
	tf := newTerraformCLI(t)
	config := func(address string) string {
		return fmt.Sprintf(`
resource "terraform_data" "server" {
  input = %q
}

resource "routeros_ip_reverse_proxy" "test" {
  sni        = "t068.example.com"
  ip_address = terraform_data.server.output
  port       = 8080
}
`, address)
	}
	const server, test = "terraform_data.server", "routeros_ip_reverse_proxy.test"
	tf.apply(config("2001:db8::1")).does("create "+server, "create "+test)
	tf.apply(config("192.0.2.1")).does("update "+server, "delete "+test, "create "+test)
	tf.apply(config("192.0.2.2")).does("update "+server, "update "+test)
	tf.apply(config("2001:db8::2")).does("update "+server, "update "+test)
}
