package routeros

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// datasourceFieldsItem is an item with fields that its data source once had no attribute for.
type datasourceFieldsItem struct {
	name  string
	args  MikrotikItem            // with disabled=yes
	needs map[string]MikrotikItem // items the arguments name, by menu
	// fields RouterOS has to report, and the data source to show, by their RouterOS names, separated by spaces.
	fields string
	// fields RouterOS takes, or refuses, and does not report.
	notReported string
}

func TestAccDatasourceFields_routes(t *testing.T) {
	testDatasourceFields(t, "routeros_ip_routes", "routes", "/ip/route", MikrotikItem{"dst-address": "192.0.2.128/28", "gateway": "192.0.2.1"},
		datasourceFieldsItem{name: "gateway", args: MikrotikItem{"check-gateway": "ping"}, fields: "check-gateway"})
}

func TestAccDatasourceFields_addresses(t *testing.T) {
	testDatasourceFields(t, "routeros_ip_addresses", "addresses", "/ip/address", MikrotikItem{"interface": "lo"},
		datasourceFieldsItem{name: "netmask", args: MikrotikItem{"address": "192.0.2.193", "netmask": "255.255.255.240"}, notReported: "netmask"},
		datasourceFieldsItem{name: "broadcast", args: MikrotikItem{"address": "192.0.2.193/28", "broadcast": "192.0.2.207"}, notReported: "broadcast"})
	testDatasourceFields(t, "routeros_ipv6_addresses", "addresses", "/ipv6/address", MikrotikItem{"interface": "lo", "advertise": "no"},
		datasourceFieldsItem{name: "pool", args: MikrotikItem{"address": "2001:db8:45::1/64", "from-pool-policy": "strict"}, fields: "from-pool-policy global"})
}

