package routeros

import "testing"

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
