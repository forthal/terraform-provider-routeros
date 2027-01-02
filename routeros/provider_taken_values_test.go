package routeros

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

// The same value in another form than RouterOS keeps is no change, and another one is: each attribute compares by itself. On a
// router: TestAccTakenValues.
func TestTakenValuesCompared(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	type value struct{ attr, written, field, sent, kept, other string }
	rule := `action = "accept"` + "\n" + `chain = "a"`
	firewall := []value{{"dscp", `"03"`, "dscp", "03", "3", "4"}, {"ingress_priority", `"0x3"`, "ingress-priority", "0x3", "3", "!3"}, {"priority", `"!0x3"`, "priority", "!0x3", "!3", "3"}}
	graph := []value{{"allow_address", `"192.0.2.1"`, "allow-address", "192.0.2.1", "192.0.2.1/32", "192.0.2.0/24"}}
	vxlan := "name = \"a\"\nvni = 1\ninterface = \"ether1\""
	tests := map[string]struct {
		path, base string
		values     []value
	}{
		"ip_firewall_filter":      {"/ip/firewall/filter", rule, firewall},
		"ip_firewall_mangle":      {"/ip/firewall/mangle", rule, firewall[:2]},
		"ip_firewall_nat":         {"/ip/firewall/nat", rule, firewall},
		"ip_firewall_raw":         {"/ip/firewall/raw", rule, firewall},
		"ipv6_firewall_filter":    {"/ipv6/firewall/filter", rule, firewall},
		"ipv6_firewall_mangle":    {"/ipv6/firewall/mangle", rule, firewall},
		"ipv6_firewall_nat":       {"/ipv6/firewall/nat", rule, firewall},
		"tool_graphing_interface": {"/tool/graphing/interface", `interface = "ether1"`, graph},
		"tool_graphing_queue":     {"/tool/graphing/queue", `simple_queue = "all"`, graph},
		"tool_graphing_resource":  {"/tool/graphing/resource", "", graph},
		"interface_vxlan":         {"/interface/vxlan", vxlan, []value{{"group", `"FF02:0::1"`, "group", "FF02:0::1", "ff02::1", "ff02::2"}}},
		"ip_hotspot": {"/ip/hotspot", "name = \"a\"\ninterface = \"ether1\"",
			[]value{{"keepalive_timeout", `"120"`, "keepalive-timeout", "120", "2m", "3m"}}},
		"snmp_community": {"/snmp/community", `name = "a"`, []value{{"addresses", `["192.0.2.10"]`, "addresses", "192.0.2.10", "192.0.2.10/32", "192.0.2.11/32"}}},
		"interface_ethernet_switch_crs_ingress_vlan_translation": {"/interface/ethernet/switch/ingress-vlan-translation", `ports = ["ether1"]`,
			[]value{{"protocol", `"arp"`, "protocol", "arp", "arp", "ip"}}},
	}
	f := testFakeRouter(t, &lifecycleRun{})
	var config strings.Builder
	for _, name := range slices.Sorted(maps.Keys(tests)) {
		fmt.Fprintf(&config, "resource \"routeros_%s\" \"test\" {\n%s\n", name, tests[name].base)
		for _, v := range tests[name].values {
			fmt.Fprintf(&config, "%s = %s\n", v.attr, v.written)
		}
		config.WriteString("}\n")
	}
	tf := newTerraformCLI(t)
	tf.apply(config.String())

	f.mu.Lock()
	for name, tt := range tests {
		for _, v := range tt.values {
			item := f.menus[tt.path][0]
			if item[v.field] != v.sent {
				t.Errorf("%s: the router gets %s = %q, want %q", name, v.field, item[v.field], v.sent)
			}
			item[v.field] = v.kept
		}
	}
	f.mu.Unlock()
	tf.plan(config.String()).quiet().does()

	updates := []string{}
	f.mu.Lock()
	for name, tt := range tests {
		updates = append(updates, "update routeros_"+name+".test")
		for _, v := range tt.values {
			f.menus[tt.path][0][v.field] = v.other
		}
	}
	f.mu.Unlock()
	plan := tf.plan(config.String()).quiet().does(updates...)
	for name, tt := range tests {
		got := plan.changed("routeros_" + name + ".test")
		for _, v := range tt.values {
			if _, ok := got[v.attr]; !ok {
				t.Errorf("%s: no change of %s from %q", name, v.attr, v.other)
			}
		}
	}
}

// RouterOS takes the multicast group of a VXLAN interface only next to its interface.
func TestVxlanGroupNeedsInterface(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	testFakeRouter(t, &lifecycleRun{})
	tf := newTerraformCLI(t)
	for line, missing := range map[string]string{`group = "239.0.0.2"`: "interface", `interface = "ether1"`: "group"} {
		tf.planFails("resource \"routeros_interface_vxlan\" \"test\" {\nname = \"a\"\nvni = 1\n"+line+"\n}\n").
			refuses("routeros_interface_vxlan.test", "must be specified", missing)
	}
}
