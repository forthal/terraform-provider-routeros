package routeros

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	ctyjson "github.com/hashicorp/go-cty/cty/json"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	tfstate "github.com/hashicorp/terraform-plugin-testing/terraform"
)

// upgradedStrings has every attribute that was a string of comma-separated
// values in a release and is a list or a set of strings now, with two values
// it takes. TestStringsToListsTable fails when one is missing.
var upgradedStrings = map[string]map[string][2]string{
	"/ip/firewall/filter":                       {"dst_address_type": {"local", "unicast"}, "dst_port": {"443", "1000-2000"}, "port": {"443", "80"}, "src_address_type": {"local", "unicast"}, "src_port": {"443", "80"}, "time": {"8h-16h", "mon"}, "connection_state": {"related", "established"}, "connection_nat_state": {"srcnat", "dstnat"}, "hotspot": {"from-client", "!auth"}},
	"/ip/firewall/mangle":                       {"dst_address_type": {"local", "unicast"}, "dst_port": {"443", "1000-2000"}, "port": {"443", "80"}, "src_address_type": {"local", "unicast"}, "src_port": {"443", "80"}, "time": {"8h-16h", "mon"}, "connection_state": {"related", "established"}, "connection_nat_state": {"srcnat", "dstnat"}, "hotspot": {"from-client", "!auth"}},
	"/ip/firewall/nat":                          {"dst_address_type": {"local", "unicast"}, "dst_port": {"443", "1000-2000"}, "port": {"443", "80"}, "src_address_type": {"local", "unicast"}, "src_port": {"443", "80"}, "time": {"8h-16h", "mon"}, "hotspot": {"from-client", "!auth"}},
	"/ip/firewall/raw":                          {"dst_address_type": {"local", "unicast"}, "dst_port": {"443", "1000-2000"}, "port": {"443", "80"}, "src_address_type": {"local", "unicast"}, "src_port": {"443", "80"}, "time": {"8h-16h", "mon"}, "hotspot": {"from-client", "!auth"}},
	"/ipv6/firewall/filter":                     {"dst_address_type": {"local", "unicast"}, "dst_port": {"443", "1000-2000"}, "port": {"443", "80"}, "src_address_type": {"local", "unicast"}, "src_port": {"443", "80"}, "time": {"8h-16h", "mon"}, "connection_state": {"related", "established"}, "headers": {"hop", "dst:contains"}},
	"/ipv6/firewall/mangle":                     {"dst_address_type": {"local", "unicast"}, "dst_port": {"443", "1000-2000"}, "port": {"443", "80"}, "src_address_type": {"local", "unicast"}, "src_port": {"443", "80"}, "time": {"8h-16h", "mon"}, "connection_state": {"related", "established"}, "connection_nat_state": {"srcnat", "dstnat"}},
	"/ipv6/firewall/nat":                        {"dst_address_type": {"local", "unicast"}, "dst_port": {"443", "1000-2000"}, "port": {"443", "80"}, "src_address_type": {"local", "unicast"}, "src_port": {"443", "80"}, "time": {"8h-16h", "mon"}},
	"/ip/hotspot/walled-garden":                 {"dst_port": {"443", "80"}},
	"/queue/simple":                             {"time": {"8h-16h", "mon"}},
	"/caps-man/rates":                           {"vht_basic_mcs": {"mcs0-9", "mcs0-7"}, "vht_supported_mcs": {"mcs0-9", "mcs0-7"}},
	"/caps-man/security":                        {"eap_methods": {"eap-tls", "passthrough"}},
	"/certificate":                              {"subject_alt_name": {"DNS:router.lan", "IP:192.0.2.1"}, "trust_store": {"fetch", "api"}},
	"/container":                                {"cpu_list": {"cpu1", "cpu0"}, "default_dns": {"192.0.2.2", "192.0.2.1"}, "dns": {"192.0.2.2", "192.0.2.1"}, "entrypoint": {"/bin/sh", "-c"}, "envlist": {"web", "common"}, "hosts": {"nas:192.0.2.9", "gw:192.0.2.1"}, "interface": {"veth2", "veth1"}, "labels": {"b=2", "a=1"}, "shell": {"/bin/sh", "-c"}, "tmpfs": {"/tmp:64M:01777", "/run:1M"}},
	"/interface/bonding":                        {"arp_ip_targets": {"192.0.2.2", "192.0.2.1"}},
	"/interface/ethernet":                       {"advertise": {"1G-baseT-full", "100M-baseT-full"}},
	"/interface/ethernet/switch/port-isolation": {"forwarding_override": {"ether4", "ether3"}},
	"/interface/ethernet/switch/vlan":           {"ports": {"ether4", "ether3"}},
	"/interface/list":                           {"exclude": {"static", "dynamic"}, "include": {"static", "dynamic"}},
	"/interface/lte":                            {"apn_profiles": {"work", "default"}},
	"/interface/pppoe-client":                   {"interface": {"ether2", "ether1"}},
	"/interface/pppoe-server/server":            {"pppoe_over_vlan_range": {"100-110", "120"}},
	"/interface/sstp-client":                    {"ciphers": {"aes256-sha", "aes256-gcm-sha384"}},
	"/interface/sstp-server/server":             {"ciphers": {"aes256-sha", "aes256-gcm-sha384"}},
	"/interface/wireguard/peers":                {"client_address": {"192.0.2.2/32", "2001:db8::2/128"}, "client_allowed_address": {"0.0.0.0/0", "::/0"}, "client_dns": {"192.0.2.1", "2001:db8::1"}},
	"/interface/wireless":                       {"scan_list": {"default", "5200-5245"}, "secondary_frequency": {"5775", "auto"}, "supported_rates_ag": {"54Mbps", "6Mbps"}, "supported_rates_b": {"11Mbps", "1Mbps"}},
	"/interface/wireless/connect-list":          {"iw_authentication_types": {"online", "dns"}, "iw_connection_capabilities": {"6:80:open", "17:53:open"}, "iw_realms": {"b.example", "a.example"}, "iw_roaming_ois": {"112233", "001122"}},
	"/interface/wireless/security-profiles":     {"eap_methods": {"eap-tls", "passthrough"}, "group_ciphers": {"tkip", "aes-ccm"}, "unicast_ciphers": {"tkip", "aes-ccm"}},
	"/ip/dhcp-client":                           {"dhcp_options": {"hostname", "clientid"}},
	"/ip/dhcp-relay":                            {"dhcp_server": {"192.0.2.2", "192.0.2.1"}},
	"/ip/dhcp-server":                           {"dynamic_lease_identifiers": {"client-mac", "client-id"}},
	"/ip/dhcp-server/lease":                     {"address_lists": {"b", "a"}, "dhcp_option": {"b", "a"}, "routes": {"192.0.2.0/24 192.168.88.1 1", "198.51.100.0/24 192.168.88.1 1"}},
	"/ip/dhcp-server/network":                   {"caps_manager": {"192.0.2.2", "192.0.2.1"}, "dhcp_option": {"b", "a"}, "dns_server": {"192.0.2.2", "192.0.2.1"}, "gateway": {"192.0.2.2", "192.0.2.1"}, "ntp_server": {"192.0.2.2", "192.0.2.1"}, "wins_server": {"192.0.2.2", "192.0.2.1"}},
	"/ip/hotspot/user/profile":                  {"address_list": {"b", "a"}},
	"/ip/ipsec/identity":                        {"certificate": {"router", "ca"}, "eap_methods": {"eap-tls", "eap-mschapv2"}},
	"/ip/ipsec/mode-config":                     {"static_dns": {"192.0.2.2", "192.0.2.1"}},
	"/ip/service":                               {"address": {"192.0.2.0/24", "2001:db8::/32"}},
	"/ip/ssh":                                   {"ciphers": {"aes-gcm", "aes-ctr"}, "known_hosts_trusted_subnets": {"192.0.2.0/24", "2001:db8::/32"}},
	"/ip/traffic-flow":                          {"interfaces": {"ether2", "ether1"}},
	"/ipv6/nd":                                  {"dns": {"2001:db8::2", "2001:db8::1"}},
	"/ipv6/pool":                                {"address_lists": {"b", "a"}},
	"/ppp/profile":                              {"address_list": {"b", "a"}},
	"/routing/bgp/connection":                   {"address_families": {"ip", "evpn"}, "input.add_path": {"ipv6", "ip"}, "output.add_path": {"ipv6", "ip"}, "output.redistribute": {"static", "connected"}},
	"/routing/bgp/template":                     {"address_families": {"ip", "evpn"}, "input.add_path": {"ipv6", "ip"}, "output.add_path": {"ipv6", "ip"}, "output.redistribute": {"static", "connected"}},
	"/routing/bgp/vpn":                          {"export.redistribute": {"static", "connected"}},
	"/routing/id":                               {"select_dynamic_id": {"only-vrf", "any"}},
	"/snmp":                                     {"trap_generators": {"temp-exception", "interfaces"}, "trap_interfaces": {"ether2", "ether1"}},
	"/snmp/community":                           {"addresses": {"192.0.2.0/24", "2001:db8::/32"}, "denied_oids": {"1.3.6.1.2.1.2", "1.3.6.1.2.1.1"}},
	"/system/ntp/server":                        {"broadcast_addresses": {"192.0.2.255", "198.51.100.255"}},
	"/tool/netwatch":                            {"http_codes": {"200-299", "404"}},
	"/tool/sniffer":                             {"filter_cpu": {"1", "0"}, "filter_size": {"64-128", "1500"}},
	"/user":                                     {"address": {"192.0.2.0/24", "2001:db8::/32"}},
	"/zerotier":                                 {"backup_priorities": {"ether2:2", "ether1:1"}},

	// Lists since an earlier release.
	"/caps-man/channel":             {"secondary_frequency": {"5775", "auto"}},
	"/caps-man/provisioning":        {"hw_supported_modes": {"ac", "an"}, "ip_address_ranges": {"192.0.2.10-192.0.2.20", "192.0.2.1"}, "slave_configurations": {"guest", "iot"}},
	"/interface/bridge/vlan":        {"vlan_ids": {"200-210", "100"}},
	"/interface/dot1x/client":       {"eap_methods": {"eap-tls", "eap-mschapv2"}},
	"/interface/dot1x/server":       {"auth_types": {"mac-auth", "dot1x"}},
	"/interface/ovpn-server/server": {"auth": {"sha256", "sha1"}, "cipher": {"aes256-gcm", "aes128-cbc"}, "redirect_gateway": {"ipv6", "def1"}},
	"/ip/dns":                       {"servers": {"192.0.2.2", "192.0.2.1"}},
	"/radius":                       {"service": {"ppp", "login"}},
	"/system/leds":                  {"interface": {"ether2", "ether1"}},
}

