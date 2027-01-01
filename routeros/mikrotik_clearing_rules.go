package routeros

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// What an update sends for an attribute that was removed from the configuration.
//
// An empty value is no answer for all of them: RouterOS completes it like the
// start of a word, so that with one pool on the router it is that pool. Nor is
// an unset ("!name"): where RouterOS does not know it for a field, it mostly
// takes it without an error and keeps the value. And a no keeps a setting
// changed whose default is yes, which RouterOS often does not report. So each
// field has what was measured on routers with 7.24.8, 7.25.3 and 7.26rc4
// (TestAccClearFields). No test router has the hardware for some: these have what
// other sources say (assumedWays). A field that has nothing here is refused.

// clearingWays has what clears a field, by menu: "unset" where RouterOS takes that
// but does not offer it (the others are in unsettableFields), "empty", or the
// value that means none or is the default. The default of the settings that are
// not in clearedMenus is from an export, which leaves out the defaults.
var clearingWays = withGenerated(map[string]map[string][]string{
	"/caps-man/manager":  {"empty": {"package-path"}, "no": {"require-peer-certificate"}},
	"/container/config":  {"unset": {"registry-url"}, "empty": {"layer-dir", "password", "tmpdir", "username"}},
	"/interface/bonding": {"empty": {"arp-ip-targets"}, "0": {"lacp-user-key", "min-links", "mlag-id"}},
	"/interface/bridge/filter": {
		"empty": {"jump-target", "log-prefix", "new-packet-mark"},
		// What a rule without it does (TestAccBridgeFilterPassthrough). Also for mark-packet, which ignores a no:
		// RouterOS keeps it, and follows it when the action changes (TestAccBridgeFilterMarkPacket).
		"yes": {"passthrough"},
	},
	"/interface/bridge/vlan": {"empty": {"tagged", "untagged"}},
	"/interface/ethernet/switch/rule": {
		"unset": {
			"dscp", "dst-address", "dst-address6", "dst-mac-address", "flow-label", "mac-protocol", "new-dst-ports",
			"protocol", "src-address", "src-address6", "src-mac-address", "traffic-class", "vlan-header",
			"vlan-priority",
		},
		"no": {"copy-to-cpu", "mirror", "redirect-to-cpu"},
	},
	"/interface/l2tp-client": {
		"empty":   {"ipsec-secret", "password"},
		"no":      {"add-default-route", "dial-on-demand", "use-ipsec"},
		"0.0.0.0": {"src-address"},
		"1":       {"default-route-distance"},
	},
	"/interface/lte/apn":             {"none": {"ipv6-interface"}},
	"/interface/ovpn-client":         {"empty": {"password"}},
	"/interface/pppoe-server/server": {"empty": {"pppoe-over-vlan-range", "service-name"}},
	"/interface/veth":                {"empty": {"address", "gateway", "gateway6"}},
	"/interface/vrrp":                {"empty": {"on-backup", "on-fail", "on-master", "password"}, "no": {"sync-connection-tracking"}, "0.0.0.0": {"remote-address"}},
	"/interface/wifi/cap": {
		"unset": {
			"caps-man-addresses", "caps-man-certificate-common-names", "caps-man-names", "certificate",
			"discovery-interfaces", "lock-to-caps-man", "mld-datapath", "mld-static", "slaves-datapath",
			"slaves-static",
		},
	},
	"/interface/wifi/capsman": {
		"unset": {
			"ca-certificate", "certificate", "interfaces", "package-path", "require-peer-certificate", "upgrade-policy",
		},
	},
	"/interface/wifi/provisioning": {"empty": {"name-format"}},
	"/interface/wireguard/peers":   {"empty": {"client-address", "client-allowed-address", "client-dns"}},
	"/interface/wireless/access-list": {
		"empty": {"management-protection-key", "private-pre-shared-key"},
		"0":     {"ap-tx-limit", "client-tx-limit"},
	},
	"/interface/wireless/cap": {
		"empty": {"caps-man-addresses", "caps-man-certificate-common-names", "caps-man-names", "discovery-interfaces"},
		"no":    {"static-virtual"},
	},
	"/interface/wireless/connect-list": {"empty": {"iw-authentication-types", "iw-realms"}},
	"/interface/wireless/security-profiles": {
		"empty": {
			"management-protection-key", "mschapv2-password", "mschapv2-username", "wpa-pre-shared-key",
			"wpa2-pre-shared-key",
		},
		"no": {"disable-pmkid", "radius-eap-accounting", "radius-mac-accounting", "radius-mac-authentication"},
	},
	"/ip/dhcp-client": {"empty": {"script"}},
	"/ip/dhcp-server": {
		"empty":   {"delay-threshold", "lease-script"},
		"no":      {"add-arp", "always-broadcast", "support-broadband-tr101", "use-reconfigure"},
		"yes":     {"allow-dual-stack-queue", "conflict-detection", "use-framed-as-classless"},
		"none":    {"dhcp-option-set", "parent-queue"},
		"0.0.0.0": {"relay", "server-address"},
		"first":   {"insert-queue-before"},
	},
	"/ip/dhcp-server/lease": {
		"unset": {"dhcp-option-set"},
		"empty": {"address-lists", "client-id", "dhcp-option", "rate-limit"},
		"no":    {"always-broadcast", "use-src-mac"},
		"all":   {"server"},
	},
	"/ip/dhcp-server/network": {
		"empty": {"boot-file-name", "caps-manager", "dhcp-option", "dns-server", "domain", "ntp-server", "wins-server"},
		"no":    {"dns-none", "ntp-none"},
		"none":  {"dhcp-option-set"},
	},
	"/ip/dns":             {"empty": {"servers", "use-doh-server"}, "no": {"allow-remote-requests", "verify-doh-cert"}},
	"/ip/dns/adlist":      {"empty": {"url"}},
	"/ip/dns/static":      {"empty": {"address-list", "text"}, "no": {"match-subdomain"}},
	"/ip/firewall/filter": {"empty": {"address-list", "jump-target", "log-prefix"}},
	"/ip/firewall/mangle": {
		"empty": {"address-list", "jump-target", "log-prefix", "new-connection-mark", "new-packet-mark"},
	},
	"/ip/firewall/nat": {"empty": {"address-list", "jump-target", "log-prefix"}},
	"/ip/firewall/raw": {"empty": {"address-list", "jump-target", "log-prefix"}},
	"/ip/hotspot":      {"none": {"address-pool"}},
	"/ip/hotspot/ip-binding": {
		"0.0.0.0":           {"address", "to-address"},
		"00:00:00:00:00:00": {"mac-address"},
		"regular":           {"type"},
	},
	"/ip/hotspot/profile": {
		"empty": {
			"dns-name", "html-directory-override", "mac-auth-password", "radius-default-domain", "radius-location-name",
		},
		"no": {"split-user-domain", "use-radius"},
	},
	"/ip/hotspot/user": {
		"empty": {"email", "password", "routes"},
		"0":     {"limit-bytes-in", "limit-bytes-out", "limit-bytes-total"},
	},
	"/ip/hotspot/user/profile": {
		"empty": {
			"address-list", "incoming-filter", "incoming-packet-mark", "on-login", "on-logout", "outgoing-filter",
			"outgoing-packet-mark", "rate-limit",
		},
		"no":   {"advertise"},
		"yes":  {"add-mac-cookie"},
		"none": {"address-pool"},
	},
	"/ip/hotspot/walled-garden/ip": {"empty": {"dst-host"}},
	"/ip/ipsec/identity":           {"empty": {"notrack-chain", "password"}, "none": {"remote-certificate"}},
	"/ip/ipsec/mode-config": {
		"empty":   {"split-dns", "split-include", "src-address-list", "static-dns"},
		"none":    {"address-pool"},
		"0.0.0.0": {"address"},
	},
	"/ip/ipsec/peer":          {"empty": {"address"}, "0.0.0.0": {"local-address"}},
	"/ip/ipsec/profile":       {"0": {"lifebytes"}, "auto": {"prf-algorithm"}},
	"/ip/ssh":                 {"no": {"strong-crypto"}},
	"/ip/tftp":                {"no": {"allow-rollover"}},
	"/ip/traffic-flow":        {"no": {"packet-sampling"}, "0": {"sampling-interval", "sampling-space"}},
	"/ip/traffic-flow/target": {"9": {"version"}},
	"/ipv6/address":           {"empty": {"from-pool"}, "no": {"eui-64", "no-dad"}},
	"/ipv6/dhcp-client":       {"empty": {"script"}, "no": {"use-interface-duid"}, "yes": {"rapid-commit"}},
	"/ipv6/dhcp-server": {
		"empty": {"address-lists", "address-pool", "binding-script", "dhcp-option", "prefix-pool"},
		"no":    {"ignore-ia-na-bindings", "use-reconfigure"},
		"yes":   {"allow-dual-stack-queue"},
		"none":  {"parent-queue"},
	},
	"/ipv6/firewall/filter": {"empty": {"address-list", "jump-target", "log-prefix"}},
	"/ipv6/firewall/mangle": {"empty": {"address-list", "log-prefix", "new-connection-mark", "new-packet-mark"}},
	"/ipv6/firewall/nat":    {"empty": {"address-list", "jump-target", "log-prefix"}},
	"/ipv6/nd":              {"no": {"managed-address-configuration", "other-configuration"}},
	"/ipv6/pool":            {"empty": {"from-pool"}},
	"/ppp/profile":          {"empty": {"address-list", "dhcpv6-pd-pool", "on-down", "on-up", "remote-ipv6-prefix-pool"}},
	"/queue/simple": {
		"empty":         {"packet-marks"},
		"0":             {"total-burst-limit", "total-burst-threshold", "total-limit-at", "total-max-limit"},
		"8":             {"total-priority"},
		"default-small": {"total-queue"},
	},
	"/queue/tree": {"empty": {"packet-mark"}},
	"/queue/type": {
		"empty": {"cake-overhead-scheme"},
		"no":    {"cake-autorate-ingress", "cake-nat", "cake-wash", "codel-ecn"},
		"0":     {"cake-memlimit"},
	},
	"/radius":                       {"empty": {"called-id", "domain", "realm", "secret", "service"}, "0.0.0.0": {"src-address"}},
	"/routing/id":                   {"no": {"disabled"}},
	"/routing/igmp-proxy/interface": {"empty": {"alternative-subnets"}, "no": {"upstream"}},
	"/snmp": {
		"empty": {"contact", "engine-id-suffix", "location", "trap-interfaces", "trap-target"},
		"::":    {"src-address"},
	},
	"/snmp/community": {"empty": {"authentication-password", "encryption-password", "name"}, "no": {"write-access"}},
	"/system/logging/action": {
		"empty": {"email-cc", "email-to"},
		"no":    {"disk-stop-on-full", "email-start-tls", "memory-stop-on-full"},
		"yes":   {"remember"},
	},
	"/system/ntp/server":     {"empty": {"broadcast-addresses"}},
	"/tool/bandwidth-server": {"empty": {"allowed-addresses4", "allowed-addresses6"}},
	"/tool/e-mail":           {"empty": {"password", "user"}},
	"/tool/sniffer": {
		"empty": {
			"file-name", "filter-cpu", "filter-dst-ip-address", "filter-dst-ipv6-address", "filter-dst-mac-address",
			"filter-dst-port", "filter-interface", "filter-ip-address", "filter-ip-protocol", "filter-ipv6-address",
			"filter-mac-address", "filter-mac-protocol", "filter-port", "filter-size", "filter-src-ip-address",
			"filter-src-ipv6-address", "filter-src-mac-address", "filter-src-port", "filter-vlan",
		},
		"no": {"only-headers", "streaming-enabled"},
	},
	"/user":                    {"empty": {"address"}},
	"/user/aaa":                {"empty": {"exclude-groups"}},
	"/user-manager/router":     {"empty": {"shared-secret"}},
	"/user-manager/user":       {"empty": {"attributes", "caller-id", "otp-secret", "password"}},
	"/user-manager/user/group": {"empty": {"attributes", "inner-auths", "outer-auths"}},
	"/zerotier/controller":     {"empty": {"ip-range", "ip6-range", "routes"}},
}, generatedClearingWays)

