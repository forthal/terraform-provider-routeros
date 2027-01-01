package routeros

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// itemValues has the values of an item, as those a resource will have.
func itemValues(item MikrotikItem) func(field string) (string, []string) {
	return func(field string) (string, []string) { return field, strings.Split(item[field], ",") }
}

// fromExport are the entries of clearingWays without a line in clearedMenus: the
// export of a router leaves the value out, so it is the default.
var fromExport = map[string][]string{}

// fromTraffic are more of them: a new item does not report the field, and with
// the value it does the same as without. The test that shows it is in the comment.
var fromTraffic = map[string][]string{
	"/interface/bridge/filter": {"passthrough"}, // TestAccBridgeFilterPassthrough
	// 7.26 converts them, and reports only what it made of them.
	"/user-manager/user/group": {"inner-auths", "outer-auths"}, // TestAccUserManagerUserGroupTest_innerOuterAuths
}

// The own parts of the generator have words for what sends nothing, and a way of these tables is a value that is sent.
func TestClearingWaysAreValues(t *testing.T) {
	for _, table := range []map[string]map[string][]string{clearingWays, assumedWays} {
		for path, ways := range table {
			for _, word := range []string{"depends", "hidden", "keep", "never", "old", "unknown"} {
				if fields := ways[word]; fields != nil {
					t.Errorf("%s: %q would be sent to clear %v", path, word, fields)
				}
			}
		}
	}
}

// clearingWays, neededWith and neverCleared say the same as what the routers did.
func TestClearingRules(t *testing.T) {
	defer func(v string) { RouterOSVersion = v }(RouterOSVersion)
	RouterOSVersion = "7.25.3" // 7.26 has an unset for more fields
	// What an item has that was added without the field, by "make schema-probe".
	added, err := os.ReadFile("../tools/schema_changes/added/7.25.3.txt")
	if err != nil {
		t.Fatal(err)
	}
	measured := map[string][]string{}
	for _, menu := range clearedMenus {
		for line := range strings.Lines(menu.fields) {
			args, way, ok := strings.Cut(strings.TrimSpace(line), " | ")
			if !ok || way == "?" {
				continue
			}
			way = clearWay(t, way)
			field, _, _ := strings.Cut(args, "=")
			measured[menu.path] = append(measured[menu.path], field)
			item := maps.Clone(menu.item)
			if item == nil {
				item = MikrotikItem{}
			}
			if v, ok := item[field]; ok && v == way && !strings.Contains(string(added), fmt.Sprintf("\n%s %s default=%s\n", menu.path, field, map[string]string{"yes": "true", "no": "false"}[v])) {
				t.Errorf("%s %s: the item has it as %s, so that this is no proof that a new item has it", menu.path, field, way)
			}
			if v := menu.unreported[field]; v != "" && v != way {
				t.Errorf("%s %s: a new item has %s, and %s is to clear it", menu.path, field, v, way)
			}
			maps.Copy(item, parseUnsettableFields(t, args)[field])
			got := clearingOfField(menu.path, field, itemValues(item))
			want := clearing{key: field, value: way}
			switch way {
			case "unset":
				want = clearing{key: "!" + field}
			case "empty":
				want = clearing{key: field}
			case "as default-" + field: // Another value on each item.
				if got.key != "" {
					t.Errorf("%s %s: %+v, and no one value is the default of every item", menu.path, field, got)
				}
				continue
			case "action", "required", "never":
				if got.key != "" || got.refused == "" || strings.HasPrefix(got.refused, notMeasured) {
					t.Errorf("%s %s: %+v, want an error: nothing clears it", menu.path, field, got)
				}
				continue
			}
			if got != want {
				t.Errorf("%s %s: %+v, want %+v", menu.path, field, got, want)
			}
		}
	}
	seen := map[string]string{}
	each := func(rules map[string]map[string][]string, check func(path, field string)) {
		for path, ways := range rules {
			for way, fields := range ways {
				for _, field := range fields {
					if other, ok := seen[path+" "+field]; ok {
						t.Errorf("%s %s is there twice: %s and %s", path, field, other, way)
					}
					seen[path+" "+field] = way
					check(path, field)
				}
			}
		}
	}
	each(clearingWays, func(path, field string) {
		if !slices.Contains(measured[path], field) && !slices.Contains(fromExport[path], field) && !slices.Contains(fromTraffic[path], field) {
			t.Errorf("%s %s: no line in clearedMenus", path, field)
		}
	})
	each(assumedWays, func(path, field string) {
		// What an own part of the generator says by hand stays here: clearingWays has only what the probe found.
		byHand := slices.Contains(generatedAssumedWays[path][seen[path+" "+field]], field)
		if slices.Contains(measured[path], field) && !byHand {
			t.Errorf("%s %s: it was measured, so it belongs in clearingWays", path, field)
		}
	})
	for path, fields := range unsetIsNotNew {
		for field := range fields {
			if !slices.Contains(measured[path], field) {
				t.Errorf("%s %s: no line in clearedMenus", path, field)
			}
			inSchema := slices.ContainsFunc(slices.Collect(maps.Values(Provider().ResourcesMap)), func(r *schema.Resource) bool {
				meta := r.Schema[MetaSetUnsetFields]
				if meta == nil || r.Schema[MetaResourcePath].Default != path {
					return false
				}
				_, ok := loadSkipFields(meta.Default.(string))[KebabToSnake(field)]
				return ok
			})
			if !slices.Contains(unsettableFields[path], field) && !inSchema {
				t.Errorf("%s %s: RouterOS cannot unset it, so it belongs in clearingWays", path, field)
			}
		}
	}
	for path, fields := range neededWith {
		for field := range fields {
			if !slices.ContainsFunc(neededCases, func(n neededCase) bool { return n.path == path && slices.Contains(n.fields, field) }) {
				t.Errorf("%s %s: no line in neededCases", path, field)
			}
		}
	}
}

