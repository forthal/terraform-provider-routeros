package routeros

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/customdiff"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// minVersionAttributes lists the settable attributes that long-term does not
// have yet: the path of the resource, the attribute and the first release with
// it. For each of them
//   - a configuration that gives it a new value fails at plan on an older
//     release (minVersionDiff);
//   - it is sent only when it is configured, or when it was removed from the
//     configuration on a release that has it (skipNewerAttribute).
//
// The test TestMinVersionTable of tools/schema_changes compares the table with
// the syntax dumps of the current releases: it names an attribute that is
// missing here, and one that long-term has by now (ADR-0003, decision 3).
var minVersionAttributes = withGenerated(map[string]map[string]string{
	"/container": {
		"labels": "7.26",
	},
	"/interface/bonding": {
		"lacp_strict": "7.26",
	},
	"/interface/bridge": {
		"arp_inspection":                "7.25",
		"dhcp_snooping_option82_policy": "7.26",
		"ip_source_guard":               "7.25",
		"mlag_init_delay":               "7.25",
		"mlag_lacp_fallback":            "7.25",
	},
	"/interface/bridge/port": {
		"trusted_arp":  "7.25",
		"trusted_ipsg": "7.26",
	},
	"/interface/dot1x/client": {
		"check_certificate": "7.26",
	},
	"/interface/eoip": {
		"arp_accept": "7.25",
	},
	"/interface/ethernet": {
		"arp_accept": "7.25",
	},
	"/interface/macvlan": {
		"arp_accept": "7.25",
	},
	"/interface/vlan": {
		"arp_accept":         "7.25",
		"forced_mac_address": "7.25",
	},
	"/interface/vxlan": {
		"arp_accept": "7.25",
	},
	"/interface/wireguard/peers": {
		"client_mtu": "7.25",
	},
	"/ip/dhcp-server": {
		"ipv6_only_preferred": "7.25",
	},
	"/ip/neighbor/discovery-settings": {
		"cdp_version": "7.26",
	},
	"/ip/ssh": {
		"known_hosts_trusted_subnets": "7.25",
		"known_hosts_validation":      "7.25",
	},
	"/ip/tftp/settings": {
		"vrf": "7.25",
	},
	"/ip/traffic-flow/ipfix": {
		"nat_dst_address6": "7.26",
		"nat_src_address6": "7.26",
	},
	"/ipv6/dhcp-server": {
		"add_dns_entries":        "7.25",
		"add_dns_entries_suffix": "7.25",
		"dns_none":               "7.26",
	},
	"/ipv6/pool": {
		"address_lists": "7.26",
	},
	"/routing/bgp/instance": {
		"always_compare_med": "7.25",
	},
	"/routing/igmp-proxy/interface": {
		"last_member_query_interval": "7.25",
		"query_interval":             "7.25",
		"query_response_interval":    "7.25",
		"robustness":                 "7.25",
	},
	"/snmp/community": {
		"denied_oids": "7.25",
	},
	"/tool/e-mail": {
		"tls_version": "7.26",
	},
	"/tool/netwatch": {
		"http_host":        "7.26",
		"http_path":        "7.26",
		"sni":              "7.26",
		"thr_fail_count":   "7.26",
		"thr_resolve_time": "7.26",
	},
	"/user-manager/user/group": {
		"allowed_auth_methods": "7.26",
		"offered_eap_methods":  "7.26",
	},
}, generatedMinVersions)

// MinVersionAttributes returns a copy of minVersionAttributes for the tools.
func MinVersionAttributes() map[string]map[string]string {
	res := make(map[string]map[string]string, len(minVersionAttributes))
	for path, attrs := range minVersionAttributes {
		res[path] = maps.Clone(attrs)
	}
	return res
}

