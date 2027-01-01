package routeros

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// listAttribute is an attribute of a resource under test in listAttributes.
type listAttribute struct {
	name, arg string   // of the provider and of RouterOS
	values    []string // two or more, as RouterOS writes them
	cleared   string   // what RouterOS reads back after []
	required  bool     // cannot be left out or cleared
	noClear   bool     // refuses []
	gone      bool     // RouterOS does not report it at all after it is cleared
	unset     bool     // leaving it out clears it, though it has a DiffSuppressFunc
	min       string   // first RouterOS release that has it
}

// listAttributes are the resources with attributes that were strings of
// comma-separated values, on what every test router has. The attributes of
// blocks, and those that need more (a certificate, a container, a radio), are
// in the tests of their resources.
var listAttributes = []struct {
	resource, path string
	base           string   // HCL lines besides the attributes
	other          string   // HCL line for the step that leaves the attributes out (in settings, base has another value); without it the comment
	extra          string   // HCL of other resources it needs
	settings       bool     // the menu holds one item, which stays
	restore        []string // the arguments of RouterOS that base sets, of a settings menu
	find           []string // picks the item of a settings menu that has several, as in testRestoreItem
	hardware       string   // what the router must have (testRequireHardware)
	x86CHR         bool     // an x86_64 CHR of testenv has it, too
	attrs          []listAttribute
}{
	{resource: "routeros_interface_list", path: "/interface/list", base: `name = "t046"`, attrs: []listAttribute{
		{name: "include", arg: "include", values: []string{"static", "dynamic"}},
		{name: "exclude", arg: "exclude", values: []string{"static", "dynamic"}},
	}},
	{resource: "routeros_interface_sstp_client", path: "/interface/sstp-client",
		base: "name = \"t046\"\nuser = \"t046\"\npassword = \"t046\"\nconnect_to = \"192.0.2.1\"\ndisabled = true",
		attrs: []listAttribute{
			{name: "ciphers", arg: "ciphers", values: []string{"aes256-sha", "aes256-gcm-sha384"}, noClear: true},
		}},
	{resource: "routeros_interface_sstp_server", path: "/interface/sstp-server/server", settings: true,
		base: "max_mru = 1500", other: "max_mru = 1450", restore: []string{"max-mru"}, attrs: []listAttribute{
			{name: "ciphers", arg: "ciphers", values: []string{"aes256-sha", "aes256-gcm-sha384"}, noClear: true},
		}},
	{resource: "routeros_interface_bonding", path: "/interface/bonding",
		base: "name = \"t046\"\nslaves = [\"ether3\", \"ether4\"]", attrs: []listAttribute{
			{name: "arp_ip_targets", arg: "arp-ip-targets", values: []string{"192.0.2.2", "192.0.2.1"}},
		}},
	{resource: "routeros_interface_ethernet", path: "/interface/ethernet", settings: true, hardware: "switch",
		x86CHR: true, // its ether3 is an E1000 (qemuArgs of tools/testenv)
		base:   "name = \"ether3\"\nfactory_name = \"ether3\"", find: []string{"default-name=ether3"},
		restore: []string{"!comment"}, attrs: []listAttribute{
			{name: "advertise", arg: "advertise", values: []string{"1G-baseT-full", "100M-baseT-full"}, noClear: true},
		}},
	{resource: "routeros_interface_dot1x_client", path: "/interface/dot1x/client",
		base: "interface = \"ether4\"\nidentity = \"t046\"\ndisabled = true", attrs: []listAttribute{
			{name: "eap_methods", arg: "eap-methods", values: []string{"eap-peap", "eap-mschapv2"}, required: true},
		}},
	{resource: "routeros_wifi_security", path: "/interface/wifi/security", base: `name = "t046"`, attrs: []listAttribute{
		{name: "eap_methods", arg: "eap-methods", values: []string{"tls", "peap"}},
	}},
	{resource: "routeros_ip_dhcp_client", path: "/ip/dhcp-client", base: "interface = \"bridge\"\ndisabled = true", attrs: []listAttribute{
		{name: "dhcp_options", arg: "dhcp-options", values: []string{"hostname", "clientid"}},
	}},
	{resource: "routeros_ip_dhcp_server", path: "/ip/dhcp-server", base: "name = \"t046\"\ninterface = \"bridge\"\ndisabled = true",
		attrs: []listAttribute{
			{name: "dynamic_lease_identifiers", arg: "dynamic-lease-identifiers", values: []string{"client-mac", "client-id"}, noClear: true},
		}},
	{resource: "routeros_ip_dhcp_relay", path: "/ip/dhcp-relay", base: "name = \"t046\"\ninterface = \"ether1\"\ndisabled = true", other: `local_address = "192.0.2.3"`,
		attrs: []listAttribute{
			{name: "dhcp_server", arg: "dhcp-server", values: []string{"192.0.2.2", "192.0.2.1"}, required: true},
		}},
	{resource: "routeros_ip_dhcp_server_lease", path: "/ip/dhcp-server/lease",
		base: "address = \"192.0.2.33\"\nmac_address = \"02:00:00:00:04:06\"\ndepends_on = [routeros_ip_dhcp_server_option.a, routeros_ip_dhcp_server_option.b]",
		extra: `resource "routeros_ip_dhcp_server_option" "a" {
	name  = "t046a"
	code  = 77
	value = "'x'"
}
resource "routeros_ip_dhcp_server_option" "b" {
	name  = "t046b"
	code  = 78
	value = "'x'"
}
`, attrs: []listAttribute{
			{name: "dhcp_option", arg: "dhcp-option", values: []string{"t046b", "t046a"}},
			{name: "address_lists", arg: "address-lists", values: []string{"t046b", "t046a"}},
			{name: "routes", arg: "routes", values: []string{"198.51.100.0/24 192.0.2.1 1", "203.0.113.0/24 192.0.2.1 1"}},
		}},
	{resource: "routeros_ip_dhcp_server_network", path: "/ip/dhcp-server/network", base: `address = "192.0.2.0/24"`,
		attrs: []listAttribute{
			{name: "gateway", arg: "gateway", values: []string{"192.0.2.2", "192.0.2.1"}},
		}},
	{resource: "routeros_ip_hotspot_user_profile", path: "/ip/hotspot/user/profile", base: "name = \"t046\"\nadd_mac_cookie = true",
		other: "transparent_proxy = true", attrs: []listAttribute{
			{name: "address_list", arg: "address-list", values: []string{"t046b", "t046a"}},
		}},
	{resource: "routeros_ip_ipsec_mode_config", path: "/ip/ipsec/mode-config",
		base: "name = \"t046\"\nsystem_dns = false", other: `name = "t046-other"`, attrs: []listAttribute{
			{name: "static_dns", arg: "static-dns", values: []string{"192.0.2.2", "192.0.2.1"}, unset: true},
		}},
	{resource: "routeros_ip_dns_forwarders", path: "/ip/dns/forwarders", base: "name = \"t046\"\ndisabled = true",
		attrs: []listAttribute{
			{name: "dns_servers", arg: "dns-servers", values: []string{"192.0.2.2", "192.0.2.1"}, required: true}, // one of the two is needed
			{name: "doh_servers", arg: "doh-servers", values: []string{"https://b.example/dns-query", "https://a.example/dns-query"}},
		}},
	{resource: "routeros_ipv6_neighbor_discovery", path: "/ipv6/nd", base: "interface = \"ether4\"\ndisabled = true",
		attrs: []listAttribute{
			{name: "dns", arg: "dns", values: []string{"2001:db8::2", "2001:db8::1"}, unset: true},
		}},
	{resource: "routeros_ipv6_pool", path: "/ipv6/pool", base: "name = \"t046\"\nprefix = \"2001:db8::/56\"\nprefix_length = 64",
		attrs: []listAttribute{
			{name: "address_lists", arg: "address-lists", values: []string{"t046b", "t046a"}, min: "7.26"},
		}},
	{resource: "routeros_ppp_profile", path: "/ppp/profile", base: `name = "t046"`, attrs: []listAttribute{
		{name: "address_list", arg: "address-list", values: []string{"t046b", "t046a"}},
		{name: "wins_server", arg: "wins-server", values: []string{"192.0.2.2", "192.0.2.1"}},
	}},
	{resource: "routeros_routing_bgp_template", path: "/routing/bgp/template", base: "name = \"t046\"\nas = \"65046\"",
		attrs: []listAttribute{
			{name: "address_families", arg: "afi", values: []string{"ipv6", "evpn", "ip"}},
		}},
	{resource: "routeros_routing_id", path: "/routing/id", base: "name = \"t046\"\nrouter_id = \"192.0.2.46\"",
		attrs: []listAttribute{
			{name: "select_dynamic_id", arg: "select-dynamic-id", values: []string{"only-vrf", "any"}},
		}},
	{resource: "routeros_snmp", path: "/snmp", settings: true, base: `contact = "t046"`, other: `contact = "t046-other"`, restore: []string{"contact"}, attrs: []listAttribute{
		{name: "trap_generators", arg: "trap-generators", values: []string{"start-trap", "interfaces"}},
		{name: "trap_interfaces", arg: "trap-interfaces", values: []string{"ether2", "ether1"}},
	}},
	{resource: "routeros_snmp_community", path: "/snmp/community", base: "name = \"t046\"\ndisabled = true", attrs: []listAttribute{
		{name: "denied_oids", arg: "denied-oids", values: []string{"1.3.6.1.2.1.2", "1.3.6.1.2.1.1"}, min: "7.25"},
	}},
	{resource: "routeros_system_ntp_server", path: "/system/ntp/server", settings: true,
		base: "local_clock_stratum = 5", other: "local_clock_stratum = 6", restore: []string{"local-clock-stratum"}, attrs: []listAttribute{
			{name: "broadcast_addresses", arg: "broadcast-addresses", values: []string{"192.0.2.255", "198.51.100.255"}},
		}},
	{resource: "routeros_system_user", path: "/user",
		base: "name = \"t046\"\ngroup = \"read\"\npassword = \"t046-Test-Only\"\ndisabled = true", attrs: []listAttribute{
			{name: "address", arg: "address", values: []string{"192.0.2.0/24", "2001:db8::/32", "192.0.2.1/32"}, unset: true},
		}},
	{resource: "routeros_system_scheduler", path: "/system/scheduler", base: "name = \"t046\"\non_event = \"\"\ndisabled = true",
		attrs: []listAttribute{
			{name: "policy", arg: "policy", values: []string{"write", "read"}, noClear: true},
		}},
	{resource: "routeros_tool_netwatch", path: "/tool/netwatch",
		base: "name = \"t046\"\ntype = \"http-get\"\nhost = \"127.0.0.1\"\ndisabled = true", attrs: []listAttribute{
			{name: "http_codes", arg: "http-codes", values: []string{"404", "200-299"}, unset: true},
		}},
	{resource: "routeros_tool_sniffer", path: "/tool/sniffer", settings: true, other: "streaming_enabled = false",
		base: "streaming_enabled = true\nfilter_interface = [\"ether3\"]", restore: []string{"streaming-enabled", "filter-interface"}, attrs: []listAttribute{
			{name: "filter_size", arg: "filter-size", values: []string{"1500", "64-128"}},
			{name: "filter_cpu", arg: "filter-cpu", values: []string{"1", "0"}},
		}},
	{resource: "routeros_ip_ssh_server", path: "/ip/ssh", settings: true,
		base: "strong_crypto = true\nforwarding_enabled = \"no\"", other: `forwarding_enabled = "local"`,
		restore: []string{"strong-crypto", "forwarding-enabled"}, attrs: []listAttribute{
			{name: "ciphers", arg: "ciphers", values: []string{"aes-gcm", "aes-ctr"}, noClear: true},
			{name: "known_hosts_trusted_subnets", arg: "known-hosts-trusted-subnets",
				values: []string{"192.0.2.0/24", "2001:db8::/32"}, min: "7.25"},
		}},
	{resource: "routeros_ip_traffic_flow", path: "/ip/traffic-flow", settings: true,
		base: `inactive_flow_timeout = "15s"`, other: `inactive_flow_timeout = "20s"`, restore: []string{"inactive-flow-timeout"}, attrs: []listAttribute{
			{name: "interfaces", arg: "interfaces", values: []string{"ether2", "ether1"}, noClear: true},
		}},
	{resource: "routeros_ip_firewall_filter", path: "/ip/firewall/filter",
		base: "chain = \"forward\"\naction = \"accept\"\nprotocol = \"tcp\"\ncomment = \"t046\"\ndisabled = true", attrs: []listAttribute{
			{name: "dst_address_type", arg: "dst-address-type", values: []string{"local", "unicast"}, gone: true},
			{name: "dst_port", arg: "dst-port", values: []string{"443", "1000-2000"}, gone: true},
			{name: "src_address_type", arg: "src-address-type", values: []string{"local", "unicast"}, gone: true},
			{name: "src_port", arg: "src-port", values: []string{"443", "80"}, gone: true},
			{name: "connection_state", arg: "connection-state", values: []string{"related", "established"}, gone: true},
			{name: "connection_nat_state", arg: "connection-nat-state", values: []string{"srcnat", "dstnat"}, gone: true},
			{name: "hotspot", arg: "hotspot", values: []string{"from-client", "!auth"}, gone: true},
			{name: "time", arg: "time", values: []string{"8h-16h", "mon", "tue"}, unset: true, gone: true},
		}},
	{resource: "routeros_ip_firewall_filter", path: "/ip/firewall/filter",
		base: "chain = \"forward\"\naction = \"accept\"\nprotocol = \"tcp\"\ncomment = \"t046\"\ndisabled = true", attrs: []listAttribute{
			{name: "port", arg: "port", values: []string{"443", "80"}, gone: true},
		}},
	{resource: "routeros_ip_firewall_mangle", path: "/ip/firewall/mangle",
		base: "chain = \"prerouting\"\naction = \"passthrough\"\nprotocol = \"tcp\"\ncomment = \"t046\"\ndisabled = true", attrs: []listAttribute{
			{name: "dst_address_type", arg: "dst-address-type", values: []string{"local", "unicast"}, gone: true},
			{name: "dst_port", arg: "dst-port", values: []string{"443", "1000-2000"}, gone: true},
			{name: "src_address_type", arg: "src-address-type", values: []string{"local", "unicast"}, gone: true},
			{name: "src_port", arg: "src-port", values: []string{"443", "80"}, gone: true},
			{name: "connection_state", arg: "connection-state", values: []string{"related", "established"}, gone: true},
			{name: "connection_nat_state", arg: "connection-nat-state", values: []string{"srcnat", "dstnat"}, gone: true},
			{name: "hotspot", arg: "hotspot", values: []string{"from-client", "!auth"}, gone: true},
			{name: "time", arg: "time", values: []string{"8h-16h", "mon", "tue"}, unset: true, gone: true},
		}},
	{resource: "routeros_ip_firewall_nat", path: "/ip/firewall/nat",
		base: "chain = \"dstnat\"\naction = \"accept\"\nprotocol = \"tcp\"\ncomment = \"t046\"\ndisabled = true", attrs: []listAttribute{
			{name: "dst_address_type", arg: "dst-address-type", values: []string{"local", "unicast"}, gone: true},
			{name: "dst_port", arg: "dst-port", values: []string{"443", "1000-2000"}, gone: true},
			{name: "src_address_type", arg: "src-address-type", values: []string{"local", "unicast"}, gone: true},
			{name: "src_port", arg: "src-port", values: []string{"443", "80"}, gone: true},
			{name: "hotspot", arg: "hotspot", values: []string{"from-client", "!auth"}, gone: true},
			{name: "time", arg: "time", values: []string{"8h-16h", "mon", "tue"}, unset: true, gone: true},
		}},
	{resource: "routeros_ip_firewall_raw", path: "/ip/firewall/raw",
		base: "chain = \"prerouting\"\naction = \"accept\"\nprotocol = \"tcp\"\ncomment = \"t046\"\ndisabled = true", attrs: []listAttribute{
			{name: "dst_address_type", arg: "dst-address-type", values: []string{"local", "unicast"}, gone: true},
			{name: "dst_port", arg: "dst-port", values: []string{"443", "1000-2000"}, gone: true},
			{name: "src_address_type", arg: "src-address-type", values: []string{"local", "unicast"}, gone: true},
			{name: "src_port", arg: "src-port", values: []string{"443", "80"}, gone: true},
			{name: "hotspot", arg: "hotspot", values: []string{"from-client", "!auth"}, gone: true},
			{name: "time", arg: "time", values: []string{"8h-16h", "mon", "tue"}, unset: true, gone: true},
		}},
	{resource: "routeros_ipv6_firewall_filter", path: "/ipv6/firewall/filter",
		base: "chain = \"forward\"\naction = \"accept\"\nprotocol = \"tcp\"\ncomment = \"t046\"\ndisabled = true", attrs: []listAttribute{
			{name: "dst_address_type", arg: "dst-address-type", values: []string{"local", "unicast"}, gone: true},
			{name: "dst_port", arg: "dst-port", values: []string{"443", "1000-2000"}, gone: true},
			{name: "src_address_type", arg: "src-address-type", values: []string{"local", "unicast"}, gone: true},
			{name: "src_port", arg: "src-port", values: []string{"443", "80"}, gone: true},
			{name: "connection_state", arg: "connection-state", values: []string{"related", "established"}, gone: true},
			{name: "time", arg: "time", values: []string{"8h-16h", "mon", "tue"}, unset: true, gone: true},
		}},
	{resource: "routeros_ipv6_firewall_mangle", path: "/ipv6/firewall/mangle",
		base: "chain = \"prerouting\"\naction = \"passthrough\"\nprotocol = \"tcp\"\ncomment = \"t046\"\ndisabled = true", attrs: []listAttribute{
			{name: "dst_address_type", arg: "dst-address-type", values: []string{"local", "unicast"}, gone: true},
			{name: "dst_port", arg: "dst-port", values: []string{"443", "1000-2000"}, gone: true},
			{name: "src_address_type", arg: "src-address-type", values: []string{"local", "unicast"}, gone: true},
			{name: "src_port", arg: "src-port", values: []string{"443", "80"}, gone: true},
			{name: "connection_state", arg: "connection-state", values: []string{"related", "established"}, gone: true},
			{name: "connection_nat_state", arg: "connection-nat-state", values: []string{"srcnat", "dstnat"}, gone: true},
			{name: "time", arg: "time", values: []string{"8h-16h", "mon", "tue"}, unset: true, gone: true},
		}},
	{resource: "routeros_ipv6_firewall_nat", path: "/ipv6/firewall/nat",
		base: "chain = \"dstnat\"\naction = \"accept\"\nprotocol = \"tcp\"\ncomment = \"t046\"\ndisabled = true", attrs: []listAttribute{
			{name: "dst_address_type", arg: "dst-address-type", values: []string{"local", "unicast"}, gone: true},
			{name: "dst_port", arg: "dst-port", values: []string{"443", "1000-2000"}, gone: true},
			{name: "src_address_type", arg: "src-address-type", values: []string{"local", "unicast"}, gone: true},
			{name: "src_port", arg: "src-port", values: []string{"443", "80"}, gone: true},
			{name: "time", arg: "time", values: []string{"8h-16h", "mon", "tue"}, unset: true, gone: true},
		}},
	{resource: "routeros_ip_hotspot_walled_garden", path: "/ip/hotspot/walled-garden", base: "dst_host = \"t046.example\"\ndisabled = true", attrs: []listAttribute{
		{name: "dst_port", arg: "dst-port", values: []string{"443", "80"}, gone: true},
	}},
	{resource: "routeros_queue_simple", path: "/queue/simple", base: "name = \"t046\"\ntarget = [\"192.0.2.0/24\"]\ndisabled = true", attrs: []listAttribute{
		{name: "time", arg: "time", values: []string{"8h-16h", "mon", "tue"}, gone: true},
	}},
}