// What clears the port of a WireGuard client depends on the release, and nobody
// guesses it.
func TestClearingByRelease(t *testing.T) {
	defer func(v string) { RouterOSVersion = v }(RouterOSVersion)
	for version, want := range map[string]clearing{
		"7.24.8":  {key: "client-listen-port", value: "0"},
		"7.25":    {key: "!client-listen-port"},
		"7.25.3":  {key: "!client-listen-port"},
		"7.26rc4": {key: "!client-listen-port"},
		"":        {refused: "What clears it depends on the release of RouterOS, and the provider does not know the one of this router."},
	} {
		RouterOSVersion = version
		if got := clearingOf(ResourceInterfaceWireguardPeer().Schema, "client_listen_port", cty.NullVal(cty.DynamicPseudoType)); got != want {
			t.Errorf("%q: %+v, want %+v", version, got, want)
		}
	}
}

// The rules by the names and values of a resource.
func TestClearingOf(t *testing.T) {
	defer func(v string) { RouterOSVersion = v }(RouterOSVersion)
	RouterOSVersion = "7.25.3"
	str, list := cty.StringVal, func(v ...string) cty.Value {
		values := []cty.Value{}
		for _, v := range v {
			values = append(values, cty.StringVal(v))
		}
		return cty.SetVal(values)
	}
	for name, tt := range map[string]struct {
		resource, attribute string
		planned             map[string]cty.Value // the rest is null
		want                clearing             // with a part of refused
	}{
		"comment":          {"routeros_radius", "comment", nil, clearing{key: "comment"}},
		"name of a share":  {"routeros_disk", "iscsi_server_iqn", map[string]cty.Value{"iscsi_export": cty.True}, clearing{refused: `while iscsi_export is "true"`, or: "Or change iscsi_export, too."}},
		"share is off":     {"routeros_disk", "iscsi_server_iqn", map[string]cty.Value{"iscsi_export": cty.False}, clearing{}},
		"no share":         {"routeros_disk", "nvme_tcp_server_nqn", nil, clearing{}},
		"another share":    {"routeros_disk", "iscsi_server_iqn", map[string]cty.Value{"nvme_tcp_export": cty.True}, clearing{}},
		"share unknown":    {"routeros_disk", "nvme_tcp_server_nqn", map[string]cty.Value{"nvme_tcp_export": cty.UnknownVal(cty.Bool)}, clearing{undecided: true}},
		"unset":            {"routeros_wifi_security", "sae_pwe", nil, clearing{key: "!sae-pwe"}},
		"no unset in 7.25": {"routeros_interface_wireguard_peer", "client_dns", nil, clearing{key: "client-dns"}},
		"a new item has another value than after an unset": {"routeros_interface_gre", "keepalive", nil,
			clearing{key: "keepalive", value: "10s,10"}},
		"the same, in MetaSetUnsetFields": {"routeros_interface_ipipv6", "keepalive", nil,
			clearing{key: "keepalive", value: "10s,10"}},
		"a new item has the value of another one": {"routeros_routing_bgp_connection", "as", nil,
			clearing{refused: "takes the AS number of its instance", or: "Or write the AS number of the instance into it."}},
		"methods of a user group": {"routeros_user_manager_user_group", "inner_auths", nil, clearing{key: "inner-auths"}},
		"default":                 {"routeros_ip_dhcp_server", "conflict_detection", nil, clearing{key: "conflict-detection", value: "yes"}},
		"argument of a write":     {"routeros_ip_firewall_filter", "place_before", nil, clearing{}},
		"of the provider":         {"routeros_system_script", "launch_trigger", nil, clearing{}},
		"needed for no value that has a default": {"routeros_ip_dns_record", "address", nil,
			clearing{refused: "while type is not set", or: "Or change type, too."}},
		"never":                 {"routeros_system_led", "leds", nil, clearing{refused: "no way to clear it", or: "Or name other LEDs."}},
		"not measured":          {"routeros_interface_lte", "band", nil, clearing{refused: notMeasured}},
		"assumed":               {"routeros_interface_ethernet_switch", "cpu_flow_control", nil, clearing{key: "cpu-flow-control", value: "yes"}},
		"on purpose":            {"routeros_system_user", "password", nil, clearing{refused: "without a password"}},
		"gone":                  {"routeros_ip_ssh_server", "allow_none_crypto", nil, clearing{}},
		"by the prefix, 64":     {"routeros_ipv6_address", "advertise", map[string]cty.Value{"address": str("2001:db8::1/64")}, clearing{key: "advertise", value: "yes"}},
		"by the prefix, 128":    {"routeros_ipv6_address", "advertise", map[string]cty.Value{"address": str("2001:db8::1/128")}, clearing{key: "advertise", value: "no"}},
		"by the prefix, 6":      {"routeros_ipv6_address", "advertise", map[string]cty.Value{"address": str("2001:db8::1/6")}, clearing{key: "advertise", value: "no"}},
		"by the prefix, none":   {"routeros_ipv6_address", "advertise", map[string]cty.Value{"address": str("2001:db8::1")}, clearing{refused: "address has none", or: "Or write the prefix length into address, too."}},
		"by the prefix, unread": {"routeros_ipv6_address", "advertise", nil, clearing{refused: "address has none", or: "Or write the prefix length into address, too."}},
		"needed": {"routeros_ip_firewall_filter", "reject_with", map[string]cty.Value{"action": str("reject")},
			clearing{refused: `while action is "reject"`, or: "Or change action, too."}},
		"not needed": {"routeros_ip_firewall_filter", "reject_with", map[string]cty.Value{"action": str("accept")}, clearing{}},
		"not known": {"routeros_ip_firewall_filter", "reject_with", map[string]cty.Value{"action": cty.UnknownVal(cty.String)},
			clearing{undecided: true}},
		"by the prefix, not known": {"routeros_ipv6_address", "advertise", map[string]cty.Value{"address": cty.UnknownVal(cty.String)},
			clearing{key: "advertise", value: "yes", undecided: true}},
		"needed for no value": {"routeros_ip_dns_record", "name", nil, clearing{refused: "while regexp is not set", or: "Or set regexp instead."}},
		"needed for one of a list": {"routeros_ipv6_dhcp_client", "pool_name", map[string]cty.Value{"request": list("address", "prefix")},
			clearing{refused: `while request has "prefix"`, or: "Or change request, too."}},
		"not needed for a list": {"routeros_ipv6_dhcp_client", "pool_name", map[string]cty.Value{"request": list("address")},
			clearing{key: "pool-name"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := testAccProvider.ResourcesMap[tt.resource]
			planned := map[string]cty.Value{}
			for name, typ := range r.CoreConfigSchema().ImpliedType().AttributeTypes() {
				planned[name] = cty.NullVal(typ)
			}
			maps.Copy(planned, tt.planned)
			got := clearingOf(r.Schema, tt.attribute, cty.ObjectVal(planned))
			if got.key != tt.want.key || got.value != tt.want.value || got.or != tt.want.or || got.undecided != tt.want.undecided || (got.refused == "") != (tt.want.refused == "") ||
				!strings.Contains(got.refused, tt.want.refused) {
				t.Errorf("%+v, want %+v", got, tt.want)
			}
		})
	}
}