// assumedWays has the same for fields that were not measured, as no test router has
// the hardware or reports the field. Most are what an update sent before there were rules:
//
//   - unset: RouterOS offers it;
//   - empty: a text or a list. An empty value cleared nearly every one that was
//     measured;
//   - yes, no and 0: the default in the manual of RouterOS, or in what a router
//     reported. Where neither has one it is no, which RouterOS takes for each yes or no.
var assumedWays = withGenerated(map[string]map[string][]string{
	"/caps-man/datapath": {"unset": {"openflow-switch"}},
	"/container": {
		"empty": {"domain-name", "envlists", "hostname", "labels", "mountlists"},
		"no":    {"logging", "start-on-boot"},
	},
	"/interface/ethernet": {"unset": {"power-cycle-ping-address"}},
	"/interface/ethernet/switch": {
		"empty": {"bypass-ingress-port-policing-for", "bypass-vlan-ingress-filter-for", "drop-if-no-vlan-assignment-on-ports"},
		"no": {
			"l3-hw-offloading", "mirror-egress-if-ingress-mirrored", "mirror-tx-on-mirror-port", "override-existing-when-ufdb-full",
			"qos-hw-offloading", "rspan", "use-svid-in-one2one-vlan-lookup",
		},
		"yes": {"cpu-flow-control"},
	},
	"/interface/ethernet/switch/egress-vlan-tag":          {"empty": {"tagged-ports"}},
	"/interface/ethernet/switch/egress-vlan-translation":  {"empty": {"ports"}, "no": {"swap-vids"}},
	"/interface/ethernet/switch/host":                     {"no": {"copy-to-cpu", "drop", "mirror", "redirect-to-cpu", "share-vlan-learned"}},
	"/interface/ethernet/switch/ingress-vlan-translation": {"empty": {"ports"}, "no": {"swap-vids"}},
	"/interface/ethernet/switch/port":                     {"no": {"mirror-egress", "mirror-ingress"}},
	"/interface/ethernet/switch/rule":                     {"empty": {"mirror-ports"}},
	"/interface/ethernet/switch/vlan":                     {"empty": {"ports"}, "no": {"flood", "ingress-mirror", "svl"}},
	"/interface/lte":                                      {"unset": {"modem-init"}},
	"/interface/w60g":                                     {"no": {"mdmg-fix"}},
	"/interface/wifi/datapath":                            {"unset": {"openflow-switch"}},
	"/interface/wireless": {
		"empty": {"area", "nv2-preshared-key"},
		"no":    {"allow-sharedkey", "compression", "disable-running-check", "hide-ssid", "wds-ignore-ssid"},
		"0":     {"default-ap-tx-limit", "default-client-tx-limit", "frame-lifetime", "frequency-offset"},
	},
	"/interface/wireless/access-list":  {"empty": {"private-key"}},
	"/interface/wireless/cap":          {"empty": {"interfaces"}, "no": {"lock-to-caps-man"}},
	"/interface/wireless/connect-list": {"empty": {"3gpp", "area-prefix", "iw-connection-capabilities", "ssid"}},
	"/interface/wireless/security-profiles": {
		"empty": {"static-key-0", "static-key-1", "static-key-2", "static-key-3", "static-sta-private-key"},
	},
	"/ip/dns/adlist":               {"empty": {"file"}},
	"/ip/firewall/filter":          {"no": {"hw-offload"}},
	"/ip/hotspot/profile":          {"empty": {"rate-limit"}},
	"/system/routerboard/settings": {"no": {"disable-pci"}},
}, generatedAssumedWays)