func TestAccDatasourceFields_firewall(t *testing.T) {
	accept := MikrotikItem{"chain": "t045", "action": "accept"}
	testDatasourceFields(t, "routeros_ip_firewall", "rules", "/ip/firewall/filter", accept,
		datasourceFieldsItem{name: "negated", args: MikrotikItem{"dscp": "!3", "priority": "!4", "ingress-priority": "!5"}, fields: "dscp priority ingress-priority"},
		datasourceFieldsItem{name: "realm", args: MikrotikItem{"realm": "5"}, fields: "realm"},
		datasourceFieldsItem{name: "p2p", args: MikrotikItem{"p2p": "all-p2p"}, fields: "p2p"},
		datasourceFieldsItem{name: "tos", args: MikrotikItem{"tos": "16"}, fields: "tos"})
	testDatasourceFields(t, "routeros_ip_firewall", "mangle", "/ip/firewall/mangle", accept,
		datasourceFieldsItem{name: "negated", args: MikrotikItem{"dscp": "!3", "priority": "!4", "ingress-priority": "!5"}, fields: "dscp priority ingress-priority"},
		datasourceFieldsItem{name: "realm", args: MikrotikItem{"realm": "5", "priority": "3"}, fields: "realm priority"},
		datasourceFieldsItem{name: "p2p", args: MikrotikItem{"p2p": "all-p2p"}, fields: "p2p"},
		datasourceFieldsItem{name: "tos", args: MikrotikItem{"tos": "16"}, fields: "tos"},
		datasourceFieldsItem{name: "tzsp", args: MikrotikItem{"action": "sniff-tzsp", "sniff-target": "192.0.2.9", "sniff-target-port": "37008"},
			fields: "sniff-target sniff-target-port"},
		datasourceFieldsItem{name: "pc", args: MikrotikItem{"action": "sniff-pc", "sniff-target": "192.0.2.9", "sniff-id": "7"},
			fields: "sniff-target sniff-id"})
	testDatasourceFields(t, "routeros_ip_firewall", "nat", "/ip/firewall/nat", accept,
		datasourceFieldsItem{name: "negated", args: MikrotikItem{"dscp": "!3", "priority": "!4", "ingress-priority": "!5"}, fields: "dscp priority ingress-priority"},
		datasourceFieldsItem{name: "realm", args: MikrotikItem{"realm": "5"}, fields: "realm"},
		datasourceFieldsItem{name: "tos", args: MikrotikItem{"tos": "16"}, fields: "tos"},
		datasourceFieldsItem{name: "ports", args: MikrotikItem{"chain": "srcnat", "action": "endpoint-independent-nat", "to-addresses": "192.0.2.3",
			"protocol": "udp", "randomise-ports": "yes"},
			fields: "randomise-ports"},
		datasourceFieldsItem{name: "socksify", args: MikrotikItem{"chain": "dstnat", "action": "socksify", "protocol": "tcp", "socksify-service": "t045"},
			needs:  map[string]MikrotikItem{"/ip/socksify": {"name": "t045", "port": "4545", "disabled": "yes"}},
			fields: "socksify-service"})
	testDatasourceFields(t, "routeros_ipv6_firewall", "rules", "/ipv6/firewall/filter", accept,
		datasourceFieldsItem{name: "negated", args: MikrotikItem{"dscp": "!3", "priority": "!4", "ingress-priority": "!5"}, fields: "dscp priority ingress-priority"},
		datasourceFieldsItem{name: "list", args: MikrotikItem{"action": "add-src-to-address-list", "address-list": "t045", "address-list-timeout": "10m"},
			fields: "address-list-timeout"},
		datasourceFieldsItem{name: "headers", args: MikrotikItem{"headers": "frag:contains"}, fields: "headers"},
		datasourceFieldsItem{name: "hops", args: MikrotikItem{"hop-limit": "equal:1"}, fields: "hop-limit"},
		datasourceFieldsItem{name: "jump", args: MikrotikItem{"action": "jump", "jump-target": "t045b"}, fields: "jump-target"},
		datasourceFieldsItem{name: "tos", args: MikrotikItem{"tos": "16"}, fields: "tos"})
	testDatasourceFields(t, "routeros_ipv6_firewall", "mangle", "/ipv6/firewall/mangle", accept,
		datasourceFieldsItem{name: "negated", args: MikrotikItem{"dscp": "!3", "priority": "!4", "ingress-priority": "!5"}, fields: "dscp priority ingress-priority"},
		datasourceFieldsItem{name: "headers", args: MikrotikItem{"headers": "frag:contains"}, fields: "headers"},
		datasourceFieldsItem{name: "hops", args: MikrotikItem{"hop-limit": "equal:1"}, fields: "hop-limit"},
		datasourceFieldsItem{name: "tos", args: MikrotikItem{"tos": "16"}, fields: "tos"},
		datasourceFieldsItem{name: "new-hops", args: MikrotikItem{"action": "change-hop-limit", "new-hop-limit": "set:5"}, fields: "new-hop-limit"},
		datasourceFieldsItem{name: "dnpt", args: MikrotikItem{"chain": "prerouting", "action": "dnpt", "src-prefix": "2001:db8:45::/64",
			"dst-prefix": "2001:db8:46::/64"}, fields: "src-prefix dst-prefix"},
		datasourceFieldsItem{name: "tzsp", args: MikrotikItem{"action": "sniff-tzsp", "sniff-target": "192.0.2.9", "sniff-target-port": "37008"},
			fields: "sniff-target sniff-target-port"},
		datasourceFieldsItem{name: "pc", args: MikrotikItem{"action": "sniff-pc", "sniff-target": "192.0.2.9", "sniff-id": "7"},
			fields: "sniff-target sniff-id"})
	testDatasourceFields(t, "routeros_ipv6_firewall", "nat", "/ipv6/firewall/nat", accept,
		datasourceFieldsItem{name: "negated", args: MikrotikItem{"dscp": "!3", "priority": "!4", "ingress-priority": "!5"}, fields: "dscp priority ingress-priority"},
		datasourceFieldsItem{name: "headers", args: MikrotikItem{"headers": "frag:contains"}, fields: "headers"},
		datasourceFieldsItem{name: "hops", args: MikrotikItem{"hop-limit": "equal:1"}, fields: "hop-limit"},
		datasourceFieldsItem{name: "tos", args: MikrotikItem{"tos": "16"}, fields: "tos"},
		datasourceFieldsItem{name: "state", args: MikrotikItem{"connection-state": "new"}, fields: "connection-state"})
}

