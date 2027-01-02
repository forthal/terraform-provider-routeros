package routeros

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// Values of numbers RouterOS takes and refuses in a text attribute.
const (
	numbers   = "10|0x10|1k| 10|+10"
	noNumbers = "abc|-2|1.|k|0xZZ|10 000|1h"
	// Of an attribute for which RouterOS stores another number instead of refusing
	// one that is negative or too large: 4294967294 or 18446744073709551614 for
	// -2, and the largest one it takes for a larger one.
	int32s   = numbers + "|0|-0|2147483647"
	noInt32s = "abc|-2|1.|k|0xZZ|10 000|1h|2147483648|4294967296|18446744073709551616"
	// Of an argument that takes the name of an item or its number: every other text can be a name.
	itemNames   = int32s + "|item1|two words|a,b|5k|1.5|1h|0xZZ|none"
	noItemNames = "-1|-2|2147483648|4294967296|18446744073709551616"
	int64s      = numbers + "|0|-0|4294967296|9223372036854775807"
	noInt64s    = "abc|-2|1.|k|0xZZ|10 000|1h|9223372036854775808|18446744073709551616"
	// The bridge filter takes no MAC address without a mask.
	macsWithMask = "02:00:00:00:01:0A/FF:FF:FF:FF:FF:FF|!02:00:00:00:01:0A/FF:FF:FF:00:00:00|" +
		"02-00-00-00-01-0a/ff-ff-ff-ff-ff-ff|0200.0000.010a/ffff.ffff.ffff"
	macs           = "02:00:00:00:01:0A|02-00-00-00-01-0a|0200.0000.010a"
	noMacs         = "02:00:00:00:01|02:00:00:00:01:0A/FF:FF:FF:FF:FF:FF|02:00:00:00:01:0A:00:01|abc"
	macMatcher     = macs + "|!02:00:00:00:01:0A|!02-00-00-00-01-0a"
	noMacMatcher   = noMacs + "|!02:00:00:00:01:0A:00:01"
	noMacsWithMask = "02:00:00:00:01:0A|!02:00:00:00:01:0A|02:00:00:00:01:0A/48|02:00:00:00:01:0A/|abc/abc|" +
		"02:00:00:00:01:0A:00:01/FF:FF:FF:FF:FF:FF:FF:FF|02:00:00:00:01:0A/FF:FF:FF:FF:FF:FF:FF:FF"
)

// A number to match, 0 to 63, which RouterOS also takes negated.
const number63, noNumber63 = "0|3|63|!0|!3", "|!|64|!64|-1|1-3|1,2|ef"