// neededWith has the fields that RouterOS needs, or cannot clear, while another
// field has one of the values. "" is no value. Otherwise an update clears the
// field with what is in instead, or sends nothing: RouterOS does not report the
// field any more, and refuses the whole update for an empty value.
var neededWith = map[string]map[string]need{
	"/disk": {
		"iscsi-server-iqn":    {"iscsi-export", []string{"true"}, ""},
		"nvme-tcp-server-nqn": {"nvme-tcp-export", []string{"true"}, ""},
	},
	"/interface/bridge/nat": {
		"new-priority":             {"action", []string{"set-priority"}, ""},
		"to-arp-reply-mac-address": {"action", []string{"arp-reply"}, ""},
		"to-dst-mac-address":       {"action", []string{"dst-nat"}, ""},
		"to-src-mac-address":       {"action", []string{"src-nat"}, ""},
	},
	"/interface/l2tp-client": {"l2tpv3-circuit-id": {"l2tp-proto-version", []string{"l2tpv3-ip", "l2tpv3-udp"}, "empty"}},
	"/ip/dns/forwarders":     {"dns-servers": {"doh-servers", []string{""}, "empty"}},
	"/ip/dns/static": {
		"address":     {"type", []string{"", "A", "AAAA"}, ""},
		"cname":       {"type", []string{"CNAME"}, "empty"},
		"forward-to":  {"type", []string{"FWD"}, "empty"},
		"mx-exchange": {"type", []string{"MX"}, "empty"},
		"name":        {"regexp", []string{""}, "empty"},
		"ns":          {"type", []string{"NS"}, "empty"},
		"regexp":      {"name", []string{""}, "empty"},
		"srv-target":  {"type", []string{"SRV"}, "empty"},
	},
	"/ip/firewall/filter": {"reject-with": {"action", []string{"reject"}, ""}},
	"/ip/firewall/mangle": {
		"new-mss":          {"action", []string{"change-mss"}, ""},
		"new-priority":     {"action", []string{"set-priority"}, ""},
		"new-routing-mark": {"action", []string{"mark-routing"}, ""},
		"new-ttl":          {"action", []string{"change-ttl"}, ""},
		"route-dst":        {"action", []string{"route"}, ""},
	},
	"/ip/firewall/nat": {"same-not-by-dst": {"action", []string{"same"}, ""}},
	"/ip/ipsec/identity": {
		"certificate": {"auth-method", []string{"digital-signature"}, "empty"},
		"key":         {"auth-method", []string{"rsa-key"}, "empty"},
		"password":    {"auth-method", []string{"pre-shared-key-xauth"}, "empty"},
		"remote-key":  {"auth-method", []string{"rsa-key"}, "empty"},
		"secret":      {"auth-method", []string{"", "pre-shared-key"}, "empty"},
		"username":    {"auth-method", []string{"eap", "pre-shared-key-xauth"}, "empty"},
	},
	"/ipv6/dhcp-client":     {"pool-name": {"request", []string{"prefix"}, "empty"}},
	"/ipv6/firewall/filter": {"reject-with": {"action", []string{"reject"}, ""}},
	"/ipv6/firewall/mangle": {
		"new-dscp":         {"action", []string{"change-dscp"}, ""},
		"new-hop-limit":    {"action", []string{"change-hop-limit"}, ""},
		"new-mss":          {"action", []string{"change-mss"}, ""},
		"new-priority":     {"action", []string{"set-priority"}, ""},
		"new-routing-mark": {"action", []string{"mark-routing"}, ""},
	},
	"/system/logging/action": {"script": {"target", []string{"script"}, "empty"}},
}

