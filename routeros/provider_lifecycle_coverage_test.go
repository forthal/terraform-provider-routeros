package routeros

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// oldResourceNames are names from before a rename, of the same resource: the
// test of the new name is the one of both.
var oldResourceNames = map[string]string{
	"routeros_bridge":                    "routeros_interface_bridge",
	"routeros_bridge_port":               "routeros_interface_bridge_port",
	"routeros_bridge_vlan":               "routeros_interface_bridge_vlan",
	"routeros_certificate_scep_server":   "routeros_system_certificate_scep_server",
	"routeros_dhcp_client":               "routeros_ip_dhcp_client",
	"routeros_dhcp_client_option":        "routeros_ip_dhcp_client_option",
	"routeros_dhcp_server":               "routeros_ip_dhcp_server",
	"routeros_dhcp_server_lease":         "routeros_ip_dhcp_server_lease",
	"routeros_dhcp_server_network":       "routeros_ip_dhcp_server_network",
	"routeros_dns":                       "routeros_ip_dns",
	"routeros_dns_record":                "routeros_ip_dns_record",
	"routeros_firewall_addr_list":        "routeros_ip_firewall_addr_list",
	"routeros_firewall_filter":           "routeros_ip_firewall_filter",
	"routeros_firewall_mangle":           "routeros_ip_firewall_mangle",
	"routeros_firewall_nat":              "routeros_ip_firewall_nat",
	"routeros_gre":                       "routeros_interface_gre",
	"routeros_identity":                  "routeros_system_identity",
	"routeros_ip_dhcp_server_option_set": "routeros_ip_dhcp_server_option_sets",
	"routeros_ipip":                      "routeros_interface_ipip",
	"routeros_scheduler":                 "routeros_system_scheduler",
	"routeros_vlan":                      "routeros_interface_vlan",
	"routeros_vrrp":                      "routeros_interface_vrrp",
	"routeros_wireguard":                 "routeros_interface_wireguard",
	"routeros_wireguard_peer":            "routeros_interface_wireguard_peer",
}

const (
	// olderTest is for the resources that had a test before testLifecycle. The
	// list only gets shorter: a new resource does not belong here.
	olderTest = "has an older test: move it to testLifecycle when you change the resource"
	// olderTests is how many they are. It only gets smaller.
	olderTests = 215
	// noHardware is for the menus that no test router has.
	noHardware = "no CHR and no test router has the hardware"
)

