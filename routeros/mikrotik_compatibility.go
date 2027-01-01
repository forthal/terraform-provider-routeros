package routeros

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// Conversions for RouterOS changes that are more than a rename (renames are in
// mikrotik_resource_drift.yaml). They keep configurations written for older
// releases working against the current API, on every version.

// sentWithEveryUpdate are the texts and numbers that an update sends from the
// state when the configuration does not have them, which it does not do with
// other fields (isEmpty). TestAccUpdateKeepsOtherFields looks for them, and
// TestAccUpdateWithoutCompanions for those whose default comes from another field.
var sentWithEveryUpdate = map[string][]string{
	// From 7.25 on, a write without the port drops it. One that the configuration does not have stays on the
	// router (ADR-0003, rule 8). A read empties the one of the state when the port is gone from the router,
	// so a removed port does not come back.
	"/interface/wireguard/peers": {"client-listen-port"},
	// While the interface has no circuit ID, RouterOS refuses every write without the address, of a comment
	// as well: "circuit ID cannot be an empty value when using L2TPv3 protocol for incoming connections".
	"/interface/l2tp-ether": {"connect-to"},
	// The remote end of a point-to-point link. 7.26rc4 replaces it with the address when a write of a new
	// address lacks it (TestAccIPAddressNetworkFollows); 7.25.3 keeps it.
	"/ip/address": {"network"},
}

// removedFields are fields of deprecated attributes that no supported RouterOS
// release has: the provider sends none of them.
var removedFields = map[string][]string{
	"/ip/ssh":                 {"allow-none-crypto"}, // 7.17
	"/routing/bgp/connection": removedBgpFields,
	"/routing/bgp/template":   removedBgpFields,
	"/system/logging/action":  {"bsd-syslog"}, // 7.18
}

// 7.19-7.20; router-id moved to /routing/bgp/instance.
var removedBgpFields = []string{"input.accept-unknown", "cluster-id", "router-id", "input.ignore-as-path-len"}

func compatWriteFields(item MikrotikItem, path string, d *schema.ResourceData) {
	if d != nil && d.Id() != "" {
		for _, field := range sentWithEveryUpdate[path] {
			if _, ok := item[field]; ok {
				continue
			}
			if v := d.Get(KebabToSnake(field)); !isZeroValue(v) {
				item[field] = fmt.Sprint(v)
			}
		}
	}

	for _, k := range removedFields[path] {
		delete(item, k)
	}

	switch path {
	case "/interface/wireguard/peers":
		writeWireguardPeerKeys(item, d)

	case "/routing/bgp/connection", "/routing/bgp/template":
		// RouterOS rejects an empty input.attr-error-handling and ignores an unset: default is the same.
		if v, ok := item["input.attr-error-handling"]; ok && v == "" {
			item["input.attr-error-handling"] = "default"
		}
		// 7.22: add-path-out became output.add-path.
		legacy, present := item["add-path-out"]
		delete(item, "add-path-out")
		if present && attributeConfigured(d, "add_path_out") {
			item["output.add-path"] = ""
			if legacy == "all" {
				item["output.add-path"] = "ip,ipv6"
			}
		}

	case "/interface/bridge/port":
		// 7.24: priority only in hex.
		if p, ok := item["priority"]; ok && p != "" && !strings.HasPrefix(strings.ToLower(p), "0x") {
			if v, err := strconv.ParseInt(p, 10, 64); err == nil {
				item["priority"] = fmt.Sprintf("0x%X", v)
			}
		}

	case "/ip/ssh":
		// 7.21: always-allow-password-login became password-authentication,
		// which also takes no (never). The old attribute maps to yes or
		// yes-if-no-key unless password_authentication is configured.
		if v, ok := item["always-allow-password-login"]; ok {
			delete(item, "always-allow-password-login")
			if !attributeConfigured(d, "password_authentication") {
				item["password-authentication"] = "yes-if-no-key"
				if BoolFromMikrotikJSON(v) {
					item["password-authentication"] = "yes"
				}
			}
		}

	case "/interface/ovpn-server/server":
		// 7.17: a list of servers with disabled instead of enabled.
		if enabled, ok := item["enabled"]; ok {
			delete(item, "enabled")
			item["disabled"] = BoolToMikrotikJSON(!BoolFromMikrotikJSON(enabled))
		}

	case "/user-manager/user/group":
		// With ignore_changes the planned value is the one of the state, which can have a note of a read.
		// Without the field the router keeps what it has, unless inner-auths is in the write: then RouterOS makes
		// the new fields again from both old forms, and a method without an old form goes (7.26rc4).
		if strings.Contains(item["outer-auths"], userGroupOnlyIn) {
			delete(item, "outer-auths")
		}
		// The plan refuses the old and the new fields together, as RouterOS drops the old ones without an error.
		_, allowed := item["allowed-auth-methods"]
		_, offered := item["offered-eap-methods"]
		if allowed || offered {
			delete(item, "inner-auths")
			delete(item, "outer-auths")
		}
	}
}