// defaultBy has the fields whose default depends on the value of another field, and
// what clears them with that value.
var defaultBy = map[string]map[string]defaultOf{
	"/ipv6/address": {"advertise": {"address", advertiseDefault,
		"Removing the line sets it back to `true` for a prefix length of 64, and to `false` for another."}},
}

type defaultOf struct {
	field string
	clear func(attribute, value string) clearing
	text  string // For the documentation.
}

// advertiseDefault is yes for a prefix length of 64, also for a link-local address
// or one from a pool. For any other RouterOS refuses a yes, and the whole update
// with it. An address without a length keeps the one it has on the router, so only
// the router knows the default. Another pool changes the prefix, but not its length
// (TestAccIPv6AddressAdvertise).
func advertiseDefault(attribute, address string) clearing {
	switch _, length, ok := strings.Cut(address, "/"); {
	case !ok:
		return clearing{
			refused: fmt.Sprintf("Its default depends on the prefix length, and %s has none.", attribute),
			or:      fmt.Sprintf("Or write the prefix length into %s, too.", attribute),
		}
	case length == "64":
		return clearing{value: "yes"}
	}
	return clearing{value: "no"}
}

// noByDefault returns what an update sends for an attribute that the configuration does
// not have, when a change of another one makes no its default (defaultBy): RouterOS
// keeps a yes, and refuses the change for it. The state does not tell whether the
// router has one. A yes is never sent: nobody asked to turn anything on.
func noByDefault(s map[string]*schema.Schema, d *schema.ResourceData, name string) (field string, ok bool) {
	defaults, ok := defaultBy[s[MetaResourcePath].Default.(string)]
	if !ok || d.Id() == "" || d.IsNewResource() {
		return "", false
	}
	fields := attributeFields(s)
	for other, f := range fields {
		if f == defaults[fields[name]].field && d.HasChange(other) {
			c := clearingOf(s, name, d.GetRawPlan())
			return c.key, c.value == "no"
		}
	}
	return "", false
}