// withoutLifecycle are the resources without testLifecycle, by the reason.
var withoutLifecycle = map[string][]string{
	noHardware: {
		// The switch chip of the CRS1xx and CRS2xx has menus of its own.
		"routeros_interface_ethernet_switch_crs",
		"routeros_interface_ethernet_switch_crs_egress_vlan_tag",
		"routeros_interface_ethernet_switch_crs_egress_vlan_translation",
		"routeros_interface_ethernet_switch_crs_ingress_vlan_translation",
		"routeros_interface_ethernet_switch_crs_vlan",
		// 60 GHz radios.
		"routeros_interface_w60g",
		"routeros_interface_w60g_station",
	},
	olderTest: {
		"routeros_bridge_mlag",
		"routeros_capsman_aaa",
		"routeros_capsman_access_list",
		"routeros_capsman_channel",
		"routeros_capsman_configuration",
		"routeros_capsman_datapath",
		"routeros_capsman_manager",
		"routeros_capsman_manager_interface",
		"routeros_capsman_provisioning",
		"routeros_capsman_rates",
		"routeros_capsman_security",
		"routeros_container",
		"routeros_container_config",
		"routeros_container_envs",
		"routeros_container_mounts",
		"routeros_disk_settings",
		"routeros_file",
		"routeros_interface_6to4",
		"routeros_interface_bonding",
		"routeros_interface_bridge",
		"routeros_interface_bridge_filter",
		"routeros_interface_bridge_host",
		"routeros_interface_bridge_msti",
		"routeros_interface_bridge_port",
		"routeros_interface_bridge_port_mst_override",
		"routeros_interface_bridge_settings",
		"routeros_interface_bridge_vlan",
		"routeros_interface_detect_internet",
		"routeros_interface_dot1x_client",
		"routeros_interface_dot1x_server",
		"routeros_interface_eoip",
		"routeros_interface_ethernet",
		"routeros_interface_ethernet_switch",
		"routeros_interface_ethernet_switch_host",
		"routeros_interface_ethernet_switch_port",
		"routeros_interface_ethernet_switch_port_isolation",
		"routeros_interface_ethernet_switch_rule",
		"routeros_interface_ethernet_switch_vlan",
		"routeros_interface_gre",
		"routeros_interface_gre6",
		"routeros_interface_ipip",
		"routeros_interface_ipipv6",
		"routeros_interface_l2tp_client",
		"routeros_interface_l2tp_ether",
		"routeros_interface_l2tp_server",
		"routeros_interface_list",
		"routeros_interface_list_member",
		"routeros_interface_lte_apn",
		"routeros_interface_macvlan",
		"routeros_interface_ovpn_client",
		"routeros_interface_ovpn_server",
		"routeros_interface_pppoe_client",
		"routeros_interface_pppoe_server",
		"routeros_interface_sstp_server",
		"routeros_interface_veth",
		"routeros_interface_vlan",
		"routeros_interface_vrrp",
		"routeros_interface_vxlan",
		"routeros_interface_vxlan_vteps",
		"routeros_interface_wireguard",
		"routeros_interface_wireguard_peer",
		"routeros_interface_wireless",
		"routeros_interface_wireless_access_list",
		"routeros_interface_wireless_cap",
		"routeros_interface_wireless_connect_list",
		"routeros_interface_wireless_security_profiles",
		"routeros_ip_address",
		"routeros_ip_arp",
		"routeros_ip_cloud",
		"routeros_ip_cloud_advanced",
		"routeros_ip_dhcp_client",
		"routeros_ip_dhcp_client_option",
		"routeros_ip_dhcp_relay",
		"routeros_ip_dhcp_server",
		"routeros_ip_dhcp_server_lease",
		"routeros_ip_dhcp_server_network",
		"routeros_ip_dhcp_server_option",
		"routeros_ip_dhcp_server_option_matcher",
		"routeros_ip_dhcp_server_option_sets",
		"routeros_ip_dns",
		"routeros_ip_dns_adlist",
		"routeros_ip_dns_forwarders",
		"routeros_ip_dns_record",
		"routeros_ip_firewall_addr_list",
		"routeros_ip_firewall_connection_tracking",
		"routeros_ip_firewall_filter",
		"routeros_ip_firewall_layer7_protocol",
		"routeros_ip_firewall_mangle",
		"routeros_ip_firewall_nat",
		"routeros_ip_firewall_raw",
		"routeros_ip_firewall_service_port",
		"routeros_ip_hotspot",
		"routeros_ip_hotspot_ip_binding",
		"routeros_ip_hotspot_profile",
		"routeros_ip_hotspot_service_port",
		"routeros_ip_hotspot_user",
		"routeros_ip_hotspot_user_profile",
		"routeros_ip_hotspot_walled_garden",
		"routeros_ip_hotspot_walled_garden_ip",
		"routeros_ip_ipsec_identity",
		"routeros_ip_ipsec_key",
		"routeros_ip_ipsec_mode_config",
		"routeros_ip_ipsec_peer",
		"routeros_ip_ipsec_policy",
		"routeros_ip_ipsec_policy_group",
		"routeros_ip_ipsec_profile",
		"routeros_ip_ipsec_proposal",
		"routeros_ip_ipsec_settings",
		"routeros_ip_nat_pmp",
		"routeros_ip_nat_pmp_interfaces",
		"routeros_ip_neighbor_discovery_settings",
		"routeros_ip_route",
		"routeros_ip_service",
		"routeros_ip_settings",
		"routeros_ip_smb",
		"routeros_ip_ssh_server",
		"routeros_ip_tftp",
		"routeros_ip_tftp_settings",
		"routeros_ip_traffic_flow",
		"routeros_ip_traffic_flow_ipfix",
		"routeros_ip_traffic_flow_target",
		"routeros_ip_upnp_interfaces",
		"routeros_ip_vrf",
		"routeros_ipv6_address",
		"routeros_ipv6_dhcp_client",
		"routeros_ipv6_dhcp_client_option",
		"routeros_ipv6_dhcp_server",
		"routeros_ipv6_dhcp_server_option",
		"routeros_ipv6_dhcp_server_option_sets",
		"routeros_ipv6_firewall_addr_list",
		"routeros_ipv6_firewall_filter",
		"routeros_ipv6_firewall_mangle",
		"routeros_ipv6_firewall_nat",
		"routeros_ipv6_nd_prefix",
		"routeros_ipv6_neighbor_discovery",
		"routeros_ipv6_pool",
		"routeros_ipv6_route",
		"routeros_ipv6_settings",
		"routeros_move_items",
		"routeros_ovpn_server",
		"routeros_ppp_aaa",
		"routeros_ppp_profile",
		"routeros_ppp_secret",
		"routeros_pppoe_server",
		"routeros_queue_simple",
		"routeros_queue_tree",
		"routeros_queue_type",
		"routeros_routing_bfd_configuration",
		"routeros_routing_bgp_connection",
		"routeros_routing_bgp_evpn",
		"routeros_routing_bgp_instance",
		"routeros_routing_bgp_template",
		"routeros_routing_filter_rule",
		"routeros_routing_id",
		"routeros_routing_igmp_proxy_interface",
		"routeros_routing_ospf_area",
		"routeros_routing_ospf_area_range",
		"routeros_routing_ospf_instance",
		"routeros_routing_ospf_interface",
		"routeros_routing_ospf_interface_template",
		"routeros_routing_rule",
		"routeros_routing_table",
		"routeros_snmp",
		"routeros_snmp_community",
		"routeros_system_certificate",
		"routeros_system_certificate_scep_server",
		"routeros_system_certificate_settings",
		"routeros_system_clock",
		"routeros_system_identity",
		"routeros_system_keymat_provider",
		"routeros_system_logging",
		"routeros_system_logging_action",
		"routeros_system_note",
		"routeros_system_ntp_client",
		"routeros_system_ntp_server",
		"routeros_system_routerboard_button_wps",
		"routeros_system_routerboard_settings",
		"routeros_system_scheduler",
		"routeros_system_script",
		"routeros_system_user",
		"routeros_system_user_aaa",
		"routeros_system_user_group",
		"routeros_system_user_settings",
		"routeros_system_user_sshkeys",
		"routeros_tool_bandwidth_server",
		"routeros_tool_email",
		"routeros_tool_graphing_interface",
		"routeros_tool_graphing_queue",
		"routeros_tool_graphing_resource",
		"routeros_tool_mac_server",
		"routeros_tool_mac_server_ping",
		"routeros_tool_mac_server_winbox",
		"routeros_tool_netwatch",
		"routeros_tool_romon",
		"routeros_tool_romon_port",
		"routeros_tool_sniffer",
		"routeros_user_manager_limitation",
		"routeros_user_manager_profile",
		"routeros_user_manager_profile_limitation",
		"routeros_user_manager_router",
		"routeros_user_manager_user",
		"routeros_user_manager_user_group",
		"routeros_wifi_aaa",
		"routeros_wifi_access_list",
		"routeros_wifi_cap",
		"routeros_wifi_channel",
		"routeros_wifi_configuration",
		"routeros_wifi_datapath",
		"routeros_wifi_interworking",
		"routeros_wifi_provisioning",
		"routeros_wifi_security_multi_passphrase",
		"routeros_wireguard_keys",
		"routeros_zerotier",
		"routeros_zerotier_controller",
		"routeros_zerotier_interface",
	},
}

