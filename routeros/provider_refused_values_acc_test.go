package routeros

import (
	"math/big"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// refusedValues has the attributes that refuse, since the release after 2.9.0,
// a value at plan that passed before, by menu. The refused values are the ones
// of validatedAttributes; TestAccRefusedValues shows on every supported release
// that RouterOS refuses them too, or stores another number for them, which shows
// a change in every plan: nothing that worked is refused. The times of
// /system/routerboard/settings need a real router:
// TestAccRouterboardReformatHoldButton tries them.
var refusedValues = []struct {
	path  string
	item  MikrotikItem // an item to set the values of; none for the settings of a menu
	attrs []string
}{
	{"/certificate", MikrotikItem{"name": "t049r", "common-name": "t049r"}, []string{"trust_store"}},
	{"/interface/bridge/filter", MikrotikItem{"chain": "forward", "action": "accept", "disabled": "yes",
		"mac-protocol": "arp"}, []string{"arp_opcode", "arp_dst_mac_address", "arp_src_mac_address", "dst_mac_address",
		"src_mac_address"}},
	{"/interface/bridge/filter", MikrotikItem{"chain": "input", "action": "accept", "disabled": "yes",
		"dst-mac-address": "01:80:C2:00:00:00/FF:FF:FF:FF:FF:FF"}, []string{"stp_root_address", "stp_sender_address"}},
	{"/interface/bridge/filter", MikrotikItem{"chain": "forward", "action": "accept", "disabled": "yes",
		"mac-protocol": "ip"}, []string{"ip_protocol"}},
	{"/interface/bridge/port", MikrotikItem{"bridge": "t049r", "interface": "t049r-vxlan"}, []string{"path_cost"}},
	{"/interface/pppoe-server/server", MikrotikItem{"service-name": "t049r", "interface": "t049r", "disabled": "yes"},
		[]string{"pado_delay"}},
	{"/interface/sstp-client", MikrotikItem{"name": "t049r-sstp", "connect-to": "192.0.2.1", "user": "t049r",
		"disabled": "yes"}, []string{"default_route_distance", "port", "proxy_port"}},
	{"/interface/sstp-server/server", nil, []string{"port"}},
	{"/interface/wifi/access-list", MikrotikItem{"comment": "t049r", "disabled": "yes"}, []string{"vlan_id"}},
	{"/interface/wifi/datapath", MikrotikItem{"name": "t049r"}, []string{"bridge_cost", "vlan_id"}},
	{"/interface/wifi/security", MikrotikItem{"name": "t049r"}, []string{"ft_mobility_domain"}},
	{"/interface/wifi/security/multi-passphrase", MikrotikItem{"group": "t049r", "passphrase": "t049r-t049r",
		"disabled": "yes"}, []string{"vlan_id"}},
	{"/interface/wireguard/peers", MikrotikItem{"interface": "t049r-wg", "disabled": "yes",
		"public-key": "MTIzNDU2Nzg5MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTI=", "allowed-address": "192.0.2.49/32"},
		[]string{"endpoint_port", "persistent_keepalive"}},
	{"/ip/dhcp-server", MikrotikItem{"name": "t049r", "interface": "t049r", "disabled": "yes"},
		[]string{"dynamic_lease_identifiers"}},
	{"/ip/dns/static", MikrotikItem{"name": "t049r.example", "type": "SRV", "srv-target": "a.example", "srv-port": "1",
		"disabled": "yes"}, []string{"srv_weight"}},
	{"/ip/firewall/address-list", MikrotikItem{"list": "t049r", "address": "192.0.2.49", "timeout": "1h"},
		[]string{"timeout"}},
	{"/ip/firewall/nat", MikrotikItem{"chain": "dstnat", "action": "accept", "disabled": "yes"},
		[]string{"socksify_service"}},
	{"/ip/settings", nil, []string{"icmp_rate_mask"}},
	{"/ip/tftp", MikrotikItem{"req-filename": "t049r", "real-filename": "t049r", "disabled": "yes"},
		[]string{"reading_window_size"}},
	{"/ip/traffic-flow/target", MikrotikItem{"dst-address": "192.0.2.9", "disabled": "yes"}, []string{"version"}},
	{"/ipv6/dhcp-client", MikrotikItem{"interface": "t049r", "request": "address", "disabled": "yes"},
		[]string{"custom_iana_id", "custom_iapd_id"}},
	{"/ipv6/firewall/address-list", MikrotikItem{"list": "t049r", "address": "2001:db8::49/128", "timeout": "1h"},
		[]string{"timeout"}},
	{"/ipv6/settings", nil, []string{"stale_neighbor_detect_interval", "stale_neighbor_timeout"}},
	{"/ppp/profile", MikrotikItem{"name": "t049r"}, []string{"bridge_horizon", "bridge_port_priority"}},
	{"/queue/tree", MikrotikItem{"name": "t049r", "parent": "global", "disabled": "yes"},
		[]string{"burst_threshold", "max_limit"}},
	{"/queue/tree", MikrotikItem{"name": "t049r", "parent": "global", "disabled": "yes", "max-limit": "10",
		"burst-threshold": "10", "burst-time": "10s"}, []string{"burst_limit"}},
	{"/queue/tree", MikrotikItem{"name": "t049r", "parent": "global", "disabled": "yes", "max-limit": "-1"},
		[]string{"limit_at"}},
	{"/routing/bgp/connection", MikrotikItem{"name": "t049r", "instance": "t049r-base", "local.role": "ebgp",
		"remote.address": "192.0.2.9", "disabled": "yes"}, []string{"as", "remote.as"}},
	{"/routing/bgp/instance", MikrotikItem{"name": "t049r", "as": "65000", "disabled": "yes"}, []string{"as"}},
	{"/routing/bgp/template", MikrotikItem{"name": "t049r", "as": "65000", "disabled": "yes"}, []string{"as"}},
	{"/routing/rule", MikrotikItem{"action": "lookup", "table": "main", "disabled": "yes",
		"src-address": "192.0.2.9/32"}, []string{"realm"}},
	{"/tool/e-mail", nil, []string{"port"}},
	{"/tool/sniffer", nil, []string{"filter_ip_protocol"}},
}

// onlyLimitIsNew are attributes of refusedValues that refused the same forms of
// a value in 2.9.0, and only have another limit since. RouterOS takes some of
// those forms, such as " 5" and "-0" for a time, so valueForms are not tried.
var onlyLimitIsNew = map[string]bool{"/interface/wireguard/peers persistent_keepalive": true}

// reRefusedValue is how RouterOS refuses a value, not an unknown argument or a
// missing item.
var reRefusedValue = regexp.MustCompile(`(?i)invalid value|invalid time value|out of range|does not match|trailing|` +
	`ambiguous|must not be negative`)

// valueForms are ways to write a number or a time. The provider may refuse one
// of them only if RouterOS does.
var valueForms = []string{"5", "+5", "-1", "-2", "-0", " 5", "5 ", "5.0", "5.9", ".5", "5.", "0x5", "+0x5", "-0x5", "0x",
	"1e3", "5k", "5K", "0.5k", "+5k", "05k", "08k", "5M", "5E", "5Mbps", "5m", "5Ki", "-5k", "010", "0", "65535", "65536", "200000001", "4294967295",
	"4294967296", "18446744073709551616", "99999999999999999999", "0xffffffffffffffffff", "1,2", "1-2", "1:2", "1.2.3",
	"5s", "1h", "00:00:05", "00:00:05m", "1:30", "-5s", "+5s", "1D", "5 s", "1d 5"}

func TestAccRefusedValues(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("needs a router (TF_ACC)")
	}
	testAccPreCheck(t)
	testSetTransportEnv(t, "API")
	for _, r := range refusedValues {
		if r.item == nil {
			var keys []string
			for _, a := range r.attrs {
				keys = append(keys, SnakeToKebab(a))
			}
			testRestoreItem(t, r.path, nil, keys...)
		}
	}
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeClient)
	create := func(t *testing.T, path string, item MikrotikItem) *ItemId {
		t.Helper()
		res, err := CreateItem(t.Context(), item, path, c)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		id := &ItemId{Type: Id, Value: res.GetID(Id)}
		t.Cleanup(func() {
			if err := DeleteItem(id, path, c); err != nil {
				t.Errorf("deleting the item %s of %s: %v", id.Value, path, err)
			}
		})
		return id
	}
	create(t, "/interface/bridge", MikrotikItem{"name": "t049r"})
	create(t, "/interface/vxlan", MikrotikItem{"name": "t049r-vxlan", "vni": "49"})
	create(t, "/interface/wireguard", MikrotikItem{"name": "t049r-wg"})
	create(t, "/routing/bgp/instance", MikrotikItem{"name": "t049r-base", "as": "65000", "disabled": "yes"})

	for _, r := range refusedValues {
		t.Run(strings.TrimPrefix(r.path, "/")+" "+r.attrs[0], func(t *testing.T) {
			set := func(key, value string) error {
				return c.SendRequest(crudPost, &URL{Path: r.path}, MikrotikItem{key: value}, nil)
			}
			var id *ItemId // nil for the settings of a menu
			get := func(key string) string {
				items, err := ReadItems(id, r.path, c)
				if err != nil || len(*items) != 1 {
					t.Fatalf("reading %s: %v", r.path, err)
				}
				return (*items)[0][key]
			}
			if r.item != nil {
				id = create(t, r.path, r.item)
				set = func(key, value string) error {
					_, err := UpdateItem(id, r.path, MikrotikItem{key: value}, c)
					return err
				}
			}
			for _, attr := range r.attrs {
				values, ok := validatedAttributes[r.path][attr]
				if !ok {
					t.Fatalf("%s is not in validatedAttributes", attr)
				}
				// The argument exists and takes a right value.
				good, _, _ := strings.Cut(values[0], "|")
				if err := set(SnakeToKebab(attr), good); err != nil {
					t.Errorf("%s = %q: %v", attr, good, err)
					continue
				}
				for _, v := range strings.Split(values[1], "|") {
					if neverTaken(r.path, attr, v) {
						continue
					}
					switch err := set(SnakeToKebab(attr), v); {
					case err == nil:
						if got := get(SnakeToKebab(attr)); !otherNumber(got, v) {
							t.Errorf("%s: RouterOS takes %q and stores %q, and the provider refuses it", attr, v, got)
						}
					case !reRefusedValue.MatchString(err.Error()):
						t.Errorf("%s = %q: %v", attr, v, err)
					}
				}
				if onlyLimitIsNew[r.path+" "+attr] {
					continue
				}
				for _, v := range valueForms {
					if neverTaken(r.path, attr, v) {
						continue
					}
					if refusal := refusedAtPlan(r.path, attr, v); refusal != "" && set(SnakeToKebab(attr), v) == nil {
						if got := get(SnakeToKebab(attr)); !otherNumber(got, v) {
							t.Errorf("%s: RouterOS takes %q and stores %q, and the provider refuses it: %s", attr, v, got, refusal)
						}
					}
				}
			}
		})
	}
}