type need struct {
	field   string
	values  []string
	instead string
}

// neverCleared has the fields that nothing clears, and what else a user can do
// about each one.
var neverCleared = withGenerated(map[string]map[string]string{
	"/caps-man/datapath": {"arp": orReplace, "l2mtu": orReplace, "mtu": orReplace},
	"/caps-man/security": {"tls-certificate": orReplace, "tls-mode": orReplace},
	"/interface/wifi":    {"master-interface": "", "mld-name": ""},
	"/ip/ipsec/policy":   {"peer": "Or name another peer.", "template": orReplace},
	"/system/leds":       {"leds": "Or name other LEDs."},
}, generatedNeverCleared)

// replacedWithout has more of them, whose resource the plan replaces (replaceWithout): an entry of an address list
// with a timeout is a dynamic one, and stays that. RouterOS refuses an empty timeout, an unset changes nothing, and 0s
// stops the countdown only, so that the entry is gone after a restart (TestAccAddrListTimeoutRemoved).
var replacedWithout = map[string][]string{
	"/ip/firewall/address-list":   {"timeout"},
	"/ipv6/firewall/address-list": {"timeout"},
}

// orReplace is for an item that can be created without the field. The option
// -replace is no way: Terraform plans the change first, and that is refused.
const orReplace = "Or have the resource deleted on the router and created without it: run terraform taint with the address of the resource, then terraform apply."

