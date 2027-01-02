package routeros

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/customdiff"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// hiddenSecret is what RouterOS reports in place of a secret to a user without
// the policy "sensitive", over the API and REST alike. Some secrets it reports
// so also when they are not set. A secret it leaves out is not set
// (TestAccHiddenSecretFields).
const hiddenSecret = "*****"

// keepHiddenSecrets has every resource with a sensitive attribute keep the
// secrets RouterOS hides (keepHidden) and refuse the asterisks for a secret
// (hiddenSecretError). It works on the resource, not on the reply of RouterOS,
// so an attribute that becomes sensitive needs nothing else.
func keepHiddenSecrets(resources map[string]*schema.Resource) {
	for _, r := range resources {
		if !hasSecret(r.Schema) {
			continue
		}
		if r.CreateContext != nil {
			r.CreateContext = keepHidden(r.Schema, refuseHidden(r.Schema, r.CreateContext))
		}
		if r.ReadContext != nil {
			r.ReadContext = keepHidden(r.Schema, r.ReadContext)
		}
		if r.UpdateContext != nil {
			r.UpdateContext = keepHidden(r.Schema, undoFailed(refuseHidden(r.Schema, r.UpdateContext)))
		}
		check := func(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
			return hiddenSecretError(r.Schema, d)
		}
		if r.CustomizeDiff != nil {
			check = customdiff.All(r.CustomizeDiff, check)
		}
		r.CustomizeDiff = check
	}
}

func hasSecret(s map[string]*schema.Schema) bool {
	for _, attr := range s {
		if block, ok := attr.Elem.(*schema.Resource); attr.Sensitive || ok && hasSecret(block.Schema) {
			return true
		}
	}
	return false
}

// keepHidden wraps a context function so that a secret RouterOS hides keeps the
// value it had: the one of the state in a read, the planned one in a create or
// an update. The state would otherwise get the asterisks, and every plan a
// change of the secret.
//
// Without a value to keep, the attribute is empty: after an import, and where
// the state has the asterisks itself, as older releases saved them. The plan
// then sets the secret of the configuration once, and nothing if there is none.
// keepUnseen has the exception.
func keepHidden(s map[string]*schema.Schema, f crudFunc) crudFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		before := map[string]interface{}{}
		for name, attr := range s {
			if attr.Sensitive {
				before[name] = stateValue(attr, d.Get(name))
			}
		}
		diags := f(ctx, d, m)
		for name, v := range before {
			kept, hidden := unhide(d.Get(name), v)
			if !hidden || isHidden(d.Get(name)) && keepUnseen(s, d, name, v) {
				continue
			}
			if err := d.Set(name, kept); err != nil {
				return append(diags, diag.FromErr(err)...)
			}
		}
		return diags
	}
}

// keepUnseen tells whether the state keeps the asterisks for a secret it never
// had: after an import, and where an older release saved them. They mean that
// the router may have one. That is for the keys of a WireGuard peer: with an
// empty value, auto in the configuration would replace a key that is in use
// (wireguardKeyKept).
func keepUnseen(s map[string]*schema.Schema, d *schema.ResourceData, name string, before interface{}) bool {
	if s[MetaResourcePath].Default != "/interface/wireguard/peers" || wireguardPeerKeys[name] == "" {
		return false
	}
	state := d.GetRawState()
	imported := state.IsKnown() && !state.IsNull() && state.GetAttr(KeyInterface).IsNull()
	return isHidden(before) || imported && before == ""
}

// unhide returns the value of an attribute with what it had before in place of
// what RouterOS hides, and whether it hides anything. RouterOS hides a list as a
// whole, and of a map (security of a WiFi interface) the secrets in it. The
// asterisks are no value to keep: nothing, or no key of the map, is left then.
func unhide(now, before interface{}) (kept interface{}, hidden bool) {
	if m, ok := now.(map[string]interface{}); ok {
		old, _ := before.(map[string]interface{})
		res := maps.Clone(m)
		for k, v := range m {
			if v != hiddenSecret {
				continue
			}
			hidden = true
			if o, ok := old[k]; ok && o != hiddenSecret {
				res[k] = o
			} else {
				delete(res, k)
			}
		}
		return res, hidden
	}
	if !isHidden(now) {
		return now, false
	}
	if isHidden(before) {
		return nil, true
	}
	return before, true
}

// isHidden tells whether RouterOS hides the value, which is a string or a list.
func isHidden(v interface{}) bool { return isText(v, hiddenSecret) }

// isText tells whether a string, or the only one of a list, is this text.
func isText(v interface{}, text string) bool {
	if set, ok := v.(*schema.Set); ok {
		v = set.List()
	}
	if list, ok := v.([]interface{}); ok && len(list) == 1 {
		v = list[0]
	}
	return v == text
}