// compatUnsetFields replaces unsets ("!field") that RouterOS ignores with the default value of the field. The
// unsets of a removed block are added after compatWriteFields, so it runs on the complete item.
func compatUnsetFields(item MikrotikItem, path string) {
	switch path {
	case "/routing/bgp/connection", "/routing/bgp/template":
		if _, ok := item["!input.attr-error-handling"]; ok {
			delete(item, "!input.attr-error-handling")
			item["input.attr-error-handling"] = "default"
		}
	}
}

// interfaceWords are the fields that take a word next to the names of interfaces, and that RouterOS can show as empty, by
// menu. Once a MACsec interface was there, also one that is gone, these words can lose their names, at times until the
// router starts again (7.24.8, 7.25.3 and 7.26rc4; on 7.26rc4 it was seen only for the primary of a bond, the three access
// lists, /interface/wifi/security and /interface/wifi/network). It still takes and follows them. Every other word for
// interfaces that was measured keeps its name: all, none, dynamic and static in the three access lists (7.24.8, 7.25.3 and
// 7.26rc4), and all-ethernet, none for a bridge and the interface lists of a firewall (7.24.8 and 7.25.3). A router that
// shows the names refuses an empty value for these fields, or ignores it. Not tested, as the test routers have no radio:
// the field of /interface/wifi, which is taken from the menus of its profiles, and none for the master-interface of
// /interface/wifi and /interface/wireless, which is not here.
var interfaceWords = map[string]map[string]string{
	"/caps-man/access-list":           {"interface": "any"},
	"/interface/bonding":              {"primary": "none"},
	"/interface/wifi":                 {"security.owe-transition-interface": "auto"},
	"/interface/wifi/access-list":     {"interface": "any"},
	"/interface/wifi/configuration":   {"security.owe-transition-interface": "auto"},
	"/interface/wifi/network":         {"security.owe-transition-interface": "auto"},
	"/interface/wifi/security":        {"owe-transition-interface": "auto"},
	"/interface/wireless/access-list": {"interface": "any"},
	"/ip/smb":                         {"interfaces": "all"},
	"/ipv6/nd":                        {"interface": "all"},
	"/routing/igmp-proxy/interface":   {"interface": "all"},
	"/tool/graphing/interface":        {"interface": "all"},
}