// unsetIsNotNew has the fields that RouterOS can unset, and that have a value in an
// item that was added without them: an unset takes that value away, too, so that a
// tunnel has no keepalive at all. The value clears them.
var unsetIsNotNew = map[string]map[string]newValue{
	"/interface/eoip":   {"keepalive": {value: "10s,10"}},
	"/interface/gre":    {"keepalive": {value: "10s,10"}},
	"/interface/gre6":   {"keepalive": {value: "10s,10"}},
	"/interface/ipip":   {"keepalive": {value: "10s,10"}},
	"/interface/ipipv6": {"keepalive": {value: "10s,10"}},
	// Only the 0 clears it on 7.24.8, and only the unset on 7.25.3 and 7.26rc4.
	"/interface/wireguard/peers": {"client-listen-port": {value: "0", before: "7.25"}},
	"/ip/dhcp-client":            {"dhcp-options": {value: "hostname,clientid"}},
	"/ip/hotspot/user/profile":   {"idle-timeout": {value: "none"}, "keepalive-timeout": {value: "2m"}},
	"/routing/ospf/interface":    {"instance-id": {value: "0"}},
}

// newValue is what a new item has. With before, only the releases before that one
// need it, and the others unset the field.
type newValue struct{ value, before string }

// keptOnPurpose has the fields that the provider does not clear although RouterOS
// can: why, and what else a user can do.
var keptOnPurpose = map[string]map[string]clearing{
	"/routing/bgp/connection": {"as": {
		refused: "A new connection takes the AS number of its instance, and RouterOS does not go back to it after an unset.",
		or:      "Or write the AS number of the instance into it.",
	}},
	"/user": {"password": {
		refused: "The provider does not clear it, as anybody could then log in as this user without a password.",
		keep: "Put the line of password back into the resource, as it was before. If you do not have it any more, set a new password: " +
			"RouterOS does not show the old one.",
	}},
}

// noSettings are arguments of a command, which a router does not keep, and those
// of routeros_move_items.
var noSettings = []string{"copy-from", "place-after", "place-before", "resource-name", "resource-path"}