var reWord = regexp.MustCompile(`\w+`)

// lifecycleSources is what the test files say: the resources that a TestAcc
// function runs testLifecycle for, the variables that none runs, and the names
// of resources in the other tests.
type lifecycleSources struct {
	run      map[string]bool
	unused   []string
	inOthers map[string]bool
}

func readLifecycleSources(files map[string]string, resources map[string]*schema.Resource) (*lifecycleSources, error) {
	res := &lifecycleSources{run: map[string]bool{}, inOthers: map[string]bool{}}
	variables := map[string]string{} // the resource of a lifecycle variable
	runs := map[string]bool{}        // the variables that a test runs
	for _, name := range slices.Sorted(maps.Keys(files)) {
		file, err := parser.ParseFile(token.NewFileSet(), name, files[name], parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		for _, decl := range file.Decls {
			switch decl := decl.(type) {
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					value, ok := spec.(*ast.ValueSpec)
					if !ok || len(value.Values) != 1 {
						continue
					}
					if r, ok := lifecycleResource(value.Values[0]); ok {
						variables[value.Names[0].Name] = r
					}
				}
			case *ast.FuncDecl:
				if !strings.HasPrefix(decl.Name.Name, "TestAcc") || decl.Body == nil {
					continue
				}
				ast.Inspect(decl.Body, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok || len(call.Args) < 2 {
						return true
					}
					if f, ok := call.Fun.(*ast.Ident); !ok || f.Name != "testLifecycle" {
						return true
					}
					if arg, ok := call.Args[1].(*ast.Ident); ok {
						runs[arg.Name] = true
					} else if r, ok := lifecycleResource(call.Args[1]); ok {
						res.run[r] = true
					}
					return true
				})
			}
		}
		if filepath.Base(name) == "provider_lifecycle_coverage_test.go" {
			continue
		}
		for _, word := range reWord.FindAllString(files[name], -1) {
			if resources[word] != nil {
				res.inOthers[word] = true
			}
		}
	}
	for name, r := range variables {
		if runs[name] {
			res.run[r] = true
		} else {
			res.unused = append(res.unused, name)
		}
	}
	slices.Sort(res.unused)
	return res, nil
}

