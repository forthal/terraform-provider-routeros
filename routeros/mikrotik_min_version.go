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

// minVersionAttributes lists the settable attributes that a supported RouterOS
// release does not have yet: the path of the resource, the attribute and the
// first release with it. For each of them
//   - a configuration that sets it fails at plan on an older release
//     (minVersionDiff);
//   - it is sent only when it is configured (TerraformResourceDataToMikrotik).
//     The value read from the router stays in the state, also after a
//     downgrade, and the older release would refuse it.
//
// An entry is no longer needed once long-term has the attribute (ADR-0003,
// decision 3).
var minVersionAttributes = map[string]map[string]string{
	"/interface/bonding":      {"lacp_strict": "7.26"},
	"/interface/bridge":       {"dhcp_snooping_option82_policy": "7.26"},
	"/interface/dot1x/client": {"check_certificate": "7.26"},
	"/ipv6/pool":              {"address_lists": "7.26"},
	"/tool/netwatch": {
		"http_host":        "7.26",
		"http_path":        "7.26",
		"sni":              "7.26",
		"thr_fail_count":   "7.26",
		"thr_resolve_time": "7.26",
	},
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

// minVersionDiff rejects configured attributes that the connected RouterOS does
// not have yet. Dropping one silently would leave the user believing that it
// works. terraform destroy plans too, so the error says how to get past it.
func minVersionDiff(attrs map[string]string) schema.CustomizeDiffFunc {
	return func(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
		config := d.GetRawConfig()
		if !config.IsKnown() || config.IsNull() {
			return nil
		}
		var errs []error
		for _, name := range slices.Sorted(maps.Keys(attrs)) {
			if v := config.GetAttr(name); !v.IsKnown() || v.IsNull() {
				continue
			}
			if atLeast, err := routerOSVersionAtLeast(attrs[name]); err != nil || atLeast {
				continue // an unknown version: RouterOS decides
			}
			errs = append(errs, fmt.Errorf("%[1]s needs RouterOS %[2]s or later, and the provider works with RouterOS "+
				"%[3]s (detected, or set with routeros_version): remove %[1]s from the configuration",
				name, attrs[name], RouterOSVersion))
		}
		return errors.Join(errs...)
	}
}
