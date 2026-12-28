package routeros

import "testing"

// RouterOS refuses a candidate that is on with groups of IPv4 and of IPv6: a change has to clear the one with the other.
func TestAccRoutingPimsmBsrCandidateScope(t *testing.T) {
	testOneOf(t, "routeros_routing_pimsm_bsr_candidate", "/routing/pimsm/bsr/candidate", "instance=lifecycle-bsr", `
resource "routeros_interface_bridge" "test" {
  name = "lifecycle-bsr"
}

resource "routeros_routing_pimsm_instance" "test" {
  name = "lifecycle-bsr"
}
`, `
  instance = routeros_routing_pimsm_instance.test.name
  address  = "192.0.2.1%${routeros_interface_bridge.test.name}"`,
		[]string{`scope4 = "239.192.0.0/16"`, `scope6 = 5`},
		[]MikrotikItem{{"scope4": "239.192.0.0/16"}, {"scope6": "5"}})
}