// lifecycleResource returns the resource of a lifecycle literal.
func lifecycleResource(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.CompositeLit)
	if !ok {
		return "", false
	}
	if t, ok := lit.Type.(*ast.Ident); !ok || t.Name != "lifecycle" {
		return "", false
	}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if value, isLit := kv.Value.(*ast.BasicLit); ok && isLit && key.Name == "resource" {
			r, err := strconv.Unquote(value.Value)
			return r, err == nil
		}
	}
	return "", false
}

// checkLifecycleCoverage returns what is wrong: a resource without
// testLifecycle and without a reason, and a reason that is not needed any more.
func checkLifecycleCoverage(resources map[string]*schema.Resource, src *lifecycleSources, oldNames map[string]string,
	without map[string][]string) (problems []string) {
	// An older test may still use the old name.
	tested := maps.Clone(src.inOthers)
	for old, name := range oldNames {
		tested[name] = tested[name] || tested[old]
	}
	reasons := map[string]string{}
	for reason, names := range without {
		for _, name := range names {
			switch {
			case reason == "":
				problems = append(problems, name+": withoutLifecycle has no reason")
			case resources[name] == nil:
				problems = append(problems, name+": in withoutLifecycle, and the provider has no such resource")
			case reasons[name] != "":
				problems = append(problems, name+": twice in withoutLifecycle")
			case oldNames[name] != "":
				problems = append(problems, name+": in withoutLifecycle, and the old name of "+oldNames[name])
			case src.run[name]:
				problems = append(problems, name+": has testLifecycle now: remove it from withoutLifecycle")
			case reason == olderTest && !tested[name]:
				problems = append(problems, name+": withoutLifecycle says it has an older test, and no test has the resource")
			}
			reasons[name] = reason
		}
	}
	for old, name := range oldNames {
		if resources[old] == nil || resources[name] == nil {
			problems = append(problems, old+": in oldResourceNames, and the provider lacks it or "+name)
		} else if path := resources[old].Schema[MetaResourcePath].Default; path != resources[name].Schema[MetaResourcePath].Default {
			problems = append(problems, old+": in oldResourceNames, and not the same menu as "+name)
		}
	}
	for name := range resources {
		if !src.run[name] && reasons[name] == "" && oldNames[name] == "" {
			problems = append(problems, name+": no TestAcc function runs testLifecycle for it (TESTING.md, \"Tests of a whole resource\")")
		}
	}
	for _, name := range src.unused {
		problems = append(problems, name+": no TestAcc function runs testLifecycle with it")
	}
	slices.Sort(problems)
	return problems
}

