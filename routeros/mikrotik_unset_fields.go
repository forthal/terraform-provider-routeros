package routeros

import (
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// unsettableFields lists, for each menu, the settable fields that RouterOS can
// unset, next to those in MetaSetUnsetFields and the comment: the values
// "<menu>/unset value-name=" completes to. For a map or a block it is the name
// before the dot ("output" for output.filter-chain).
//
// Such a field is left out of the reply while it has no value and is in it with
// every value it can have, so one that is missing has no value on the router,
// whatever the state says (clearUnsetFields). This does not hold for other
// fields: RouterOS also leaves out some that have a value, such as reject-with
// of a firewall rule with another action. A new line needs the menu in
// TestAccUnsettableFields, which checks it on a router.
//
// A release that cannot unset one of them leaves it alone (unsettableSince), and
// so does one that does not have it yet (minVersionAttributes).
//
// For a user: an attribute with a default of the provider (distance of a
// route) shows that default in the plan when the field was unset, even if the
// configuration does not have it. A false of a bool or a 0 of a number that was
// unset on the router shows nothing: the read cannot tell it from no value.
//
// Not listed: fib of a routing table, a flag that the resource reads itself;
// openflow-switch of a CAPsMAN or WiFi datapath, which no test router has;
// master-interface and mld-name of a WiFi interface, which RouterOS offers to unset
// and then refuses to; the PoE and SFP settings of /interface/ethernet, which no test
// router has.
var unsettableFields = withGenerated(map[string][]string{
	"/caps-man/access-list": {
		"action", "allow-signal-out-of-range", "ap-tx-limit", "client-to-client-forwarding",
		"client-tx-limit", "interface", "mac-address", "mac-address-mask", "private-passphrase",
		"radius-accounting", "signal-range", "ssid-regexp", "time", "vlan-id", "vlan-mode",
	},
	"/caps-man/configuration": {
		"channel", "country", "datapath", "disconnect-timeout", "distance", "frame-lifetime",
		"guard-interval", "hide-ssid", "hw-protection-mode", "hw-retries", "installation",
		"keepalive-frames", "load-balancing-group", "max-sta-count", "mode", "multicast-helper", "rates",
		"rx-chains", "security", "ssid", "tx-chains",
	},
	"/caps-man/datapath": {
		"bridge", "bridge-cost", "bridge-horizon", "client-to-client-forwarding", "interface-list",
		"local-forwarding", "vlan-id", "vlan-mode",
	},
	"/caps-man/interface": {"channel", "configuration", "datapath", "rates", "security"},
	"/caps-man/rates": {
		"basic", "ht-basic-mcs", "ht-supported-mcs", "supported", "vht-basic-mcs", "vht-supported-mcs",
	},
	"/caps-man/security": {
		"authentication-types", "disable-pmkid", "eap-methods", "eap-radius-accounting", "encryption",
		"group-encryption", "passphrase",
	},
	"/container": {
		"cmd", "dns", "entrypoint", "healthcheck-cmd", "healthcheck-interval", "healthcheck-retries",
		"healthcheck-start-interval", "healthcheck-start-period", "healthcheck-timeout", "shell",
		"stop-signal", "user", "workdir",
	},
	"/interface/6to4":                     {"ipsec-secret", "keepalive"},
	"/interface/bonding":                  {"forced-mac-address"},
	"/interface/bridge/host":              {"vid"},
	"/interface/bridge/port":              {"internal-path-cost", "path-cost"},
	"/interface/bridge/port/mst-override": {"internal-path-cost"},
	"/interface/dot1x/server":             {"guest-vlan-id", "reauth-period", "reject-vlan-id", "server-fail-vlan-id"},
	"/interface/eoip":                     {"ipsec-secret", "keepalive"},
	"/interface/gre":                      {"ipsec-secret", "keepalive"},
	"/interface/gre6":                     {"ipsec-secret", "keepalive"},
	"/interface/ipip":                     {"ipsec-secret", "keepalive"},
	"/interface/ipipv6":                   {"ipsec-secret"},
	"/interface/l2tp-ether":               {"mac-address"},
	"/interface/pppoe-client":             {"host-uniq"},
	"/interface/vxlan":                    {"group", "interface", "local-address"},
	"/interface/wifi": {
		"aaa", "arp", "channel", "configuration", "datapath", "disable-running-check", "interworking",
		"l2mtu", "mld-interface", "mtu", "security", "steering",
	},
	"/interface/wifi/access-list": {
		"action", "allow-signal-out-of-range", "client-isolation", "days", "interface", "mac-address",
		"mac-address-mask", "multi-passphrase-group", "passphrase", "radius-accounting", "signal-range", "ssid-regexp", "time",
		"vlan-id",
	},
	"/interface/wifi/channel": {
		"afc", "band", "deprioritize-unii-3-4", "frequency", "preamble-puncturing", "reselect-interval",
		"reselect-time", "secondary-frequency", "skip-dfs-channels", "width",
	},
	"/interface/wifi/configuration": {
		"aaa", "antenna-gain", "beacon-interval", "chains", "channel", "country", "datapath", "distance",
		"dtim-period", "hide-ssid", "hw-protection-mode", "installation", "interworking", "manager", "max-clients",
		"mode", "multicast-enhance", "qos-classifier", "security", "ssid", "station-roaming", "steering",
		"tx-chains", "tx-power",
	},
	"/interface/wifi/datapath": {
		"batman-adv", "bridge", "bridge-cost", "bridge-horizon", "client-isolation", "interface-list",
		"traffic-processing", "vlan-id",
	},
	"/interface/wifi/provisioning": {
		"address-ranges", "common-name-regexp", "identity-regexp", "master-configuration", "multi-link-mode",
		"radio-mac", "slave-configurations", "supported-bands", "supported-hw-caps",
	},
	"/interface/wifi/security": {
		"authentication-types", "beacon-protection", "connect-group", "connect-priority", "dh-groups", "disable-pmkid",
		"eap-accounting", "eap-anonymous-identity", "eap-certificate-mode", "eap-methods", "eap-password",
		"eap-tls-certificate", "eap-username", "encryption", "ft", "ft-mobility-domain", "ft-nas-identifier",
		"ft-over-ds", "ft-preserve-vlanid", "ft-r0-key-lifetime", "ft-reassociation-deadline",
		"group-encryption", "group-key-update", "management-encryption", "management-protection",
		"multi-passphrase-group", "owe-transition-interface", "passphrase", "sae-anti-clogging-threshold",
		"sae-max-failure-rate", "sae-pwe", "wps",
	},
	"/interface/wifi/security/multi-passphrase": {"expires", "isolation", "vlan-id"},
	"/interface/wireguard/peers":                {"client-address", "client-allowed-address", "client-dns", "client-listen-port"},
	"/interface/wireless/access-list":           {"time"},
	"/ip/dhcp-client":                           {"dhcp-options"},
	"/ip/dhcp-server/lease":                     {"allow-dual-stack-queue", "insert-queue-before"},
	"/ip/dhcp-server/network":                   {"next-server"},
	"/ip/hotspot/user/profile":                  {"idle-timeout", "keepalive-timeout"},
	"/ip/hotspot/walled-garden":                 {"dst-host", "dst-port", "method", "path", "server", "src-address"},
	"/ip/hotspot/walled-garden/ip": {
		"dst-address", "dst-address-list", "dst-port", "protocol", "server", "src-address",
		"src-address-list",
	},
	"/ip/nat-pmp/interfaces": {"forced-ip"},
	"/ip/route": {
		"check-gateway", "distance", "gateway", "pref-src", "scope", "target-scope", "vrf-interface",
	},
	"/ip/upnp/interfaces": {"forced-ip"},
	"/ipv6/dhcp-client":   {"custom-iana-id", "custom-iapd-id", "pool-prefix-length"},
	"/ipv6/nd":            {"dns", "pref64"},
	"/ppp/profile": {
		"bridge", "bridge-horizon", "bridge-path-cost", "bridge-port-priority", "dhcpv6-lease-time",
		"dhcpv6-use-radius", "dns-server", "idle-timeout", "incoming-filter", "insert-queue-before",
		"interface-list", "local-address", "outgoing-filter", "parent-queue", "queue-type", "rate-limit",
		"remote-address", "remote-ipv6-prefix-reuse", "session-timeout", "wins-server",
	},
	"/queue/simple": {"dst", "target"},
	"/routing/bfd/configuration": {
		"address-list", "addresses", "forbid-bfd", "interfaces", "min-rx", "min-tx", "multiplier", "vrf",
	},
	"/routing/bgp/connection": {
		"afi", "as", "cisco-vpls-nlri-len-fmt", "input", "local", "multihop", "nexthop-choice", "output",
		"remote", "routing-table", "save-to", "tcp-md5-key", "templates", "use-bfd", "vrf",
	},
	"/routing/bgp/instance": {
		"always-compare-med", "as", "cluster-id", "ignore-as-path-len", "multipath", "router-id",
		"routing-table", "vrf",
	},
	"/routing/bgp/template": {
		"afi", "as", "cisco-vpls-nlri-len-fmt", "hold-time", "input", "keepalive-time", "multihop",
		"nexthop-choice", "output", "routing-table", "save-to", "templates", "use-bfd", "vrf",
	},
	"/routing/ospf/area/range": {"cost"},
	"/routing/ospf/instance": {
		"domain-id", "domain-tag", "in-filter-chain", "mpls-te-address", "mpls-te-area", "originate-default",
		"out-filter-chain", "out-filter-select", "redistribute", "routing-table",
	},
	"/routing/ospf/interface": {"auth-id", "instance-id", "use-bfd"},
	"/routing/ospf/interface-template": {
		"auth", "auth-id", "auth-key", "interfaces", "networks", "prefix-list", "use-bfd",
	},
	"/routing/rule": {"chain", "dst-address", "interface", "min-prefix", "realm", "routing-mark", "src-address"},
	"/tool/netwatch": {
		"accept-icmp-time-exceeded", "check-certificate", "dns-server", "down-script",
		"early-failure-detection", "early-success-detection", "http-codes", "http-host", "http-path",
		"ignore-initial-down", "ignore-initial-up", "interval", "packet-count", "packet-interval",
		"packet-size", "port", "record-type", "sni", "src-address", "start-delay", "startup-delay",
		"test-script", "thr-avg", "thr-fail-count", "thr-http-time", "thr-jitter", "thr-loss-count",
		"thr-loss-percent", "thr-max", "thr-resolve-time", "thr-stdev", "thr-tcp-conn-time", "timeout",
		"ttl", "up-script",
	},
}, generatedUnsettableFields)

// unsettableSince has the first release that can unset a field, where older
// ones have the field and cannot. What it means there that a reply lacks the
// field is not known, so a read clears it only from this release on.
var unsettableSince = withGenerated(map[string]map[string]string{
	"/interface/wireguard/peers": {"client-address": "7.26", "client-allowed-address": "7.26", "client-dns": "7.26"},
}, generatedUnsettableSince)

// unreportedValues are the values RouterOS takes for a field it can unset, or
// for a comment, and then does not report, as if the field was not set. No
// values: none is reported. The state keeps them.
var unreportedValues = withGenerated(map[string]map[string][]string{
	// Of the action of the rule, reported with that action only.
	"/interface/bridge/filter": {"new-packet-mark": nil, "new-priority": nil},
	"/interface/vxlan":         {"group": {"0.0.0.0", "::"}, "local-address": {"0.0.0.0", "::"}},
	// Kept and not reported with add-relay-info=no. Its removal shows in add-relay-info.
	"/ip/dhcp-relay": {"relay-info-remote-id": nil},
	// The same with add-mac-cookie=no.
	"/ip/hotspot/user/profile":  {"mac-cookie-timeout": nil},
	"/ip/hotspot/walled-garden": {"dst-port": {"0"}},
	"/ip/proxy/access":          {"dst-port": {"0"}},
	"/ip/proxy/cache":           {"dst-port": {"0"}},
	"/ip/proxy/direct":          {"dst-port": {"0"}},
	"/ipv6/nd":                  {KeyComment: nil},
	"/tool/graphing/interface":  {KeyComment: nil},
	"/tool/graphing/queue":      {KeyComment: nil},
	"/user/ssh-keys":            {KeyComment: nil}, // RouterOS cannot change a key
	"/tool/graphing/resource":   {KeyComment: nil},
}, generatedUnreportedValues)

// reportedWith are the fields RouterOS reports with some values of another
// attribute only. With the others it keeps the value and hides it, so the state
// keeps it, too. "" is no value of the attribute.
var reportedWith = map[string]map[string]struct {
	attribute string
	values    []string
}{
	"/routing/rule": {"realm": {"action", []string{"", "lookup", "lookup-only-in-table"}}},
}

// shownAtTimes are the read-only texts that RouterOS reports at times only. Without them in the reply the state has
// none, and not what a read before found.
var shownAtTimes = map[string][]string{
	"/ip/ipsec/policy": {"active_interface"},
}

// uncheckedMenus need hardware no test router has. Nothing is cleared there.
var uncheckedMenus = []string{
	"/interface/ethernet/switch", "/interface/lte", "/interface/w60g", "/interface/wireless",
	"/interface/wireless/connect-list",
}

// attributeFields returns the name RouterOS has for each settable attribute of
// the schema.
func attributeFields(s map[string]*schema.Schema) map[string]string {
	transformSet := map[string]string{}
	if ts, ok := s[MetaTransformSet]; ok {
		transformSet = loadTransformSet(ts.Default.(string), false)
	}
	for k, v := range AttributeDrift(RouterOSVersion, s[MetaResourcePath].Default.(string)) {
		transformSet[k] = v
	}
	fields := map[string]string{}
	for name, attr := range s {
		if reMetadataFields.MatchString(name) || (attr.Computed && !attr.Optional) {
			continue
		}
		field := name
		if new, ok := transformSet[name]; ok {
			field = new
		}
		fields[name] = SnakeToKebab(field)
	}
	return fields
}

// unsettableAttributes returns the attributes of the schema that have no value
// on the router when it does not report them, with their RouterOS names.
func unsettableAttributes(s map[string]*schema.Schema) map[string]string {
	path := s[MetaResourcePath].Default.(string)
	if slices.Contains(uncheckedMenus, path) || strings.HasPrefix(path, "/interface/ethernet/switch/") {
		return nil
	}
	setUnsetFields := map[string]struct{}{}
	if suf, ok := s[MetaSetUnsetFields]; ok {
		setUnsetFields = loadSkipFields(suf.Default.(string))
	}
	fields := attributeFields(s)
	for name, field := range fields {
		_, ok := setUnsetFields[name]
		if !ok && name != KeyComment && !slices.Contains(unsettableFields[path], field) {
			delete(fields, name)
			continue
		}
		if values, ok := unreportedValues[path][field]; ok && values == nil {
			delete(fields, name)
		}
		// A value of an attribute the release does not have stays in the state: a plan that puts it
		// back would fail, also the one of a destroy (minVersionDiff).
		min := minVersionAttributes[path][name]
		if min == "" {
			min = unsettableSince[path][field]
		}
		if min != "" {
			if atLeast, err := routerOSVersionAtLeast(min); err != nil || !atLeast {
				delete(fields, name)
			}
		}
	}
	return fields
}

// clearUnsetFields empties the attributes that have a value in the state and
// none on the router: somebody removed it there, and the plan has to show it.
// reported are the attributes in the reply, which has to be a whole item.
func clearUnsetFields(s map[string]*schema.Schema, d *schema.ResourceData, reported map[string]struct{}) diag.Diagnostics {
	path := s[MetaResourcePath].Default.(string)
	var diags diag.Diagnostics
	for _, name := range shownAtTimes[path] {
		if _, ok := reported[name]; !ok && d.Get(name) != "" {
			if err := d.Set(name, ""); err != nil {
				diags = append(diags, diag.FromErr(err)...)
			}
		}
	}
	for name, field := range unsettableAttributes(s) {
		if _, ok := reported[name]; ok {
			continue
		}
		with, ok := reportedWith[path][field]
		if ok && !slices.Contains(with.values, fmt.Sprint(d.Get(with.attribute))) {
			continue
		}
		value, ok := d.GetOk(name)
		if !ok || hasNoValue(value) && !hasNumbers(path, value) {
			// Empty already. An empty value of the configuration stays as it is.
			continue
		}
		if v, ok := value.(string); ok && slices.Contains(unreportedValues[path][field], v) {
			continue
		}
		if v, ok := value.(*schema.Set); ok && slices.Contains(unreportedValues[path][field], ListToString(v.List())) {
			continue
		}
		var unset interface{}
		switch s[name].Type {
		case schema.TypeBool:
			unset = false
		case schema.TypeMap:
			// nil would only drop what this read set, and the map of the state would be back.
			unset = map[string]interface{}{}
		case schema.TypeList, schema.TypeSet:
			unset = []interface{}{}
		}
		if err := d.Set(name, unset); err != nil {
			diags = append(diags, diag.FromErr(err)...)
		}
	}
	return diags
}

// hasNumbers tells whether a list or set has numbers, also a 0 alone, which hasNoValue takes for an empty value: the
// radio chain 0 is one. Only for the menus of zeroInList: the older lists of numbers do not show in the plan that
// somebody cleared a 0 on the router.
func hasNumbers(path string, v interface{}) bool {
	if set, ok := v.(*schema.Set); ok {
		v = set.List()
	}
	list, _ := v.([]interface{})
	return slices.Contains(zeroInList, path) && slices.ContainsFunc(list, func(e interface{}) bool { _, number := e.(int); return number })
}

var zeroInList = []string{"/interface/wifi/network", "/interface/wifi/network/radio"}

// hasNoValue tells whether a list, map or block holds empty values only.
// RouterOS does not report those, and the configuration may have them.
func hasNoValue(v interface{}) bool {
	switch v := v.(type) {
	case []interface{}:
		return !slices.ContainsFunc(v, func(e interface{}) bool { return !hasNoValue(e) })
	case *schema.Set:
		return hasNoValue(v.List())
	case map[string]interface{}:
		for _, e := range v {
			if !hasNoValue(e) {
				return false
			}
		}
		return true
	}
	return isZeroValue(v)
}
