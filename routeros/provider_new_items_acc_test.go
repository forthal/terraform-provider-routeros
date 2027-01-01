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

// newItems are items of the menus with a field whose false or 0 the first apply
// clears (zeroIsSet), in the kinds that can matter to a default: a type, an action, a
// role, or a value that decides whether RouterOS has the field at all. A kind is the
// item with other values, "" for one without the field.
var newItems = []struct {
	path  string
	needs []unsettableNeed
	item  MikrotikItem
	kinds []MikrotikItem
}{
	{"/app", nil, MikrotikItem{"yaml": "name: t075\nservices:\n  web:\n    image: 192.0.2.1/t075:1\n", "disabled": "yes"},
		[]MikrotikItem{{}, {"network": "internal"}}},
	{"/caps-man/access-list", nil, MikrotikItem{}, []MikrotikItem{{}, {"action": "accept"}, {"action": "reject"}, {"action": "query-radius"},
		{"mac-address": "02:00:00:00:00:75"}}},
	{"/caps-man/channel", nil, MikrotikItem{"name": "t075"}, []MikrotikItem{{}, {"band": "2ghz-g/n"}, {"band": "5ghz-n/ac"}, {"frequency": "5180"}}},
	{"/caps-man/configuration", nil, MikrotikItem{"name": "t075"}, []MikrotikItem{{}, {"mode": "ap"}, {"country": "latvia"}, {"ssid": "t075"}}},
	{"/caps-man/datapath", nil, MikrotikItem{"name": "t075"}, []MikrotikItem{{}, {"local-forwarding": "yes"}, {"vlan-mode": "use-tag", "vlan-id": "7"}}},
	{"/caps-man/security", nil, MikrotikItem{"name": "t075"}, []MikrotikItem{{}, {"authentication-types": "wpa2-psk"}, {"authentication-types": "wpa2-eap"}}},
	{"/interface/bridge/filter", nil, MikrotikItem{"chain": "forward", "disabled": "yes"},
		[]MikrotikItem{{}, {"action": "accept"}, {"action": "drop"}, {"action": "jump", "jump-target": "t074"}, {"action": "log"},
			{"action": "mark-packet", "new-packet-mark": "t074"}, {"action": "passthrough"}, {"action": "return", "chain": "t074"}, // Not in a chain of RouterOS itself.
			{"action": "set-priority", "new-priority": "1"}}},
	{"/interface/bridge/mdb", []unsettableNeed{{"/interface/bridge", MikrotikItem{"name": "t075", "igmp-snooping": "yes"}},
		{"/interface/vxlan", MikrotikItem{"name": "t075v", "vni": "75"}}, {"/interface/bridge/port", MikrotikItem{"bridge": "t075", "interface": "t075v"}}},
		MikrotikItem{"bridge": "t075", "interface": "t075v", "group": "239.192.0.75", "disabled": "yes"}, []MikrotikItem{{}, {"group": "ff15::75"}}},
	{"/interface/dot1x/server", nil, MikrotikItem{"interface": "ether4", "disabled": "yes"},
		[]MikrotikItem{{}, {"auth-types": "dot1x"}, {"auth-types": "mac-auth"}, {"auth-types": "dot1x,mac-auth"}}},
	{"/interface/eoipv6", nil, MikrotikItem{"name": "t075", "tunnel-id": "75", "remote-address": "2001:db8::75", "disabled": "yes"},
		[]MikrotikItem{{}, {"mtu": "1400"}, {"local-address": "2001:db8::76"}}},
	{"/interface/ethernet/switch/rule", nil, MikrotikItem{"switch": "switch1", "ports": "ether3", "disabled": "yes"},
		[]MikrotikItem{{}, {"mac-protocol": "ip"}, {"mac-protocol": "ipv6"}, {"vlan-id": "7"}, {"redirect-to-cpu": "yes"}}},
	{"/interface/l2tp-client", nil, MikrotikItem{"name": "t075", "connect-to": "192.0.2.1", "user": "u", "disabled": "yes"},
		[]MikrotikItem{{}, {"add-default-route": "yes"}, {"l2tp-proto-version": "l2tpv3-udp", "l2tpv3-circuit-id": "t075"}, {"dial-on-demand": "yes"}}},
	{"/interface/macsec", nil, MikrotikItem{"name": "t075", "interface": "ether4", "disabled": "yes"}, []MikrotikItem{{}, {"profile": "default"}}},
	{"/interface/macsec/profile", nil, MikrotikItem{"name": "t075", "ciphers": "aes-gcm-128"}, []MikrotikItem{{}, {"ciphers": "aes-gcm-xpn-128"}}},
	{"/interface/pptp-client", nil, MikrotikItem{"name": "t075", "connect-to": "192.0.2.1", "user": "u", "disabled": "yes"},
		[]MikrotikItem{{}, {"add-default-route": "yes"}, {"dial-on-demand": "yes"}}},
	{"/interface/vpls", nil, MikrotikItem{"name": "t075", "peer": "192.0.2.75", "vpls-id": "65000:75", "disabled": "yes"},
		[]MikrotikItem{{}, {"vpls-id": "", "cisco-static-id": "75"}}},
	{"/interface/wifi/access-list", nil, MikrotikItem{"disabled": "yes"},
		[]MikrotikItem{{}, {"action": "accept"}, {"action": "reject"}, {"action": "query-radius"}, {"mac-address": "02:00:00:00:00:75"}}},
	{"/interface/wifi/channel", nil, MikrotikItem{"name": "t075", "disabled": "yes"},
		[]MikrotikItem{{}, {"band": "2ghz-ax"}, {"band": "6ghz-ax"}, {"width": "20/40/80/160mhz"}, {"frequency": "5180"}}},
	{"/interface/wifi/configuration", nil, MikrotikItem{"name": "t075", "disabled": "yes"},
		[]MikrotikItem{{}, {"mode": "ap"}, {"mode": "station"}, {"mode": "station-bridge"}, {"mode": "station-pseudobridge"}, {"country": "Latvia"}}},
	{"/interface/wifi/datapath", nil, MikrotikItem{"name": "t075", "disabled": "yes"},
		[]MikrotikItem{{}, {"vlan-id": "7"}, {"traffic-processing": "on-cap"}, {"traffic-processing": "on-capsman"}}},
	{"/interface/wifi/interworking", nil, MikrotikItem{"name": "t075", "disabled": "yes"},
		[]MikrotikItem{{}, {"network-type": "public-free"}, {"hotspot20": "yes"}, {"internet": "yes"}, {"wan-status": "up"}}},
	{"/interface/wifi/network", nil, MikrotikItem{"disabled": "yes"},
		[]MikrotikItem{{}, {"mode": "ap"}, {"labels": "all"}, {"datapath.vlan-id": "7"}, {"datapath.traffic-processing": "on-cap"},
			{"security.authentication-types": "wpa2-psk"}, {"security.authentication-types": "wpa3-eap"}, {"security.ft": "yes"}}},
	{"/interface/wifi/network/radio", nil, MikrotikItem{"disabled": "yes"},
		[]MikrotikItem{{}, {"labels": "all"}, {"channel.band": "6ghz-ax"}, {"configuration.country": "Latvia"}}},
	{"/interface/wifi/security", nil, MikrotikItem{"name": "t075", "disabled": "yes"},
		[]MikrotikItem{{}, {"authentication-types": ""}, {"authentication-types": "wpa2-psk"}, {"authentication-types": "wpa3-psk"},
			{"authentication-types": "wpa2-eap"}, {"authentication-types": "wpa3-eap"}, {"authentication-types": "owe"}, {"ft": "yes"}}},
	{"/interface/wifi/security/multi-passphrase", nil, MikrotikItem{"group": "t075", "passphrase": "t075-probe-secret", "disabled": "yes"},
		[]MikrotikItem{{}, {"vlan-id": "7"}}},
	{"/interface/wifi/steering", nil, MikrotikItem{"name": "t075", "disabled": "yes"}, []MikrotikItem{{}, {"neighbor-group": "t075"}, {"rrm": "yes"}, {"wnm": "yes"}}},
	{"/ip/dhcp-server", nil, MikrotikItem{"name": "t075", "interface": "ether4", "disabled": "yes"},
		[]MikrotikItem{{}, {"address-pool": "static-only"}, {"relay": "192.0.2.1"}, {"use-radius": "yes"}, {"authoritative": "no"}, {"bootp-support": "none"}}},
	{"/ip/dhcp-server/lease", nil, MikrotikItem{"address": "192.0.2.75", "mac-address": "02:00:00:00:00:75"},
		[]MikrotikItem{{}, {"rate-limit": "1M/1M"}, {"block-access": "yes"}, {"mac-address": "", "client-id": "1:2:0:0:0:0:75"}}},
	{"/ip/dns/forwarders", nil, MikrotikItem{"name": "t075", "dns-servers": "192.0.2.1", "disabled": "yes"},
		[]MikrotikItem{{}, {"doh-servers": "https://192.0.2.1/dns-query"}, {"dns-servers": "", "doh-servers": "https://192.0.2.1/dns-query"}}},
	{"/ip/hotspot/user/profile", nil, MikrotikItem{"name": "t075"}, []MikrotikItem{{}, {"transparent-proxy": "yes"}, {"shared-users": "2"}, {"open-status-page": "http-login"}}},
	{"/ip/socksify", nil, MikrotikItem{"name": "t075", "disabled": "yes"}, []MikrotikItem{{}, {"socks5-server": "192.0.2.1"}}},
	{"/ipv6/address", []unsettableNeed{
		{"/ipv6/pool", MikrotikItem{"name": "t075", "prefix": "2001:db8:47::/48", "prefix-length": "64"}},
		{"/ipv6/pool", MikrotikItem{"name": "t075w", "prefix": "2001:db8:56::/48", "prefix-length": "56"}},
	}, MikrotikItem{"address": "2001:db8:75::1/64", "interface": "ether4", "disabled": "yes"},
		[]MikrotikItem{{}, {"address": "2001:db8:75::1/128"}, {"address": "2001:db8:75::1/128", "interface": "lo"}, {"address": "2001:db8:75::1/127"},
			{"address": "2001:db8:75::1/48"}, {"address": "2001:db8:75::1"}, {"address": "fe80::75/64", "auto-link-local": "no"},
			{"address": "2001:db8:75::/64", "eui-64": "yes"}, {"address": "", "from-pool": "t075"}, {"address": "::1/64", "from-pool": "t075"},
			{"address": "::1/128", "from-pool": "t075"}, {"address": "", "from-pool": "t075w"}, {"address": "::1/56", "from-pool": "t075w"}}},
	{"/ipv6/dhcp-client", nil, MikrotikItem{"interface": "ether4", "request": "prefix", "pool-name": "t075", "disabled": "yes"},
		[]MikrotikItem{{}, {"request": "address", "pool-name": ""}, {"request": "info", "pool-name": ""}, {"request": "address,prefix"}, {"prefix-hint": "::/56"}}},
	{"/ipv6/dhcp-server", nil, MikrotikItem{"name": "t075", "interface": "ether4", "disabled": "yes"},
		[]MikrotikItem{{}, {"address-pool": "static-only"}, {"prefix-pool": "static-only"}, {"use-radius": "yes"}}},
	{"/ppp/profile", nil, MikrotikItem{"name": "t075"}, []MikrotikItem{{}, {"use-ipv6": "no"}, {"use-ipv6": "required"}, {"local-address": "192.0.2.1"}}},
	{"/queue/simple", nil, MikrotikItem{"name": "t075", "target": "192.0.2.1/32", "disabled": "yes"},
		[]MikrotikItem{{}, {"max-limit": "1M/1M"}, {"total-max-limit": "1M"}, {"total-queue": "default"}}},
	{"/mpls/interface", nil, MikrotikItem{"interface": "ether4", "disabled": "yes"}, []MikrotikItem{{}, {"interface": "all"}}},
	{"/mpls/ldp", nil, MikrotikItem{"lsr-id": "192.0.2.75", "disabled": "yes"}, []MikrotikItem{{}, {"afi": "ipv6"}, {"vrf": "main"}}},
	{"/mpls/ldp/accept-filter", nil, MikrotikItem{"disabled": "yes"}, []MikrotikItem{{}, {"prefix": "192.0.2.0/24"}}},
	{"/mpls/ldp/advertise-filter", nil, MikrotikItem{"disabled": "yes"}, []MikrotikItem{{}, {"prefix": "192.0.2.0/24"}}},
	{"/mpls/ldp/interface", nil, MikrotikItem{"interface": "ether4", "disabled": "yes"}, []MikrotikItem{{}, {"afi": "ipv6"}}},
	{"/mpls/ldp/neighbor", nil, MikrotikItem{"transport": "192.0.2.75", "disabled": "yes"}, []MikrotikItem{{}, {"transport": "2001:db8:75::1"}}},
	{"/mpls/traffic-eng/interface", nil, MikrotikItem{"interface": "ether4", "disabled": "yes"}, []MikrotikItem{{}, {"bandwidth": "1000000"}}},
	{"/mpls/traffic-eng/path", nil, MikrotikItem{"name": "t075", "disabled": "yes"}, []MikrotikItem{{}, {"use-cspf": "no", "hops": "192.0.2.75/strict"}}},
	{"/mpls/traffic-eng/tunnel", nil, MikrotikItem{"name": "t075", "to-address": "192.0.2.75", "disabled": "yes"},
		[]MikrotikItem{{}, {"bandwidth": "1000000"}, {"vrf": "main"}}},
	{"/routing/bgp/vpls", nil, MikrotikItem{"name": "t075", "site-id": "75", "disabled": "yes"},
		[]MikrotikItem{{}, {"site-id": "", "cisco-id": "192.0.2.75&65000:75"}}},
	{"/routing/bfd/configuration", nil, MikrotikItem{"disabled": "yes"}, []MikrotikItem{{}, {"interfaces": "ether4"}, {"addresses": "192.0.2.0/24"}}},
	{"/routing/bgp/connection", []unsettableNeed{{"/routing/bgp/instance", MikrotikItem{"name": "t075", "as": "65000", "disabled": "yes"}}},
		MikrotikItem{"name": "t075", "instance": "t075", "local.role": "ebgp", "remote.address": "192.0.2.1", "disabled": "yes"},
		[]MikrotikItem{{}, {"local.role": "ibgp"}, {"local.role": "ibgp-rr"}, {"local.role": "ebgp-peer"}, {"remote.as": "65001"}, {"listen": "yes"}}},
	{"/routing/bgp/evpn", []unsettableNeed{{"/routing/bgp/instance", MikrotikItem{"name": "t075", "as": "65000", "disabled": "yes"}}},
		MikrotikItem{"name": "t075", "instance": "t075", "disabled": "yes"}, []MikrotikItem{{}, {"import.route-targets": "65000:1"}}},
	{"/routing/bgp/instance", nil, MikrotikItem{"name": "t075", "as": "65000", "disabled": "yes"}, []MikrotikItem{{}, {"cluster-id": "192.0.2.1"}, {"routing-table": "main"}}},
	{"/routing/bgp/template", nil, MikrotikItem{"name": "t075", "as": "65000"}, []MikrotikItem{{}, {"routing-table": "main"}, {"afi": "ip,ipv6"}, {"templates": "default"}}},
	{"/routing/filter/select-rule", nil, MikrotikItem{"chain": "t075", "do-take": "2", "disabled": "yes"}, []MikrotikItem{{}, {"do-take": "1"}}},
	{"/routing/isis/instance", nil, MikrotikItem{"name": "t075", "areas": "49.0075", "system-id": "0000.0000.0075", "disabled": "yes"},
		[]MikrotikItem{{}, {"afi": "ipv6"}, {"l1.redistribute": "static"}}},
	{"/routing/isis/interface-template", []unsettableNeed{{"/routing/isis/instance",
		MikrotikItem{"name": "t075", "areas": "49.0075", "system-id": "0000.0000.0075", "disabled": "yes"}}},
		MikrotikItem{"instance": "t075", "interfaces": "ether4", "levels": "l1,l2", "disabled": "yes"}, []MikrotikItem{{}, {"ptp": "yes"}, {"passive": "yes"}}},
	{"/routing/pimsm/bsr/candidate", []unsettableNeed{{"/routing/pimsm/instance", MikrotikItem{"name": "t075", "disabled": "yes"}}},
		MikrotikItem{"instance": "t075", "address": "192.0.2.75%ether4", "disabled": "yes"}, []MikrotikItem{{}, {"scope4": "239.192.0.0/16"}}},
	{"/routing/rip/interface-template", []unsettableNeed{{"/routing/rip/instance", MikrotikItem{"name": "t075", "disabled": "yes"}}},
		MikrotikItem{"instance": "t075", "disabled": "yes"}, []MikrotikItem{{}, {"mode": "passive"}, {"mode": "strict"}}},
	{"/routing/rpki", nil, MikrotikItem{"group": "t075", "address": "192.0.2.75", "port": "3323", "disabled": "yes"}, []MikrotikItem{{}, {"preference": "1"}}},
	{"/routing/ospf/area", []unsettableNeed{{"/routing/ospf/instance", MikrotikItem{"name": "t075", "version": "2", "disabled": "yes"}}},
		MikrotikItem{"name": "t075", "instance": "t075", "area-id": "0.0.0.75", "disabled": "yes"}, []MikrotikItem{{}, {"type": "default"}, {"type": "stub"}, {"type": "nssa"}}},
	{"/routing/ospf/area/range", []unsettableNeed{
		{"/routing/ospf/instance", MikrotikItem{"name": "t075", "version": "2", "disabled": "yes"}},
		{"/routing/ospf/area", MikrotikItem{"name": "t075", "instance": "t075"}},
	}, MikrotikItem{"area": "t075", "prefix": "192.0.2.0/24", "disabled": "yes"}, []MikrotikItem{{}, {"advertise": "no"}}},
	{"/routing/ospf/instance", nil, MikrotikItem{"name": "t075", "version": "2", "disabled": "yes"},
		[]MikrotikItem{{}, {"version": "3"}, {"originate-default": "always"}, {"redistribute": "connected"}, {"vrf": "main"}}},
	{"/routing/ospf/interface-template", []unsettableNeed{
		{"/routing/ospf/instance", MikrotikItem{"name": "t075", "version": "2", "disabled": "yes"}},
		{"/routing/ospf/area", MikrotikItem{"name": "t075", "instance": "t075"}},
	}, MikrotikItem{"area": "t075", "disabled": "yes"},
		[]MikrotikItem{{}, {"type": "ptp"}, {"type": "nbma"}, {"type": "ptmp"}, {"auth": "simple", "auth-key": "t075"}, {"auth": "md5", "auth-key": "t075"},
			{"auth": "sha256", "auth-key": "t075"}, {"interfaces": "ether4"}}},
	{"/routing/rule", nil, MikrotikItem{"action": "lookup", "table": "main", "disabled": "yes"},
		[]MikrotikItem{{}, {"action": "lookup-only-in-table"}, {"action": "drop", "table": ""}, {"action": "unreachable", "table": ""}}},
	{"/system/logging/action", []unsettableNeed{{"/system/script", MikrotikItem{"name": "t075", "source": "#"}}}, MikrotikItem{"name": "t075", "target": "memory"},
		[]MikrotikItem{{}, {"target": "disk", "disk-file-name": "t075"}, {"target": "echo"}, {"target": "email", "email-to": "t075@example.com"}, {"target": "remote", "remote": "192.0.2.1"},
			{"target": "script", "script": "t075"}}},
	{"/system/ntp/client/servers", nil, MikrotikItem{"address": "192.0.2.75", "disabled": "yes"}, []MikrotikItem{{}, {"address": "2001:db8:75::1"}}},
	{"/tool/netwatch", nil, MikrotikItem{"host": "192.0.2.1", "type": "simple", "disabled": "yes"},
		[]MikrotikItem{{}, {"type": "icmp"}, {"type": "tcp-conn", "port": "80"}, {"type": "http-get"}, {"type": "https-get"}, {"type": "dns", "host": "t075.example"}}},
	{"/tool/traffic-monitor", nil, MikrotikItem{"name": "t075", "interface": "ether4", "disabled": "yes"},
		[]MikrotikItem{{}, {"traffic": "received"}, {"traffic": "transmitted"}, {"trigger": "below"}, {"trigger": "always"}}},
}