// Every resource has the standard test, or a reason why not.
func TestLifecycleCoverage(t *testing.T) {
	names, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, name := range names {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = string(b)
	}
	resources := Provider().ResourcesMap
	src, err := readLifecycleSources(files, resources)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range checkLifecycleCoverage(resources, src, oldResourceNames, withoutLifecycle) {
		t.Error(p)
	}
	if n := len(withoutLifecycle[olderTest]); n != olderTests {
		t.Errorf("%d resources have an older test, and olderTests is %d: the list only gets shorter, and olderTests with it", n, olderTests)
	}
	t.Logf("%d resources with testLifecycle, %d with an older test", len(src.run), len(withoutLifecycle[olderTest]))
}

func TestCheckLifecycleCoverage(t *testing.T) {
	menu := func(path string) *schema.Resource {
		return &schema.Resource{Schema: map[string]*schema.Schema{MetaResourcePath: PropResourcePath(path)}}
	}
	resources := map[string]*schema.Resource{"r_a": menu("/a"), "r_b": menu("/b"), "r_c": menu("/c"), "r_old": menu("/a")}
	const data = "package routeros\nvar a = lifecycle{path: \"/a\", resource: \"r_a\"}\nvar b = lifecycle{resource: \"r_b\"}\n"
	const run = "func TestAccA(t *testing.T) { testLifecycle(t, a) }\nfunc TestAccB(t *testing.T) { testLifecycle(t, b, lifecycleOwn{}) }\n"
	const older = "func TestAccC(t *testing.T) { _ = `resource \"r_c\" \"test\" {}` }\n"
	old := map[string]string{"r_old": "r_a"}
	for name, tt := range map[string]struct {
		source  string
		old     map[string]string
		without map[string][]string
		want    []string
	}{
		"all":               {data + run + older, old, map[string][]string{olderTest: {"r_c"}}, nil},
		"other reason":      {data + run, old, map[string][]string{noHardware: {"r_c"}}, nil},
		"new resource":      {data + run + older, old, nil, []string{"r_c: no TestAcc"}},
		"old name unlisted": {data + run + older, nil, map[string][]string{olderTest: {"r_c"}}, []string{"r_old: no TestAcc"}},
		"not run": {data + older, old, map[string][]string{olderTest: {"r_c"}},
			[]string{"a: no TestAcc", "b: no TestAcc", "r_a: no TestAcc", "r_b: no TestAcc"}},
		"no reason":     {data + run + older, old, map[string][]string{"": {"r_c"}}, []string{"r_c: no TestAcc", "r_c: withoutLifecycle has no reason"}},
		"no older test": {data + run, old, map[string][]string{olderTest: {"r_c"}}, []string{"r_c: withoutLifecycle says"}},
		"moved":         {data + run + older, old, map[string][]string{olderTest: {"r_b", "r_c"}}, []string{"r_b: has testLifecycle now"}},
		"removed":       {data + run + older, old, map[string][]string{olderTest: {"r_c"}, noHardware: {"r_x"}}, []string{"r_x: in withoutLifecycle"}},
		"another menu": {data + run + older, map[string]string{"r_old": "r_b"}, map[string][]string{olderTest: {"r_c"}},
			[]string{"r_old: in oldResourceNames"}},
	} {
		t.Run(name, func(t *testing.T) {
			src, err := readLifecycleSources(map[string]string{"x_test.go": tt.source}, resources)
			if err != nil {
				t.Fatal(err)
			}
			got := checkLifecycleCoverage(resources, src, tt.old, tt.without)
			if !slices.EqualFunc(got, tt.want, strings.HasPrefix) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