// validatedAttributes has the attributes whose validation changed after release
// 2.9.0, with values that pass and values that do not, separated by "|". The
// first are what one of the supported releases takes, and what passed before.
var validatedAttributes = map[string]map[string][2]string{
	"/caps-man/access-list":   {"vlan_id": {"1|4094|4095", "4096|-1"}},
	"/caps-man/channel":       {"extension_channel": {"XX|XXXX|XXXXXXXX|xx|Ce|disabled", "X"}},
	"/caps-man/configuration": {"guard_interval": {"any|any |long", "short"}, "multicast_helper": {"default|dhcp|disabled|full", "dis"}},
	"/caps-man/datapath":      {"vlan_id": {"1|4095", "4096"}},
	"/caps-man/provisioning":  {"radio_mac": {macs, noMacs + "|!02:00:00:00:01:0A"}},
	"/certificate": {
		"key_size":    {"2048|prime256v1|secp256r1|secp384r1", "2049"},
		"trust_store": {"all|fetch|reverse-proxy|www|wpa-eap", "ALL|other"},
	},
	"/container/mounts": {"mode": {"ro|rw|ro,noexec|rw,noexec", "noexec"}},
	"/interface/bonding": {
		"arp": {"local-proxy-arp|enabled", "auto"}, "mtu": {"64|1500|65536", "0|65537"},
		"transmit_hash_policy": {"layer-2|encap-2-and-3|encap-3-and-4", "encap"},
	},
	"/interface/bridge/filter": {
		"arp_dst_mac_address": {macsWithMask, noMacsWithMask}, "arp_src_mac_address": {macsWithMask, noMacsWithMask},
		"dst_mac_address": {macsWithMask, noMacsWithMask}, "src_mac_address": {macsWithMask, noMacsWithMask},
		"stp_root_address": {macsWithMask, noMacsWithMask}, "stp_sender_address": {macsWithMask, noMacsWithMask},
		"arp_opcode":      {"request|drarp-reply|REPLY|!reply|0|0x0000|0xffff|65535|!5", "rarp-reply|abc"},
		"arp_packet_type": {"0|2048|0x800|65535|!0x5", "ip|65536|-1"},
		"ip_protocol":     {"tcp|TCP|!tcp|ddp|ipv6-encap|0|6|65536|2147483647", "ipv6|abc|-1|2147483648|4294967296"},
		"mac_protocol":    {"ip|802.2|length|lldp|!lldp|capsman|mvrp|0x88CC|0|0xffff", "abc|0x10000"},
		"stp_flags":       {"topology-change|topology-change-ack|0|255|!1", "256|change"},
		"stp_type":        {"config|tcn|0|255|!tcn", "256|bpdu"},
		"vlan_encap":      {"0|2048|65535|ip|!ip|802.2|0x1234", "65536|abc"},
		"vlan_id":         {"0|4095", "4096"},
	},
	"/interface/bridge/port":          {"path_cost": {numbers + "|1|200000000", noNumbers + "|0|200000001"}},
	"/interface/ethernet":             {"l2mtu": {"0|1598|65536", "65537"}, "poe_out": {"auto-on|forced-on-a|forced-on-bt", "on"}},
	"/interface/ethernet/switch/rule": {"new_vlan_id": {"0|4095", "4096"}, "vlan_id": {"0|4095", "4096"}},
	"/interface/l2tp-client":          {"l2tpv3_cookie_length": {"0|4-bytes|8-bytes", "4"}},
	"/interface/l2tp-server/server":   {"max_mru": {"512|65535", "511|65536"}, "max_mtu": {"512|65535", "511|65536"}},
	"/interface/ovpn-client":          {"auth": {"sha384|sha1,md5", "sha3"}, "tls_version": {tlsTaken, "1.2"}},
	"/interface/ovpn-server/server":   {"auth": {"sha384|null", "sha3"}, "tls_version": {tlsTaken, "1.2"}},
	"/interface/pppoe-server/server":  {"pado_delay": {numbers + "|0|10000", noNumbers + "|10001"}},
	"/interface/sstp-client": {
		"default_route_distance": {numbers + "|1|255", noNumbers + "|0|256"},
		"max_mru":                {"512|65535", "511|65536"}, "max_mtu": {"512|65535", "511|65536"},
		"port":        {numbers + "|1|65535", noNumbers + "|0|65536"},
		"proxy_port":  {numbers + "|1|65535", noNumbers + "|0|65536"},
		"tls_version": {tlsTaken, "1.2"},
	},
	"/interface/sstp-server/server": {
		"port": {numbers + "|1|65535", noNumbers + "|0|65536"}, "tls_version": {tlsTaken, "1.2"}},
	"/interface/vlan": {"vlan_id": {"1|4094", "4095"}},
	"/interface/vrrp": {"vrid": {"0|1|255", "256"}},
	"/interface/vxlan": {"dont_fragment": {"auto|inherit|disabled|enabled", "yes"},
		"group": {"239.0.0.2|ff02::1:2", "IPv4|IPv6|192.0.2.1|239.0.0.0/8"}},
	"/interface/w60g": {"frequency": {"66960|66000|auto", "1"}, "scan_list": {"66960|66000|auto", "1"}},
	"/interface/wifi/access-list": {
		"mac_address": {macs, noMacs + "|!02:00:00:00:01:0A"}, "vlan_id": {vlanIds, "0|4096|any|1k|1.5"}},
	"/interface/wifi/channel": {
		"band":  {"2ghz-be|5ghz-be|60ghz-ad|6ghz-ax|6ghz-be|s1ghz-ah|5ghz-an|2ghz-g", "7ghz"},
		"width": {"1/2/4/8mhz|1/2/4mhz|1/2mhz|1080mhz|1mhz|20/40/80/160/320mhz|2160mhz|20mhz", "30mhz"},
	},
	"/interface/wifi/configuration": {
		"manager": {"easymesh|local", "none"}, "mode": {"meshpoint|station-pseudobridge|ap", "mesh"}},
	"/interface/wifi/datapath": {
		"bridge_cost":        {numbers + "|1|200000000", noNumbers + "|0|200000001"},
		"traffic_processing": {"on-cap|on-capsman|on-capsman-secure", "on"}, "vlan_id": {vlanIds, "0|4096|1k"},
	},
	"/interface/wifi/interworking": {"wan_downlink_load": {"0|4294967295", "-1|4294967296"},
		"wan_measurement_duration": {"0|4294967295", "-1|4294967296"}, "wan_uplink_load": {"0|4294967295", "-1|4294967296"}},
	"/interface/wifi/provisioning": {
		"action": {"none|use-network-config", "create"}, "supported_bands": {"2ghz-be|6ghz-ax|s1ghz-ah|5ghz-n", "5ghz-an"},
		"radio_mac": {macs, noMacs + "|!02:00:00:00:01:0A"}},
	"/interface/wifi/security": {
		"authentication_types": {"wpa2-psk-sha2|wpa3-psk-gd|owe", "wpa4"},
		"ft_mobility_domain":   {numbers + "|0|0x0000|0xffff|65535", noNumbers + "|0x10000"},
	},
	"/interface/wifi/security/multi-passphrase": {"vlan_id": {vlanIds, "0|4096|1k"}},
	"/interface/wireguard/peers": {
		"endpoint_port":        {numbers + "|0|13231|4294967295", noNumbers + "|4294967296"},
		"persistent_keepalive": {"0s|0|25|25s|18h12m15s", "18h12m15s1ms|65535.4|18h12m16s|none"},
	},
	"/interface/wireless": {"arp": {"local-proxy-arp|enabled", "auto"}, "multicast_helper": {"default|dhcp|disabled|full", "dis"},
		"vht_basic_mcs":     {"none|mcs0-8|`mcs0-8`|mcs0-9,none", "mcs0-6"},
		"vht_supported_mcs": {"none|mcs0-8|`mcs0-8`", "mcs0-6"}, "vlan_id": {"1|4095", "4096"}, "wps_mode": {"push-button-5s|disabled", "on"}},
	"/interface/wireless/access-list": {"vlan_id": {"1|4095", "4096"}},
	"/interface/wireless/connect-list": {"interworking": {"any|auto|yes|no", "all"}, "iw_asra": {"any|auto|yes|no", "all"},
		"iw_esr": {"any|auto|yes|no", "all"}, "iw_hotspot20": {"any|auto|yes|no", "all"},
		"iw_hotspot20_dgaf": {"any|auto|yes|no", "all"}},
	"/interface/wireless/security-profiles": {"radius_mac_format": {
		"xx xx xx xx xx xx|xx-xx-xx-xx-xx-xx|xx:xx:xx:xx:xx:xx|xxxx:xxxx:xxxx|xxxxxx-xxxxxx|xxxxxx:xxxxxx|xxxxxxxxxxxx|" +
			"XX:XX:XX:XX:XX:XX", "xx"}},
	"/ip/dhcp-server":             {"dynamic_lease_identifiers": {"client-id|client-mac|opt-82", "mac"}},
	"/ip/dns/static":              {"srv_weight": {numbers + "|0|65535", noNumbers + "|65536"}},
	"/ip/firewall/address-list":   {"timeout": {times, "none-static|none-dynamic|none|5M|5min|0x10"}},
	"/ipv6/firewall/address-list": {"timeout": {times, "none-static|none-dynamic|none"}},
	"/interface/ethernet/switch":  {"switch_id": {"*0|*A|*1F", "0|*|*a|*G"}},
	"/interface/wifi/aaa":         {"interim_update": {"1s|90|1m30s|disabled|", "0|0s|500ms|off|dis"}},
	"/interface/wifi/cap":         {"caps_man_addresses": {"192.0.2.1|router.example|bridge|fe80::1%bridge", ""}},
	"/interface/wifi/network":     {"aaa_interim_update": {"1s|90|1m30s|disabled|", "0|0s|500ms|off|dis"}},
	"/routing/bfd/configuration":  {"addresses": {"192.0.2.1|192.0.2.0/24|2001:db8::1|2001:db8::/32", "router.example|192.0.2.0/33|192.0.2.77/24"}},
	"/tool/graphing/interface":    {"allow_address": {"|192.0.2.1|0.0.0.0/0|2001:db8:1::/64|::/0", "router.example|192.0.2.0/33|192.0.2.77/24"}},
	"/tool/graphing/queue":        {"allow_address": {"|192.0.2.1|0.0.0.0/0|2001:db8:1::/64|::/0", "router.example|192.0.2.0/33|192.0.2.77/24"}},
	"/tool/graphing/resource":     {"allow_address": {"|192.0.2.1|0.0.0.0/0|2001:db8:1::/64|::/0", "router.example|192.0.2.0/33|192.0.2.77/24"}},
	"/ip/firewall/filter":         {"dscp": {number63, noNumber63}, "ingress_priority": {number63, noNumber63}, "priority": {number63, noNumber63}, "src_mac_address": {macMatcher, noMacMatcher}},
	"/ip/firewall/raw":            {"dscp": {number63, noNumber63}, "ingress_priority": {number63, noNumber63}, "priority": {number63, noNumber63}, "src_mac_address": {macMatcher, noMacMatcher}},
	"/ipv6/firewall/filter":       {"dscp": {number63, noNumber63}, "ingress_priority": {number63, noNumber63}, "priority": {number63, noNumber63}, "src_mac_address": {macMatcher, noMacMatcher}},
	"/ip/firewall/nat":            {"dscp": {number63, noNumber63}, "ingress_priority": {number63, noNumber63}, "priority": {number63, noNumber63}, "action": {"socksify|dst-nat", "drop"}, "socksify_service": {itemNames, noItemNames}, "src_mac_address": {macMatcher, noMacMatcher}},
	"/ip/firewall/mangle":         {"dscp": {number63, noNumber63}, "ingress_priority": {number63, noNumber63}, "src_mac_address": {macMatcher, noMacMatcher}},
	"/ipv6/firewall/mangle":       {"dscp": {number63, noNumber63}, "ingress_priority": {number63, noNumber63}, "priority": {number63, noNumber63}, "src_mac_address": {macMatcher, noMacMatcher}},
	"/ipv6/firewall/nat":          {"dscp": {number63, noNumber63}, "ingress_priority": {number63, noNumber63}, "priority": {number63, noNumber63}, "src_mac_address": {macMatcher, noMacMatcher}},
	"/ip/service":                 {"numbers": {"reverse-proxy|www-ssl", "proxy"}},
	"/ip/settings":                {"icmp_rate_mask": {numbers + "|0x1818|0xFFFFFFFF", noNumbers + "|0x100000000"}},
	"/ip/ssh":                     {"ciphers": {"null|auto|aes-gcm", "none"}, "host_key_type": {"rsa|ed25519|secp256r1|secp384r1|secp521r1", "dsa"}},
	"/ip/tftp":                    {"reading_window_size": {"none|pipelining", "4"}},
	"/ipv6/dhcp-client":           {"custom_iana_id": {numbers + "|0|4294967295", noNumbers}, "custom_iapd_id": {numbers, noNumbers}},
	// IPFIX passed before, but RouterOS refuses it.
	"/ip/traffic-flow/target":  {"version": {"1|5|9|ipfix", "IPFIX|10"}},
	"/ipv6/dhcp-server/option": {"code": {"1|254|65535", "0|65536"}},
	"/ipv6/nd":                 {"mtu": {"0|1280|4294967295", "-1|4294967296"}},
	"/ipv6/route":              {"check_gateway": {"none|ping", "icmp"}},
	"/ipv6/settings": {"stale_neighbor_detect_interval": {numbers + "|0|4294967295", noNumbers + "|60s"},
		"stale_neighbor_timeout": {numbers + "|0|4294967295", noNumbers + "|60s"}},
	"/ppp/profile": {"bridge_horizon": {"0|1|4294967295", "-1|4294967296"}, "bridge_port_priority": {"0|128|255|0xff|0x80|010", "256|abc|-1|1k|0.1k"}},
	// conservative is misspelled in RouterOS 7.24.
	"/queue/type": {"cake_overhead_scheme": {"|bridged-llcsnap|bridged-ptm|bridged-vcmux|conservative|convervative|docsis|" +
		"ether-vlan|ethernet|ipoa-llcsnap|ipoa-vcmux|pppoa-llc|pppoa-vcmux|pppoe-llcsnap|pppoe-ptm|pppoe-vcmux|raw|via-ethernet",
		"none|doc|pppoe"}},
	"/queue/tree": {"burst_limit": {bits, noInt64s + "|20000P|+1.5M|08k|0XA|10m|10Mi|10Mbps|10Mbit|1E"}, "burst_threshold": {bits, noInt64s + "|20000P|+1.5M|08k|0XA|10m|10Mi|10Mbps|10Mbit|1E"},
		"limit_at": {bits, noInt64s + "|20000P|+1.5M|08k|0XA|10m|10Mi|10Mbps|10Mbit|1E"}, "max_limit": {bits, noInt64s + "|20000P|+1.5M|08k|0XA|10m|10Mi|10Mbps|10Mbit|1E"}},
	"/routing/bgp/connection": {"as": {asTaken, asRefused}, "remote.as": {asPairTaken, asPairRefused},
		"local.port": {"0|179|65535|4294967295", "-1"}, "remote.port": {"0|179|65535|4294967295", "-1"},
		"output.redistribute": {"isis|slaac|bgp-mpls-vpn|static", "copy"}},
	"/routing/bgp/instance":            {"as": {asPairTaken, asPairRefused}},
	"/routing/bgp/template":            {"as": {asTaken, asRefused}, "output.redistribute": {"isis|slaac|static", "copy"}},
	"/routing/bgp/vpn":                 {"export.redistribute": {"isis|slaac|static", "bgp-mpls-vpn"}},
	"/routing/ospf/instance":           {"redistribute": {"bgp-mpls-vpn|isis|slaac|static", "all"}},
	"/routing/ospf/interface-template": {"type": {"ptmp-broadcast|ptmp|broadcast", "p2p"}},
	"/routing/rule":                    {"action": {"mangle|lookup", "accept"}, "realm": {numbers + "|0|4294967295", noNumbers}},
	"/snmp/community":                  {"encryption_protocol": {"AES256|AES|DES", "aes256"}},
	"/system/leds":                     {"type": {"interface-speed-100G|interface-speed-2.5G|off", "blink"}},
	"/system/logging":                  {"topics": {"acme-client|cmr|!poe-in|zerotier|info", "packets"}},
	"/system/logging/action":           {"target": {"cmr|memory", "file"}},
	"/system/routerboard/settings": {"boot_device": {"compact-flash|try-ethernet-then-compact-flash|nand-only", "usb"},
		"preboot_etherboot_server": {"any|192.0.2.1", "all|192.0.2"},
		// A hAP ax3 refuses the same: TestAccRouterboardReformatHoldButton.
		"reformat_hold_button":     {"5s|5|1m30s|00:00:05|5m|300", "4s|4|4s900ms|0|5m1ms|300.5|5m1s|301|6m|abc"},
		"reformat_hold_button_max": {"15s|15|1m30s|00:10:00|10m|600", "14s|14|14s900ms|0|10m1ms|600.5|10m1s|601|11m|abc"}},
	"/system/script": {"policy": {"romon|read", "api"}},
	"/tool/e-mail":   {"port": {numbers + "|0|25|65535", noNumbers + "|65536"}},
	"/tool/sniffer":  {"filter_ip_protocol": {"tcp|!udp|0|6|ddp|xtp|ipv6-encap|2147483647", "ip|2147483648|-1"}},
	"/user-manager/limitation": {
		"reset_counters_interval": {"disabled|daily|" + times, "none|yearly|5M"}},
	"/zerotier":                        {"port": {"0|9993|65535", "65536"}},
	"/zerotier/controller":             {"mtu": {"0|1500|4294967295", "-1"}},
	"/ip/address":                      {"address": {"192.0.2.1|192.0.2.1/24|192.0.2.1/32", ""}},
	"/system/routerboard/mode-button":  {"hold_time": {holdTaken, holdRefused}},
	"/system/routerboard/reset-button": {"hold_time": {holdTaken, holdRefused}},
	"/system/routerboard/wps-button":   {"hold_time": {holdTaken, holdRefused}},
}

