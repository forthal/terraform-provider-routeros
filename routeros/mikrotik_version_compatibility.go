package routeros

import (
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// Version-dependent conversions at the API boundary.
//
// A plain rename of a parameter belongs in mikrotik_resource_drift.yaml. The
// changes below are more than a rename: a parameter was removed, moved or
// changed its value format. versionedWriteFields adjusts an item before it
// is sent to the router, versionedReadFields adjusts an item read from the
// router before it reaches the Terraform state. Both do nothing when the
// RouterOS version is unknown.
//
// The versions are the first RouterOS release (minor) that needs the change,
// checked with /console/inspect on the newest patch of every minor release
// from 7.16 to 7.25 (7.16.2, 7.17.2, ..., 7.24.8, 7.25.3).

const (
	// /routing/bgp/{connection,template}: input.accept-unknown gone.
	rosBgpAcceptUnknownRemoved = "7.19"
	// /routing/bgp/{connection,template}: router-id moved to the new
	// /routing/bgp/instance (which connections must name); cluster-id and
	// input.ignore-as-path-len gone.
	rosBgpInstance = "7.20"
	// /routing/bgp/{connection,template}: add-path-out replaced by
	// output.add-path (a list of address families).
	rosBgpOutputAddPath = "7.22"
	// /interface/bridge/port: priority only in hex (0x10..0xF0).
	rosBridgePortPriorityHex = "7.24"
	// /system/logging/action: bsd-syslog gone.
	rosLoggingBsdSyslogRemoved = "7.18"
	// /ip/ssh: allow-none-crypto gone.
	rosSshAllowNoneCryptoRemoved = "7.17"
	// /ip/ssh: always-allow-password-login (bool) replaced by
	// password-authentication (no | yes | yes-if-no-key).
	rosSshPasswordAuthentication = "7.21"
	// /interface/ovpn-server/server: several servers (add/remove, name,
	// disabled) instead of one server with enabled.
	rosOvpnServerMultiInstance = "7.17"
)

// rosVersionAtLeast reports whether the RouterOS version in use is known and
// at least min.
func rosVersionAtLeast(min string) bool {
	if RouterOSVersion == "" {
		return false
	}
	current, err := parseRouterOSVersion(RouterOSVersion)
	if err != nil {
		return false
	}
	want, err := parseRouterOSVersion(min)
	if err != nil {
		panic(fmt.Sprintf("bad RouterOS version constant %q: %v", min, err))
	}
	return current >= want
}

// attributeConfigured reports whether the user set the attribute (top level)
// in the configuration.
func attributeConfigured(d *schema.ResourceData, name string) bool {
	if d == nil {
		return false
	}
	config := d.GetRawConfig()
	return config.IsKnown() && !config.IsNull() && config.Type().HasAttribute(name) &&
		!config.GetAttr(name).IsNull()
}

func versionedWriteFields(item MikrotikItem, path string, d *schema.ResourceData) {
	switch path {
	case "/routing/bgp/connection", "/routing/bgp/template":
		if rosVersionAtLeast(rosBgpAcceptUnknownRemoved) {
			delete(item, "input.accept-unknown")
		}
		if rosVersionAtLeast(rosBgpInstance) {
			delete(item, "cluster-id")
			delete(item, "router-id")
			delete(item, "input.ignore-as-path-len")
		}
		if rosVersionAtLeast(rosBgpOutputAddPath) {
			legacy, present := item["add-path-out"]
			delete(item, "add-path-out")
			if present && attributeConfigured(d, "add_path_out") {
				if legacy == "all" {
					item["output.add-path"] = "ip,ipv6"
				} else {
					item["output.add-path"] = ""
				}
			}
		}

	case "/interface/bridge/port":
		if !rosVersionAtLeast(rosBridgePortPriorityHex) {
			return
		}
		if p, ok := item["priority"]; ok && p != "" && !strings.HasPrefix(strings.ToLower(p), "0x") {
			if v, err := strconv.ParseInt(p, 10, 64); err == nil {
				item["priority"] = fmt.Sprintf("0x%X", v)
			}
		}

	case "/system/logging/action":
		if rosVersionAtLeast(rosLoggingBsdSyslogRemoved) {
			delete(item, "bsd-syslog")
		}

	case "/ip/ssh":
		if rosVersionAtLeast(rosSshAllowNoneCryptoRemoved) {
			delete(item, "allow-none-crypto")
		}
		if rosVersionAtLeast(rosSshPasswordAuthentication) {
			if v, ok := item["always-allow-password-login"]; ok {
				delete(item, "always-allow-password-login")
				item["password-authentication"] = "yes-if-no-key"
				if BoolFromMikrotikJSON(v) {
					item["password-authentication"] = "yes"
				}
			}
		}

	case "/interface/ovpn-server/server":
		if !rosVersionAtLeast(rosOvpnServerMultiInstance) {
			delete(item, "name")
			return
		}
		if enabled, ok := item["enabled"]; ok {
			delete(item, "enabled")
			item["disabled"] = BoolToMikrotikJSON(!BoolFromMikrotikJSON(enabled))
		}
	}
}

func versionedReadFields(item MikrotikItem, path string, d *schema.ResourceData) MikrotikItem {
	switch path {
	case "/routing/bgp/connection", "/routing/bgp/template":
		if rosVersionAtLeast(rosBgpOutputAddPath) && attributeConfigured(d, "add_path_out") {
			item = maps.Clone(item)
			item["add-path-out"] = "none"
			if strings.Contains(item["output.add-path"], "ip") {
				item["add-path-out"] = "all"
			}
			delete(item, "output.add-path")
		}

	case "/ip/ssh":
		if rosVersionAtLeast(rosSshPasswordAuthentication) {
			if v, ok := item["password-authentication"]; ok {
				item = maps.Clone(item)
				delete(item, "password-authentication")
				item["always-allow-password-login"] = BoolToMikrotikJSON(v == "yes")
			}
		}

	case "/interface/ovpn-server/server":
		if rosVersionAtLeast(rosOvpnServerMultiInstance) {
			if disabled, ok := item["disabled"]; ok {
				item = maps.Clone(item)
				delete(item, "disabled")
				item["enabled"] = BoolToMikrotikJSON(!BoolFromMikrotikJSON(disabled))
			}
		}
	}
	return item
}