func TestAccDatasourceFields_bridgeFilter(t *testing.T) {
	const mac = "02:00:00:00:45:01/FF:FF:FF:FF:FF:FF"
	testDatasourceFields(t, "routeros_interface_bridge_filter", "filters", "/interface/bridge/filter", MikrotikItem{"chain": "forward", "action": "accept"},
		datasourceFieldsItem{name: "arp", args: MikrotikItem{"mac-protocol": "arp", "arp-dst-address": "192.0.2.1/32", "arp-src-address": "192.0.2.2/32",
			"arp-dst-mac-address": mac, "arp-src-mac-address": mac, "arp-gratuitous": "yes", "arp-hardware-type": "1", "arp-opcode": "request",
			"arp-packet-type": "2048"},
			fields: "disabled arp-dst-address arp-src-address arp-dst-mac-address arp-src-mac-address arp-gratuitous arp-hardware-type arp-opcode arp-packet-type"},
		datasourceFieldsItem{name: "ip", args: MikrotikItem{"mac-protocol": "ip", "ip-protocol": "tcp", "src-address": "192.0.2.1/32",
			"dst-address": "192.0.2.2/32", "src-port": "1024", "dst-port": "443"},
			fields: "ip-protocol src-address dst-address src-port dst-port"},
		datasourceFieldsItem{name: "tls", args: MikrotikItem{"mac-protocol": "ip", "ip-protocol": "tcp", "tls-host": "example.com"}, fields: "tls-host"},
		datasourceFieldsItem{name: "ipv6", args: MikrotikItem{"mac-protocol": "ipv6", "src-address6": "2001:db8:45::1/128",
			"dst-address6": "2001:db8:45::2/128"}, fields: "src-address6 dst-address6"},
		datasourceFieldsItem{name: "vlan", args: MikrotikItem{"mac-protocol": "vlan", "vlan-id": "45", "vlan-priority": "3", "vlan-encap": "ip"},
			fields: "vlan-id vlan-priority vlan-encap"},
		datasourceFieldsItem{name: "stp", args: MikrotikItem{"dst-mac-address": "01:80:C2:00:00:00/FF:FF:FF:FF:FF:FF", "stp-type": "config",
			"stp-flags": "topology-change", "stp-forward-delay": "15", "stp-hello-time": "2", "stp-max-age": "20", "stp-msg-age": "1", "stp-port": "4",
			"stp-root-address": mac, "stp-root-cost": "10", "stp-root-priority": "32768", "stp-sender-address": mac, "stp-sender-priority": "32768"},
			fields: "dst-mac-address stp-type stp-flags stp-forward-delay stp-hello-time stp-max-age stp-msg-age stp-port stp-root-address " +
				"stp-root-cost stp-root-priority stp-sender-address stp-sender-priority"},
		datasourceFieldsItem{name: "lists", args: MikrotikItem{"in-interface-list": "all", "out-interface-list": "static", "in-bridge-list": "all",
			"out-bridge-list": "static"}, fields: "in-interface-list out-interface-list in-bridge-list out-bridge-list"},
		datasourceFieldsItem{name: "interfaces", args: MikrotikItem{"out-interface": "ether2", "in-bridge": "t045", "out-bridge": "t045"},
			needs: map[string]MikrotikItem{"/interface/bridge": {"name": "t045"}}, fields: "out-interface in-bridge out-bridge"},
		datasourceFieldsItem{name: "log", args: MikrotikItem{"log": "yes", "log-prefix": "t045", "limit": "5,5", "packet-type": "broadcast",
			"ingress-priority": "3", "packet-mark": "t045", "src-mac-address": mac},
			fields: "log log-prefix limit packet-type ingress-priority packet-mark src-mac-address"},
		// passthrough has no attribute, and must not be a lost field where RouterOS reports it.
		datasourceFieldsItem{name: "mark", args: MikrotikItem{"action": "mark-packet", "new-packet-mark": "t045", "passthrough": "no"},
			fields: "new-packet-mark"},
		datasourceFieldsItem{name: "priority", args: MikrotikItem{"action": "set-priority", "new-priority": "3", "passthrough": "no"},
			fields: "new-priority"},
		datasourceFieldsItem{name: "jump", args: MikrotikItem{"action": "jump", "jump-target": "t045"}, fields: "jump-target"})
}