const (
	asTaken   = "65000|0|4294967295|08|018|1.10|65000.1|65535.65535|0x10| 7|+7|.5|010|-0"
	asRefused = "abc|1k|1.08|AS65000|0xZZ|43/34|1.|1.2.3|-1|7 |4294967296|65536.1"
	// A BGP instance and the remote side of a connection take a confederation.
	asPairTaken   = asTaken + "|43/34|65000.1/65000|65000/1.10|0x2b/0x22"
	asPairRefused = "abc|1k|AS65000|0xZZ|43/|/34|43/34/5|43/x|43 /34|-1/34|5/4294967297"
	bits          = int64s + "|10M|1.5M|2G|1T|100000k|10K|1P"
	times         = "0s|90|90.5| 90|1.5h|1d2h|1w2d|500ms|00:01:00|1:30|1d 02:00:00|1d12:00:00|2h 5m"
	vlanIds       = "none|1|4095|010|0x10|+10"
	holdTaken     = "0s|10s|10|1m|60|60s|60000ms|0:01:00|10s..30s|10s..1m|1m..1m|30s..10s"
	holdRefused   = "2m|61|1m1s|1m500ms|2m..1m|2m..3m|10s..2m|0:01:01"
	tlsTaken      = "any|only-1.2|min-1.2|min-1.3|only-1.3"
)