// attributeOf is the attribute key ("attr" or "block.attr") of the schema s.
func attributeOf(s map[string]*schema.Schema, key string) *schema.Schema {
	block, attr, nested := strings.Cut(key, ".")
	if a := s[block]; !nested || a == nil {
		return a
	}
	if r, ok := s[block].Elem.(*schema.Resource); ok {
		return r.Schema[attr]
	}
	return nil
}

// stringAttributes has the keys that are strings in the state type t.
func stringAttributes(t cty.Type) (keys []string) {
	for k, at := range t.AttributeTypes() {
		switch {
		case at == cty.String:
			keys = append(keys, k)
		case at.IsListType() && at.ElementType().IsObjectType():
			for _, n := range stringAttributes(at.ElementType()) {
				keys = append(keys, k+"."+n)
			}
		}
	}
	return keys
}

func isStringList(s *schema.Schema) bool {
	if s == nil || s.Type != schema.TypeList && s.Type != schema.TypeSet {
		return false
	}
	_, ok := s.Elem.(*schema.Schema)
	return ok
}

// releasedStrings reads testdata/strings_2.6.0.txt: per resource, its schema
// version in release 2.6.0 and the attributes that were strings.
func releasedStrings(t *testing.T) map[string]struct {
	version int
	attrs   []string
} {
	t.Helper()
	data, err := os.ReadFile("testdata/strings_2.6.0.txt")
	if err != nil {
		t.Fatal(err)
	}
	res := map[string]struct {
		version int
		attrs   []string
	}{}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || f[0] == "#" {
			continue
		}
		version, err := strconv.Atoi(f[1])
		if err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		res[f[0]] = struct {
			version int
			attrs   []string
		}{version, f[2:]}
	}
	return res
}

