package routeros

import (
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// An update does not send the attributes that are not in the configuration
// (isEmpty), so RouterOS has to keep a field that a write lacks, and to take
// the write. This sets each field, writes others alone, and reads the first one
// again. When RouterOS refuses a write, it looks for a field of the item that
// makes it take the same write. What it finds goes into sentWithEveryUpdate. It
// needs ROS_TEST_ALL_PAIRS, as TestAccUnsettableFieldsDepending does.
func TestAccUpdateKeepsOtherFields(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	if os.Getenv("ROS_TEST_ALL_PAIRS") == "" {
		t.Skip("set ROS_TEST_ALL_PAIRS=1 to try all fields")
	}
	testRequireTestRouter(t)
	testSetTransportEnv(t, "API")
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeClient)
	resources, dumps, total := unsettableByPath(), readSyntaxDumps(t), keptCount{}
	count := func(c keptCount) {
		total.kept, total.refused, total.same = total.kept+c.kept, total.refused+c.refused, total.same+c.same
		total.hidden, total.left = total.hidden+c.hidden, total.left+c.left
	}
	for _, r := range Provider().ResourcesMap {
		if path := GetMetadata(r.Schema).Path; resources[path] == nil {
			resources[path] = r
		}
	}
	menus := maps.Clone(unsettableMenus)
	maps.Copy(menus, otherMenus)
	for _, path := range notAllFields {
		delete(menus, path)
	}
	for _, path := range slices.Sorted(maps.Keys(menus)) {
		r, ok := resources[path]
		if !ok {
			continue
		}
		t.Run(strings.ReplaceAll(path[1:], "/", "."), func(t *testing.T) {
			count(testKeptFields(t, c, path, menus[path], r.Schema, dumps))
		})
	}
	for _, path := range keptSettings {
		t.Run(strings.ReplaceAll(path[1:], "/", "."), func(t *testing.T) {
			count(testKeptSettings(t, c, path, resources[path].Schema, dumps))
		})
	}
	if total.kept == 0 {
		t.Error("RouterOS took no field")
	}
	t.Logf("%d fields; nothing is known about %d more: for %d RouterOS refused every value, also together with "+
		"the other fields of the item, for %d it took only the one they have, and of the settings %d were not tried, as "+
		"it does not report the value to restore, and %d lists, blocks and switches", total.kept,
		total.refused+total.same+total.hidden+total.left, total.refused, total.same, total.hidden, total.left)
}

// otherMenus are menus with nothing a read clears, which unsettableMenus lacks.
var otherMenus = map[string]unsettableMenu{
	"/interface/ethernet/switch/rule": {item: MikrotikItem{"switch": "switch1", "ports": "ether4", "mac-protocol": "ip",
		"protocol": "tcp", "disabled": "yes"}},
	"/ip/hotspot/profile":      {item: MikrotikItem{"name": "t047"}},
	"/ip/ipsec/mode-config":    {item: MikrotikItem{"name": "t047"}},
	"/ip/ipsec/profile":        {item: MikrotikItem{"name": "t047"}},
	"/ip/traffic-flow/target":  {item: MikrotikItem{"dst-address": "192.0.2.35"}},
	"/queue/type":              {item: MikrotikItem{"name": "t047", "kind": "pcq"}},
	"/tool/graphing/interface": {item: MikrotikItem{"interface": "all"}},
	"/tool/graphing/queue":     {item: MikrotikItem{"simple-queue": "all"}},
	"/tool/graphing/resource":  {item: MikrotikItem{"allow-address": "192.0.2.35/32"}},
}

// keptSettings are menus with one item, without those that can cut off the
// router, change its clock, or reach another host.
var keptSettings = []string{
	"/interface/l2tp-server/server",
	"/interface/sstp-server/server",
	"/ip/dns",
	"/ip/firewall/connection/tracking",
	"/ip/ipsec/settings",
	"/ip/neighbor/discovery-settings",
	"/ip/smb",
	"/ip/traffic-flow",
	"/ip/traffic-flow/ipfix",
	"/ppp/aaa",
	"/radius/incoming",
	"/snmp",
	"/system/note",
	"/system/ntp/server",
	"/tool/e-mail",
	"/tool/sniffer",
}

// otherSamples are values of fields without a fixed set of words.
var otherSamples = []string{"1400", "1", "10", "1600", "4096", "10s", "10m", "t035", "02:00:00:00:35:01", "192.0.2.1", "192.0.2.0/24"}

// keptSamples are values as in unsettableMenu.fields, each with the fields
// RouterOS wants with it, for the fields that take none of the others.
var keptSamples = map[string]string{
	"/interface/bonding":       "min-links=1 mode=802.3ad",
	"/interface/bridge/filter": "new-priority=5 action=set-priority",
	"/interface/ethernet/switch/rule": `
		dst-mac-address=02:00:00:00:35:01/FF:FF:FF:FF:FF:FF
		src-mac-address=02:00:00:00:35:01/FF:FF:FF:FF:FF:FF
	`,
	"/interface/l2tp-ether": `
		peer-cookie=0123456789abcdef
		send-cookie=0123456789abcdef
	`,
	"/interface/wireguard":    "private-key=YAnz5TF+lXXJte14tji3zlMNftft3yk4kO1xAhMkZ2c=",
	"/ip/dhcp-server/lease":   "dhcp-option=t047",
	"/ip/dhcp-server/network": "dhcp-option=t047",
	"/ip/dns/static": `
		mx-preference=10 type=MX mx-exchange=mx.example
		srv-port=5060 type=SRV srv-target=srv.example
		srv-priority=1 type=SRV srv-target=srv.example
		srv-weight=2 type=SRV srv-target=srv.example
	`,
	"/ip/firewall/mangle": `
		new-dscp=5 action=change-dscp
		new-ttl=set:5 action=change-ttl
	`,
	"/ip/hotspot/user":      "email=t047@example.com",
	"/ipv6/dhcp-server":     "dhcp-option=t047",
	"/ipv6/firewall/mangle": "new-hop-limit=set:5 action=change-hop-limit",
	"/ipv6/nd":              "ra-interval=1m-5m",
	"/queue/simple": `
		total-burst-limit=4M total-max-limit=2M total-burst-time=10s
		total-limit-at=1M total-max-limit=2M
	`,
	"/queue/type": `
		codel-ce-threshold=5ms kind=codel
		fq-codel-ce-threshold=5ms kind=fq-codel
	`,
	"/routing/bgp/vpn": `
		export.route-targets=65000:5
		import.route-targets=65000:5
	`,
	"/system/logging/action": "script=t047 target=script",
	"/user-manager/user": `
		attributes=Framed-IP-Address:192.0.2.9
		otp-secret=JBSWY3DPEHPK3PXP
	`,
}