// Menus of attributes of more than one resource, or of a resource for one kind
// of switch chip.
var validatedByResource = map[string]map[string][2]string{
	"routeros_ip_firewall_mangle": {"action": {"drop|accept", "reject"}},
	"routeros_interface_ethernet_switch": {
		"rspan_egress_vlan_id": {"1|4095", "0|4096"}, "rspan_ingress_vlan_id": {"1|4095", "0|4096"}},
	"routeros_ip_service": {"tls_version": {tlsTaken, "1.2"}},
}

func TestValidatedAttributes(t *testing.T) {
	seen := map[string]bool{}
	for name, r := range Provider().ResourcesMap {
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		check := func(attrs map[string][2]string) {
			for attr, values := range attrs {
				s := nestedAttribute(r.Schema, attr)
				if s == nil {
					continue // of another resource of this menu
				}
				seen[path+" "+attr], seen[name+" "+attr] = true, true
				for _, v := range strings.Split(values[0], "|") {
					if err := validateText(s, v); err != "" {
						t.Errorf("%s: %s = %q is refused: %s", name, attr, v, err)
					}
				}
				for _, v := range strings.Split(values[1], "|") {
					if validateText(s, v) == "" {
						t.Errorf("%s: %s = %q passes", name, attr, v)
					}
				}
			}
		}
		check(validatedAttributes[path])
		check(validatedByResource[name])
	}
	for _, table := range []map[string]map[string][2]string{validatedAttributes, validatedByResource} {
		for of, attrs := range table {
			for attr := range attrs {
				if !seen[of+" "+attr] {
					t.Errorf("%s: no attribute %s", of, attr)
				}
			}
		}
	}
}

// nestedAttribute is the attribute "a", or b of the block a ("a.b"), or the
// element of a list of values.
func nestedAttribute(s map[string]*schema.Schema, attr string) *schema.Schema {
	block, nested, found := strings.Cut(attr, ".")
	a := s[block]
	if a == nil {
		return nil
	}
	if found {
		r, ok := a.Elem.(*schema.Resource)
		if !ok {
			return nil
		}
		return nestedAttribute(r.Schema, nested)
	}
	if elem, ok := a.Elem.(*schema.Schema); ok && a.Type != schema.TypeMap {
		return elem
	}
	return a
}