// Every string of release 2.6.0 that is a list now has an upgrader for the
// state of that release.
func TestReleasedStringsHaveUpgraders(t *testing.T) {
	resources := Provider().ResourcesMap
	lists := 0
	for name, released := range releasedStrings(t) {
		r := resources[name]
		if r == nil {
			continue
		}
		for _, key := range released.attrs {
			if !isStringList(attributeOf(r.Schema, key)) {
				continue
			}
			lists++
			if !slices.ContainsFunc(r.StateUpgraders, func(u schema.StateUpgrader) bool {
				return u.Version == released.version && slices.Contains(stringAttributes(u.Type), key)
			}) {
				t.Errorf("%s: %s was a string in release 2.6.0 (schema version %d) and has no state upgrader: "+
					"add it to upgradeStringsToLists", name, key, released.version)
			}
		}
	}
	if lists < 75 {
		t.Errorf("only %d strings became lists: is testdata/strings_2.6.0.txt complete?", lists)
	}
}

// Every string of an older state that is a list now is in the table, and every
// row of the table is one.
func TestStringsToListsTable(t *testing.T) {
	seen := map[string]bool{}
	for name, r := range Provider().ResourcesMap {
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		for _, u := range r.StateUpgraders {
			for _, key := range stringAttributes(u.Type) {
				if !isStringList(attributeOf(r.Schema, key)) {
					continue
				}
				if _, ok := upgradedStrings[path][key]; !ok {
					t.Errorf("%s (%s): %s was a string in version %d and is not in upgradedStrings", name, path, key, u.Version)
				}
				seen[path+" "+key] = true
			}
		}
	}
	for path, attrs := range upgradedStrings {
		for key := range attrs {
			if !seen[path+" "+key] {
				t.Errorf("%s %s: no resource has a state upgrader that knows it as a string", path, key)
			}
		}
	}
}

// The state of every older schema version, with each of the attributes as
// "a,b", " a , b ", "", null and left out, goes through the provider server as
// in Terraform: all the upgraders from that version, then the current schema.
func TestStringsToListsUpgrade(t *testing.T) {
	ctx := context.Background()
	provider := Provider()
	provider.SetMeta(nameToIdTestClient{})
	server := schema.NewGRPCProviderServer(provider)
	for name, r := range Provider().ResourcesMap {
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		for key, v := range upgradedStrings[path] {
			attr := attributeOf(r.Schema, key)
			if attr == nil {
				continue // another resource of the same path
			}
			block, field, nested := strings.Cut(key, ".")
			cases := []struct {
				name  string
				state map[string]any // of the attribute
				want  []string
			}{
				{"values", map[string]any{"v": v[0] + "," + v[1]}, v[:]},
				{"spaces", map[string]any{"v": " " + v[0] + " , " + v[1]}, v[:]},
				{"one value", map[string]any{"v": v[0]}, v[:1]},
				{"empty", map[string]any{"v": ""}, nil},
				{"null", map[string]any{"v": nil}, nil},
				{"left out", nil, nil},
			}
			// The versions in which the attribute was a string.
			// (None in another resource of the same path that always had a list.)
			var versions []int
			for _, u := range r.StateUpgraders {
				if slices.Contains(stringAttributes(u.Type), key) {
					versions = append(versions, u.Version)
				}
			}
			for _, version := range versions {
				for _, c := range cases {
					t.Run(fmt.Sprintf("%s/%s/v%d/%s", name, key, version, c.name), func(t *testing.T) {
						state := map[string]any{"id": "*1"}
						fields := state
						if nested {
							fields = map[string]any{}
							state[block] = []any{fields}
						}
						for _, val := range c.state {
							if nested {
								fields[field] = val
							} else {
								fields[key] = val
							}
						}
						js, err := json.Marshal(state)
						if err != nil {
							t.Fatal(err)
						}
						resp, err := server.UpgradeResourceState(ctx, &tfprotov5.UpgradeResourceStateRequest{
							TypeName: name, Version: int64(version), RawState: &tfprotov5.RawState{JSON: js},
						})
						if err != nil {
							t.Fatal(err)
						}
						for _, d := range resp.Diagnostics {
							t.Fatalf("%s: %s", d.Summary, d.Detail)
						}
						ty := r.CoreConfigSchema().ImpliedType()
						got := upgradedStringList(t, resp.UpgradedState, ty, block, field)
						want := slices.Clone(c.want)
						if attr.Type == schema.TypeSet {
							slices.Sort(got)
							slices.Sort(want)
						}
						if !slices.Equal(got, want) {
							t.Errorf("state %s: got %q, want %q", js, got, want)
						}
					})
				}
			}
		}
	}
}

// nameToIdTestClient is a router that has an item with the ID *1 for every
// name (stateMigrationNameToId).
type nameToIdTestClient struct{}

func (nameToIdTestClient) GetExtraParams() *ExtraParams { return &ExtraParams{} }
func (nameToIdTestClient) GetTransport() TransportType  { return TransportREST }
func (nameToIdTestClient) SendRequest(_ crudMethod, _ *URL, _ MikrotikItem, result interface{}) error {
	*result.(*[]MikrotikItem) = []MikrotikItem{{".id": "*1"}}
	return nil
}