// clearedWhenLeftOut tells whether the test wants the router to have no value after the line is gone.
func (a listAttribute) clearedWhenLeftOut(s map[string]*schema.Schema) bool {
	return a.unset || s[a.name].DiffSuppressFunc == nil && !s[a.name].Computed && !a.required
}

// What the test wants on a router is what the provider does, without a router: the table of what a removed line sets back
// grows, and a run on a router takes long.
func TestListAttributesLeftOut(t *testing.T) {
	resources := NewProviderServer().(*leftOutServer).resources
	for _, r := range listAttributes {
		for _, a := range r.attrs {
			if r := resources[r.resource]; !a.required && a.clearedWhenLeftOut(r.schema) != r.takenAway(a.name) {
				t.Errorf("%s of %s: a removed line clears it: %t, and the test on a router wants %t (unset)", a.name, r.path(), r.takenAway(a.name), !r.takenAway(a.name))
			}
		}
	}
}

// Every attribute, over the API and REST: the values, the other way round,
// left out, cleared, and created empty, read back from the router after each. The test
// framework plans again after every step and fails when that is not empty.
//
// One router needs up to nine minutes for all of them, longer than its share of
// the suite, so they are three tests that CI can give to different routers
// (tools/testenv/split.go). A new row goes into one of them by its place.
func TestAccListAttributes_1(t *testing.T) { testAccListAttributes(t, 1) }
func TestAccListAttributes_2(t *testing.T) { testAccListAttributes(t, 2) }
func TestAccListAttributes_3(t *testing.T) { testAccListAttributes(t, 3) }