// neverWithout are the fields that an item gets in each test, also where RouterOS takes one
// without: it does not remove such an item ("could not get interface index for device"), and
// takes no second one. The provider requires them.
var neverWithout = map[string]string{"/ipv6/nd/proxy": "interface"}

// turnedOnOnce are the menus whose item is not turned off and on again here: RouterOS 7.25.3 and 7.26rc4 then refuse to turn
// it off or to remove it until the router starts again. The provider makes a new one (xfrmTurnOnDiff).
var turnedOnOnce = map[string]bool{"/interface/xfrm": true}

// keptNeeds are the items that the samples name.
var keptNeeds = map[string][]unsettableNeed{
	"/ip/dhcp-server/lease":   {{"/ip/dhcp-server/option", MikrotikItem{"name": "t047", "code": "250", "value": "'t047'"}}},
	"/ip/dhcp-server/network": {{"/ip/dhcp-server/option", MikrotikItem{"name": "t047", "code": "250", "value": "'t047'"}}},
	"/ipv6/dhcp-server":       {{"/ipv6/dhcp-server/option", MikrotikItem{"name": "t047", "code": "250", "value": "'t047'"}}},
	"/system/logging/action":  {{"/system/script", MikrotikItem{"name": "t047", "source": ":nothing"}}},
}

// keptValues returns the values to try for a field.
func keptValues(t *testing.T, dumps []syntaxKeywords, key string, ty schema.ValueType) (values []string) {
	t.Helper()
	if ty == schema.TypeBool {
		return []string{"yes", "no"}
	}
	for _, v := range append(sweepValues(t, dumps, key), otherSamples...) {
		if !emptyValue(ty, v) {
			values = append(values, v)
		}
	}
	return values
}

// keptCount counts the fields RouterOS kept, those for which it refused every
// value, those for which it took no other value than the one they have, and the
// settings that were not tried: not reported, or left out.
type keptCount struct{ kept, refused, same, hidden, left int }

// keptItem is an item, or the settings of a menu, to try the fields on.
type keptItem struct {
	path  string
	s     map[string]*schema.Schema
	read  func() MikrotikItem
	write func(MikrotikItem) error
	seen  map[string]bool // the errors that were looked into
}

// reWrongValue matches the errors about a value itself. No single field helps
// there, so the write is only tried with all of them, to save time.
var reWrongValue = regexp.MustCompile(`input does not match any value|invalid value|ambiguous value|unknown parameter|` +
	`no such item|out of range|value of `)

// others returns the fields the item has that an update could send with item.
func (k *keptItem) others(item MikrotikItem) MikrotikItem {
	res := MikrotikItem{}
	for field, v := range k.read() {
		top, sub, _ := strings.Cut(field, ".")
		attr := k.s[KebabToSnake(top)]
		if _, ok := item[field]; ok || attr == nil || attr.Computed && !attr.Optional || v == "" || strings.Contains(v, "*****") {
			continue
		}
		if block, ok := attr.Elem.(*schema.Resource); ok {
			if a := block.Schema[KebabToSnake(sub)]; a == nil || a.Computed && !a.Optional {
				continue
			}
		}
		res[field] = yesNo(v)
	}
	return res
}

func yesNo(v string) string {
	if w, ok := map[string]string{"true": "yes", "false": "no"}[v]; ok {
		return w
	}
	return v
}

// update writes the fields of item as an update of the provider does, and tells
// whether RouterOS took them. Some writes RouterOS judges by what is in them,
// not by what the item has: the test fails when it takes the write only
// together with another field of the item. what describes the item.
func (k *keptItem) update(t *testing.T, what string, item MikrotikItem) bool {
	t.Helper()
	with := func(more MikrotikItem) error {
		all := maps.Clone(more)
		maps.Copy(all, item)
		return k.write(all)
	}
	others, always := k.others(item), MikrotikItem{}
	for _, field := range sentWithEveryUpdate[k.path] {
		if v, ok := others[field]; ok {
			always[field] = v
		}
	}
	err := with(always)
	if err == nil {
		return true
	}
	message := err.Error()
	for _, v := range item {
		message = strings.ReplaceAll(message, v, "")
	}
	message += fmt.Sprint(what, slices.Sorted(maps.Keys(item)))
	if k.seen[message] {
		return false
	}
	k.seen[message] = true
	// RouterOS takes mx-preference of an A record together with the address, and drops it.
	stored := func() bool {
		now := k.read()
		for field, v := range item {
			if v != "" && !reports(now, field) {
				return false
			}
		}
		return true
	}
	all := with(others) == nil && stored()
	if !all && reWrongValue.MatchString(message) {
		return false
	}
	for _, field := range slices.Sorted(maps.Keys(others)) {
		if with(MikrotikItem{field: others[field]}) == nil && stored() {
			t.Errorf("%s: %s: RouterOS refuses %v (%v), and takes it with %s=%s: add the field to sentWithEveryUpdate",
				k.path, what, item, err, field, others[field])
			return true
		}
	}
	if all {
		t.Errorf("%s: %s: RouterOS refuses %v (%v), and takes it with all of %v", k.path, what, item, err, others)
		return true
	}
	return false
}