// clearing is what an update does about a removed attribute: it sends key and
// value, or nothing without a key. With refused it cannot be done, and this is
// the sentence that tells why. or is one with another way out, if there is one,
// besides the value that the router has. keep replaces the text about that value.
// undecided is for a plan that cannot tell yet, as the value of the other
// attribute is not known.
type clearing struct {
	key, value, refused, or, keep string
	undecided                     bool
}

// clearingOf returns how to clear an attribute of the schema. planned is the
// value the resource will have.
func clearingOf(s map[string]*schema.Schema, name string, planned cty.Value) clearing {
	return clearingsOf(s)(name, planned)
}

// clearingsOf is clearingOf for many attributes of a schema: it reads the names of all fields once.
func clearingsOf(s map[string]*schema.Schema) func(name string, planned cty.Value) clearing {
	path, fields, inProvider := s[MetaResourcePath].Default.(string), attributeFields(s), onlyInProviderOf(s)
	var unsets map[string]struct{}
	if meta, ok := s[MetaSetUnsetFields]; ok {
		unsets = loadSkipFields(meta.Default.(string))
	}
	return func(name string, planned cty.Value) clearing {
		if _, unset := unsets[name]; unset {
			if _, ok := unsetIsNotNew[path][fields[name]]; !ok {
				return clearing{key: "!" + fields[name]}
			}
		}
		if inProvider(name) {
			return clearing{}
		}
		if name == KeyComment {
			return clearing{key: name}
		}
		return clearingOfField(path, fields[name], func(field string) (string, []string) {
			for other, f := range fields {
				if f == field {
					return other, plannedValues(planned, other)
				}
			}
			return field, nil
		})
	}
}

// RemovalOf says for the tools what happens to an attribute that is removed from
// the configuration: unset, empty, or the value that is sent; never, where
// nothing clears it; unknown, where nobody has measured it; keep, where the plan
// shows nothing; replace; depends, on another attribute; or "" where the question
// does not come up.
func RemovalOf(s map[string]*schema.Schema, name string) string {
	path, _ := s[MetaResourcePath].Default.(string)
	attr, field := s[name], attributeFields(s)[name]
	_, block := attr.Elem.(*schema.Resource)
	switch {
	case reMetadataFields.MatchString(name), !attr.Optional, block, onlyInProvider(s, name):
		return ""
	case keptWhenLeftOut(s, name):
		return "keep"
	case !slices.Contains(shownWhenLeftOut(s), name) && !slices.Contains(alwaysManaged[path], name):
		return ""
	case attr.ForceNew, slices.Contains(replacedWithout[path], field):
		return "replace"
	}
	if _, ok := neededWith[path][field]; ok {
		return "depends"
	}
	if _, ok := defaultBy[path][field]; ok {
		return "depends"
	}
	since := unsettableSince[path][field]
	if n := unsetIsNotNew[path][field]; n.before != "" {
		since = n.before
	}
	switch c := clearingOf(s, name, cty.NullVal(cty.DynamicPseudoType)); {
	case slices.Contains(unsettableFields[path], field) && since != "":
		return "unset since " + since
	case c.refused == notMeasured:
		return "unknown"
	case c.refused != "":
		return "never"
	case strings.HasPrefix(c.key, "!"):
		return "unset"
	case c.value != "":
		return c.value
	}
	return "empty"
}

// onlyInProvider tells whether the router does not keep an attribute: the provider
// has it for itself, it is an argument of a command, or RouterOS has it no longer.
func onlyInProvider(s map[string]*schema.Schema, name string) bool {
	return onlyInProviderOf(s)(name)
}

// onlyInProviderOf is onlyInProvider for many attributes of a schema: it reads the names
// of all fields once, and not again for each attribute.
func onlyInProviderOf(s map[string]*schema.Schema) func(name string) bool {
	skipped := map[string]struct{}{}
	if meta, ok := s[MetaSkipFields]; ok {
		skipped = loadSkipFields(meta.Default.(string))
	}
	fields, removed := attributeFields(s), removedFields[s[MetaResourcePath].Default.(string)]
	return func(name string) bool {
		if _, ok := skipped[name]; ok {
			return true
		}
		return slices.Contains(noSettings, fields[name]) || slices.Contains(removed, fields[name])
	}
}