// upgradedStringList decodes the strings of the attribute block, or of the
// attribute field of the first element of block.
func upgradedStringList(t *testing.T, dv *tfprotov5.DynamicValue, ty cty.Type, block, field string) []string {
	t.Helper()
	js, err := ctyjson.MarshalType(ty)
	if err != nil {
		t.Fatal(err)
	}
	tfType, err := tftypes.ParseJSONType(js) //nolint:staticcheck // the only way from a cty type to a tftypes one
	if err != nil {
		t.Fatal(err)
	}
	v, err := dv.Unmarshal(tfType)
	if err != nil {
		t.Fatalf("the upgraded state does not fit the current schema: %v", err)
	}
	object := map[string]tftypes.Value{}
	if err := v.As(&object); err != nil {
		t.Fatal(err)
	}
	value := object[block]
	if field != "" {
		var blocks []tftypes.Value
		if err := value.As(&blocks); err != nil || len(blocks) != 1 {
			t.Fatalf("%s has %d elements (%v), want 1", block, len(blocks), err)
		}
		object = map[string]tftypes.Value{}
		if err := blocks[0].As(&object); err != nil {
			t.Fatal(err)
		}
		value = object[field]
	}
	var elems []tftypes.Value
	if err := value.As(&elems); err != nil {
		t.Fatal(err)
	}
	var res []string
	for _, e := range elems {
		var s string
		if err := e.As(&s); err != nil {
			t.Fatal(err)
		}
		res = append(res, s)
	}
	return res
}

// A set that became a list, or the reverse, needs no upgrader: the state is a
// JSON array either way.
func TestSetAndListStatesDecode(t *testing.T) {
	for name, attrs := range map[string][]string{
		"routeros_container":              {"env", "mounts"},
		"routeros_interface_dot1x_client": {"eap_methods"},
		"routeros_ip_dns_forwarders":      {"dns_servers", "doh_servers"},
		"routeros_ipv6_dhcp_client":       {"request"},
		"routeros_ppp_profile":            {"dns_server", "wins_server"},
		"routeros_system_scheduler":       {"policy"},
		"routeros_wifi_security":          {"eap_methods"},
	} {
		r := Provider().ResourcesMap[name]
		for _, attr := range attrs {
			t.Run(name+"/"+attr, func(t *testing.T) {
				if !isStringList(r.Schema[attr]) {
					t.Fatal("not a list or a set of strings")
				}
				resp, err := schema.NewGRPCProviderServer(Provider()).UpgradeResourceState(context.Background(),
					&tfprotov5.UpgradeResourceStateRequest{TypeName: name, Version: int64(r.SchemaVersion),
						RawState: &tfprotov5.RawState{JSON: fmt.Appendf(nil, `{"id":"*1",%q:["b","a"]}`, attr)}})
				if err != nil || len(resp.Diagnostics) != 0 {
					t.Fatal(err, resp.Diagnostics)
				}
				got := upgradedStringList(t, resp.UpgradedState, r.CoreConfigSchema().ImpliedType(), attr, "")
				if r.Schema[attr].Type == schema.TypeSet {
					slices.Sort(got)
					slices.Reverse(got)
				}
				if want := []string{"b", "a"}; !slices.Equal(got, want) {
					t.Errorf("got %q, want %q", got, want)
				}
			})
		}
	}
}

func TestListElem(t *testing.T) {
	for _, c := range []struct {
		name, value, err string
		elem             *schema.Schema
	}{
		{"any", "x y", "", ListElem()},
		{"comma", "a,b", "holds a comma", ListElem()},
		{"empty", "", "write []", ListElem()},
		{"keyword", "ip", "", ListElem("ip", "ipv6")},
		{"no keyword", "ipx", "expected", ListElem("ip", "ipv6")},
		{"comma with keywords", "ip,ipv6", "holds a comma", ListElem("ip", "ipv6")},
		{"space in front", " 198.51.100.7", `write "198.51.100.7"`, ListElem()},
		{"space at the end", "198.51.100.7 ", `write "198.51.100.7"`, ListElem()},
		{"space with a function", " 192.0.2.1", `write "192.0.2.1"`, ListElemFunc(validation.IsIPv4Address)},
		{"space inside", "a b", "", ListElem()},
		{"text with a space at the end", "A=b ", "", TextListElem()},
		{"text with a space in front", " A=b", `write "A=b"`, TextListElem()},
		{"text with a comma", "A=b,c", "holds a comma", TextListElem()},
		{"secret with a space at the end", "A=b ", "", SecretListElem()},
		{"secret with a comma", "A=b,c", "attr.0 holds a comma", SecretListElem()},
		{"empty secret", "", "write []", SecretListElem()},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, errs := c.elem.ValidateFunc(c.value, "attr.0")
			switch {
			case c.err == "" && len(errs) != 0:
				t.Errorf("%q: %v", c.value, errs)
			case c.err != "" && (len(errs) != 1 || !strings.Contains(errs[0].Error(), c.err)):
				t.Errorf("%q: errors %v, want one with %q", c.value, errs, c.err)
			}
		})
	}
}

func TestNormalizePrefix(t *testing.T) {
	for in, want := range map[string]string{
		"192.0.2.20":       "192.0.2.20/32",
		"192.0.2.0/24":     "192.0.2.0/24",
		"192.0.2.1/24":     "192.0.2.1/24", // host bits kept
		"2001:db8::1":      "2001:db8::1/128",
		"2001:DB8::0:1/64": "2001:db8::1/64",
		"foo":              "foo",
		"":                 "",
	} {
		if got := normalizePrefix(in); got != want {
			t.Errorf("normalizePrefix(%q) = %q, want %q", in, got, want)
		}
	}
}

// Only the way to write an address is no change: neither its interface nor a length is a detail.
func TestAddressListEqual(t *testing.T) {
	r := &schema.Resource{Schema: map[string]*schema.Schema{
		"a": {Type: schema.TypeSet, Optional: true, Elem: ListElem(), DiffSuppressFunc: addressListEqual},
	}}
	for _, c := range []struct {
		old, new []string
		change   bool
	}{
		{[]string{"2001:db8::1", "fe80::1%ether1"}, []string{"FE80:0:0::1%ether1", "2001:DB8:0:0::1"}, false},
		{[]string{"fe80::1%ether1"}, []string{"fe80::1%ether2"}, true},
		{[]string{"2001:db8::1"}, []string{"2001:db8::1/128"}, true},
		{[]string{"2001:db8::1"}, []string{"2001:db8::1", "2001:db8::2"}, true},
		{[]string{"2001:db8::1"}, nil, true},
	} {
		if got := listAttributePlans(t, r, "a", c.old, c.new); got != c.change {
			t.Errorf("%v to %v: a change is planned: %v, want %v", c.old, c.new, got, c.change)
		}
	}
}