// Writes of one field of a pair or group, as an update sends them when the
// others are not in the configuration: what it requires, what changes, and
// sentWithEveryUpdate. RouterOS has to take each and to keep the rest of the
// item, also a value of its own where the default comes from the other field.
func TestAccUpdateWithoutCompanions(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	testSetTransportEnv(t, "API")
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeClient)
	resources := map[string]*schema.Resource{}
	for _, r := range Provider().ResourcesMap {
		resources[GetMetadata(r.Schema).Path] = r
	}
	peer := unsettableNeed{"/ip/ipsec/peer", MikrotikItem{"name": "t047", "address": "192.0.2.1/32", "disabled": "yes"}}
	for _, tt := range []struct {
		path     string
		needs    []unsettableNeed
		item     MikrotikItem
		required []string
		writes   []MikrotikItem
	}{
		{"/system/keymat-provider", nil,
			// "ssl" is a certificate of the test router.
			MikrotikItem{"name": "t047", "type": "qkd", "qkd-address": "192.0.2.2", "qkd-certificate": "ssl", "key-size": "128",
				"qkd-kme-id": "k", "qkd-peer-sae-id": "p"},
			[]string{"name", "type"},
			[]MikrotikItem{{"key-size": "256"}, {"qkd-address": "192.0.2.3"}, {"qkd-kme-id": "k2"}, {"qkd-peer-sae-id": "p2"},
				{"disabled": "yes"}}},
		{"/system/keymat-provider", nil,
			MikrotikItem{"name": "t047", "type": "hkdf", "hkdf-secret": strings.Repeat("0a", 32), "key-size": "128"},
			[]string{"name", "type"},
			[]MikrotikItem{{"key-size": "256"}, {"hkdf-hash": "sha512"}, {"hkdf-secret": strings.Repeat("0B", 32)}, {"disabled": "yes"}}},
		{"/ip/ipsec/identity", []unsettableNeed{peer},
			MikrotikItem{"peer": "t047", "auth-method": "digital-signature", "certificate": "ssl", "disabled": "yes"},
			[]string{"peer"},
			[]MikrotikItem{{"certificate": "ssl", "comment": "t035"}, {"comment": "t035"}}},
		{"/ip/ipsec/identity", []unsettableNeed{{"/ip/ipsec/peer", MikrotikItem{"name": "t047", "address": "192.0.2.1/32",
			"exchange-mode": "ike2", "passive": "yes", "disabled": "yes"}}},
			MikrotikItem{"peer": "t047", "auth-method": "eap-radius", "certificate": "ssl", "disabled": "yes"},
			[]string{"peer"},
			[]MikrotikItem{{"comment": "t035"}}},
		{"/ip/ipsec/identity", []unsettableNeed{peer, {"/ip/ipsec/key/rsa", MikrotikItem{"name": "t047", "key-size": "2048"}}},
			MikrotikItem{"peer": "t047", "auth-method": "rsa-key", "key": "t047", "remote-key": "t047", "disabled": "yes"},
			[]string{"peer"},
			[]MikrotikItem{{"key": "t047", "comment": "t035"}, {"remote-key": "t047", "comment": "t035"}, {"comment": "t035"}}},
		{"/ip/ipsec/identity", []unsettableNeed{peer},
			MikrotikItem{"peer": "t047", "auth-method": "pre-shared-key-xauth", "secret": "t047", "username": "u", "password": "p",
				"disabled": "yes"},
			[]string{"peer"},
			[]MikrotikItem{{"secret": "t048"}, {"username": "v"}, {"password": "q"}, {"comment": "t035"}}},
		{"/ip/ipsec/identity", []unsettableNeed{peer},
			MikrotikItem{"peer": "t047", "auth-method": "rsa-signature-hybrid", "remote-certificate": "ssl", "username": "u",
				"password": "p", "disabled": "yes"},
			[]string{"peer"},
			[]MikrotikItem{{"username": "v"}, {"password": "q"}, {"comment": "t035"}}},
		{"/ip/ipsec/peer", []unsettableNeed{{"/ip/ipsec/profile", MikrotikItem{"name": "t047", "dh-group": "modp2048"}}},
			MikrotikItem{"name": "t047", "address": "192.0.2.1/32", "exchange-mode": "aggressive", "profile": "t047", "disabled": "yes"},
			[]string{"name"},
			[]MikrotikItem{{"port": "501"}, {"address": "192.0.2.2/32"}, {"comment": "t035"}}},
		{"/ipv6/address", nil,
			MikrotikItem{"address": "fe80::35/64", "interface": "ether4", "auto-link-local": "no", "advertise": "no", "disabled": "yes"},
			[]string{"interface"},
			[]MikrotikItem{{"address": "fe80::36/64"}, {"comment": "t035"}}},
		{"/ip/ipsec/policy", []unsettableNeed{peer},
			MikrotikItem{"peer": "t047", "tunnel": "yes", "src-address": "192.0.2.0/24", "dst-address": "198.51.100.0/24",
				"protocol": "tcp", "dst-port": "80", "disabled": "yes"},
			[]string{"peer", "tunnel", "src-address", "dst-address"},
			[]MikrotikItem{{"dst-port": "81"}, {"src-port": "81"}, {"comment": "t035"}}},
		{"/interface/lte/apn", []unsettableNeed{{"/interface/bridge", MikrotikItem{"name": "t047"}}},
			MikrotikItem{"name": "t047", "apn": "t", "passthrough-interface": "t047", "passthrough-mac": "auto"},
			[]string{"name", "apn"},
			[]MikrotikItem{{"passthrough-mac": "02:00:00:00:35:01"}, {"comment": "t035"}}},
		{"/queue/simple", nil,
			MikrotikItem{"name": "t047", "target": "192.0.2.1/32", "limit-at": "1M/1M", "max-limit": "2M/2M", "disabled": "yes"},
			[]string{"name", "target"},
			[]MikrotikItem{{"limit-at": "1500k/1500k"}, {"max-limit": "3M/3M"}}},
		{"/queue/simple", nil,
			MikrotikItem{"name": "t047", "target": "192.0.2.1/32", "limit-at": "1M/1M", "max-limit": "2M/2M", "burst-limit": "4M/4M",
				"burst-threshold": "1M/1M", "burst-time": "10s/10s", "disabled": "yes"},
			[]string{"name", "target"},
			[]MikrotikItem{{"burst-limit": "5M/5M", "burst-threshold": "1500k/1500k"}, {"burst-limit": "5M/5M"},
				{"burst-threshold": "1500k/1500k"}, {"burst-time": "12s/12s"}, {"limit-at": "1500k/1500k"}, {"max-limit": "3M/3M"}}},
		{"/queue/simple", nil,
			MikrotikItem{"name": "t047", "target": "192.0.2.1/32", "total-limit-at": "1M", "total-max-limit": "2M",
				"total-burst-limit": "4M", "total-burst-threshold": "1M", "total-burst-time": "10s", "disabled": "yes"},
			[]string{"name", "target"},
			[]MikrotikItem{{"total-limit-at": "1500k"}, {"total-max-limit": "3M"}, {"total-burst-limit": "5M"},
				{"total-burst-threshold": "1500k"}, {"total-burst-time": "12s"}}},
		{"/queue/tree", nil,
			MikrotikItem{"name": "t047", "parent": "global", "limit-at": "1M", "max-limit": "2M", "burst-limit": "4M",
				"burst-threshold": "1M", "burst-time": "10s", "disabled": "yes"},
			[]string{"name", "parent"},
			[]MikrotikItem{{"burst-limit": "5M", "burst-threshold": "1500k"}, {"burst-limit": "5M"}, {"burst-threshold": "1500k"},
				{"burst-time": "12s"}, {"limit-at": "1500k"}, {"max-limit": "3M"}}},
		{"/user-manager/limitation", nil,
			MikrotikItem{"name": "t047", "rate-limit-rx": "1M", "rate-limit-burst-rx": "2M", "rate-limit-burst-threshold-rx": "1M",
				"rate-limit-burst-time-rx": "10s"},
			[]string{"name"},
			[]MikrotikItem{{"rate-limit-rx": "1M", "rate-limit-burst-rx": "3M", "rate-limit-burst-threshold-rx": "1M"},
				{"rate-limit-rx": "1500k"}, {"rate-limit-burst-rx": "3M"}, {"rate-limit-burst-time-rx": "12s"}}},
		{"/interface/l2tp-ether", nil,
			MikrotikItem{"name": "t047", "connect-to": "192.0.2.1", "circuit-id": "t047", "unmanaged-mode": "yes",
				"local-address": "192.0.2.2", "local-tunnel-id": "1", "remote-tunnel-id": "2", "local-session-id": "3",
				"remote-session-id": "4", "disabled": "yes"},
			[]string{"name"},
			[]MikrotikItem{{"local-address": "192.0.2.3"}, {"local-tunnel-id": "9"}, {"mtu": "1400"}, {"comment": "t035"}}},
		{"/interface/l2tp-ether", nil,
			MikrotikItem{"name": "t047", "connect-to": "192.0.2.1", "disabled": "yes"},
			[]string{"name"},
			[]MikrotikItem{{"mtu": "1400"}, {"comment": "t035"}}},
		{"/ip/dns/static", nil,
			MikrotikItem{"regexp": "t047", "address": "192.0.2.1", "disabled": "yes"},
			nil,
			[]MikrotikItem{{"regexp": "t048"}, {"address": "192.0.2.2"}, {"comment": "t035"}}},
		// From here on: a field with a default that RouterOS takes from another one, or that comes with it,
		// has a value of its own, and the other one changes.
		{"/ip/address", nil,
			MikrotikItem{"address": "192.0.2.1/32", "network": "203.0.113.1", "interface": "ether4", "disabled": "yes"},
			[]string{"interface"},
			[]MikrotikItem{{"address": "192.0.2.2/32"}, {"address": "192.0.2.1/32", "comment": "t035"}}},
		{"/interface/macvlan", nil,
			MikrotikItem{"name": "t047", "interface": "ether4", "mac-address": "02:00:00:00:35:01", "disabled": "yes"},
			[]string{"name"},
			[]MikrotikItem{{"interface": "ether3"}, {"disabled": "no"}}},
		{"/interface/vxlan", nil,
			MikrotikItem{"name": "t047", "vni": "4711", "mac-address": "02:00:00:00:35:01", "disabled": "yes"},
			[]string{"name"},
			[]MikrotikItem{{"vni": "4712"}, {"disabled": "no"}}},
		{"/interface/vxlan", []unsettableNeed{{"/interface/bridge", MikrotikItem{"name": "t035b"}}},
			MikrotikItem{"name": "t047", "vni": "4711", "bridge": "t035b", "bridge-pvid": "35", "disabled": "yes"},
			[]string{"name", "vni"},
			[]MikrotikItem{{"bridge": "bridge"}, {"comment": "t035"}}},
		{"/interface/bridge", nil,
			MikrotikItem{"name": "t047", "auto-mac": "no", "admin-mac": "02:00:00:00:35:01", "protocol-mode": "rstp",
				"priority": "0x7000", "forward-delay": "10s", "max-message-age": "15s", "transmit-hold-count": "5"},
			[]string{"name"},
			[]MikrotikItem{{"protocol-mode": "stp"}, {"mtu": "1400"}}},
		{"/interface/bridge", nil,
			MikrotikItem{"name": "t047", "igmp-snooping": "yes", "igmp-version": "2", "query-interval": "1m",
				"query-response-interval": "5s", "startup-query-interval": "20s", "startup-query-count": "3",
				"last-member-query-count": "3", "membership-interval": "5m", "querier-interval": "5m"},
			[]string{"name"},
			[]MikrotikItem{{"igmp-version": "3"}, {"multicast-querier": "yes"}, {"query-interval": "2m"},
				{"query-response-interval": "6s"}, {"startup-query-count": "4"}}},
		{"/interface/bridge", nil,
			MikrotikItem{"name": "t047", "vlan-filtering": "yes", "pvid": "35", "ether-type": "0x88a8",
				"frame-types": "admit-only-vlan-tagged"},
			[]string{"name"},
			[]MikrotikItem{{"ingress-filtering": "no"}, {"pvid": "36"}, {"ether-type": "0x8100"}}},
		{"/interface/bridge/port", nil,
			MikrotikItem{"bridge": "bridge", "interface": "ether4", "path-cost": "35", "internal-path-cost": "36", "disabled": "yes"},
			[]string{"bridge"},
			[]MikrotikItem{{"disabled": "no"}, {"comment": "t035"}}},
		{"/interface/lte/apn", []unsettableNeed{{"/interface/bridge", MikrotikItem{"name": "t047"}}},
			MikrotikItem{"name": "t047", "apn": "t", "passthrough-interface": "t047", "passthrough-mac": "02:00:00:00:35:01"},
			[]string{"name", "apn"},
			[]MikrotikItem{{"passthrough-interface": "ether4"}}},
		{"/interface/dot1x/server", nil,
			MikrotikItem{"interface": "ether4", "auth-types": "mac-auth", "mac-auth-mode": "mac-as-username-and-password",
				"radius-mac-format": "XXXXXXXXXXXX", "disabled": "yes"},
			[]string{"interface"},
			[]MikrotikItem{{"auth-types": "dot1x,mac-auth"}, {"comment": "t035"}}},
		{"/interface/vrrp", nil,
			MikrotikItem{"name": "t047", "interface": "ether4", "vrid": "47", "sync-connection-tracking": "yes",
				"remote-address": "192.0.2.1", "connection-tracking-port": "8300", "disabled": "yes"},
			[]string{"name"},
			[]MikrotikItem{{"vrid": "48"}, {"interface": "ether3"}}},
		{"/interface/pppoe-client", nil,
			MikrotikItem{"name": "t047", "interface": "ether4", "add-default-route": "yes", "default-route-distance": "35",
				"disabled": "yes"},
			[]string{"name"},
			[]MikrotikItem{{"interface": "ether3"}, {"use-peer-dns": "yes"}}},
		{"/interface/l2tp-client", nil,
			MikrotikItem{"name": "t047", "connect-to": "192.0.2.1", "user": "u", "add-default-route": "yes",
				"default-route-distance": "35", "disabled": "yes"},
			[]string{"name"},
			[]MikrotikItem{{"connect-to": "192.0.2.2"}}},
		{"/interface/sstp-client", nil,
			MikrotikItem{"name": "t047", "connect-to": "192.0.2.1", "user": "u", "add-default-route": "yes",
				"default-route-distance": "35", "disabled": "yes"},
			[]string{"name"},
			[]MikrotikItem{{"connect-to": "192.0.2.2"}}},
		{"/ip/dhcp-client", nil,
			MikrotikItem{"interface": "ether4", "add-default-route": "yes", "default-route-distance": "35", "disabled": "yes"},
			[]string{"interface"},
			[]MikrotikItem{{"add-default-route": "special-classless"}, {"use-peer-dns": "no"}}},
		{"/ipv6/dhcp-client", nil,
			MikrotikItem{"interface": "ether4", "request": "prefix", "pool-name": "t047", "add-default-route": "yes",
				"default-route-distance": "35", "disabled": "yes"},
			[]string{"interface", "request"},
			[]MikrotikItem{{"pool-name": "t048"}}},
		{"/ip/dhcp-server", nil,
			MikrotikItem{"name": "t047", "interface": "ether4", "bootp-support": "dynamic", "bootp-lease-time": "1h", "disabled": "yes"},
			[]string{"name"},
			[]MikrotikItem{{"lease-time": "2h"}, {"interface": "ether3"}}},
		{"/ip/dhcp-server/network", nil,
			MikrotikItem{"address": "192.0.2.0/24", "netmask": "25", "gateway": "192.0.2.1"},
			nil,
			[]MikrotikItem{{"address": "198.51.100.0/24"}, {"gateway": "192.0.2.2"}}},
		{"/ip/dns/static", nil,
			MikrotikItem{"name": "t047.example", "type": "SRV", "srv-target": "srv.example", "srv-port": "5060", "srv-priority": "3",
				"srv-weight": "5", "disabled": "yes"},
			[]string{"name", "type"},
			[]MikrotikItem{{"srv-target": "srv2.example"}, {"srv-port": "5061"}, {"srv-priority": "4"}, {"srv-weight": "6"}}},
		{"/ip/dns/static", nil,
			MikrotikItem{"name": "t047.example", "type": "MX", "mx-exchange": "mx.example", "mx-preference": "35", "disabled": "yes"},
			[]string{"name", "type"},
			[]MikrotikItem{{"mx-exchange": "mx2.example"}, {"comment": "t035"}}},
		{"/ip/firewall/mangle", nil,
			MikrotikItem{"chain": "prerouting", "action": "change-dscp", "new-dscp": "5", "passthrough": "no", "disabled": "yes"},
			[]string{"chain", "action"},
			[]MikrotikItem{{"new-dscp": "6"}, {"comment": "t035"}}},
		{"/ip/hotspot/profile", nil,
			MikrotikItem{"name": "t047", "login-by": "cookie,http-chap,mac", "http-cookie-lifetime": "1d",
				"mac-auth-mode": "mac-as-username-and-password", "use-radius": "yes", "radius-interim-update": "5m",
				"radius-mac-format": "XXXXXXXXXXXX", "nas-port-type": "ethernet"},
			[]string{"name"},
			[]MikrotikItem{{"login-by": "cookie,http-chap,https,mac"}, {"nas-port-type": "cable"}}},
		{"/ip/hotspot/user/profile", nil,
			MikrotikItem{"name": "t047", "add-mac-cookie": "yes", "mac-cookie-timeout": "1d", "transparent-proxy": "yes",
				"open-status-page": "http-login"},
			[]string{"name"},
			[]MikrotikItem{{"shared-users": "2"}, {"add-mac-cookie": "yes", "idle-timeout": "5m"}}},
		{"/ip/ipsec/identity", []unsettableNeed{{"/ip/ipsec/peer", MikrotikItem{"name": "t047", "address": "192.0.2.1/32",
			"exchange-mode": "ike2", "disabled": "yes"}}},
			MikrotikItem{"peer": "t047", "auth-method": "pre-shared-key", "secret": "t047", "my-id": "fqdn:a.example",
				"remote-id": "fqdn:b.example", "disabled": "yes"},
			[]string{"peer"},
			[]MikrotikItem{{"remote-id": "fqdn:c.example"}, {"my-id": "fqdn:c.example"}}},
		{"/ip/ipsec/mode-config", nil,
			MikrotikItem{"name": "t047", "address": "192.0.2.9", "address-prefix-length": "28", "system-dns": "no"},
			[]string{"name"},
			[]MikrotikItem{{"address": "192.0.2.10"}, {"split-include": "198.51.100.0/24"}}},
		{"/ip/ipsec/peer", nil,
			MikrotikItem{"name": "t047", "address": "192.0.2.1/32", "passive": "yes", "disabled": "yes"},
			[]string{"name"},
			[]MikrotikItem{{"address": "192.0.2.2/32"}}},
		{"/ip/ipsec/profile", nil,
			MikrotikItem{"name": "t047", "dpd-interval": "10s", "dpd-maximum-failures": "7"},
			[]string{"name"},
			[]MikrotikItem{{"dpd-interval": "20s"}}},
		{"/ip/route", nil,
			MikrotikItem{"dst-address": "198.51.100.0/24", "gateway": "192.0.2.1", "distance": "35", "scope": "25", "target-scope": "11",
				"disabled": "yes"},
			nil,
			[]MikrotikItem{{"gateway": "192.0.2.2"}, {"dst-address": "203.0.113.0/24"}, {"disabled": "no"}}},
		{"/ipv6/address", nil,
			MikrotikItem{"address": "2001:db8:47::1/64", "interface": "ether4", "advertise": "no", "disabled": "yes"},
			[]string{"interface"},
			[]MikrotikItem{{"address": "2001:db8:48::1/64"}}},
		{"/ipv6/route", nil,
			MikrotikItem{"dst-address": "2001:db8:47::/64", "gateway": "2001:db8::1", "distance": "35", "scope": "25",
				"target-scope": "11", "disabled": "yes"},
			nil,
			[]MikrotikItem{{"gateway": "2001:db8::2"}, {"dst-address": "2001:db8:48::/64"}, {"disabled": "no"}}},
		{"/queue/type", nil,
			MikrotikItem{"name": "t047", "kind": "fq-codel", "fq-codel-limit": "2000", "fq-codel-flows": "512",
				"fq-codel-quantum": "1000", "fq-codel-target": "10ms", "fq-codel-interval": "200ms"},
			[]string{"name", "kind"},
			[]MikrotikItem{{"fq-codel-limit": "3000"}, {"fq-codel-target": "11ms"}, {"fq-codel-interval": "300ms"}}},
		{"/queue/type", nil,
			MikrotikItem{"name": "t047", "kind": "red", "red-limit": "80", "red-min-threshold": "15", "red-max-threshold": "60",
				"red-burst": "30", "red-avg-packet": "900"},
			[]string{"name", "kind"},
			[]MikrotikItem{{"red-limit": "90"}, {"red-max-threshold": "55"}}},
		{"/routing/rule", []unsettableNeed{{"/routing/table", MikrotikItem{"name": "t047", "fib": ""}}},
			MikrotikItem{"action": "lookup", "table": "t047", "disabled": "yes"},
			nil,
			[]MikrotikItem{{"action": "lookup-only-in-table"}, {"comment": "t035"}}},
		{"/system/logging/action", nil,
			MikrotikItem{"name": "t047", "target": "remote", "remote": "192.0.2.1", "remote-port": "1514", "src-address": "192.0.2.3"},
			[]string{"name", "target"},
			[]MikrotikItem{{"remote": "192.0.2.2"}, {"remote-port": "1515"}}},
		{"/system/logging/action", nil,
			MikrotikItem{"name": "t047", "target": "disk", "disk-file-name": "t047", "disk-file-count": "3", "disk-lines-per-file": "100"},
			[]string{"name", "target"},
			[]MikrotikItem{{"disk-file-count": "4"}, {"disk-lines-per-file": "200"}}},
		{"/system/scheduler", nil,
			MikrotikItem{"name": "t047", "on-event": "#", "start-date": "2036-01-02", "start-time": "10:00:00", "interval": "1h",
				"disabled": "yes"},
			[]string{"name", "on-event"},
			[]MikrotikItem{{"start-time": "11:00:00"}, {"interval": "2h"}}},
		{"/interface/wireguard/peers", nil,
			MikrotikItem{"interface": "wg1", "public-key": "yGXQ7Y0p9ny/nrfx4z8dQ7S0mUHkV79+oF5yCkuGSQ4=",
				"allowed-address": "192.0.2.0/24", "endpoint-address": "192.0.2.1", "endpoint-port": "13235",
				"persistent-keepalive": "25s", "disabled": "yes"},
			[]string{"interface", "public-key"},
			[]MikrotikItem{{"endpoint-address": "192.0.2.2"}, {"endpoint-port": "13236"}}},
		{"/interface/bridge/port", []unsettableNeed{{"/interface/bridge", MikrotikItem{"name": "t035b"}}},
			MikrotikItem{"bridge": "bridge", "interface": "ether4", "frame-types": "admit-only-vlan-tagged", "ingress-filtering": "no",
				"horizon": "35", "edge": "yes", "path-cost": "35", "pvid": "35", "priority": "0x70", "disabled": "yes"},
			nil,
			[]MikrotikItem{{"bridge": "t035b", "interface": "ether4"}, {"bridge": "bridge", "interface": "ether3"}}},
		{"/interface/gre", nil,
			MikrotikItem{"name": "t047", "remote-address": "192.0.2.1", "local-address": "192.0.2.3", "keepalive": "20s,5",
				"mtu": "1400", "disabled": "yes"},
			[]string{"name"},
			[]MikrotikItem{{"remote-address": "192.0.2.2"}}},
		{"/interface/ipip", nil,
			MikrotikItem{"name": "t047", "remote-address": "192.0.2.1", "local-address": "192.0.2.3", "keepalive": "20s,5",
				"mtu": "1400", "disabled": "yes"},
			[]string{"name"},
			[]MikrotikItem{{"remote-address": "192.0.2.2"}}},
		{"/interface/eoip", nil,
			MikrotikItem{"name": "t047", "remote-address": "192.0.2.1", "tunnel-id": "47", "local-address": "192.0.2.3",
				"keepalive": "20s,5", "mtu": "1400", "disabled": "yes"},
			[]string{"name"},
			[]MikrotikItem{{"remote-address": "192.0.2.2"}, {"tunnel-id": "48"}}},
		{"/interface/gre6", nil,
			MikrotikItem{"name": "t047", "remote-address": "2001:db8::1", "local-address": "2001:db8::3", "keepalive": "20s,5",
				"mtu": "1400", "disabled": "yes"},
			[]string{"name"},
			[]MikrotikItem{{"remote-address": "2001:db8::2"}}},
		{"/interface/ipipv6", nil,
			MikrotikItem{"name": "t047", "remote-address": "2001:db8::1", "local-address": "2001:db8::3", "keepalive": "20s,5",
				"mtu": "1400", "disabled": "yes"},
			[]string{"name"},
			[]MikrotikItem{{"remote-address": "2001:db8::2"}}},
		{"/interface/6to4", nil,
			MikrotikItem{"name": "t047", "remote-address": "192.0.2.1", "local-address": "192.0.2.3", "keepalive": "20s,5",
				"mtu": "1400", "disabled": "yes"},
			[]string{"name"},
			[]MikrotikItem{{"remote-address": "192.0.2.2"}}},
		{"/interface/ovpn-client", nil,
			MikrotikItem{"name": "t047", "connect-to": "192.0.2.1", "user": "u", "mode": "ethernet",
				"mac-address": "02:00:00:00:35:01", "disabled": "yes"},
			[]string{"name", "user"},
			[]MikrotikItem{{"connect-to": "192.0.2.2"}}},
		{"/interface/veth", nil,
			MikrotikItem{"name": "t047", "address": "192.0.2.9/24", "mac-address": "02:00:00:00:35:01",
				"container-mac-address": "02:00:00:00:35:02"},
			[]string{"name"},
			[]MikrotikItem{{"address": "192.0.2.10/24"}}},
		{"/interface/vlan", nil,
			MikrotikItem{"name": "t047", "vlan-id": "47", "interface": "ether4", "mtu": "1400", "disabled": "yes"},
			[]string{"name", "vlan-id"},
			[]MikrotikItem{{"interface": "ether3"}}},
		{"/interface/vrrp", nil,
			MikrotikItem{"name": "t047", "interface": "ether4", "vrid": "47", "version": "3", "v3-protocol": "ipv6", "disabled": "yes"},
			[]string{"name"},
			[]MikrotikItem{{"interface": "ether3"}}},
		// Only on a router with two radios.
		{"/interface/wifi", nil,
			MikrotikItem{"name": "t047", "master-interface": "wifi1", "mac-address": "02:00:00:00:35:01", "disabled": "yes"},
			[]string{"name"},
			[]MikrotikItem{{"master-interface": "wifi2"}}},
		{"/ip/arp", nil,
			MikrotikItem{"address": "192.0.2.1", "interface": "ether4", "mac-address": "02:00:00:00:35:01", "disabled": "yes"},
			nil,
			[]MikrotikItem{{"address": "192.0.2.2", "interface": "ether4"}, {"address": "192.0.2.1", "interface": "ether3"}}},
		{"/ip/dhcp-relay", nil,
			MikrotikItem{"name": "t047", "interface": "ether4", "dhcp-server": "192.0.2.1", "local-address": "192.0.2.3",
				"disabled": "yes"},
			[]string{"name", "dhcp-server"},
			[]MikrotikItem{{"interface": "ether3"}}},
		{"/ip/route", nil,
			MikrotikItem{"dst-address": "198.51.100.0/24", "gateway": "192.0.2.1", "vrf-interface": "ether4", "disabled": "yes"},
			nil,
			[]MikrotikItem{{"gateway": "192.0.2.2"}}},
		{"/routing/bgp/connection", []unsettableNeed{
			{"/routing/bgp/instance", MikrotikItem{"name": "t047", "as": "65000", "disabled": "yes"}},
			{"/routing/bgp/instance", MikrotikItem{"name": "t035i", "as": "65001", "disabled": "yes"}},
			{"/ip/vrf", MikrotikItem{"name": "t035v", "interfaces": "none", "disabled": "yes"}},
			{"/routing/table", MikrotikItem{"name": "t035t", "fib": ""}}},
			MikrotikItem{"name": "t047", "instance": "t047", "local.role": "ebgp", "remote.address": "192.0.2.1", "vrf": "t035v",
				"routing-table": "t035t", "disabled": "yes"},
			[]string{"name", "local.role"},
			[]MikrotikItem{{"instance": "t035i"}, {"remote.address": "192.0.2.2"}}},
	} {
		t.Run(strings.ReplaceAll(tt.path[1:], "/", "."), func(t *testing.T) {
			u := addUnsettableItem(t, c, tt.path, unsettableMenu{needs: tt.needs, item: tt.item})
			k := &keptItem{path: tt.path, s: resources[tt.path].Schema, read: u.read, seen: map[string]bool{}}
			k.write = func(item MikrotikItem) error {
				_, err := UpdateItem(&ItemId{Id, u.id}, tt.path, maps.Clone(item), c) // it adds the .id
				return err
			}
			for _, field := range slices.Sorted(maps.Keys(tt.item)) {
				if k.others(MikrotikItem{})[field] == "" {
					t.Errorf("a read has no %s, so nobody can tell whether RouterOS keeps it", field)
				}
			}
			for _, write := range tt.writes {
				item := maps.Clone(write)
				for _, field := range tt.required {
					item[field] = tt.item[field]
				}
				before := k.others(MikrotikItem{})
				if !k.update(t, fmt.Sprint(tt.item), u.own(item)) {
					t.Errorf("RouterOS refuses %v for %v", item, tt.item)
				}
				after := k.others(MikrotikItem{})
				for _, field := range slices.Sorted(maps.Keys(tt.item)) {
					if _, ok := write[field]; !ok && after[field] != before[field] {
						t.Errorf("%s was %q, and is %q after a write of %v", field, before[field], after[field], item)
					}
				}
				if maps.Equal(before, after) && write["certificate"] == "" {
					t.Errorf("a write of %v changed nothing", item)
				}
				u.renew(t, c, tt.path)
			}
		})
	}
}

