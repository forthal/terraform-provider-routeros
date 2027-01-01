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

// encryption is what one attribute of a menu encrypts. Without it, everything goes on as before, but can be read: a plan that
// takes it away because its line was removed warns (ADR-0003, decision 8).
type encryption struct {
	by     string // The attribute.
	what   string // What the warning calls the item,
	name   string // and the attribute that tells it from others.
	loses  string
	detail string // What the apply does, and how it goes on.
	page   string // What the page says that a removed line does.
}

func encryptedTunnel(what string) encryption {
	return encryption{by: KeyIpsecSecret, what: what, name: KeyName, loses: "its encryption",
		detail: "the apply takes the secret off the router, and the tunnel goes on without encryption, unless an IPsec policy of your own covers it",
		page:   "turns the encryption of the tunnel off"}
}

// encryptions are the menus with such an attribute. TestEncryptions has those with an ipsec_secret or a use_ipsec that are not
// here, and why.
var encryptions = map[string]encryption{
	"/interface/6to4":   encryptedTunnel("6to4 tunnel"),
	"/interface/eoip":   encryptedTunnel("EoIP tunnel"),
	"/interface/eoipv6": encryptedTunnel("EoIPv6 tunnel"),
	"/interface/gre":    encryptedTunnel("GRE tunnel"),
	"/interface/gre6":   encryptedTunnel("GRE6 tunnel"),
	"/interface/ipip":   encryptedTunnel("IPIP tunnel"),
	"/interface/ipipv6": encryptedTunnel("IPIPv6 tunnel"),
	"/interface/l2tp-client": {by: "use_ipsec", what: "L2TP client", name: KeyName, loses: "IPsec",
		detail: "the apply turns IPsec off. If the server takes that, the tunnel goes on with only the encryption of its PPP profile, or with none",
		page:   "turns IPsec off"},
	"/file/sync": {by: "password", what: "file sync with", name: "remote_address", loses: "its encryption",
		detail: "the apply takes the password off the router. RouterOS encrypts a sync only with a password, so what it still sends can be read on the way",
		page:   "turns the encryption off"},
}

// encryptionOffWarning is for a plan that takes the encryption away because its line was removed. As in serviceOffWarning,
// the summary has the name and the router.
func (r leftOutResource) encryptionOffWarning(typeName, router string, prior, config, planned cty.Value, record bool) []*tfprotov5.Diagnostic {
	e, ok := encryptions[r.path()]
	if !ok || prior.IsNull() || !config.GetAttr(e.by).IsNull() || !hasValue(prior, e.by) || hasValue(planned, e.by) {
		return nil
	}
	before := prior.GetAttr(e.by)
	if before.Type() == cty.String && isHidden(before.AsString()) || !record && slices.Contains(r.names, e.by) {
		return nil // The asterisks of an older release stay, and the warning of the first apply names the attribute.
	}
	which := "The " + e.what
	if name := prior.GetAttr(e.name); !name.IsNull() {
		which += " " + name.AsString()
	}
	if router != "" {
		which += " of " + router
	}
	return []*tfprotov5.Diagnostic{{
		Severity: tfprotov5.DiagnosticSeverityWarning,
		Summary:  fmt.Sprintf("%s loses %s: %s was removed from this %s", which, e.loses, e.by, typeName),
		Detail: fmt.Sprintf("The line %s is not in the configuration any more, so %s. To keep it encrypted, put the line back into the resource.",
			e.by, e.detail),
	}}
}

// path is the menu of the resource.
func (r leftOutResource) path() string {
	path, _ := r.schema[MetaResourcePath].Default.(string)
	return path
}

// hasValue tells whether an attribute is true or has a text that is not empty, or a value that is not known yet.
func hasValue(v cty.Value, name string) bool {
	if v.IsNull() || v.GetAttr(name).IsNull() {
		return false
	}
	it := v.GetAttr(name)
	if it.IsKnown() && it.Type() == cty.Bool {
		return it.True()
	}
	return !it.IsKnown() || it.AsString() != ""
}

// fastPathOrIpsec are the menus of encryptions with a fast path, which goes past IPsec: RouterOS
// refuses it next to a secret (failure: cannot enable fastpath together with ipsec yet).
var fastPathOrIpsec = []string{"/interface/eoip", "/interface/gre", "/interface/ipip"}

// fastPathError refuses in the plan what RouterOS would refuse in the apply. It has to be here, and not
// in a CustomizeDiff: that runs before a removed line is planned back to the true of a new item.
func (r leftOutResource) fastPathError(prior, config, planned cty.Value) []*tfprotov5.Diagnostic {
	if !slices.Contains(fastPathOrIpsec, r.path()) || !hasValue(planned, KeyIpsecSecret) || !planned.GetAttr(KeyIpsecSecret).IsKnown() {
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

// describeEncryptions adds to the documentation of those attributes what a removed line does.
func describeEncryptions(resources map[string]*schema.Resource) {
	for _, r := range resources {
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		e, ok := encryptions[path]
		if attr := r.Schema[e.by]; ok && attr != nil && takenAway(r.Schema, e.by) {
			described := *attr // Resources share some of them.
			described.Description = strings.TrimSpace(described.Description + " Removing the line " + e.page + ", and the plan warns.")
			r.Schema[e.by] = &described
		}
	}
}

// takenAway tells whether the removal of a line takes the value off the router, and does not leave it there (describeRemovals).
func takenAway(s map[string]*schema.Schema, name string) bool {
	_, reset := resetsOf(s)[name]
	return reset || !slices.Contains(hiddenWhenLeftOut(s), name)
}