// The networks of BFD: a single address is a network of its own, and 2001:db8::77/64 is its network.
func TestNetworkListEqual(t *testing.T) {
	r := ResourceRoutingBfdConfiguration()
	for _, c := range []struct {
		old, new []string
		change   bool
	}{
		{[]string{"192.0.2.1/32", "2001:db8::1/128"}, []string{"2001:DB8::1", "192.0.2.1"}, false},
		{[]string{"2001:db8::/64"}, []string{"2001:db8::77/64"}, false},
		{[]string{"192.0.2.0/24"}, []string{"192.0.2.0/25"}, true},
		{[]string{"192.0.2.0/24"}, nil, true},
	} {
		if got := listAttributePlans(t, r, "addresses", c.old, c.new); got != c.change {
			t.Errorf("%v to %v: a change is planned: %v, want %v", c.old, c.new, got, c.change)
		}
	}
}

// The plan of a list or a set of prefixes, old in the state and new in the
// configuration.
func TestPrefixListEqual(t *testing.T) {
	plans := func(typ schema.ValueType, old, new []string) bool {
		r := &schema.Resource{Schema: map[string]*schema.Schema{
			"a": {Type: typ, Optional: true, Elem: ListElem(), DiffSuppressFunc: NotUserProvidedOr(PrefixListEqual)},
		}}
		return listAttributePlans(t, r, "a", old, new)
	}
	for _, c := range []struct {
		name      string
		old, new  []string // new nil: left out
		list, set bool     // a change is planned
	}{
		{"left out", []string{"192.0.2.0/24"}, nil, false, false},
		{"cleared", []string{"192.0.2.0/24"}, []string{}, true, true},
		{"empty", nil, []string{}, false, false},
		{"first value", nil, []string{"192.0.2.0/24"}, true, true},
		{"any is a value", nil, []string{"0.0.0.0/0"}, true, true},
		{"identical", []string{"192.0.2.0/24"}, []string{"192.0.2.0/24"}, false, false},
		{"hosts", []string{"192.0.2.20/32", "2001:db8::1/128"}, []string{"192.0.2.20", "2001:DB8::1"}, false, false},
		{"order", []string{"198.51.100.0/24", "192.0.2.20/32"}, []string{"192.0.2.20", "198.51.100.0/24"}, true, false},
		{"host bits", []string{"192.0.2.0/24"}, []string{"192.0.2.1/24"}, true, true},
		{"prefix length", []string{"192.0.2.0/24"}, []string{"192.0.2.0/25"}, true, true},
		{"one more", []string{"192.0.2.0/24"}, []string{"192.0.2.0/24", "198.51.100.0/24"}, true, true},
		{"one less", []string{"192.0.2.0/24", "198.51.100.0/24"}, []string{"192.0.2.0/24"}, true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := plans(schema.TypeList, c.old, c.new); got != c.list {
				t.Errorf("list: a change is planned: %v, want %v", got, c.list)
			}
			if got := plans(schema.TypeSet, c.old, c.new); got != c.set {
				t.Errorf("set: a change is planned: %v, want %v", got, c.set)
			}
		})
	}
}

// RouterOS refuses or ignores an empty value for these, so the plan refuses [].
func TestEmptyListsRefused(t *testing.T) {
	for name, attr := range map[string]string{
		"routeros_container":              "interface",
		"routeros_interface_pppoe_client": "interface",
		"routeros_ip_dhcp_relay":          "dhcp_server",
		"routeros_ip_ssh_server":          "ciphers",
		"routeros_ipv6_dhcp_client":       "request",
		"routeros_system_scheduler":       "policy",
	} {
		r := Provider().ResourcesMap[name]
		diags := r.Validate(terraform.NewResourceConfigRaw(map[string]any{attr: []any{}}))
		if !slices.ContainsFunc(diags, func(d diag.Diagnostic) bool {
			return strings.Contains(d.Summary+d.Detail, attr) && strings.Contains(d.Summary+d.Detail, "1 item minimum")
		}) {
			t.Errorf("%s: %s = [] is not refused: %v", name, attr, diags)
		}
	}
}

// A list the configuration leaves out holds the router's own value in the
// state. An update of another attribute does not write it: a BGP connection
// would stop following the families of its template.
func TestInheritedListNotWritten(t *testing.T) {
	r := Provider().ResourcesMap["routeros_routing_bgp_connection"]
	update := func(attrs map[string]cty.Value) MikrotikItem {
		d := r.TestResourceData()
		d.SetId("*1")
		if err := errors.Join(d.Set("address_families", []string{"ip", "ipv6"}), d.Set("name", "peer"),
			d.Set("input", []any{map[string]any{"add_path": []any{"ip"}}})); err != nil {
			t.Fatal(err)
		}
		state := d.State()
		attrs["name"] = cty.StringVal("peer")
		attrs["input"] = cty.ListVal([]cty.Value{cty.ObjectVal(nullAttributes(
			r.CoreConfigSchema().ImpliedType().AttributeType("input").ElementType()))})
		state.RawConfig = rawConfigFor(r, attrs)
		item, _ := TerraformResourceDataToMikrotik(r.Schema, r.Data(state))
		return item
	}
	families := func(item MikrotikItem) (v string, ok bool) {
		for _, k := range []string{"address-families", "afi"} {
			if v, ok = item[k]; ok {
				return v, ok
			}
		}
		return "", false
	}
	left := update(map[string]cty.Value{})
	if v, ok := families(left); ok {
		t.Errorf("left out: the families %q are written", v)
	}
	if v, ok := left["input.add-path"]; ok {
		t.Errorf("left out in a block: input.add-path %q is written", v)
	}
	if v, _ := families(update(map[string]cty.Value{"address_families": cty.SetVal([]cty.Value{
		cty.StringVal("ip"), cty.StringVal("ipv6")})})); v == "" {
		t.Error("configured: the families are not written")
	}
}

