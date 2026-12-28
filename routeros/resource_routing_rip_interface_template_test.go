package routeros

import (
	"testing"

	sdkterraform "github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// RouterOS takes a password next to a key chain, and does not use it then: a change from one to the other leaves none behind.
func TestAccRoutingRipInterfaceTemplateOneOf(t *testing.T) {
	testOneOf(t, "routeros_routing_rip_interface_template", "/routing/rip/interface-template", "instance=lifecycle-rip", `
resource "routeros_interface_bridge" "test" {
  name = "lifecycle-rip"
}

resource "routeros_routing_rip_instance" "test" {
  name = "lifecycle-rip"
}

resource "routeros_routing_rip_keys" "test" {
  chain  = "lifecycle-rip"
  key_id = 1
  key    = "lifecycle-key-1"
}
`, `
  instance   = routeros_routing_rip_instance.test.name
  interfaces = [routeros_interface_bridge.test.name]`,
		[]string{`password = "lifecycle-1"`, `key_chain = routeros_routing_rip_keys.test.chain`},
		[]MikrotikItem{{"password": "lifecycle-1"}, {"key-chain": "lifecycle-rip"}})
}

// RouterOS can refuse the new name of a key chain for a moment (waitForReference). After a replacement of the instance the
// template has the old one, so it is replaced, too.
func TestAccRoutingRipInterfaceTemplateReferences(t *testing.T) {
	const instance, template = "routeros_routing_rip_instance.test", "routeros_routing_rip_interface_template.test"
	config := func(chain string) string {
		return providerConfig + `
resource "routeros_interface_bridge" "test" {
  name = "lifecycle-rip"
}

resource "routeros_routing_rip_instance" "test" {
  name = "lifecycle-rip"
}

resource "routeros_routing_rip_keys" "test" {
  chain  = "` + chain + `"
  key_id = 1
  key    = "lifecycle-key-1"
}

resource "routeros_routing_rip_interface_template" "test" {
  instance   = routeros_routing_rip_instance.test.name
  interfaces = [routeros_interface_bridge.test.name]
  key_chain  = routeros_routing_rip_keys.test.chain
  lifecycle {
    replace_triggered_by = [routeros_routing_rip_instance.test.id]
  }
}
`
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			has := func(chain string) resource.TestCheckFunc {
				return resource.ComposeTestCheckFunc(resource.TestCheckResourceAttr(template, "key_chain", chain),
					resource.TestCheckResourceAttr(template, "instance", "lifecycle-rip"))
			}
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/routing/rip/interface-template", "routeros_routing_rip_interface_template"),
				Steps: []resource.TestStep{
					{Config: config("lifecycle-1"), Check: has("lifecycle-1")},
					{Config: config("lifecycle-2"), Check: has("lifecycle-2")},
					{Config: config("lifecycle-2"), Taint: []string{instance}, Check: has("lifecycle-2")},
				},
			})
		})
	}
}

// RouterOS takes a template without interfaces for all of them, also the one to the internet: an empty list, which can
// come from an expression, does not mean that.
func TestTemplatesRefuseNoInterfaces(t *testing.T) {
	for _, name := range []string{"rip_interface_template", "isis_interface_template", "pimsm_interface_template", "pimsm_igmp_interface_template"} {
		r := Provider().ResourcesMap["routeros_routing_"+name]
		for _, interfaces := range [][]any{{}, {"ether2"}} {
			config := map[string]any{"instance": "a", "interfaces": interfaces}
			if r.Schema["levels"] != nil {
				config["levels"] = []any{"l2"}
			}
			if diags := r.Validate(sdkterraform.NewResourceConfigRaw(config)); diags.HasError() != (len(interfaces) == 0) {
				t.Errorf("%s with the interfaces %v: %v", name, interfaces, diags)
			}
		}
	}
}