// clearingOfField is the same by the names of RouterOS. planned returns the name
// of the attribute for a field, and the values the resource will have there.
func clearingOfField(path, field string, planned func(field string) (attribute string, values []string)) clearing {
	by := func(way string) clearing {
		switch way {
		case "":
			return clearing{}
		case "unset":
			return clearing{key: "!" + field}
		case "empty":
			return clearing{key: field}
		}
		return clearing{key: field, value: way}
	}
	if c, ok := keptOnPurpose[path][field]; ok {
		return c
	}
	if n, ok := unsetIsNotNew[path][field]; ok {
		if n.before == "" {
			return by(n.value)
		}
		switch newer, err := routerOSVersionAtLeast(n.before); {
		case err != nil:
			return clearing{refused: "What clears it depends on the release of RouterOS, and the provider does not know the one of this router."}
		case !newer:
			return by(n.value)
		}
	}
	if slices.Contains(unsettableFields[path], field) && releaseUnsets(path, field) {
		return by("unset")
	}
	if slices.Contains(replacedWithout[path], field) {
		return clearing{refused: noWayToClear, or: orReplace}
	}
	if or, ok := neverCleared[path][field]; ok {
		return clearing{refused: noWayToClear, or: or}
	}
	if d, ok := defaultBy[path][field]; ok {
		attribute, values := planned(d.field)
		if len(values) != 1 {
			return clearing{key: field, value: "yes", undecided: true}
		}
		c := d.clear(attribute, values[0])
		if c.refused == "" {
			c.key = field
		}
		return c
	}
	if n, ok := neededWith[path][field]; ok {
		attribute, values := planned(n.field)
		for _, v := range values {
			if !slices.Contains(n.values, v) {
				continue
			}
			c := clearing{refused: fmt.Sprintf("RouterOS cannot clear it while %s is %q.", attribute, v), or: fmt.Sprintf("Or change %s, too.", attribute)}
			switch {
			case len(n.values) == 1 && v == "":
				c = clearing{refused: fmt.Sprintf("RouterOS cannot clear it while %s is not set.", attribute), or: fmt.Sprintf("Or set %s instead.", attribute)}
			case v == "":
				c.refused = fmt.Sprintf("RouterOS cannot clear it while %s is not set.", attribute)
			case len(values) > 1:
				c.refused = fmt.Sprintf("RouterOS cannot clear it while %s has %q.", attribute, v)
			}
			return c
		}
		c := by(n.instead)
		c.undecided = values == nil
		return c
	}
	for _, ways := range []map[string]map[string][]string{clearingWays, assumedWays} {
		for way, cleared := range ways[path] {
			if slices.Contains(cleared, field) {
				return by(way)
			}
		}
	}
	return clearing{refused: notMeasured}
}

const noWayToClear = "RouterOS has no way to clear it."

// notMeasured says whose fault it is: not that of the configuration.
const notMeasured = "This provider cannot clear it yet, as its authors have not tested how RouterOS does that. " +
	"That is a gap in the provider, not a mistake in the configuration."

// releaseUnsets tells whether the release can unset a field of unsettableFields.
func releaseUnsets(path, field string) bool {
	since := unsettableSince[path][field]
	if since == "" {
		return true
	}
	atLeast, err := routerOSVersionAtLeast(since)
	return err == nil && atLeast
}

// plannedValues are the values of an attribute, "" for none. An unknown one has
// no values: only the apply can tell.
func plannedValues(planned cty.Value, name string) []string {
	if planned.IsNull() || !planned.IsKnown() {
		return nil
	}
	v := planned.GetAttr(name)
	switch {
	case !v.IsKnown():
		return nil
	case v.IsNull():
		return []string{""}
	case v.Type() == cty.String:
		return []string{v.AsString()}
	case v.Type() == cty.Bool:
		return []string{strconv.FormatBool(v.True())}
	case !v.CanIterateElements():
		return nil
	}
	values := []string{}
	for _, e := range v.AsValueSlice() {
		if e.IsKnown() && !e.IsNull() && e.Type() == cty.String {
			values = append(values, e.AsString())
		}
	}
	if len(values) == 0 && v.IsWhollyKnown() {
		values = append(values, "")
	}
	return values
}
