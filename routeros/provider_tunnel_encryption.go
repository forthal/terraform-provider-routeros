package routeros

import (
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// encryptedTunnels are the menus whose ipsec_secret encrypts the tunnel, and without it
// the tunnel goes on without encryption: a plan that takes the secret away because its line
// was removed warns (ADR-0003, decision 8). The value is what the warning calls it.
// TestTunnelsWithSecret has the menus where the secret alone does not decide that.
var encryptedTunnels = map[string]string{
	"/interface/6to4":   "6to4 tunnel",
	"/interface/eoip":   "EoIP tunnel",
	"/interface/eoipv6": "EoIPv6 tunnel",
	"/interface/gre":    "GRE tunnel",
	"/interface/gre6":   "GRE6 tunnel",
	"/interface/ipip":   "IPIP tunnel",
	"/interface/ipipv6": "IPIPv6 tunnel",
}

// encryptionOffWarning is for a plan that takes the ipsec_secret of a tunnel away because its line
// was removed. As in serviceOffWarning, the summary has the name and the router.
func (r leftOutResource) encryptionOffWarning(typeName, router string, prior, config, planned cty.Value, record bool) []*tfprotov5.Diagnostic {
	tunnel := encryptedTunnels[r.path()]
	if tunnel == "" || prior.IsNull() || !config.GetAttr(KeyIpsecSecret).IsNull() || !isText(prior, KeyIpsecSecret) || isText(planned, KeyIpsecSecret) {
		return nil
	}
	if isHidden(prior.GetAttr(KeyIpsecSecret).AsString()) || !record && slices.Contains(r.names, KeyIpsecSecret) {
		return nil // The asterisks of an older release stay, and the warning of the first apply names the secret.
	}
	which := "The " + tunnel
	if name := prior.GetAttr(KeyName); !name.IsNull() {
		which += " " + name.AsString()
	}
	if router != "" {
		which += " of " + router
	}
	return []*tfprotov5.Diagnostic{{
		Severity: tfprotov5.DiagnosticSeverityWarning,
		Summary:  fmt.Sprintf("%s loses its encryption: ipsec_secret was removed from this %s", which, typeName),
		Detail: "The line ipsec_secret is not in the configuration any more, so the apply takes the secret off the router, and the tunnel " +
			"goes on without encryption, unless an IPsec policy of your own covers it. To keep it encrypted, put the line back into the resource.",
	}}
}

// path is the menu of the resource.
func (r leftOutResource) path() string {
	path, _ := r.schema[MetaResourcePath].Default.(string)
	return path
}

// isText tells whether an attribute has a text that is not empty, or one that is not known yet.
func isText(v cty.Value, name string) bool {
	if v.IsNull() || v.GetAttr(name).IsNull() {
		return false
	}
	it := v.GetAttr(name)
	return !it.IsKnown() || it.AsString() != ""
}

// fastPathOrIpsec are the menus of encryptedTunnels with a fast path, which goes past IPsec: RouterOS
// refuses it next to a secret (failure: cannot enable fastpath together with ipsec yet).
var fastPathOrIpsec = []string{"/interface/eoip", "/interface/gre", "/interface/ipip"}

// fastPathError refuses in the plan what RouterOS would refuse in the apply. It has to be here, and not
// in a CustomizeDiff: that runs before a removed line is planned back to the true of a new item.
func (r leftOutResource) fastPathError(prior, config, planned cty.Value) []*tfprotov5.Diagnostic {
	if !slices.Contains(fastPathOrIpsec, r.path()) || !isText(planned, KeyIpsecSecret) || !planned.GetAttr(KeyIpsecSecret).IsKnown() {
		return nil
	}
	fast := planned.GetAttr(KeyAllowFastPath)
	missing := config.GetAttr(KeyAllowFastPath).IsNull()
	if on := missing && prior.IsNull() || fast.IsKnown() && !fast.IsNull() && fast.True(); !on { // A new tunnel has it on.
		return nil
	}
	detail := "RouterOS encrypts a tunnel only without the fast path. "
	if missing {
		detail += "Without a line, allow_fast_path is true. Put this line into the resource:\n  allow_fast_path = false\n\nOr remove ipsec_secret: the tunnel is then not encrypted."
	} else {
		detail += "Set allow_fast_path = false, or remove ipsec_secret: the tunnel is then not encrypted."
	}
	return []*tfprotov5.Diagnostic{{
		Severity:  tfprotov5.DiagnosticSeverityError,
		Summary:   "allow_fast_path cannot be true together with ipsec_secret",
		Detail:    detail,
		Attribute: tftypes.NewAttributePath().WithAttributeName(KeyAllowFastPath),
	}}
}

// describeTunnels adds to the documentation of the secrets what a removed line does.
func describeTunnels(resources map[string]*schema.Resource) {
	for _, r := range resources {
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		attr := r.Schema[KeyIpsecSecret]
		if encryptedTunnels[path] == "" || attr == nil {
			continue
		}
		if _, cleared := resetsOf(r.Schema)[KeyIpsecSecret]; !cleared && slices.Contains(hiddenWhenLeftOut(r.Schema), KeyIpsecSecret) {
			continue // A removal leaves it on the router (describeRemovals).
		}
		described := *attr // Resources share some of them.
		described.Description = strings.TrimSpace(described.Description + " Removing the line turns the encryption of the tunnel off, and the plan warns.")
		r.Schema[KeyIpsecSecret] = &described
	}
}
