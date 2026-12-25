package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccUserManagerRouterTest_protocol(t *testing.T) {
	const address, path = "routeros_user_manager_router.test", "/user-manager/router"
	config := func(attrs string) string {
		return providerConfig + `
resource "routeros_user_manager_router" "test" {
  name          = "t035"
  address       = "192.0.2.35"
  shared_secret = "t035"
  ` + attrs + `
}
`
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy(path, "routeros_user_manager_router"),
				Steps: []resource.TestStep{
					{Config: config(""), Check: testCheckRouterItemAttr(address, path, "protocol", "udp")},
					{Config: config(`protocol = "radsec"`), Check: testCheckRouterItemAttr(address, path, "protocol", "radsec")},
					// Left out, it stays (ADR-0003, rule 8).
					{Config: config(""), Check: testCheckRouterItemAttr(address, path, "protocol", "radsec")},
					{Config: config(`protocol = "udp"`), Check: testCheckRouterItemAttr(address, path, "protocol", "udp")},
				},
			})
		})
	}
}

// A protocol that is left out stays, and is not sent.
func TestUserManagerRouterProtocolLeftOut(t *testing.T) {
	config := map[string]string{"name": "r", "address": "192.0.2.2"}
	client := &queueTypeTestClient{item: MikrotikItem{".id": "*1", "name": "r", "address": "192.0.2.2", "protocol": "radsec"}}
	sent, after := testApplySent(t, "routeros_user_manager_router",
		map[string]string{"id": "*1", "name": "r", "address": "192.0.2.1", "protocol": "radsec"}, config, client)
	if v, ok := sent["protocol"]; ok || sent["address"] != "192.0.2.2" {
		t.Errorf("sent %v (protocol %q)", sent, v)
	}
	if got := after["protocol"]; got.IsNull() || got.AsString() != "radsec" {
		t.Errorf("protocol is %#v after the update", got)
	}
}
