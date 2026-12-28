package routeros

import "testing"

// RouterOS takes the values with ptp only for a link with one other router, and those with bcast only for the others: a change
// of the link has to clear the old ones and set the new ones in one write.
func TestAccRoutingIsisInterfaceTemplateLink(t *testing.T) {
	testOneOf(t, "routeros_routing_isis_interface_template", "/routing/isis/interface-template", "instance=lifecycle-isis", `
resource "routeros_interface_bridge" "test" {
  name = "lifecycle-isis"
}

resource "routeros_routing_isis_instance" "test" {
  name      = "lifecycle-isis"
  areas     = ["49.0001"]
  system_id = "0000.0000.0001"
}
`, `
  instance   = routeros_routing_isis_instance.test.name
  interfaces = [routeros_interface_bridge.test.name]
  levels     = ["l2"]`,
		[]string{"ptp = true\n  ptp_l2_metric = 10", "bcast_l2_metric = 5"},
		[]MikrotikItem{{"ptp.l2.metric": "10"}, {"bcast.l2.metric": "5"}})
}
