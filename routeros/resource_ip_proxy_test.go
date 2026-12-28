package routeros

import (
	"fmt"
	"strings"
	"testing"

	sdkterraform "github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func testProxyEnabled(want bool) resource.TestCheckFunc {
	return func(*terraform.State) error {
		item, err := testReadItem("/ip/proxy", nil)
		if err != nil {
			return err
		}
		if _, ok := item["enabled"]; !ok || BoolFromMikrotikJSON(item["enabled"]) != want {
			return fmt.Errorf("the proxy is enabled=%q, want %v", item["enabled"], want)
		}
		return nil
	}
}

// RouterOS makes the port 8080 of an empty list, and :: an address, so the empty list would be in every plan.
func TestIpProxyRefusesEmptyLists(t *testing.T) {
	for name, one := range map[string]string{"port": "8080", "src_address": "192.0.2.1"} {
		for value, ok := range map[string]bool{"": false, one: true} {
			list := []any{}
			if ok {
				list = append(list, value)
			}
			diags := ResourceIpProxy().Validate(sdkterraform.NewResourceConfigRaw(map[string]any{name: list}))
			if ok == diags.HasError() || !ok && !strings.Contains(diags[0].Summary+diags[0].Detail, "requires 1 item minimum") {
				t.Errorf("%s = %v: %v, want it taken: %t", name, list, diags, ok)
			}
		}
	}
}

// The proxy runs behind a rule that refuses everybody. It goes off with its line in the configuration, and with a
// destroy, which takes the rule away, too.
func TestAccIpProxyServer(t *testing.T) {
	testRequireCHR(t, "it starts a proxy, and a real router can have clients")
	config := func(settings string) string {
		return providerConfig + fmt.Sprintf(`
resource "routeros_ip_proxy_access" "rest" {
  action  = "deny"
  comment = "lifecycle-proxy"
}

resource "routeros_ip_proxy" "test" {
  %s
  depends_on = [routeros_ip_proxy_access.rest]
}
`, settings)
	}
	const name, on = "routeros_ip_proxy.test", "enabled = true\n  port = [3128, 8080]"
	for _, transport := range testNames {
		t.Run(transport, func(t *testing.T) {
			testSetTransportEnv(t, transport)
			testRestoreItem(t, "/ip/proxy", nil, "enabled", "port")
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy: resource.ComposeTestCheckFunc(
					testCheckResourceDestroy("/ip/proxy/access", "routeros_ip_proxy_access"), testProxyEnabled(false)),
				Steps: []resource.TestStep{
					{Config: config(on), Check: resource.ComposeTestCheckFunc(testProxyEnabled(true), resource.TestCheckResourceAttr(name, "port.#", "2"))},
					{Config: config(""), Check: testProxyEnabled(false)},
					{Config: config(on), Check: testProxyEnabled(true)},
				},
			})
		})
	}
}