// validateText is the error for v, which a number attribute gets as a number.
func validateText(s *schema.Schema, v string) string {
	var value any = v
	if s.Type == schema.TypeInt {
		n, err := strconv.Atoi(v)
		if err != nil {
			return err.Error()
		}
		value = n
	}
	if s.ValidateFunc != nil {
		if _, errs := s.ValidateFunc(value, "attr"); len(errs) > 0 {
			return errs[0].Error()
		}
	}
	if s.ValidateDiagFunc != nil {
		if d := s.ValidateDiagFunc(value, cty.GetAttrPath("attr")); d.HasError() {
			return d[0].Summary
		}
	}
	return ""
}

// RouterOS 7.25.3 reads +5 as 5, and .5, -0 and 0x as 0.
func TestValidationNumberForms(t *testing.T) {
	for v, ok := range map[string][2]bool{ // from 0 to 9, from 0 to the largest one
		"5": {true, true}, "+5": {true, true}, "+0x5": {true, true}, " 5": {true, true}, "5.9": {true, true},
		".5": {true, true}, "-0": {true, true}, "0x": {true, true}, "5k": {true, true}, "10": {false, true},
		"-5": {}, "-0x5": {}, "99999999999999999999": {}, "0xffffffffffffffffff": {},
		"5.": {}, "1E": {}, "10Mbps": {}, ".": {}, "-": {}, "+": {}, " ": {}, "k": {}, "-5k": {}, "5m": {}, "1e3": {}, "5 ": {}, "++5": {},
	} {
		for i, validate := range []schema.SchemaValidateFunc{ValidationNumber(0, 9), ValidationNumber(0, math.MaxUint64)} {
			if _, errs := validate(v, "attr"); (len(errs) == 0) != ok[i] {
				t.Errorf("%q, validation %d: %v", v, i, errs)
			}
		}
	}
}

// The empty string is "not set" for a text attribute.
func TestValidationTakesEmptyText(t *testing.T) {
	for _, v := range []schema.SchemaValidateFunc{ValidationNumber(1, 2), ValidationAsNumber, ValidationAsConfederation, macProtocols.Validate,
		validateButtonHoldTime} {
		if _, errs := v("", "attr"); len(errs) > 0 {
			t.Error(errs)
		}
	}
	if _, errs := ValidationNumber(0, math.MaxUint64)("18446744073709551616", "attr"); len(errs) == 0 {
		t.Error("a number above 64 bits passes")
	}
}

// comparedNumbers has the attributes that take a number in more than one form,
// with values that are the same and values that are not: router, configuration.
var comparedNumbers = map[string]map[string]struct {
	same, other [][2]string
	kept        bool // left out, the value of the router stays
}{
	"/interface/bridge/filter": {
		"arp_opcode": {same: [][2]string{{"reply", "2"}, {"0xFFFF", "65535"}, {"!reply", "!0x2"}, {"reply", "REPLY"}},
			other: [][2]string{{"reply", "1"}, {"reply", "!reply"}}},
		"arp_packet_type": {same: [][2]string{{"0x800", "2048"}, {"!0x5", "!5"}, {"0", "0x0"}},
			other: [][2]string{{"0x800", "2049"}, {"0x5", "!5"}}},
		"ip_protocol": {same: [][2]string{{"tcp", "6"}, {"udp", "0x11"}, {"255", "0xff"}, {"tcp", "TCP"}},
			other: [][2]string{{"tcp", "17"}, {"tcp", "udp"}, {"tcp", "!tcp"}}},
		"mac_protocol": {same: [][2]string{{"lldp", "0x88cc"}, {"ipv6", "34525"}, {"length", "LENGTH"}, {"length", "1"}, {"802.2", "4"}, {"802.2", "802"}, {"802.2", "8"}, {"0x8", "0x08"}, {"!0", "!0x0000"}},
			other: [][2]string{{"lldp", "ip"}, {"length", "0"}, {"0x8", "8"}}},
		"stp_flags": {same: [][2]string{{"topology-change", "1"}, {"255", "0xff"}},
			other: [][2]string{{"topology-change", "128"}}},
		"stp_type":   {same: [][2]string{{"config", "0"}, {"tcn", "0x80"}}, other: [][2]string{{"config", "tcn"}}},
		"vlan_encap": {same: [][2]string{{"ip", "2048"}, {"0x1234", "4660"}}, other: [][2]string{{"ip", "2054"}}},
	},
	"/interface/pppoe-client": {
		"host_uniq": {same: [][2]string{{"0A1B", "0a1b"}, {"0A1B", "0x0a1b"}, {"10", "0x10"}}, other: [][2]string{{"10", "010"}, {"10", "0010"}, {"10", "0x0A"}}, kept: true}},
	"/queue/tree": {"max_limit": {same: [][2]string{{"1500000", "1.5M"}, {"16", "0x10"}, {"10", "+10"}, {"8000", "010k"}, {"1", "1.9"}},
		other: [][2]string{{"8", "010"}, {"1500000", "1M"}}, kept: true}},
	"/queue/type": {
		"cake_atm":        {same: [][2]string{{"atm", "atm"}, {"none", "none"}, {"", "none"}}, other: [][2]string{{"atm", "ptm"}, {"atm", "none"}}, kept: true},
		"cake_rtt":        {same: [][2]string{{"100ms", "0.1"}}, other: [][2]string{{"100ms", "100"}}, kept: true},
		"cake_rtt_scheme": {same: [][2]string{{"lan", "lan"}, {"", "none"}}, other: [][2]string{{"lan", "metro"}, {"lan", "none"}}, kept: true},
		"codel_interval":  {same: [][2]string{{"100ms", "0.1s"}}, other: [][2]string{{"100ms", "100"}}, kept: true}},
	"/routing/bgp/connection": {"as": {same: asSame, other: asOther, kept: true}},
	"/routing/bgp/instance": {"as": {same: append([][2]string{{"43/34", "0x2b/34"}, {"4259840001/65000", "65000.1/65000"}}, asSame...),
		other: append([][2]string{{"43/34", "43"}, {"43", "43/34"}}, asOther...)}},
	"/routing/bgp/template": {"as": {same: asSame, other: asOther}},
	"/interface/wifi/access-list": {
		"vlan_id": {same: [][2]string{{"10", "10"}, {"none", "none"}}, other: [][2]string{{"10", "20"}, {"none", "10"}, {"10", "none"}}, kept: true}},
	"/interface/wifi/datapath": {
		"vlan_id": {same: [][2]string{{"10", "0xA"}, {"10", "010"}, {"10", "+10"}}, other: [][2]string{{"none", "10"}, {"8", "010"}}, kept: true}},
	"/interface/wifi/security/multi-passphrase": {
		"vlan_id": {same: [][2]string{{"10", "10"}}, other: [][2]string{{"10", "none"}}, kept: true}},
	"/interface/wireguard/peers": {
		"persistent_keepalive": {same: [][2]string{{"25s", "25"}}, other: [][2]string{{"25s", "0s"}, {"25s", "30"}}, kept: true}},
	"/ppp/profile": {
		"bridge_port_priority": {same: [][2]string{{"0x80", "128"}, {"0", "0"}, {"0xA", "010"}}, other: [][2]string{{"0x80", "0x90"}, {"0x8", "010"}}, kept: true}},
}