// The fields of settings, which have no items. The export of a router leaves the
// default out, and none of these is there with a false.
var newSettings = []string{
	"/app/settings", "/console/settings", "/interface/lte/settings", "/interface/pptp-server/server", "/interface/wifi/cap",
	"/interface/wifi/capsman", "/ip/proxy", "/ip/service/webserver", "/ip/socks", "/ip/upnp", "/ipv6/nd/prefix/default",
	"/ipv6/nd/settings", "/mpls/settings", "/routing/igmp-proxy", "/routing/settings", "/tr069-client",
}

// zeroFields returns the attributes with a false or a 0 that the first apply clears
// in some item, by menu and then by field.
func zeroFields() map[string]map[string]leftOutZero {
	res := map[string]map[string]leftOutZero{}
	resources := testAccProvider.ResourcesMap
	for _, name := range slices.Sorted(maps.Keys(resources)) {
		s := resources[name].Schema
		if _, ok := s[MetaResourcePath]; !ok {
			continue
		}
		r := leftOutResource{stateType: resources[name].CoreConfigSchema().ImpliedType(), names: shownWhenLeftOut(s), schema: s}
		none, fields, path := cty.NullVal(r.stateType), attributeFields(s), s[MetaResourcePath].Default.(string)
		for _, attribute := range r.names {
			zero := cty.False
			if s[attribute].Type == schema.TypeInt || s[attribute].Type == schema.TypeFloat {
				zero = cty.Zero
			} else if s[attribute].Type != schema.TypeBool {
				continue
			}
			if r.zeroIsSet(attribute, zero, none, none) {
				if res[path] == nil {
					res[path] = map[string]leftOutZero{}
				}
				res[path][fields[attribute]] = leftOutZero{r, attribute, zero}
			}
		}
	}
	return res
}