// neededCase is an item with fields that it needs, and a change after which it
// does not need them any more.
type neededCase struct {
	path   string
	needs  []unsettableNeed
	item   MikrotikItem
	change MikrotikItem
	fields []string
	// empties is why an empty value does not clear the field although RouterOS takes it.
	empties string
}

var neededCases = []neededCase{
	{path: "/disk", item: MikrotikItem{"type": "ramdisk", "ramdisk-size": "4194304", "slot": "t065", "iscsi-export": "true", "iscsi-server-iqn": "iqn.2000-02.com.mikrotik:t065"},
		change: MikrotikItem{"iscsi-export": "false"}, fields: []string{"iscsi-server-iqn"}, empties: "a new disk has a name, and this one has none"},
	{path: "/disk", item: MikrotikItem{"type": "ramdisk", "ramdisk-size": "4194304", "slot": "t065", "nvme-tcp-export": "true", "nvme-tcp-server-nqn": "nqn.2000-02.com.mikrotik:t065"},
		change: MikrotikItem{"nvme-tcp-export": "false"}, fields: []string{"nvme-tcp-server-nqn"}, empties: "the same"},
	{path: "/interface/bridge/nat", item: MikrotikItem{"chain": "t068", "action": "set-priority", "new-priority": "3", "disabled": "yes"},
		change: MikrotikItem{"action": "accept"}, fields: []string{"new-priority"}},
	{path: "/interface/bridge/nat", item: MikrotikItem{"chain": "dstnat", "action": "arp-reply", "mac-protocol": "arp", "to-arp-reply-mac-address": "02:00:00:00:00:01", "disabled": "yes"},
		change: MikrotikItem{"action": "accept"}, fields: []string{"to-arp-reply-mac-address"}},
	{path: "/interface/bridge/nat", item: MikrotikItem{"chain": "dstnat", "action": "dst-nat", "to-dst-mac-address": "02:00:00:00:00:01", "disabled": "yes"},
		change: MikrotikItem{"action": "accept"}, fields: []string{"to-dst-mac-address"}},
	{path: "/interface/bridge/nat", item: MikrotikItem{"chain": "srcnat", "action": "src-nat", "to-src-mac-address": "02:00:00:00:00:01", "disabled": "yes"},
		change: MikrotikItem{"action": "accept"}, fields: []string{"to-src-mac-address"}},
	{path: "/interface/l2tp-client", item: MikrotikItem{"name": "t070", "connect-to": "192.0.2.1", "user": "u", "disabled": "yes",
		"l2tp-proto-version": "l2tpv3-udp", "l2tpv3-circuit-id": "t070"},
		change: MikrotikItem{"l2tp-proto-version": "l2tpv2"}, fields: []string{"l2tpv3-circuit-id"}},
	{path: "/ip/dns/forwarders", item: MikrotikItem{"name": "t070", "dns-servers": "192.0.2.1", "disabled": "yes"},
		change: MikrotikItem{"doh-servers": "https://192.0.2.1/dns-query"}, fields: []string{"dns-servers"}},
	{path: "/ip/dns/static", item: MikrotikItem{"name": "t070.example", "address": "192.0.2.1", "disabled": "yes"},
		change: MikrotikItem{"type": "CNAME", "cname": "t070b.example"}, fields: []string{"address"}},
	{path: "/ip/dns/static", item: MikrotikItem{"name": "t070.example", "type": "CNAME", "cname": "t070b.example", "disabled": "yes"},
		change: MikrotikItem{"type": "A", "address": "192.0.2.1"}, fields: []string{"cname"}},
	{path: "/ip/dns/static", item: MikrotikItem{"name": "t070.example", "type": "FWD", "forward-to": "192.0.2.3", "disabled": "yes"},
		change: MikrotikItem{"type": "A", "address": "192.0.2.1"}, fields: []string{"forward-to"}},
	{path: "/ip/dns/static", item: MikrotikItem{"name": "t070.example", "type": "MX", "mx-exchange": "t070b.example", "mx-preference": "1", "disabled": "yes"},
		change: MikrotikItem{"type": "A", "address": "192.0.2.1"}, fields: []string{"mx-exchange"}},
	{path: "/ip/dns/static", item: MikrotikItem{"name": "t070.example", "type": "NS", "ns": "t070b.example", "disabled": "yes"},
		change: MikrotikItem{"type": "A", "address": "192.0.2.1"}, fields: []string{"ns"}},
	{path: "/ip/dns/static", item: MikrotikItem{"name": "t070.example", "type": "SRV", "srv-target": "t070b.example", "disabled": "yes"},
		change: MikrotikItem{"type": "A", "address": "192.0.2.1"}, fields: []string{"srv-target"}},
	{path: "/ip/dns/static", item: MikrotikItem{"name": "t070.example", "address": "192.0.2.1", "disabled": "yes"},
		change: MikrotikItem{"regexp": "t070"}, fields: []string{"name"}},
	{path: "/ip/dns/static", item: MikrotikItem{"regexp": "t070", "address": "192.0.2.1", "disabled": "yes"},
		change: MikrotikItem{"name": "t070.example"}, fields: []string{"regexp"}},
	{path: "/ip/firewall/filter", item: MikrotikItem{"chain": "t070", "action": "reject", "reject-with": "icmp-admin-prohibited", "disabled": "yes"},
		change: MikrotikItem{"action": "accept"}, fields: []string{"reject-with"}},
	{path: "/ip/firewall/mangle", item: MikrotikItem{"chain": "prerouting", "action": "change-mss", "new-mss": "1300", "protocol": "tcp", "tcp-flags": "syn", "disabled": "yes"},
		change: MikrotikItem{"action": "accept"}, fields: []string{"new-mss"}},
	{path: "/ip/firewall/mangle", item: MikrotikItem{"chain": "prerouting", "action": "set-priority", "new-priority": "1", "disabled": "yes"},
		change: MikrotikItem{"action": "accept"}, fields: []string{"new-priority"}},
	{path: "/ip/firewall/mangle", needs: []unsettableNeed{{"/routing/table", MikrotikItem{"name": "t070", "fib": ""}}},
		item:   MikrotikItem{"chain": "prerouting", "action": "mark-routing", "new-routing-mark": "t070", "disabled": "yes"},
		change: MikrotikItem{"action": "accept"}, fields: []string{"new-routing-mark"}},
	{path: "/ip/firewall/mangle", item: MikrotikItem{"chain": "prerouting", "action": "change-ttl", "new-ttl": "set:5", "disabled": "yes"},
		change: MikrotikItem{"action": "accept"}, fields: []string{"new-ttl"}},
	{path: "/ip/firewall/mangle", item: MikrotikItem{"chain": "prerouting", "action": "route", "route-dst": "192.0.2.1", "disabled": "yes"},
		change: MikrotikItem{"action": "accept"}, fields: []string{"route-dst"}},
	{path: "/ip/firewall/nat", item: MikrotikItem{"chain": "t070", "action": "same", "to-addresses": "192.0.2.0/24", "same-not-by-dst": "yes", "disabled": "yes"},
		change: MikrotikItem{"action": "accept"}, fields: []string{"same-not-by-dst"}},
	{path: "/ip/ipsec/identity", needs: ikev2Peer, item: MikrotikItem{"peer": "t070", "secret": "t070", "disabled": "yes"},
		change: MikrotikItem{"auth-method": "eap", "eap-methods": "eap-mschapv2", "username": "t070", "password": "t070"}, fields: []string{"secret"}},
	{path: "/ip/ipsec/identity", needs: append(slices.Clone(ikev2Peer), unsettableNeed{"/certificate", MikrotikItem{"name": "t070", "common-name": "t070", "key-size": "prime256v1"}}),
		item:   MikrotikItem{"peer": "t070", "auth-method": "digital-signature", "certificate": "t070", "disabled": "yes"},
		change: MikrotikItem{"auth-method": "pre-shared-key", "secret": "t070"}, fields: []string{"certificate"}},
	{path: "/ip/ipsec/identity", needs: []unsettableNeed{
		{"/ip/ipsec/peer", MikrotikItem{"name": "t070", "address": "192.0.2.1/32", "exchange-mode": "main", "disabled": "yes"}},
		{"/ip/ipsec/key/rsa", MikrotikItem{"name": "t070", "key-size": "2048"}},
	},
		item:   MikrotikItem{"peer": "t070", "auth-method": "rsa-key", "key": "t070", "remote-key": "t070", "disabled": "yes"},
		change: MikrotikItem{"auth-method": "pre-shared-key", "secret": "t070"}, fields: []string{"key", "remote-key"}},
	{path: "/ip/ipsec/identity", needs: []unsettableNeed{{"/ip/ipsec/peer", MikrotikItem{"name": "t070", "address": "192.0.2.1/32", "exchange-mode": "main", "disabled": "yes"}}},
		item:   MikrotikItem{"peer": "t070", "auth-method": "pre-shared-key-xauth", "secret": "t070", "username": "t070", "password": "t070", "disabled": "yes"},
		change: MikrotikItem{"auth-method": "pre-shared-key"}, fields: []string{"username", "password"}},
	{path: "/ipv6/dhcp-client", item: MikrotikItem{"interface": "ether4", "request": "address,prefix", "pool-name": "t070", "disabled": "yes"},
		change: MikrotikItem{"request": "address"}, fields: []string{"pool-name"}},
	{path: "/ipv6/firewall/filter", item: MikrotikItem{"chain": "t070", "action": "reject", "reject-with": "icmp-admin-prohibited", "disabled": "yes"},
		change: MikrotikItem{"action": "accept"}, fields: []string{"reject-with"}},
	{path: "/ipv6/firewall/mangle", item: MikrotikItem{"chain": "prerouting", "action": "change-dscp", "new-dscp": "5", "disabled": "yes"},
		change: MikrotikItem{"action": "accept"}, fields: []string{"new-dscp"}},
	{path: "/ipv6/firewall/mangle", item: MikrotikItem{"chain": "prerouting", "action": "change-hop-limit", "new-hop-limit": "set:5", "disabled": "yes"},
		change: MikrotikItem{"action": "accept"}, fields: []string{"new-hop-limit"}},
	{path: "/ipv6/firewall/mangle", item: MikrotikItem{"chain": "prerouting", "action": "change-mss", "new-mss": "1300", "protocol": "tcp", "tcp-flags": "syn", "disabled": "yes"},
		change: MikrotikItem{"action": "accept"}, fields: []string{"new-mss"}},
	{path: "/ipv6/firewall/mangle", item: MikrotikItem{"chain": "prerouting", "action": "set-priority", "new-priority": "1", "disabled": "yes"},
		change: MikrotikItem{"action": "accept"}, fields: []string{"new-priority"}},
	{path: "/ipv6/firewall/mangle", needs: []unsettableNeed{{"/routing/table", MikrotikItem{"name": "t070", "fib": ""}}},
		item:   MikrotikItem{"chain": "prerouting", "action": "mark-routing", "new-routing-mark": "t070", "disabled": "yes"},
		change: MikrotikItem{"action": "accept"}, fields: []string{"new-routing-mark"}},
	{path: "/system/logging/action", needs: []unsettableNeed{{"/system/script", MikrotikItem{"name": "t070", "source": "#"}}},
		item:   MikrotikItem{"name": "t070", "target": "script", "script": "t070"},
		change: MikrotikItem{"target": "memory"}, fields: []string{"script"}},
}

