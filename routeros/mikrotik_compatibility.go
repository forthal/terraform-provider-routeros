package routeros

import (
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// Conversions for RouterOS changes that are more than a rename (renames are in
// mikrotik_resource_drift.yaml). They keep configurations written for older
// releases working against the current API, on every version.

func compatWriteFields(item MikrotikItem, path string, d *schema.ResourceData) {
	switch path {
	case "/routing/bgp/connection", "/routing/bgp/template":
		// Removed in 7.19-7.20; router-id moved to /routing/bgp/instance.
		for _, k := range []string{"input.accept-unknown", "cluster-id", "router-id", "input.ignore-as-path-len"} {
			delete(item, k)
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

	case "/system/logging/action":
		delete(item, "bsd-syslog") // removed in 7.18

	case "/ip/ssh":
		delete(item, "allow-none-crypto") // removed in 7.17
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
	}
}

func compatReadFields(item MikrotikItem, path string, d *schema.ResourceData) MikrotikItem {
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
	}
	return item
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