// testAccListAttributes runs every third row, from row part.
func testAccListAttributes(t *testing.T, part int) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("acceptance tests run only with %s set", resource.EnvTfAcc)
	}
	for i, r := range listAttributes {
		if i%3 != part-1 {
			continue
		}
		t.Run(strings.TrimPrefix(r.resource, "routeros_"), func(t *testing.T) {
			testAccPreCheck(t)
			onCHR := r.x86CHR && os.Getenv("ROS_ARCH") == "x86_64" && os.Getenv("ROS_HARDWARE") == ""
			if r.hardware != "" && !onCHR {
				testRequireHardware(t, r.hardware)
			}
			if r.settings {
				args := slices.Clone(r.restore)
				for _, a := range r.attrs {
					args = append(args, a.arg)
				}
				testRestoreItem(t, r.path, r.find, args...)
			}
			for _, name := range testNames {
				t.Run(name, func(t *testing.T) {
					testListAttributes(t, name, r.resource, r.path, r.base, r.other, r.extra, r.settings, r.attrs)
				})
			}
		})
	}
}

func testListAttributes(t *testing.T, transport, resourceType, path, base, other, extra string, settings bool, all []listAttribute) {
	testAccPreCheck(t)
	testSetTransportEnv(t, transport)
	var attrs []listAttribute
	for _, a := range all {
		if a.min == "" || testCheckMinVersion(t, a.min) {
			attrs = append(attrs, a)
		}
	}
	if len(attrs) == 0 {
		t.Skip("this RouterOS has none of the attributes")
	}
	address := resourceType + ".test"
	resourceSchema := Provider().ResourcesMap[resourceType].Schema
	if other == "" {
		if resourceSchema[KeyComment] == nil {
			t.Fatalf("%s has no comment: give the row an other line", resourceType)
		}
		other = `comment = "t046 left out"`
	}
	// base with the line other, in place of the one of the same attribute.
	otherAttr, _, _ := strings.Cut(other, " ")
	otherBase := strings.Join(append(slices.DeleteFunc(strings.Split(base, "\n"), func(l string) bool {
		return strings.HasPrefix(l, otherAttr+" ")
	}), other), "\n")
	configWith := func(base string, value func(listAttribute) (values []string, ok bool)) string {
		var b strings.Builder
		fmt.Fprintf(&b, "%s\nresource %q \"test\" {\n%s\n", providerConfig, resourceType, base)
		for _, a := range attrs {
			if values, ok := value(a); ok {
				quoted := make([]string, len(values))
				for i, v := range values {
					quoted[i] = strconv.Quote(v)
				}
				fmt.Fprintf(&b, "%s = [%s]\n", a.name, strings.Join(quoted, ", "))
			}
		}
		return b.String() + "}\n" + extra
	}
	config := func(value func(listAttribute) (values []string, ok bool)) string {
		return configWith(base, value)
	}
	check := func(want func(listAttribute) []string) resource.TestCheckFunc {
		var checks []resource.TestCheckFunc
		for _, a := range attrs {
			ordered := resourceSchema[a.name].Type == schema.TypeList
			checks = append(checks, testCheckRouterItemList(address, path, a.arg, want(a), ordered))
			if a.gone && len(want(a)) == 0 {
				checks = append(checks, testCheckRouterNoFields(address, path, a.arg))
			}
		}
		return resource.ComposeAggregateTestCheckFunc(checks...)
	}
	values := func(a listAttribute) []string { return a.values }
	reversed := func(a listAttribute) []string {
		v := slices.Clone(a.values)
		slices.Reverse(v)
		return v
	}
	cleared := func(a listAttribute) []string {
		switch {
		case a.required || a.noClear:
			return reversed(a)
		case a.cleared == "":
			return nil
		}
		return strings.Split(a.cleared, ",")
	}
	emptyConfig := config(func(a listAttribute) ([]string, bool) {
		if a.required || a.noClear {
			return reversed(a), true
		}
		return nil, true
	})
	test := resource.TestCase{
		ProtoV5ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(func(a listAttribute) ([]string, bool) { return values(a), true }),
				Check:  check(values),
			},
			{
				Config: config(func(a listAttribute) ([]string, bool) { return reversed(a), true }),
				Check:  check(reversed),
			},
			{
				// Left out: the router keeps the values (ADR-0003, rule 8), or the plan shows the removal and
				// the apply clears them, for an attribute that has done so since it was a string. Another
				// attribute changes, so an update is sent, and it must not write the ones left out.
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate),
				}},
				Config: configWith(otherBase, func(a listAttribute) ([]string, bool) { return reversed(a), a.required }),
				Check: check(func(a listAttribute) []string {
					if a.clearedWhenLeftOut(resourceSchema) {
						return cleared(a)
					}
					return reversed(a)
				}),
			},
			{
				Config: emptyConfig,
				Check:  check(cleared),
			},
		},
	}
	if !settings {
		// Created again, now with the empty lists: "" in an add can mean something else than in a set.
		test.Steps = append(test.Steps, resource.TestStep{
			Taint: []string{address},
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(address, plancheck.ResourceActionReplace),
			}},
			Config: emptyConfig,
			Check:  check(cleared),
		})
		test.CheckDestroy = testCheckResourceDestroy(path, resourceType)
	}
	resource.Test(t, test)
}