// skipNewerAttribute reports whether an attribute that needs RouterOS min is
// left out of what is sent. The value read from the router stays in the state,
// also after a downgrade, and the older release would refuse it. Removing an
// attribute from the configuration can clear it on the router, so that change
// is sent where the release has the attribute. It is sent for any
// routeros_version too: that can be older than the router, and a removal that
// is dropped would come back in every plan.
func skipNewerAttribute(d *schema.ResourceData, name, min string) bool {
	if attributeConfigured(d, name) {
		return false
	}
	if !d.HasChange(name) {
		return true
	}
	atLeast, err := routerOSVersionAtLeast(min)
	return err == nil && !atLeast && !routerOSVersionSet // an unknown version: RouterOS decides
}

// addMinVersionDiffs adds minVersionDiff to the resources that have attributes
// in minVersionAttributes, after a CustomizeDiff of their own.
func addMinVersionDiffs(resources map[string]*schema.Resource) {
	for _, r := range resources {
		path, ok := r.Schema[MetaResourcePath]
		if !ok {
			continue
		}
		attrs := map[string]string{}
		for name, version := range minVersionAttributes[path.Default.(string)] {
			// Another resource of the same path may not have the attribute.
			if _, ok := r.Schema[name]; ok {
				attrs[name] = version
			}
		}
		if len(attrs) == 0 {
			continue
		}
		check := minVersionDiff(attrs)
		if r.CustomizeDiff != nil {
			check = customdiff.All(r.CustomizeDiff, check)
		}
		r.CustomizeDiff = check
	}
}

// minVersionDiff rejects a new value for an attribute that RouterOS does not
// have yet. Dropping it silently would leave the user believing that it works.
//
// New is what the plan changes: also every value of a resource that is replaced
// (tainted, -replace, a new name where that is ForceNew), and one that was
// changed on the router. A value the plan keeps passes: it came from the
// router, so either routeros_version is older than the router, or the router
// was downgraded, and then the next update fails at the router. This is also
// what lets such a resource be destroyed: terraform destroy makes a normal plan
// first, which the provider cannot tell from any other. With ignore_changes,
// Terraform puts the value of the state into the configuration, so the plan
// keeps it.
func minVersionDiff(attrs map[string]string) schema.CustomizeDiffFunc {
	return func(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
		config, state := d.GetRawConfig(), d.GetRawState()
		if !config.IsKnown() || config.IsNull() {
			return nil
		}
		var errs []error
		for _, name := range slices.Sorted(maps.Keys(attrs)) {
			if v := config.GetAttr(name); !v.IsKnown() || v.IsNull() {
				continue
			}
			// The keys of the diff, and not HasChange, which ignores
			// DiffSuppressFunc (125s is 2m5s). Neither is asked about a state
			// without a value: false or "" is new there.
			if !state.IsNull() && !state.GetAttr(name).IsNull() && len(d.GetChangedKeysPrefix(name)) == 0 {
				continue
			}
			if atLeast, err := routerOSVersionAtLeast(attrs[name]); err != nil || atLeast {
				continue // an unknown version: RouterOS decides
			}
			errs = append(errs, minVersionError(name, attrs[name]))
		}
		return errors.Join(errs...)
	}
}

// destroyRefused ends the error of a plan that refuses the configuration: a
// destroy plans with it, too, unless it leaves out the refresh.
const destroyRefused = "To destroy the resource without a change of the configuration, use terraform destroy -refresh=false"

// minVersionError says what to change: first routeros_version, when that is
// where the version comes from.
func minVersionError(name, min string) error {
	if routerOSVersionSet {
		return fmt.Errorf("%[1]s needs RouterOS %[2]s or later, and routeros_version (or ROS_VERSION) is %[3]s: "+
			"correct or remove routeros_version if the router has a newer release, otherwise remove %[1]s from the "+
			"configuration. %[4]s", name, min, RouterOSVersion, destroyRefused)
	}
	return fmt.Errorf("%[1]s needs RouterOS %[2]s or later, and the router has %[3]s: remove %[1]s from the "+
		"configuration. %[4]s", name, min, RouterOSVersion, destroyRefused)
}