func compatReadFields(item MikrotikItem, path string, d *schema.ResourceData) MikrotikItem {
	for field, word := range interfaceWords[path] {
		if v, ok := item[field]; ok && v == "" {
			item = maps.Clone(item)
			item[field] = word
		}
	}
	switch path {
	case "/routing/bgp/connection", "/routing/bgp/template":
		// add_path_out follows output.add-path, also when only output.add_path
		// is configured, and on a refresh, which has no config.
		if v, ok := item["output.add-path"]; ok {
			item = maps.Clone(item)
			item["add-path-out"] = "none"
			if strings.Contains(v, "ip") {
				item["add-path-out"] = "all"
			}
		} else if _, ok := item["add-path-out"]; !ok && item[".id"] != "" {
			// An item the router reports (with .id; the API's set returns nothing) without output.add-path
			// (an output block removed, or add_path_out = "none") has no add-path either; without this
			// add_path_out keeps its last value.
			item = maps.Clone(item)
			item["add-path-out"] = "none"
		}

	// RouterOS reads these back as if they were not set. The attributes are required, so an
	// imported item has to show the value the configuration writes.
	case "/ip/dhcp-server/matcher":
		if _, ok := item["server"]; !ok && item[".id"] != "" {
			item = maps.Clone(item)
			item["server"] = "all"
		}

	case "/interface/gre6", "/interface/ipipv6":
		// "::" reads as "", and "::@vrf1" as "@vrf1".
		if v, ok := item["remote-address"]; ok && (v == "" || strings.HasPrefix(v, "@")) {
			item = maps.Clone(item)
			item["remote-address"] = "::" + v
		}

	case "/ip/ssh":
		if v, ok := item["password-authentication"]; ok {
			item = maps.Clone(item)
			item["always-allow-password-login"] = BoolToMikrotikJSON(v == "yes")
		}

	case "/interface/ovpn-server/server":
		if disabled, ok := item["disabled"]; ok {
			item = maps.Clone(item)
			delete(item, "disabled")
			item["enabled"] = BoolToMikrotikJSON(!BoolFromMikrotikJSON(disabled))
		}

	case "/user-manager/user/group":
		// 7.26 takes inner-auths and outer-auths, but reports what it made of them. An import reads the new ones
		// alone, so that a configuration that Terraform generates does not have both, which the plan refuses.
		_, old := item["inner-auths"]
		if allowed, ok := item["allowed-auth-methods"]; ok && !old && !importing(d) {
			item = maps.Clone(item)
			item["inner-auths"], item["outer-auths"] = userGroupOldAuths(allowed, item["offered-eap-methods"])
		}
	}
	return item
}

// userGroupOnlyIn begins the note of userGroupOldAuths. It never goes to the router.
const userGroupOnlyIn = " (only in "

// userGroupOldAuths returns the inner-auths and outer-auths that RouterOS 7.26 makes allowed-auth-methods and
// offered-eap-methods from (measured on 7.26rc4):
//
//	inner ttls-pap, peap-mschap2, ...   allowed eap-ttls-pap, eap-peap-mschap2, ...
//	outer pap, chap, mschap1, mschap2   allowed, the same word
//	outer eap-ttls, eap-peap            offered ttls, peap
//	outer eap-tls, eap-mschap2          allowed, the same word, and offered tls, mschap2
//
// A method that no old value gives, such as eap-tls that is allowed and not offered, is in outer with a note.
// A configuration cannot have such a value, so the plan shows it as a change.
func userGroupOldAuths(allowed, offered string) (inner, outer string) {
	words := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
	}
	const onlyAllowed, onlyOffered = userGroupOnlyIn + "allowed_auth_methods)", userGroupOnlyIn + "offered_eap_methods)"
	var in, out []string
	offers := words(offered)
	for _, method := range words(allowed) {
		switch method {
		case "eap-ttls-pap", "eap-ttls-chap", "eap-ttls-mschap1", "eap-ttls-mschap2", "eap-peap-mschap2":
			in = append(in, strings.TrimPrefix(method, "eap-"))
		case "pap", "chap", "mschap1", "mschap2":
			out = append(out, method)
		case "eap-tls", "eap-mschap2":
			i := slices.Index(offers, strings.TrimPrefix(method, "eap-"))
			if i < 0 {
				out = append(out, method+onlyAllowed)
				continue
			}
			out, offers = append(out, method), slices.Delete(offers, i, i+1)
		default:
			out = append(out, method+onlyAllowed)
		}
	}
	for _, method := range offers {
		if method != "ttls" && method != "peap" {
			method += onlyOffered
		} else {
			method = "eap-" + method
		}
		out = append(out, method)
	}
	return strings.Join(in, ","), strings.Join(out, ",")
}

// userGroupOldAuthsLeftOut suppresses the diff of inner_auths and outer_auths that are not in the configuration when a
// new attribute is: then they are only another view of it. Otherwise their removal clears them, as on releases
// before 7.26, so that no method stays allowed without a word in the plan.
func userGroupOldAuthsLeftOut(k, old, new string, d *schema.ResourceData) bool {
	return (attributeConfigured(d, "allowed_auth_methods") || attributeConfigured(d, "offered_eap_methods")) &&
		AlwaysPresentNotUserProvided(k, old, new, d)
}