// testKeptSettings is testKeptFields for a menu with one item, which it leaves
// as it was. It does not turn a service on.
func testKeptSettings(t *testing.T, c Client, path string, s map[string]*schema.Schema, dumps []syntaxKeywords) (count keptCount) {
	k := &keptItem{path: path, s: s, seen: map[string]bool{}}
	k.read = func() MikrotikItem {
		item := MikrotikItem{}
		if err := c.SendRequest(crudRead, &URL{Path: path}, nil, &item); err != nil {
			t.Fatal(err)
		}
		return item
	}
	k.write = func(item MikrotikItem) error { return c.SendRequest(crudPost, &URL{Path: path}, item, nil) }
	first := k.read()
	restore := func(fields ...string) {
		item := MikrotikItem{}
		for _, field := range fields {
			item[field] = yesNo(first[field])
		}
		if err := k.write(item); err != nil {
			t.Fatalf("%s: restoring %v: %v", path, item, err)
		}
	}

	taken, refused, same, hidden, left := map[string]string{}, []string{}, []string{}, []string{}, []string{}
	for _, name := range slices.Sorted(maps.Keys(s)) {
		attr, field := s[name], SnakeToKebab(name)
		if reMetadataFields.MatchString(name) || !attr.Optional {
			continue
		}
		if attr.Elem != nil || name == KeyEnabled || name == "allow_remote_requests" {
			left = append(left, field)
			continue
		}
		if _, ok := first[field]; !ok {
			hidden = append(hidden, field) // no way to restore it
			continue
		}
		accepted := false
		for _, v := range keptValues(t, dumps, path+" "+field, attr.Type) {
			if !k.update(t, "as it is", MikrotikItem{field: v}) {
				continue
			}
			accepted = true
			got := k.read()[field]
			restore(field)
			if got != first[field] {
				taken[field] = v
				break
			}
		}
		if taken[field] == "" && accepted {
			same = append(same, field)
		} else if taken[field] == "" {
			refused = append(refused, field)
		}
	}
	for _, field := range slices.Sorted(maps.Keys(taken)) {
		others, lost := 0, []string{}
		for _, other := range slices.Sorted(maps.Keys(taken)) {
			if other == field || others == 3 || k.write(MikrotikItem{field: taken[field]}) != nil {
				continue
			}
			before := k.read()[field]
			if k.update(t, "with "+field, MikrotikItem{other: taken[other]}) {
				others++
				if after := k.read()[field]; after != before {
					lost = append(lost, other)
				}
			}
			restore(field, other)
		}
		// One field may change another. A field that is lost with every write is another matter.
		if others > 0 && len(lost) == others {
			t.Errorf("%s: a write without %s loses it (%v)", path, field, lost)
		} else if len(lost) > 0 {
			t.Logf("%s: %s changes with %v", path, field, lost)
		}
		if others > 0 {
			count.kept++
		}
	}
	last := k.read()
	for name, attr := range s {
		if field := SnakeToKebab(name); attr.Optional && first[field] != last[field] {
			t.Errorf("%s: %s was %q, and is %q", path, field, first[field], last[field])
		}
	}
	if count.left = len(left); count.left > 0 {
		t.Logf("%s: not tried, a list, a block or the switch of a service: %s", path, strings.Join(left, ", "))
	}
	if count.hidden = len(hidden); count.hidden > 0 {
		t.Logf("%s: not tried, not reported: %s", path, strings.Join(hidden, ", "))
	}
	return logUntried(t, path, count, refused, same)
}

