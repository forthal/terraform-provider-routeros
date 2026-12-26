package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// A rule that is on, as in the example: the common test keeps its rules off, as the first one
// that is on opens the port of the service, which can be the one of www-ssl. Here the service
// has a port of its own first. Nobody has the address of the web server (RFC 5737).
func TestAccIpReverseProxyRunning(t *testing.T) {
	const proxy = "routeros_ip_reverse_proxy.test"
	service := []string{"name=reverse-proxy"}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testRequireCHR(t, "the router listens for clients then")
			testSetTransportEnv(t, name)
			testRestoreItem(t, "/ip/service", service, "port")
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