// undoFailed leaves the state as it was when an update fails. The SDK would save
// the planned values, and the next refresh corrects all of them but a hidden
// secret, which RouterOS may not have got: no plan would show it again.
func undoFailed(update crudFunc) crudFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		diags := update(ctx, d, m)
		if diags.HasError() {
			d.Partial(true)
		}
		return diags
	}
}

// refuseHidden stops a create or an update before it sends the asterisks for a
// secret, where the plan did not know the value yet (hiddenSecretError). So it does
// for ignoredTwin: a change that fails here leaves the state and its record as any other one.
func refuseHidden(s map[string]*schema.Schema, change crudFunc) crudFunc {
	return func(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
		if diags, ok := ctx.Value(ignoredTwinKey{}).(diag.Diagnostics); ok {
			return diags
		}
		if err := hiddenSecretError(s, d); err != nil {
			return diag.FromErr(err)
		}
		return change(ctx, d, m)
	}
}

// hiddenSecretError refuses the asterisks as the new value of a secret. They
// are what RouterOS shows in place of one, copied into the configuration or
// taken from a data source or from a state of an older release. Leaving them
// out without a word would look as if the secret was set. A value that stays as
// it is in the state passes, and is not sent (leaveHidden). So does writeOnlyPlaceholder, which
// nothing sends either: one from a configuration would never reach the router, and no plan would end that.
func hiddenSecretError(s map[string]*schema.Schema, d interface {
	GetChange(string) (interface{}, interface{})
}) error {
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(s)) {
		block, _ := s[name].Elem.(*schema.Resource)
		if !s[name].Sensitive && (block == nil || !hasSecret(block.Schema)) {
			continue
		}
		old, planned := d.GetChange(name)
		for text, refused := range map[string]func(string) error{hiddenSecret: refusedSecret, writeOnlyPlaceholder: refusedPlaceholder} {
			before := hiddenIn(s[name], name, old, text)
			for _, attribute := range hiddenIn(s[name], name, stateValue(s[name], planned), text) {
				if !slices.Contains(before, attribute) {
					errs = append(errs, refused(attribute))
				}
			}
		}
	}
	return errors.Join(errs...)
}

// hiddenIn returns the attributes that have a text for a secret, such as the asterisks, in the
// value of attr, also "security.passphrase" of a map and "import.passphrase" of
// a block.
func hiddenIn(attr *schema.Schema, name string, v interface{}, text string) []string {
	var res []string
	if block, ok := attr.Elem.(*schema.Resource); ok {
		if set, ok := v.(*schema.Set); ok {
			v = set.List()
		}
		items, _ := v.([]interface{})
		for _, item := range items {
			values, _ := item.(map[string]interface{}) // nil for an empty block
			for _, n := range slices.Sorted(maps.Keys(values)) {
				res = append(res, hiddenIn(block.Schema[n], name+"."+n, values[n], text)...)
			}
		}
		return res
	}
	if !attr.Sensitive {
		return nil
	}
	if m, ok := v.(map[string]interface{}); ok {
		for _, k := range slices.Sorted(maps.Keys(m)) {
			if m[k] == text {
				res = append(res, name+"."+k)
			}
		}
		return res
	}
	if isText(v, text) {
		return []string{name}
	}
	return nil
}

func refusedSecret(attribute string) error {
	return fmt.Errorf("%s is %q, which RouterOS shows in place of a secret to a login without the policy sensitive: "+
		"set the secret itself. Without the attribute the router keeps what it has, which an older release may have set "+
		"to the asterisks. If the value comes from another resource, plan without -refresh=false; from a data source, "+
		"use a login with the policy", attribute, hiddenSecret)
}

func refusedPlaceholder(attribute string) error {
	return fmt.Errorf("%s is the text that the provider has in place of a secret it does not know: set the secret itself", attribute)
}

// leaveHidden tells whether an update must leave a value out, because the state
// has the asterisks of an older release in place of the secret, and nothing has
// refreshed it since (-refresh=false). The value is the asterisks with
// ignore_changes, or with another change of the resource. Without the attribute
// in the configuration it is empty, and would clear a secret nobody has seen.
// config is the one of the resource. So is a secret that only its write-only twin had.
func leaveHidden(d *schema.ResourceData, attr *schema.Schema, attribute string, v interface{}, config cty.Value) bool {
	if !attr.Sensitive {
		return false
	}
	old, _ := d.GetChange(attribute)
	return isHidden(v) || v == writeOnlyPlaceholder || isHidden(old) && (config.IsNull() || config.GetAttr(attribute).IsNull())
}