var (
	asSame  = [][2]string{{"65546", "1.10"}, {"8", "010"}, {"43", "0x2b"}}
	asOther = [][2]string{{"65546", "1.11"}, {"10", "010"}}
)

// The number of a remote AS in a block, as RouterOS has it: router, configuration.
func TestComparedRemoteAs(t *testing.T) {
	attr := nestedAttribute(ResourceRoutingBgpConnection().Schema, "remote.as")
	if attr.DiffSuppressFunc == nil {
		t.Fatal("remote.as compares nothing")
	}
	for _, v := range append([][2]string{{"43/34", "0x2b/34"}, {"65000/65546", "65000/1.10"}}, asSame...) {
		if !attr.DiffSuppressFunc("remote.0.as", v[0], v[1], nil) {
			t.Errorf("%q -> %q shows a change", v[0], v[1])
		}
	}
	for _, v := range append([][2]string{{"43/34", "34/43"}}, asOther...) {
		if attr.DiffSuppressFunc("remote.0.as", v[0], v[1], nil) {
			t.Errorf("%q -> %q shows no change", v[0], v[1])
		}
	}
}

// The names RouterOS 7.25.3 reads each number back as. A wrong number in the
// tables of the provider would hide a change of a rule; TestAccNumberNames
// compares them with the router.
func TestNumberNames(t *testing.T) {
	for _, c := range []struct {
		table numberNames
		names string
	}{
		{arpOpcodes, "1 request|2 reply|3 request-reverse|4 reply-reverse|5 drarp-request|6 drarp-reply|7 drarp-error|" +
			"8 inarp-request|9 inarp-reply|10 arp-nak"},
		{ipProtocols, "1 icmp|2 igmp|3 ggp|4 ipencap|5 st|6 tcp|8 egp|12 pup|17 udp|20 hmp|22 xns-idp|27 rdp|29 iso-tp4|" +
			"33 dccp|36 xtp|37 ddp|38 idpr-cmtp|41 ipv6-encap|43 ipv6-route|44 ipv6-frag|46 rsvp|47 gre|50 ipsec-esp|" +
			"51 ipsec-ah|58 icmpv6|59 ipv6-nonxt|60 ipv6-opts|73 rspf|81 vmtp|89 ospf|94 ipip|97 etherip|98 encap|" +
			"103 pim|112 vrrp|115 l2tp|132 sctp|136 udp-lite"},
		{macProtocols, "1 length|4 802.2|2048 ip|2054 arp|32821 rarp|33024 vlan|33079 ipx|34525 ipv6|34825 lacp|" +
			"34887 mpls-unicast|34888 mpls-multicast|34915 pppoe-discovery|34916 pppoe|34958 dot1x|34984 service-vlan|" +
			"35003 capsman|35007 romon|35020 lldp|35041 homeplug-av|35045 macsec|35061 mvrp|36864 packing-simple|" +
			"36865 packing-compr|36867 loop-protect"},
		{stpFlags, "1 topology-change|128 topology-change-ack"},
		{stpTypes, "0 config|128 tcn"},
	} {
		want := map[string]uint64{}
		for _, v := range strings.Split(c.names, "|") {
			number, name, _ := strings.Cut(v, " ")
			n, err := strconv.ParseUint(number, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			want[name] = n
		}
		if !maps.Equal(c.table.names, want) {
			t.Errorf("%v, want %v", c.table.names, want)
		}
	}
}

func TestComparedNumbers(t *testing.T) {
	provider := Provider()
	provider.SetMeta(nameToIdTestClient{})
	server := schema.NewGRPCProviderServer(provider)
	seen := map[string]bool{}
	for name, r := range Provider().ResourcesMap {
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		ty := r.CoreConfigSchema().ImpliedType()
		for key, c := range comparedNumbers[path] {
			seen[path] = true
			check := func(router string, config, want cty.Value) {
				t.Helper()
				state := nullAttributes(ty)
				state["id"], state[key] = cty.StringVal("*1"), cty.StringVal(router)
				if got := planAttribute(t, server, name, ty, cty.ObjectVal(state), key, config); !got.RawEquals(want) {
					t.Errorf("%s: %s = %q on the router, configuration %#v: planned %#v, want %#v", name, key, router,
						config, got, want)
				}
			}
			for _, v := range c.same {
				check(v[0], cty.StringVal(v[1]), cty.StringVal(v[0]))
			}
			for _, v := range c.other {
				check(v[0], cty.StringVal(v[1]), cty.StringVal(v[1]))
			}
			want := cty.NullVal(cty.String)
			if c.kept {
				want = cty.StringVal(c.same[0][0])
			}
			check(c.same[0][0], cty.NullVal(cty.String), want)
		}
	}
	if len(seen) != len(comparedNumbers) {
		t.Errorf("only %v have a resource", seen)
	}
}

// As RouterOS 7.25.3 reads them back.
func TestAsEqual(t *testing.T) {
	for _, c := range []struct {
		old, new string
		same     bool
	}{
		{"65546", "1.10", true}, {"65000", "65000", true}, {"5", ".5", true}, {"5", "0.5", true}, {"327680", "5.0", true},
		{"43", "0x2b", true}, {"35", "043", true}, {"8", "010", true}, {"8", "08", true}, {"18", "018", true}, {"0", "-0", true}, {"65544", "01.010", true}, {"5", "+5", true},
		{"43/34", "43/34", true}, {"43/34", " 43/+34", true}, {"4259840001/65000", "65000.1/65000", true}, {"43/65546", "43/1.10", true},
		{"65546", "1.11", false}, {"10", "010", false}, {"43/34", "43", false}, {"43", "43/34", false}, {"43/34", "34/43", false},
		{"65000", "", false}, {"", "65000", false}, {"0", "4294967296", false}, {"65536", "0.65536", false},
	} {
		if got := AsEqual("as", c.old, c.new, nil); got != c.same {
			t.Errorf("%q -> %q: %v", c.old, c.new, got)
		}
	}
}

func TestMaskedNumberEqual(t *testing.T) {
	for _, c := range []struct {
		old, new string
		same     bool
	}{
		{"0x10", "16", true}, {"0x10", "0X10", true}, {"!0x10", "!16", true}, {"0x10/0xf0", "16/240", true}, {"!0x10/0xf0", "!0x10/240", true},
		{"0x10", "0x11", false}, {"0x10", "10", false}, {"0x10", "!0x10", false}, {"0x10/0xf0", "0x10", false}, {"0x10", "0x10/0xf0", false},
		{"0x10/0xf0", "0x10/0xf1", false}, {"", "0x10", false}, {"0x10", "", false}, {"0x10", "abc", false},
	} {
		if got := maskedNumberEqual("tos", c.old, c.new, nil); got != c.same {
			t.Errorf("%q -> %q: %v", c.old, c.new, got)
		}
	}
}

func TestSameCurve(t *testing.T) {
	for _, c := range []struct {
		old, new string
		same     bool
	}{
		{"prime256v1", "secp256r1", true}, {"secp256r1", "prime256v1", true}, {"2048", "2048", true},
		{"prime256v1", "secp384r1", false}, {"2048", "4096", false}, {"", "prime256v1", false},
	} {
		if got := sameCurve("key_size", c.old, c.new, nil); got != c.same {
			t.Errorf("%q -> %q: %v", c.old, c.new, got)
		}
	}
}

// numbersNowStrings are the attributes that were a number in a release.
var numbersNowStrings = map[string][]string{
	"/caps-man/datapath": {"bridge_horizon"},
	"/interface/bridge/filter": {"arp_hardware_type", "arp_packet_type", "ingress_priority", "new_priority",
		"stp_forward_delay", "stp_hello_time", "stp_max_age", "stp_port", "stp_root_cost", "stp_root_priority",
		"stp_sender_priority", "vlan_encap", "vlan_id", "vlan_priority"},
	"/interface/ethernet/switch/rule": {"dst_port", "src_port"},
	"/interface/l2tp-client":          {"keepalive_timeout", "l2tpv3_cookie_length"},
	"/interface/lte":                  {"operator"},
	"/interface/ovpn-server/server":   {"netmask"},
	"/interface/wireless":             {"tdma_period_size"},
	"/ip/dhcp-client/option":          {"code"},
	"/ip/dhcp-server":                 {"client_mac_limit"},
	"/ip/dhcp-server/matcher":         {"code"},
	"/ip/dhcp-server/network":         {"netmask"},
	"/ip/dhcp-server/option":          {"code"},
	"/ip/firewall/mangle":             {"new_dscp"},
	"/ip/hotspot/user":                {"address", "limit_uptime", "mac_address"},
	"/ipv6/nd":                        {"hop_limit", "mtu"},
	"/queue/simple":                   {"total_burst_time"},
	"/queue/type": {"codel_ce_threshold", "fq_codel_ce_threshold", "pcq_dst_address_mask",
		"pcq_src_address_mask"},
	"/system/routerboard/settings":              {"baud_rate"},
	"/interface/wifi/access-list":               {"vlan_id"},
	"/interface/wifi/datapath":                  {"vlan_id"},
	"/interface/wifi/security/multi-passphrase": {"vlan_id"},
	"/ppp/profile":                              {"bridge_port_priority"},
}

// boolsNowStrings are the attributes that were a bool in a release.
var boolsNowStrings = map[string][]string{
	"/interface/bridge/filter":      {"arp_gratuitous"},
	"/interface/l2tp-server/server": {"use_ipsec"},
	"/interface/ovpn-client":        {"use_peer_dns"},
	"/interface/sstp-client":        {"pfs"},
	"/interface/sstp-server/server": {"pfs"},
	"/ipv6/dhcp-server":             {"use_radius"},
	"/ipv6/nd":                      {"advertise_dns"},
}

// A state with a number becomes one with a string from every older version of
// the schema, and a configuration that still writes the number plans no change
// (Terraform turns the number into the string).
func TestNumbersToStringsUpgrade(t *testing.T) {
	testUpgradeToStrings(t, numbersNowStrings, cty.Number, "5")
}

// The same for bools: true is "true" in the state and from the configuration.
func TestBoolsToStringsUpgrade(t *testing.T) {
	testUpgradeToStrings(t, boolsNowStrings, cty.Bool, "true", "false")
}

// unsetWhenFalse are the bools whose false never reached the router: the
// upgraded state has no value.
var unsetWhenFalse = []string{"/interface/bridge/filter arp_gratuitous"}

func testUpgradeToStrings(t *testing.T, table map[string][]string, old cty.Type, values ...string) {
	t.Helper()
	provider := Provider()
	provider.SetMeta(nameToIdTestClient{})
	server := schema.NewGRPCProviderServer(provider)
	seen := map[string]bool{}
	for name, r := range Provider().ResourcesMap {
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		ty := r.CoreConfigSchema().ImpliedType()
		for _, key := range table[path] {
			if r.Schema[key] == nil {
				continue // of another resource of this menu
			}
			seen[path+" "+key] = true
			if len(r.StateUpgraders) != r.SchemaVersion {
				t.Errorf("%s: schema version %d with %d upgraders", name, r.SchemaVersion, len(r.StateUpgraders))
			}
			// The upgrader that turns the attribute into a string: the last one
			// whose state has the old type.
			last := -1
			for i, u := range r.StateUpgraders {
				got := u.Type.AttributeType(key)
				if got == old && last == i-1 {
					last = i
				} else if got != cty.String {
					t.Errorf("%s: %s of version %d is %s", name, key, u.Version, got.FriendlyName())
				}
			}
			if last < 0 {
				t.Errorf("%s: no version has %s as a %s", name, key, old.FriendlyName())
				continue
			}
			states := map[string]cty.Value{"null": cty.NullVal(cty.String)}
			for _, v := range values {
				states[v] = cty.StringVal(v)
				if v == "false" && slices.Contains(unsetWhenFalse, path+" "+key) {
					states[v] = cty.StringVal("")
				}
			}
			for _, u := range r.StateUpgraders[:last+1] {
				for in, want := range states {
					resp, err := server.UpgradeResourceState(context.Background(), &tfprotov5.UpgradeResourceStateRequest{
						TypeName: name, Version: int64(u.Version),
						RawState: &tfprotov5.RawState{JSON: []byte(`{"id":"*1","` + key + `":` + in + `}`)},
					})
					if err != nil || len(resp.Diagnostics) != 0 {
						t.Fatal(name, err, resp.Diagnostics)
					}
					state, err := msgpack.Unmarshal(resp.UpgradedState.MsgPack, ty)
					if err != nil {
						t.Fatal(err)
					}
					if got := state.GetAttr(key); !got.RawEquals(want) {
						t.Errorf("%s: %s = %s of version %d became %#v", name, key, in, u.Version, got)
					}
					planned := want
					if def, ok := r.Schema[key].Default.(string); ok && want.IsNull() {
						planned = cty.StringVal(def)
					}
					if got := planAttribute(t, server, name, ty, state, key, want); !got.RawEquals(planned) {
						t.Errorf("%s: %s = %s of version %d: planned %#v", name, key, in, u.Version, got)
					}
				}
			}
			// The SDK turns a JSON number into a string on its own: the
			// upgrader is checked without it.
			for _, v := range values {
				var raw map[string]any
				if err := json.Unmarshal([]byte(`{"`+key+`":`+v+`}`), &raw); err != nil {
					t.Fatal(err)
				}
				up, err := r.StateUpgraders[last].Upgrade(context.Background(), raw, nil)
				if err != nil || up[key] != states[v].AsString() {
					t.Errorf("%s: the upgrader leaves %s = %#v (%v)", name, key, up[key], err)
				}
			}
		}
	}
	for path, keys := range table {
		for _, key := range keys {
			if !seen[path+" "+key] {
				t.Errorf("%s has no %s", path, key)
			}
		}
	}
}

// What RouterOS 7.24.8, 7.25.3 and 7.26rc4 answered to each of the four arguments: the ones of ARP take an address in its
// network, the others only the first one of it.
func TestBridgeFirewallAddresses(t *testing.T) {
	for v, want := range map[string]struct{ arp, ip string }{
		"": {}, "192.0.2.0/24": {}, "!192.0.2.0/24": {}, "192.0.2.1/32": {}, "!192.0.2.1/32": {}, "0.0.0.0/0": {}, "!0.0.0.0/0": {},
		"192.0.2.0/255.255.255.0": {}, "!192.0.2.0/255.255.255.0": {},
		"192.0.2.1":                {"write 192.0.2.1/32 for", "write 192.0.2.1/32 for"},
		"!192.0.2.1":               {"write !192.0.2.1/32 for", "write !192.0.2.1/32 for"},
		"192.0.2.77/24":            {"", "write 192.0.2.0/24, or 192.0.2.77/32 for"},
		"!192.0.2.77/24":           {"", "write !192.0.2.0/24, or !192.0.2.77/32 for"},
		"192.0.2.77/255.255.255.0": {"", "write 192.0.2.0/24, or 192.0.2.77/32 for"},
		"192.0.2.77/0":             {"", "write 0.0.0.0/0, or 192.0.2.77/32 for"},
		"192.000.002.001/32":       {"is no IPv4 address", "is no IPv4 address"},
		"2001:db8::/32":            {"is no IPv4 address", "is no IPv4 address"},
		"192.0.2.0/33":             {"is no IPv4 address", "is no IPv4 address"},
		"192.0.2.0/255.0.255.0":    {"is no IPv4 address", "is no IPv4 address"},
		"!":                        {"is no IPv4 address", "is no IPv4 address"},
		"lan":                      {"is no IPv4 address", "is no IPv4 address"},
	} {
		for _, name := range []string{"routeros_interface_bridge_filter", "routeros_interface_bridge_nat"} {
			for attribute, want := range map[string]string{
				"arp_src_address": want.arp, "arp_dst_address": want.arp, "src_address": want.ip, "dst_address": want.ip,
			} {
				s := testAccProvider.ResourcesMap[name].Schema[attribute]
				if s == nil {
					if name != "routeros_interface_bridge_filter" || attribute != "arp_dst_address" { // the filter lacks it
						t.Fatalf("%s has no %s", name, attribute)
					}
					continue
				}
				_, errs := s.ValidateFunc(v, attribute)
				if got := errors.Join(errs...); want == "" && got != nil || want != "" && (got == nil || !strings.Contains(got.Error(), want)) {
					t.Errorf("%s %s = %q: %v, want %q", name, attribute, v, got, want)
				}
				if !s.DiffSuppressFunc(attribute, "192.0.2.0/24", "192.0.2.0/255.255.255.0", nil) {
					t.Errorf("%s %s: a netmask is a change", name, attribute)
				}
			}
		}
	}
}

func TestValidationTimeBetween(t *testing.T) {
	validate := ValidationTimeBetween("100ms", "7101w3d6h28m15s")
	for v, ok := range map[any]bool{
		"100ms": true, "0.1s": true, "1": true, "00:01:00": true, "4294967295": true,
		"99ms": false, "0": false, "4294967296": false, "": false, "soon": false, 5: false,
	} {
		if _, errs := validate(v, "interval"); (len(errs) == 0) != ok {
			t.Errorf("%v: %v, want it to pass: %v", v, errs, ok)
		}
	}
	if _, errs := validate("99ms", "interval"); len(errs) != 1 || errs[0].Error() != `expected interval to be a time from 100ms to 7101w3d6h28m15s, got "99ms"` {
		t.Errorf("%v", errs)
	}
}