// The same for a list, which is ordered: client_dns of a WireGuard peer and
// hosts of a container.
func TestLeftOutListNotWritten(t *testing.T) {
	for _, c := range []struct {
		resource, attr, arg string
		values              []string
	}{
		{"routeros_interface_wireguard_peer", "client_dns", "client-dns", []string{"192.0.2.2", "192.0.2.1"}},
		{"routeros_container", "hosts", "hosts", []string{"nas:192.0.2.9", "gw:192.0.2.1"}},
	} {
		r := Provider().ResourcesMap[c.resource]
		if r.Schema[c.attr].Type != schema.TypeList {
			t.Fatalf("%s: %s is no list", c.resource, c.attr)
		}
		update := func(attrs map[string]cty.Value) (string, bool) {
			d := r.TestResourceData()
			d.SetId("*1")
			if err := d.Set(c.attr, c.values); err != nil {
				t.Fatal(err)
			}
			state := d.State()
			state.RawConfig = rawConfigFor(r, attrs)
			item, _ := TerraformResourceDataToMikrotik(r.Schema, r.Data(state))
			v, ok := item[c.arg]
			return v, ok
		}
		if v, ok := update(map[string]cty.Value{}); ok {
			t.Errorf("%s: %s left out is written: %q", c.resource, c.attr, v)
		}
		want := strings.Join(c.values, ",")
		if v, _ := update(map[string]cty.Value{c.attr: cty.ListVal([]cty.Value{
			cty.StringVal(c.values[0]), cty.StringVal(c.values[1])})}); v != want {
			t.Errorf("%s: %s configured is written as %q, want %q", c.resource, c.attr, v, want)
		}
	}
}

// nullAttributes has a null for every attribute of the object type t.
func nullAttributes(t cty.Type) map[string]cty.Value {
	res := map[string]cty.Value{}
	for k, at := range t.AttributeTypes() {
		res[k] = cty.NullVal(at)
	}
	return res
}

// A list removed from the configuration shows a change, unless the attribute
// keeps the value of the router (NotUserProvidedOr).
func TestListEqualLeftOut(t *testing.T) {
	for name, attr := range map[string]string{
		"routeros_container":               "dns",
		"routeros_ip_dns_forwarders":       "dns_servers",
		"routeros_ip_ipsec_mode_config":    "static_dns",
		"routeros_ipv6_neighbor_discovery": "dns",
		"routeros_system_user":             "address",
	} {
		if !listAttributePlans(t, Provider().ResourcesMap[name], attr, []string{"192.0.2.1"}, nil) {
			t.Errorf("%s: removing %s shows no change", name, attr)
		}
	}
	for name, r := range Provider().ResourcesMap {
		if _, ok := r.Schema[MetaNegatedFields]; !ok || name == "routeros_queue_simple" {
			continue
		}
		for _, attr := range append(sortedFields(r.Schema[MetaNegatedFields]), "hotspot") {
			if _, ok := r.Schema[attr]; ok && !listAttributePlans(t, r, attr, []string{"!a", "!b"}, nil) {
				t.Errorf("%s: removing %s shows no change", name, attr)
			}
		}
	}
	// As in release 2.6.0, tmpfs left out keeps what the router has.
	container := Provider().ResourcesMap["routeros_container"]
	if listAttributePlans(t, container, "tmpfs", []string{"/tmp"}, nil) {
		t.Error("routeros_container: removing tmpfs shows a change")
	}
	if !listAttributePlans(t, container, "tmpfs", []string{"/tmp"}, []string{}) {
		t.Error("routeros_container: tmpfs = [] shows no change")
	}
}