var ikev2Peer = []unsettableNeed{{"/ip/ipsec/peer", MikrotikItem{"name": "t070", "address": "192.0.2.1/32", "exchange-mode": "ike2", "disabled": "yes"}}}

// The fields of neededWith: an empty value does not clear them, or an update
// fails, while they are needed. With the change, the rules clear them.
func TestAccClearNeededFields(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	testWithClients(t, func(t *testing.T, c Client) {
		for _, tt := range neededCases {
			t.Run(strings.ReplaceAll(tt.path[1:], "/", ".")+", "+strings.Join(tt.fields, " and "), func(t *testing.T) {
				for _, need := range tt.needs {
					id := testAddItem(t, c, need.path, need.item)
					if need.path == "/certificate" {
						testSign(t, c, id)
					}
				}
				id := &ItemId{Id, testAddItem(t, c, tt.path, tt.item)}
				read := func(field string) string {
					res, err := ReadItems(id, tt.path, c)
					if err != nil || len(*res) != 1 {
						t.Fatalf("reading %s: %v", tt.path, err)
					}
					return (*res)[0][field]
				}
				after, update := maps.Clone(tt.item), maps.Clone(tt.change)
				maps.Copy(after, tt.change)
				for _, field := range tt.fields {
					if got := clearingOfField(tt.path, field, itemValues(tt.item)); got.refused == "" {
						t.Errorf("%s: %+v, want an error while the item needs it", field, got)
					}
					_, err := UpdateItem(id, tt.path, MikrotikItem{field: ""}, c)
					if now := read(field); err == nil && now == "" && tt.empties == "" {
						t.Errorf("an empty value clears %s: it is not needed", field)
					}
					if _, err := UpdateItem(id, tt.path, MikrotikItem{field: tt.item[field]}, c); err != nil {
						t.Fatal(err)
					}
					delete(after, field)
				}
				for _, field := range tt.fields {
					c := clearingOfField(tt.path, field, itemValues(after))
					if c.refused != "" {
						t.Fatalf("%s: %s", field, c.refused)
					}
					if c.key != "" {
						update[c.key] = c.value
					}
				}
				if _, err := UpdateItem(id, tt.path, update, c); err != nil {
					t.Fatalf("%v: %v", update, err)
				}
				for _, field := range tt.fields {
					if now := read(field); now != "" {
						t.Errorf("%s is %q after %v", field, now, update)
					}
				}
			})
		}
	})
}

// What clears a field that has its default by another one depends on that one, as for
// a field of neededWith.
func TestRemovalOfDepends(t *testing.T) {
	want := map[string]map[string]bool{}
	for path, fields := range neededWith {
		want[path] = map[string]bool{}
		for field := range fields {
			want[path][field] = true
		}
	}
	for path, fields := range defaultBy {
		if want[path] == nil {
			want[path] = map[string]bool{}
		}
		for field := range fields {
			want[path][field] = true
		}
	}
	seen := 0
	for name, r := range Provider().ResourcesMap {
		meta := r.Schema[MetaResourcePath]
		if meta == nil {
			continue
		}
		path, _ := meta.Default.(string)
		for attr, field := range attributeFields(r.Schema) {
			switch got := RemovalOf(r.Schema, attr); {
			case (got == "depends") && !want[path][field]:
				t.Errorf("%s.%s: depends, and no table says on what", name, attr)
			case got == "depends":
				seen++
			case defaultBy[path][field].clear != nil:
				t.Errorf("%s.%s: want depends, got %q", name, attr, got)
			}
		}
	}
	if seen == 0 {
		t.Error("no field depends on another one")
	}
}