// otherNumber is true when RouterOS stored another number (got) for the whole
// number v, as 2147483647 for 4294967296 or 4294967294 for -2.
func otherNumber(got, v string) bool {
	digits, base := strings.TrimLeft(v, " +"), 10
	if strings.Contains(digits, "0x") {
		digits, base = strings.Replace(digits, "0x", "", 1), 16
	}
	stored, ok1 := new(big.Int).SetString(got, 10)
	written, ok2 := new(big.Int).SetString(digits, base)
	if n, err := parseBits(v); !ok2 && err == nil && !n.IsInt64() { // a rate, cut to 64 bits
		written, ok2 = n, true
	}
	return ok1 && ok2 && stored.Cmp(written) != 0
}

func TestOtherNumber(t *testing.T) {
	for _, c := range []struct {
		got, v string
		other  bool
	}{
		{"4294967294", "-2", true}, {"2147483647", "4294967296", true}, {"0", "18446744073709551616", true},
		{"2147483647", "0xffffffffffffffffff", true}, {"0", "-0", false}, {"5", "+5", false}, {"5", "0x5", false},
		{"10", "010", false}, {"5000", "5k", false}, {"1553255926290448384", "20000P", true}, {"none", "5", false}, {"", "5", false},
	} {
		if got := otherNumber(c.got, c.v); got != c.other {
			t.Errorf("%q stored for %q: %v", c.got, c.v, got)
		}
	}
}