// testDatasourceFields adds each item to the menu, with the arguments they have
// in common, and compares what the data source shows with the reply of the router.
func testDatasourceFields(t *testing.T, dataSource, list, path string, common MikrotikItem, items ...datasourceFieldsItem) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("needs a router (TF_ACC)")
	}
	testAccPreCheck(t)
	t.Setenv("ROS_STRICT_SCHEMA", "1") // a field without an attribute is an error
	for _, transport := range testNames {
		testSetTransportEnv(t, transport)
		c, done, err := testRouterClient()
		if err != nil {
			t.Fatal(err)
		}
		defer done()
		add := func(t *testing.T, path string, item MikrotikItem) (string, error) {
			res, err := CreateItem(context.Background(), item, path, c)
			if err != nil {
				return "", err
			}
			id := res.GetID(Id)
			t.Cleanup(func() {
				if err := DeleteItem(&ItemId{Id, id}, path, c); err != nil {
					t.Errorf("removing %s %s: %v", path, id, err)
				}
			})
			return id, nil
		}
		for _, item := range items {
			t.Run(strings.TrimPrefix(path, "/")+"/"+item.name+"/"+transport, func(t *testing.T) {
				for path, needed := range item.needs {
					if _, err := add(t, path, needed); err != nil {
						t.Fatalf("adding %s %v: %v", path, needed, err)
					}
				}
				args := MikrotikItem{"disabled": "yes"}
				for _, m := range []MikrotikItem{common, item.args} {
					for k, v := range m {
						args[k] = v
					}
				}
				id, err := add(t, path, args)
				if err != nil {
					if item.notReported != "" {
						t.Skipf("the router refuses %v: %v", args, err)
					}
					t.Fatalf("adding %v: %v", args, err)
				}
				raw, err := PrintItems(path, []string{".id=" + id}, nil, c)
				if err != nil || len(raw) != 1 {
					t.Fatalf("reading %s: %v, %v", id, raw, err)
				}

				config := map[string]any{KeyFilter: map[string]any{"id": id}}
				if strings.HasSuffix(dataSource, "_firewall") {
					config = map[string]any{list: []any{config}}
				}
				r := Provider().DataSourcesMap[dataSource]
				d := schema.TestResourceDataRaw(t, r.Schema, config)
				if diags := r.ReadContext(t.Context(), d, c); diags.HasError() {
					t.Fatalf("%v, for the reply %v", diags, raw[0])
				}
				shown := d.Get(list).([]any)
				if len(shown) != 1 {
					t.Fatalf("%d items, want 1", len(shown))
				}
				for _, field := range strings.Fields(item.fields) {
					got, want := fmt.Sprint(shown[0].(map[string]any)[KebabToSnake(field)]), raw[0][field]
					if want == "" {
						t.Errorf("the router does not report %s: %v", field, raw[0])
					} else if BoolFromMikrotikJSONStr(got) != BoolFromMikrotikJSONStr(want) {
						t.Errorf("%s: the data source shows %q, and the router %q", field, got, want)
					}
				}
				for _, field := range strings.Fields(item.notReported) {
					if v, ok := raw[0][field]; ok {
						t.Errorf("the router reports %s=%q: the data source needs an attribute for it", field, v)
					}
				}
			})
		}
	}
}

// A negated number is a value like any other: it does not fail the read of the other rules, and filter and match find it.
// The rules are added without the resource, which does not take a negated number.
func TestAccDatasourceFields_negatedNumber(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("needs a router (TF_ACC)")
	}
	testAccPreCheck(t)
	testWithClients(t, func(t *testing.T, c Client) {
		const path = "/ip/firewall/filter"
		var ids []string
		for _, dscp := range []string{"!3", "3", ""} {
			rule := MikrotikItem{"chain": "t074", "action": "accept", "disabled": "yes"}
			if dscp != "" {
				rule["dscp"] = dscp
			}
			ids = append(ids, testAddItem(t, c, path, rule))
		}
		for _, tt := range []struct {
			filter map[string]any
			match  []any
			want   []string
		}{
			{map[string]any{"chain": "t074"}, nil, ids},
			{map[string]any{"chain": "t074", "dscp": "!3"}, nil, ids[:1]},
			{map[string]any{"chain": "t074", "dscp": "3"}, nil, ids[1:2]},
			{map[string]any{"chain": "t074"}, []any{matchBlock("dscp", "!3", "3")}, ids[:2]},
		} {
			got := datasourceItems(t, c, "routeros_ip_firewall", "rules", map[string]any{"rules": []any{
				map[string]any{KeyFilter: tt.filter, KeyMatch: tt.match}}})
			if !slices.Equal(got, tt.want) {
				t.Errorf("filter %v, match %v: %q, want %q", tt.filter, tt.match, got, tt.want)
			}
		}
	})
}