// listAttributePlans tells whether the attribute attr of r, old in the state,
// has a planned change when it is new in the configuration (nil: left out).
func listAttributePlans(t *testing.T, r *schema.Resource, attr string, old, new []string) bool {
	t.Helper()
	d := r.TestResourceData()
	d.SetId("*1")
	if err := d.Set(attr, old); err != nil {
		t.Fatal(err)
	}
	ty := r.CoreConfigSchema().ImpliedType()
	raw := map[string]cty.Value{}
	config := map[string]any{}
	if new != nil {
		config[attr] = []any{}
		elems := make([]cty.Value, 0, len(new))
		for _, v := range new {
			config[attr] = append(config[attr].([]any), v)
			elems = append(elems, cty.StringVal(v))
		}
		switch at := ty.AttributeType(attr); {
		case len(elems) == 0 && at.IsSetType():
			raw[attr] = cty.SetValEmpty(cty.String)
		case len(elems) == 0:
			raw[attr] = cty.ListValEmpty(cty.String)
		case at.IsSetType():
			raw[attr] = cty.SetVal(elems)
		default:
			raw[attr] = cty.ListVal(elems)
		}
	}
	state := d.State()
	state.RawConfig = rawConfigFor(r, raw)
	diff, err := schema.InternalMap(r.Schema).Diff(context.Background(), state,
		terraform.NewResourceConfigRaw(config), nil, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if diff == nil {
		return false
	}
	// Only the attribute itself: a default of another one is a change too.
	for k := range diff.Attributes {
		if strings.HasPrefix(k, attr+".") {
			return true
		}
	}
	return false
}

func TestContainerTmpfsMountEqual(t *testing.T) {
	for _, c := range []struct {
		old, new string
		want     bool
	}{
		{"/tmp:67108864:01777", "/tmp:64M:01777", true},
		{"/tmp:67108864:01777", "/tmp:64M", true},
		{"/tmp:67108864:01777", "/tmp", true},
		{"/run:65536:03361", "/run:64k", true},
		{"/tmp:67108864:03361", "/tmp:64M:1777", true}, // without a 0 the mode is decimal
		{"/tmp:67108864:01777", "/tmp:64M:1777", false},
		{"/tmp:67108864:01777", "/tmp:32M:01777", false},
		{"/tmp:67108864:01777", "/run:64M:01777", false},
	} {
		if got := containerTmpfsMountEqual(c.old, c.new); got != c.want {
			t.Errorf("containerTmpfsMountEqual(%q, %q) = %v, want %v", c.old, c.new, got, c.want)
		}
	}
}

// A list and a set inside a block, written and read back.
func TestNestedLists(t *testing.T) {
	s := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/test/resource"),
		MetaId:           PropId(Id),
		"output": {Type: schema.TypeList, Optional: true, MaxItems: 1, Elem: &schema.Resource{Schema: map[string]*schema.Schema{
			"order": {Type: schema.TypeList, Optional: true, Elem: ListElem()},
			"set":   {Type: schema.TypeSet, Optional: true, Elem: ListElem()},
		}}},
	}
	r := &schema.Resource{Schema: s}
	d := r.TestResourceData()
	d.SetId("*1")
	item := MikrotikItem{".id": "*1", "output.order": "b,a", "output.set": ""}
	if err := MikrotikResourceDataToTerraform(item, s, d); err != nil {
		t.Fatal(err)
	}
	if got, want := d.Get("output.0.order"), []any{"b", "a"}; !reflect.DeepEqual(got, want) {
		t.Errorf("order: got %#v, want %#v", got, want)
	}
	if got := d.Get("output.0.set").(*schema.Set).Len(); got != 0 {
		t.Errorf("the empty set has %d elements", got)
	}

	output := cty.ListVal([]cty.Value{cty.ObjectVal(map[string]cty.Value{
		"order": cty.ListVal([]cty.Value{cty.StringVal("b"), cty.StringVal("a")}),
		"set":   cty.SetValEmpty(cty.String),
	})})
	state := d.State()
	state.RawConfig = rawConfigFor(r, map[string]cty.Value{"output": output})
	got, _ := TerraformResourceDataToMikrotik(s, r.Data(state))
	if got["output.order"] != "b,a" {
		t.Errorf("written: %#v", got)
	}
}

// An emptied set of MetaSetUnsetFields is unset; MetaRevokeFields sends the
// removed values with "!".
func TestEmptySetIsUnset(t *testing.T) {
	s := map[string]*schema.Schema{
		MetaResourcePath:   PropResourcePath("/test/resource"),
		MetaId:             PropId(Id),
		MetaSetUnsetFields: PropSetUnsetFields("cleared"),
		MetaRevokeFields:   PropRevokeFields("policy"),
		"cleared":          {Type: schema.TypeSet, Optional: true, Elem: ListElem()},
		"policy":           {Type: schema.TypeSet, Optional: true, Elem: ListElem()},
	}
	state := map[string]string{"id": "*1", "cleared.#": "1", "policy.#": "2"}
	hash := schema.HashSchema(ListElem())
	state[fmt.Sprintf("cleared.%d", hash("a"))] = "a"
	state[fmt.Sprintf("policy.%d", hash("read"))] = "read"
	state[fmt.Sprintf("policy.%d", hash("api"))] = "api"
	d, err := schema.InternalMap(s).Data(&terraform.InstanceState{ID: "*1", Attributes: state}, &terraform.InstanceDiff{
		Attributes: map[string]*terraform.ResourceAttrDiff{
			"cleared.#":                            {Old: "1", New: "0"},
			fmt.Sprintf("cleared.%d", hash("a")):   {Old: "a", NewRemoved: true},
			"policy.#":                             {Old: "2", New: "1"},
			fmt.Sprintf("policy.%d", hash("read")): {Old: "read", NewRemoved: true},
		},
		RawConfig: rawConfigFor(&schema.Resource{Schema: s}, map[string]cty.Value{
			"cleared": cty.SetValEmpty(cty.String), "policy": cty.SetVal([]cty.Value{cty.StringVal("api")})}),
	})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := TerraformResourceDataToMikrotik(s, d)
	if _, ok := got["!cleared"]; !ok {
		t.Errorf("no unset of the empty set: %#v", got)
	}
	policy := strings.Split(got["policy"], ",")
	slices.Sort(policy)
	if want := []string{"!read", "api"}; !slices.Equal(policy, want) {
		t.Errorf("policy: got %q, want %q", policy, want)
	}
}

// A new rule with an empty list has no matcher in each firewall menu: RouterOS keeps an empty one that it is sent.
func TestNewRuleWithEmptyLists(t *testing.T) {
	for name, r := range testAccProvider.ResourcesMap {
		if _, ok := r.Schema[MetaNegatedFields]; !ok || !strings.Contains(r.Schema[MetaResourcePath].Default.(string), "/firewall/") {
			continue
		}
		config, diff := map[string]cty.Value{}, map[string]*terraform.ResourceAttrDiff{}
		for attr := range loadSkipFields(r.Schema[MetaNegatedFields].Default.(string)) {
			config[attr] = cty.ListValEmpty(cty.String)
			if r.Schema[attr].Type == schema.TypeSet {
				config[attr] = cty.SetValEmpty(cty.String)
			}
			diff[attr+".#"] = &terraform.ResourceAttrDiff{Old: "", New: "0"}
		}
		if len(config) == 0 {
			t.Errorf("%s: no lists", name)
		}
		d, err := schema.InternalMap(r.Schema).Data(nil, &terraform.InstanceDiff{Attributes: diff, RawConfig: rawConfigFor(r, config)})
		if err != nil {
			t.Fatal(err)
		}
		item, _ := TerraformResourceDataToMikrotik(r.Schema, d)
		for attr := range config {
			if v, ok := item[SnakeToKebab(attr)]; ok {
				t.Errorf("%s: sends %s = %q", name, attr, v)
			}
		}
	}
}

