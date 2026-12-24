package routeros

import (
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

var (
	ranges = [][2]string{{"5", "5"}, {"5", "0x5"}, {"5-9", "5-9"}, {"5", "5-5"}}
	// Not a pair for the ports of a switch rule, which take no "!".
	negatedRanges       = append([][2]string{{"!5", "!5"}, {"!5-9", "!5-9"}}, ranges...)
	otherRanges         = [][2]string{{"5", "6"}, {"5", "5-9"}, {"5-9", "5-10"}, {"0", "5"}, {"5", "0"}}
	otherNegatedRanges  = append([][2]string{{"5", "!5"}, {"!5-9", "5-9"}}, otherRanges...)
	negatedNumbers      = [][2]string{{"5", "5"}, {"5", "0x5"}, {"!5", "!5"}, {"!5", "!0x5"}, {"0", "0"}}
	otherNegatedNumbers = [][2]string{{"5", "6"}, {"5", "!5"}, {"!5", "5"}, {"0", "5"}, {"5", "0"}, {"", "0"}}
	boolWords           = [][2]string{{"true", "true"}, {"false", "false"}, {"true", "yes"}, {"false", "no"}, {"yes", "true"}}
	otherBoolWords      = [][2]string{{"true", "false"}, {"false", "true"}, {"true", "no"}}
	netmasks            = [][2]string{{"24", "24"}, {"24", "255.255.255.0"}, {"0", "0"}, {"0", "0.0.0.0"}}
	otherNetmasks       = [][2]string{{"24", "25"}, {"24", "255.255.0.0"}, {"0", "24"}, {"24", "0"}}
	optionCodes         = [][2]string{{"43", "43"}, {"43", "vendor-specific"}, {"12", "0xc"}}
	otherOptionCodes    = [][2]string{{"12", "vendor-specific"}, {"43", "44"}}
	ceThresholds        = [][2]string{{"5ms", "5ms"}, {"5ms", "5000us"}, {"5s", "5"}, {"0ms", "0"}}
	otherCeThresholds   = [][2]string{{"5ms", "5"}, {"5ms", "6ms"}, {"0ms", "1us"}}
)

func withWord(word string, pairs ...[2]string) comparedValues {
	return comparedValues{
		same:    append([][2]string{{"5", "5"}, {"5", "0x5"}, {word, word}}, pairs...),
		other:   [][2]string{{"5", "6"}, {"5", word}, {word, "5"}},
		leftOut: keeps,
	}
}

func boolOr(word string) comparedValues {
	return comparedValues{
		same:    append([][2]string{{word, word}}, boolWords...),
		other:   append([][2]string{{"true", word}, {word, "true"}, {word, "false"}}, otherBoolWords...),
		leftOut: keeps,
	}
}

// widenedAttributes are the attributes that were a number or a bool in a
// release and take more now, with what RouterOS 7.25.3 reads back for a value.
var widenedAttributes = map[string]map[string]comparedValues{
	"/caps-man/datapath": {"bridge_horizon": withWord("none")},
	"/interface/bridge/filter": {
		"arp_hardware_type":   {same: negatedNumbers, other: otherNegatedNumbers},
		"ingress_priority":    {same: negatedNumbers, other: otherNegatedNumbers},
		"vlan_id":             {same: negatedNumbers, other: otherNegatedNumbers},
		"vlan_priority":       {same: negatedNumbers, other: otherNegatedNumbers},
		"new_priority":        {same: [][2]string{{"5", "5"}, {"5", "0x5"}, {"from-ingress", "from-ingress"}}, other: [][2]string{{"5", "from-ingress"}, {"0", "5"}, {"5", "0"}}, leftOut: keeps},
		"stp_forward_delay":   {same: negatedRanges, other: otherNegatedRanges},
		"stp_hello_time":      {same: negatedRanges, other: otherNegatedRanges},
		"stp_max_age":         {same: negatedRanges, other: otherNegatedRanges},
		"stp_port":            {same: negatedRanges, other: otherNegatedRanges},
		"stp_root_cost":       {same: negatedRanges, other: otherNegatedRanges},
		"stp_root_priority":   {same: negatedRanges, other: otherNegatedRanges},
		"stp_sender_priority": {same: negatedRanges, other: otherNegatedRanges}},
	"/interface/ethernet/switch/rule": {
		"dst_port": {same: ranges, other: otherRanges},
		"src_port": {same: ranges, other: otherRanges}},
	"/interface/l2tp-client":        {"keepalive_timeout": withWord("disabled", [2]string{"disabled", "0"}, [2]string{"0", "disabled"})},
	"/interface/l2tp-server/server": {"use_ipsec": boolOr("required")},
	"/interface/lte": {"operator": {
		same: [][2]string{{"26001", "26001"}}, other: [][2]string{{"26001", "26002"}, {"26001", "026001"}}, leftOut: keeps}},
	"/interface/ovpn-client":        {"use_peer_dns": boolOr("exclusively")},
	"/interface/ovpn-server/server": {"netmask": {same: netmasks, other: otherNetmasks, leftOut: defaults}},
	"/interface/sstp-client":        {"pfs": boolOr("required")},
	"/interface/sstp-server/server": {"pfs": boolOr("required")},
	"/interface/wireless":           {"tdma_period_size": withWord("auto")},
	"/ip/dhcp-client/option": {"code": {
		same: append([][2]string{{"12", "hostname"}, {"60", "vendor-class-id"}, {"61", "client-id"}}, optionCodes...), other: otherOptionCodes}},
	"/ip/dhcp-server":         {"client_mac_limit": withWord("unlimited", [2]string{"unlimited", "-1"})},
	"/ip/dhcp-server/matcher": {"code": {same: optionCodes, other: otherOptionCodes}},
	"/ip/dhcp-server/network": {"netmask": {same: netmasks, other: otherNetmasks, leftOut: defaults}},
	"/ip/dhcp-server/option":  {"code": {same: optionCodes, other: otherOptionCodes}},
	"/ip/firewall/mangle":     {"new_dscp": withWord("from-priority")},
	"/ip/hotspot/user": {
		"address": {
			same: [][2]string{{"192.0.2.5", "192.0.2.5"}, {"0.0.0.0", "0.0.0.0"}}, other: [][2]string{{"192.0.2.5", "192.0.2.6"}}, leftOut: keeps},
		"limit_uptime": {
			same: [][2]string{{"1m30s", "90"}, {"1m30s", "90s"}, {"0s", "0"}}, other: [][2]string{{"1m30s", "91"}, {"0s", "90"}, {"1m30s", "0"}}, leftOut: keeps},
		"mac_address": {
			same: [][2]string{{"02:00:00:00:01:0A", "02:00:00:00:01:0a"}, {"02:00:00:00:01:0A", "02-00-00-00-01-0a"}}, other: [][2]string{{"02:00:00:00:01:0A", "02:00:00:00:01:0B"}}, leftOut: keeps}},
	"/ipv6/dhcp-server": {"use_radius": boolOr("accounting")},
	"/ipv6/nd": {
		"advertise_dns": {
			same: append([][2]string{{"self", "self"}}, boolWords...), other: append([][2]string{{"self", "true"}, {"true", "self"}}, otherBoolWords...), leftOut: defaults},
		"hop_limit": withWord("unspecified", [2]string{"unspecified", "0"}, [2]string{"0", "unspecified"}),
		"mtu":       withWord("unspecified", [2]string{"unspecified", "0"}, [2]string{"0", "unspecified"})},
	"/queue/simple": {"total_burst_time": {
		same: [][2]string{{"1m30s", "90"}, {"0s", "0"}}, other: [][2]string{{"1m30s", "91"}, {"0s", "90"}, {"1m30s", "0"}}, leftOut: keeps}},
	"/queue/type": {
		"codel_ce_threshold":    {same: ceThresholds, other: otherCeThresholds, leftOut: keeps},
		"fq_codel_ce_threshold": {same: ceThresholds, other: otherCeThresholds, leftOut: keeps},
		"pcq_dst_address_mask":  {same: netmasks, other: otherNetmasks, leftOut: keeps},
		"pcq_src_address_mask":  {same: netmasks, other: otherNetmasks, leftOut: keeps}},
	"/system/routerboard/settings": {"baud_rate": withWord("off", [2]string{"115200", "115200"})},
}

func TestWidenedAttributes(t *testing.T) {
	testComparedValues(t, widenedAttributes)
}

// Each value of the table is one the provider takes, and those here are not.
func TestWidenedAttributesValidation(t *testing.T) {
	refused := map[string][]string{
		"bridge_horizon": {"any", "!5", ""}, "new_priority": {"65536", "from-dscp", "!5", ""}, "arp_hardware_type": {"65536", "5-9", "!", "ethernet", "-1", ""}, "ingress_priority": {"64", "5-9", "-1", ""}, "vlan_id": {"4096", "5-9", "-1", ""},
		"vlan_priority": {"8", "!8", "-1", ""}, "stp_port": {"65536", "5-", "!", "!!5", "a", ""},
		"dst_port": {"65536", "80,443", "!80", ""}, "src_port": {"65536", "80,443", "!80", ""}, "keepalive_timeout": {"30s", "off", "-2", "2147483648", "!5", ""},
		"use_ipsec": {"require", "1"}, "use_peer_dns": {"required"}, "pfs": {"accounting"}, "use_radius": {"required"},
		"advertise_dns": {"required"}, "netmask": {"33", "/24", "255.255.255.1", ""}, "tdma_period_size": {"0", "11", "none", "!5", ""},
		"code": {"0", "255", "domain", "!60", ""}, "client_mac_limit": {"none", "-2", "2147483648", "!5", ""}, "new_dscp": {"64", "from-ingress", "!5", "!from-priority", ""},
		"address": {"5", "192.0.2.5/32", "2001:db8::1"}, "mac_address": {"5", "02:00:00:00:01"}, "limit_uptime": {"never", ""},
		"hop_limit": {"256", "none", "!5", ""}, "mtu": {"4294967296", "none", "!unspecified", ""}, "total_burst_time": {"never", ""},
		"codel_ce_threshold": {"never", ""}, "fq_codel_ce_threshold": {"none", ""}, "pcq_dst_address_mask": {"33", ""},
		"pcq_src_address_mask": {"255.0.255.0"}, "baud_rate": {"auto", "-7", "!5", ""},
	}
	for name, r := range Provider().ResourcesMap {
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		for key, c := range widenedAttributes[path] {
			s := r.Schema[key]
			if s == nil {
				continue // of another resource of this menu
			}
			for _, v := range append(c.same, c.other...) {
				if err := validateText(s, v[1]); err != "" {
					t.Errorf("%s: %s = %q: %s", name, key, v[1], err)
				}
			}
			for _, v := range refused[key] {
				if validateText(s, v) == "" {
					t.Errorf("%s: %s = %q passes", name, key, v)
				}
			}
		}
	}
}

// The frequencies of a CAPsMAN channel and the bucket size of the total queue
// stay numbers, which now may have a fraction: neither the state nor a
// configuration changes.
func TestWidenedNumbers(t *testing.T) {
	provider := Provider()
	provider.SetMeta(nameToIdTestClient{})
	server := schema.NewGRPCProviderServer(provider)
	list := func(f float64) cty.Value { return cty.ListVal([]cty.Value{cty.NumberFloatVal(f)}) }
	for _, c := range []struct {
		name, key          string
		old, same, changed cty.Value
		removed            cty.Value
	}{
		{"routeros_capsman_channel", "frequency", list(2412), list(2412), list(2412.5), cty.ListValEmpty(cty.Number)},
		{"routeros_queue_simple", "total_bucket_size", cty.NumberIntVal(1), cty.NumberIntVal(1), cty.MustParseNumberVal("0.1"),
			cty.NumberIntVal(1)},
	} {
		ty := Provider().ResourcesMap[c.name].CoreConfigSchema().ImpliedType()
		state := nullAttributes(ty)
		state["id"], state[c.key] = cty.StringVal("*1"), c.old
		for _, v := range [][2]cty.Value{{c.same, c.old}, {c.changed, c.changed}, {cty.NullVal(c.old.Type()), c.removed}} {
			if got := planAttribute(t, server, c.name, ty, cty.ObjectVal(state), c.key, v[0]); !got.RawEquals(v[1]) {
				t.Errorf("%s: %s = %#v: planned %#v, want %#v", c.name, c.key, v[0], got, v[1])
			}
		}
	}
	if got := ListToString([]any{2412.0, 5180.5}); got != "2412,5180.5" {
		t.Error(got)
	}
}