// neverTaken is true for a number with a unit or a fraction (1k, 1.5) of an
// attribute that was a number in a release, where Terraform refused it: RouterOS
// takes it, and nothing that worked is refused.
func neverTaken(path, attr, v string) bool {
	_, whole := parseWholeNumber(cleanNumber(v))
	return !whole && isAnyNumber(v) && slices.Contains(numbersNowStrings[path], attr)
}

// refusedAtPlan is the error of the provider for the value v of an attribute
// of the menu path, empty if it passes.
func refusedAtPlan(path, attr, v string) string {
	for _, r := range Provider().ResourcesMap {
		if p, _ := r.Schema[MetaResourcePath].Default.(string); p != path {
			continue
		}
		// An element of a list has no comma or space, whatever values the list takes.
		if a := r.Schema[attr]; a != nil && (a.Type == schema.TypeSet || a.Type == schema.TypeList) && strings.ContainsAny(v, ", ") {
			continue
		}
		// A number attribute refuses other text by its type, as in every release.
		if s := nestedAttribute(r.Schema, attr); s != nil && s.Type == schema.TypeString {
			return validateText(s, v)
		}
	}
	return ""
}

// Every attribute with a refusal of its own is in the table above.
func TestRefusedValuesListed(t *testing.T) {
	listed := map[string]bool{}
	for _, r := range refusedValues {
		for _, a := range r.attrs {
			listed[r.path+" "+a] = true
		}
	}
	for path, attrs := range validatedAttributes {
		for attr, values := range attrs {
			number := strings.HasPrefix(values[1], noNumbers) || strings.HasPrefix(values[1], "abc|-2|1.") ||
				values[1] == asRefused || values[1] == asPairRefused || values[1] == noItemNames
			if number && !listed[path+" "+attr] {
				t.Errorf("%s %s refuses values at plan: add it to refusedValues", path, attr)
			}
		}
	}
}