func logUntried(t *testing.T, path string, count keptCount, refused, same []string) keptCount {
	t.Helper()
	if len(refused) > 0 {
		t.Logf("%s: every value refused for %d fields: %s", path, len(refused), strings.Join(refused, ", "))
	}
	if len(same) > 0 {
		t.Logf("%s: no other value taken for %d fields: %s", path, len(same), strings.Join(same, ", "))
	}
	count.refused, count.same = len(refused), len(same)
	return count
}

func testKeptFields(t *testing.T, c Client, path string, menu unsettableMenu, s map[string]*schema.Schema, dumps []syntaxKeywords) (count keptCount) {
	menu.needs = append(slices.Clone(menu.needs), keptNeeds[path]...)
	u := addUnsettableItem(t, c, path, menu)
	k := &keptItem{path: path, s: s, read: u.read, seen: map[string]bool{}}
	k.write = func(item MikrotikItem) error {
		_, err := UpdateItem(&ItemId{Id, u.id}, path, maps.Clone(item), c) // it adds the .id
		return err
	}
	// What is written alone.
	alone := []MikrotikItem{}
	if _, ok := s[KeyComment]; ok {
		alone = append(alone, MikrotikItem{KeyComment: "t035"})
	}
	if v, ok := menu.item[KeyName]; ok && len(alone) == 0 {
		alone = append(alone, u.own(MikrotikItem{KeyName: v})) // not the kind of a queue type
	}
	for _, field := range slices.Sorted(maps.Keys(menu.item)) {
		if len(alone) == 0 || field == KeyDisabled {
			alone = append(alone, u.own(MikrotikItem{field: menu.item[field]}))
		}
	}
	if len(alone) == 0 {
		t.Skip("no field to write alone")
	}
	rest := func(what string, fields MikrotikItem) {
		t.Helper()
		before := u.read()
		for _, item := range alone {
			if !k.update(t, what, item) {
				t.Errorf("%s: %s: RouterOS refuses %v", path, what, item)
			}
		}
		after := u.read()
		for field := range fields {
			if reports(before, field) && after[field] != before[field] && field != KeyDisabled { // written alone
				t.Errorf("%s: %s: %s is lost with a write of %v", path, what, field, alone)
			}
		}
		for _, field := range slices.Sorted(maps.Keys(fields)) {
			k.update(t, what, MikrotikItem{field: fields[field]})
		}
	}

	// The item without each of its fields: l2tp-ether needs connect-to only while it has no circuit-id.
	for _, field := range slices.Sorted(maps.Keys(menu.item)) {
		if field == neverWithout[path] {
			continue
		}
		item := u.own(menu.item)
		delete(item, field)
		if err := DeleteItem(&ItemId{Id, u.id}, path, c); err != nil {
			t.Fatalf("removing %s %s: %v", path, u.id, err)
		}
		res, err := CreateItem(t.Context(), item, path, c)
		if err == nil {
			u.id = res.GetID(Id)
			rest("without "+field, item)
			u.renew(t, c, path)
			continue
		}
		if res, err = CreateItem(t.Context(), u.own(menu.item), path, c); err != nil {
			t.Fatalf("adding %s %v: %v", path, menu.item, err)
		}
		u.id = res.GetID(Id)
	}

	// Every type, mode or action of the item.
	deciding := decidingFields(dumps, path, s)
	for _, by := range slices.Sorted(maps.Keys(deciding)) {
		if by == KeyDisabled && turnedOnOnce[path] {
			continue
		}
		for _, word := range deciding[by] {
			item := MikrotikItem{by: word}
			maps.Copy(item, decidingNeeds[""][by+"="+word])
			maps.Copy(item, decidingNeeds[path][by+"="+word])
			item = u.own(item)
			if err := k.write(item); err != nil {
				t.Logf("%s: not tried with %v: %v", path, item, err)
				u.renew(t, c, path) // RouterOS may keep a part of it, and refuse all that follow
				continue
			}
			rest(fmt.Sprintf("with %v", item), item)
			u.renew(t, c, path)
		}
	}

	samples, first := parseUnsettableFields(t, menu.fields), u.read()
	maps.Copy(samples, parseUnsettableFields(t, keptSamples[path]))
	var refused, same []string
	for _, name := range slices.Sorted(maps.Keys(s)) {
		if reMetadataFields.MatchString(name) || !s[name].Optional || name == KeyComment || name == KeyPlaceBefore {
			continue
		}
		top := SnakeToKebab(name)
		if _, ok := menu.item[top]; ok {
			continue
		}
		fields := sweepFields(dumps, path, top, s[name])
		for _, field := range slices.Sorted(maps.Keys(fields)) {
			tries := []MikrotikItem{}
			if sample, ok := samples[field]; ok {
				tries = append(tries, u.own(sample))
			}
			for _, v := range keptValues(t, dumps, path+" "+field, fields[field]) {
				tries = append(tries, MikrotikItem{field: v})
			}
			taken, accepted := false, false
			for _, item := range tries {
				if !k.update(t, "as it is", item) {
					continue
				}
				accepted = true
				before := u.read()
				if !reports(before, field) || before[field] == first[field] {
					continue
				}
				taken = true
				rest(fmt.Sprintf("with %v", item), item)
				break
			}
			u.renew(t, c, path)
			if taken {
				count.kept++
			} else if accepted {
				same = append(same, field)
			} else {
				refused = append(refused, field)
			}
		}
	}
	return logUntried(t, path, count, refused, same)
}
