package routeros

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Values that RouterOS takes, and that the provider refused, did not send or planned again up to 2.24.0. The plan after each
// step is empty.
func TestAccTakenValues(t *testing.T) {
	type step struct {
		args  string
		field string // of the router
		want  string
	}
	negated := []step{
		{"dscp = \"!3\"\n ingress_priority = \"!3\"\n priority = \"!3\"", "priority", "!3"},
		{"dscp = \"!0\"\n ingress_priority = \"0\"\n priority = \"!0\"", "dscp", "!0"},
	}
	rule := "chain = \"forward\"\n action = \"accept\"\n disabled = true"
	graph := []step{
		{`allow_address = "2001:DB8:1::/64"`, "allow-address", "2001:db8:1::/64"},
		{`allow_address = "192.0.2.1"`, "allow-address", "192.0.2.1/32"},
		{`allow_address = "192.0.2.0/24"`, "allow-address", "192.0.2.0/24"},
	}
	for _, tt := range []struct {
		resource, path, base string
		steps                []step
	}{
		{"ip_firewall_filter", "/ip/firewall/filter", rule, negated},
		{"ip_firewall_mangle", "/ip/firewall/mangle", rule, []step{
			{"dscp = \"!3\"\n ingress_priority = \"!3\"", "ingress-priority", "!3"},
			{"dscp = \"!0\"\n ingress_priority = \"0\"", "dscp", "!0"},
		}},
		{"ip_firewall_nat", "/ip/firewall/nat", strings.Replace(rule, "forward", "dstnat", 1), negated},
		{"ip_firewall_raw", "/ip/firewall/raw", strings.Replace(rule, "forward", "prerouting", 1), negated},
		{"ipv6_firewall_filter", "/ipv6/firewall/filter", rule, negated},
		{"ipv6_firewall_mangle", "/ipv6/firewall/mangle", rule, negated},
		{"ipv6_firewall_nat", "/ipv6/firewall/nat", strings.Replace(rule, "forward", "dstnat", 1), negated},
		{"tool_graphing_interface", "/tool/graphing/interface", `interface = "ether3"`, graph},
		{"tool_graphing_resource", "/tool/graphing/resource", "", graph},
		{"tool_graphing_queue", "/tool/graphing/queue", "", graph},
		{"routing_bfd_configuration", "/routing/bfd/configuration", "disabled = true", []step{
			{`addresses = ["192.0.2.1"]`, "addresses", "192.0.2.1/32"},
			{`addresses = ["2001:DB8::77/64"]`, "addresses", "2001:db8::/64"},
			{`addresses = ["198.51.100.0/24"]`, "addresses", "198.51.100.0/24"},
		}},
		{"snmp_community", "/snmp/community", "name = \"taken\"\n disabled = true", []step{
			{`addresses = ["192.0.2.10"]`, "addresses", "192.0.2.10/32"},
			{`addresses = ["2001:DB8::10"]`, "addresses", "2001:db8::10/128"},
			{`addresses = ["192.0.2.0/24"]`, "addresses", "192.0.2.0/24"},
		}},
		{"ip_hotspot", "/ip/hotspot", "name = \"taken\"\n interface = \"ether3\"\n disabled = true", []step{
			{`keepalive_timeout = "2m"`, "keepalive-timeout", "2m"},
			{`keepalive_timeout = "90"`, "keepalive-timeout", "1m30s"},
			{`keepalive_timeout = "none"`, "keepalive-timeout", "none"},
			{`keepalive_timeout = "2m"`, "keepalive-timeout", "2m"},
			{"", "keepalive-timeout", "2m"}, // The line that is removed changes nothing.
		}},
		{"ip_hotspot_walled_garden", "/ip/hotspot/walled-garden", "dst_host = \"taken.example\"\n disabled = true", []step{
			{`dst_port = []`, "dst-port", ""},
			{`dst_port = ["443"]`, "dst-port", "443"},
			{`dst_port = []`, "dst-port", ""},
		}},
		{"wifi_cap", "/interface/wifi/cap", "enabled = false", []step{
			{`caps_man_addresses = ["router.example", "192.0.2.1"]`, "caps-man-addresses", "router.example,192.0.2.1"},
			{`caps_man_addresses = []`, "caps-man-addresses", ""},
		}},
	} {
		for _, name := range testNames {
			t.Run(tt.resource+"/"+name, func(t *testing.T) {
				if tt.resource == "wifi_cap" {
					testRestoreItem(t, tt.path, nil, "enabled", "!caps-man-addresses")
				}
				address := "routeros_" + tt.resource + ".test"
				var steps []resource.TestStep
				for _, s := range tt.steps {
					steps = append(steps, resource.TestStep{
						Config: providerConfig + "\nresource \"routeros_" + tt.resource + "\" \"test\" {\n " + tt.base + "\n " + s.args + "\n}\n",
						Check:  testCheckRouterItemAttr(address, tt.path, s.field, s.want),
					})
				}
				resource.Test(t, resource.TestCase{
					PreCheck:                 func() { testAccPreCheck(t); testSetTransportEnv(t, name) },
					ProtoV5ProviderFactories: testAccProviderFactories,
					Steps:                    steps,
				})
			})
		}
	}
}