// An empty list in a new item of a generated resource sends nothing, and one that empties the list of an item is sent.
func TestQuietLists(t *testing.T) {
	seen := 0
	for name, function := range generatedResources {
		r := function()
		for _, field := range generatedQuietLists[r.Schema[MetaResourcePath].Default.(string)] {
			attr := "" // l1_redistribute is l1.redistribute there
			for a, f := range attributeFields(r.Schema) {
				if f == field {
					attr = a
				}
			}
			seen++
			if attr == "" {
				t.Errorf("%s has no %s", name, field)
				continue
			}
			empty := cty.ListValEmpty(cty.String)
			if r.Schema[attr].Type == schema.TypeSet {
				empty = cty.SetValEmpty(cty.String)
			}
			for _, id := range []string{"", "*1"} {
				d, err := schema.InternalMap(r.Schema).Data(&terraform.InstanceState{ID: id, Attributes: map[string]string{"id": id, attr + ".#": "0"}},
					&terraform.InstanceDiff{Attributes: map[string]*terraform.ResourceAttrDiff{attr + ".#": {Old: "1", New: "0"}},
						RawConfig: rawConfigFor(r, map[string]cty.Value{attr: empty})})
				if err != nil {
					t.Fatal(err)
				}
				item, _ := TerraformResourceDataToMikrotik(r.Schema, d)
				_, set := item[field]
				_, unset := item["!"+field]
				if (set || unset) != (id != "") {
					t.Errorf("%s with the ID %q: sent %#v for an empty %s", name, id, item, attr)
				}
			}
		}
	}
	if seen == 0 {
		t.Error("no list")
	}
}

// A removed number of MetaSetUnsetFields is unset, and a 0 of the
// configuration is sent.
func TestRemovedNumberIsUnset(t *testing.T) {
	r := ResourceInterfaceBridgeFilter()
	for _, attr := range []string{"arp_hardware_type", "ingress_priority", "vlan_id", "vlan_priority"} {
		for _, tt := range []struct {
			name, field, value string
			diff               *terraform.ResourceAttrDiff
			config             cty.Value
		}{
			{"removed", "!", "", &terraform.ResourceAttrDiff{Old: "5", NewRemoved: true}, cty.NullVal(cty.Number)},
			{"0", "", "0", &terraform.ResourceAttrDiff{Old: "5", New: "0"}, cty.NumberIntVal(0)},
		} {
			config := map[string]cty.Value{"action": cty.StringVal("accept"), "chain": cty.StringVal("forward"), attr: tt.config}
			d, err := schema.InternalMap(r.Schema).Data(
				&terraform.InstanceState{ID: "*1", Attributes: map[string]string{
					"id": "*1", "action": "accept", "chain": "forward", attr: "5"}},
				&terraform.InstanceDiff{Attributes: map[string]*terraform.ResourceAttrDiff{attr: tt.diff}, RawConfig: rawConfigFor(r, config)})
			if err != nil {
				t.Fatal(err)
			}
			item, _ := TerraformResourceDataToMikrotik(r.Schema, d)
			field := SnakeToKebab(attr)
			_, set := item[field]
			_, unset := item["!"+field]
			if got, ok := item[tt.field+field]; !ok || got != tt.value || set && unset {
				t.Errorf("%s, %s: sent %#v", attr, tt.name, item)
			}
		}
	}
}

// testCheckList checks the values of a list in the state, testCheckSet those of
// a set, in any order. No values: the attribute is empty or missing.
func testCheckList(address, attr string, want ...string) resource.TestCheckFunc {
	return testCheckValues(address, attr, want, false)
}

func testCheckSet(address, attr string, want ...string) resource.TestCheckFunc {
	return testCheckValues(address, attr, want, true)
}

func testCheckValues(address, attr string, want []string, sorted bool) resource.TestCheckFunc {
	want = slices.Clone(want)
	return func(s *tfstate.State) error {
		rs, ok := s.RootModule().Resources[address]
		if !ok || rs.Primary == nil {
			return fmt.Errorf("%s is not in the state", address)
		}
		var got []string
		for i := 0; ; i++ {
			v, ok := rs.Primary.Attributes[fmt.Sprintf("%s.%d", attr, i)]
			if !ok {
				break
			}
			got = append(got, v)
		}
		if sorted {
			slices.Sort(got)
			slices.Sort(want)
		}
		if !slices.Equal(got, want) {
			return fmt.Errorf("%s: %s = %q, want %q", address, attr, got, want)
		}
		return nil
	}
}

// testCheckRouterItemValues is testCheckRouterItemAttr for a list whose order
// does not matter.
func testCheckRouterItemValues(name, resourcePath, attr string, want ...string) resource.TestCheckFunc {
	return func(s *tfstate.State) error {
		var item MikrotikItem
		if err := testCheckResourceExists(name, resourcePath, &item)(s); err != nil {
			return err
		}
		var got []string
		if item[attr] != "" {
			got = strings.Split(item[attr], ",")
		}
		slices.Sort(got)
		w := slices.Sorted(slices.Values(want))
		if !slices.Equal(got, w) {
			return fmt.Errorf("%s: RouterOS reports %s = %q, want %q", name, attr, got, w)
		}
		return nil
	}
}

// testAccListUpgradeFromRelease creates a resource with testAccLastRelease and
// config, in which the lists are strings, and plans newConfig, in which they
// are lists, with the provider under test: nothing changes. changedConfig is
// then applied, which also saves the upgraded state for the destroy.
func testAccListUpgradeFromRelease(t *testing.T, path, resourceType, config, newConfig, changedConfig string,
	check resource.TestCheckFunc) {
	// As in testAccStateUpgradeFromRelease.
	t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "forthal")
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				CheckDestroy: testCheckResourceDestroy(path, resourceType),
				Steps: []resource.TestStep{
					{
						ExternalProviders: map[string]resource.ExternalProvider{
							"routeros": {Source: "forthal/routeros", VersionConstraint: testAccLastRelease},
						},
						Config: config,
					},
					testAccStepNoChange(newConfig),
					{
						ProtoV5ProviderFactories: testAccProviderFactories,
						Config:                   changedConfig,
						Check:                    check,
					},
				},
			})
		})
	}
}