// attributeConfigured reports whether the user set the (top-level) attribute.
func attributeConfigured(d *schema.ResourceData, name string) bool {
	if d == nil {
		return false
	}
	config := d.GetRawConfig()
	return config.IsKnown() && !config.IsNull() && config.Type().HasAttribute(name) &&
		!config.GetAttr(name).IsNull()
}

// importing reports whether this is the first read after an import of a resource with a required name: the state has
// the ID only.
func importing(d *schema.ResourceData) bool {
	if d == nil {
		return false
	}
	state := d.GetRawState()
	return state.IsKnown() && !state.IsNull() && state.Type().HasAttribute(KeyName) && state.GetAttr(KeyName).IsNull()
}

// outputAddPathNotUserProvided suppresses the diff of output.add_path while
// the deprecated add_path_out sets it, or while there is no output block in
// the configuration. In an output block without add_path the diff stays, so
// removing add_path from the block clears output.add-path on the router.
func outputAddPathNotUserProvided(k, old, new string, d *schema.ResourceData) bool {
	if attributeConfigured(d, "add_path_out") {
		return true
	}
	config := d.GetRawConfig()
	if !config.IsKnown() || config.IsNull() || !config.Type().HasAttribute("output") {
		return true
	}
	output := config.GetAttr("output")
	return !output.IsKnown() || output.IsNull() || output.LengthInt() == 0
}

// outputOnlyFromAddPathOut suppresses the removal of the output block that the read builds from
// output.add-path while the deprecated add_path_out sets it and the configuration has no output block.
// Without it every plan removes the block and every apply sends output.add-path again. A block that holds
// any other field (set outside Terraform) is not suppressed.
func outputOnlyFromAddPathOut(k, old, new string, d *schema.ResourceData) bool {
	if !attributeConfigured(d, "add_path_out") {
		return false
	}
	config := d.GetRawConfig()
	if config.Type().HasAttribute("output") {
		if output := config.GetAttr("output"); !output.IsKnown() || (!output.IsNull() && output.LengthInt() > 0) {
			return false
		}
	}
	prior, _ := d.GetChange("output")
	list, _ := prior.([]interface{})
	if len(list) != 1 {
		return false
	}
	block, _ := list[0].(map[string]interface{})
	for field, value := range block {
		if field != "add_path" && !isZeroValue(value) {
			return false
		}
	}
	return true
}

func isZeroValue(v interface{}) bool {
	switch v := v.(type) {
	case nil:
		return true
	case string:
		return v == ""
	case bool:
		return !v
	case int:
		return v == 0
	case float64:
		return v == 0
	case []interface{}:
		return len(v) == 0
	case *schema.Set:
		return v.Len() == 0
	}
	return false
}

// attrErrorHandlingEqual treats an unset input.attr_error_handling as default, which RouterOS reports once the
// field was set.
func attrErrorHandlingEqual(k, old, new string, d *schema.ResourceData) bool {
	norm := func(s string) string {
		if s == "" {
			return "default"
		}
		return s
	}
	return norm(old) == norm(new)
}

// inputOnlyAttrErrorHandlingDefault suppresses the removal of the input block of a BGP connection or template
// when the configuration has no input block and the block the read builds holds only
// attr_error_handling = "default": RouterOS cannot unset the field, so it stays after the block is cleared.
func inputOnlyAttrErrorHandlingDefault(k, old, new string, d *schema.ResourceData) bool {
	config := d.GetRawConfig()
	if config.IsKnown() && !config.IsNull() && config.Type().HasAttribute("input") {
		if input := config.GetAttr("input"); !input.IsKnown() || (!input.IsNull() && input.LengthInt() > 0) {
			return false
		}
	}
	prior, _ := d.GetChange("input")
	list, _ := prior.([]interface{})
	if len(list) != 1 {
		return false
	}
	block, _ := list[0].(map[string]interface{})
	for field, value := range block {
		if field == "attr_error_handling" && (value == "default" || value == "") {
			continue
		}
		if !isZeroValue(value) {
			return false
		}
	}
	return true
}
