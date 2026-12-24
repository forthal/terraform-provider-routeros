package routeros

import "testing"

func TestAccRoutingBgpVpnTest_basic(t *testing.T) {
	instance := pair{
		ref{"routeros_routing_bgp_instance.test.name", "lifecycle"},
		ref{"routeros_routing_bgp_instance.test.name", "lifecycle"},
	}
	testLifecycle(t, lifecycleRoutingBgpVpn, lifecycleOwn{
		config: ownConfig{why: "a VPN belongs to an instance", hcl: `
resource "routeros_routing_bgp_instance" "test" {
  as   = "65000"
  name = "lifecycle"
}
`},
		values: map[string]ownValue{
			"instance": {instance, "an instance that exists"},
			"vrf":      {pair{"main", "main"}, "see fixed"},
		},
		fixed: why{
			"one instance is enough":                {"instance"},
			"another VRF would have to exist first": {"vrf"},
		},
		untested: why{"needs a routing filter; TestAccUnsettableFields sets them": {
			"export.filter_chain", "export.filter_select", "import.filter_chain"}},
	})
}