type leftOutZero struct {
	leftOutResource
	attribute string
	zero      cty.Value
}

// of returns the item as a state has it, with the texts only.
func (z leftOutZero) of(item MikrotikItem) cty.Value {
	attrs := nullAttributes(z.stateType)
	for name, field := range attributeFields(z.schema) {
		if v, ok := item[field]; ok && z.schema[name].Type == schema.TypeString {
			attrs[name] = cty.StringVal(v)
		}
	}
	return cty.ObjectVal(attrs)
}

// Each menu with such a field has its kinds of items.
func TestNewItems(t *testing.T) {
	defer func(v string) { RouterOSVersion = v }(RouterOSVersion)
	for _, RouterOSVersion = range []string{"7.24.8", "7.26"} {
		listed := slices.Clone(newSettings)
		for _, n := range newItems {
			listed = append(listed, n.path)
		}
		menus := slices.Sorted(maps.Keys(zeroFields()))
		if slices.Sort(listed); !slices.Equal(listed, menus) {
			t.Errorf("%s: newItems and newSettings have\n%q, and the menus are\n%q", RouterOSVersion, listed, menus)
		}
	}
}

// A new item has no false and no 0 that the first apply would take for a value that
// somebody set: otherwise the first plan of each such resource shows its removal, and
// the apply sends another value. And RouterOS takes what clears the field in each kind
// of item, which then has what a new one has.
func TestAccNewItems(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	testSetTransportEnv(t, "REST")
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeClient)
	zeros := zeroFields()
	for _, n := range newItems {
		t.Run(strings.ReplaceAll(n.path[1:], "/", "."), func(t *testing.T) {
			if _, err := ReadItems(nil, n.path, c); err != nil {
				t.Skipf("not on this router: %v", err)
			}
			for _, need := range n.needs {
				testAddItem(t, c, need.path, need.item)
			}
			for _, kind := range n.kinds {
				t.Run(strings.TrimSuffix(strings.TrimPrefix(fmt.Sprint(kind), "map["), "]"), func(t *testing.T) {
					item := maps.Clone(n.item)
					maps.Copy(item, kind)
					maps.DeleteFunc(item, func(_, v string) bool { return v == "" })
					t.Cleanup(func() {
						if t.Skipped() && n.path == "/interface/bridge/filter" {
							t.Error("every router has these rules: one that it refuses is a mistake here")
						}
					})
					id := testAddItem(t, c, n.path, item)
					read := func() MikrotikItem {
						res, err := ReadItems(&ItemId{Id, id}, n.path, c)
						if err != nil || len(*res) != 1 {
							t.Fatalf("reading it: %v", err)
						}
						return (*res)[0]
					}
					start, got := read(), []string{}
					for _, field := range slices.Sorted(maps.Keys(zeros[n.path])) {
						if _, own := item[field]; own {
							continue
						}
						if since := minVersionAttributes[n.path][zeros[n.path][field].attribute]; since != "" && !testCheckMinVersion(t, since) {
							continue
						}
						v, reported := start[field]
						zero, state := zeros[n.path][field], zeros[n.path][field].of(start)
						if slices.Contains([]string{"false", "no", "0"}, v) && zero.zeroIsSet(zero.attribute, zero.zero, state, state) {
							t.Errorf("a new item has %s = %q, and the first apply would clear it", field, v)
						}
						clear := clearingOf(zero.schema, zero.attribute, state)
						if clear.key == "" {
							t.Errorf("nothing clears %s: %s", field, clear.refused)
							continue
						}
						if _, err := UpdateItem(&ItemId{Id, id}, n.path, MikrotikItem{clear.key: clear.value}, c); err != nil {
							t.Errorf("%s=%s: %v", clear.key, clear.value, err)
						}
						now, after := read()[field]
						if reported && now != v {
							t.Errorf("a new item has %s = %q, and %q after %s=%s", field, v, now, clear.key, clear.value)
						}
						got = append(got, fmt.Sprintf("%s=%s (%v), after %s=%s %s (%v)", field, v, reported, clear.key, clear.value, now, after))
					}
					t.Logf("NEW\t%s\t%v\t%s", n.path, kind, strings.Join(got, "; "))
				})
			}
		})
	}
}
