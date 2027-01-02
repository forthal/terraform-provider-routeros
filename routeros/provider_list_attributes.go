package routeros

import (
	"cmp"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// Attributes RouterOS takes as several values, written "a,b" on the wire and
// ["a", "b"] in a configuration (ADR-0005, decision 1): a TypeList where the
// order means something, a TypeSet where it does not or RouterOS sorts it.
//
//	"dns": {
//		Type:             schema.TypeList,
//		Optional:         true,
//		Elem:             ListElem(),            // or ListElem("ip", "ipv6"), ListElemFunc(validation.IsIPAddress)
//		Description:      "...",
//		DiffSuppressFunc: AlwaysPresentNotUserProvided, // left out: the router keeps its value; []: cleared
//	},
//
// Use AlwaysPresentNotUserProvided and not Computed for an attribute the
// router fills: the SDK takes [] for an unset attribute when it is Computed,
// so a configuration could not clear it.
//
// An attribute that was a string "a,b" in a release also goes into
// upgradeStringsToLists, which wraps the resource.

// ListElem is the element of a list or set of strings: any value, or one of
// the keywords.
func ListElem(keywords ...string) *schema.Schema {
	if len(keywords) == 0 {
		return ListElemFunc(nil)
	}
	return ListElemFunc(validation.StringInSlice(keywords, false))
}

// ListElemFunc is the element of a list or set of strings that validate
// accepts. An empty element, one with a comma and one with a space around it
// are refused: RouterOS would read ["a,b"] back as ["a", "b"], [""] as [] and
// [" a"] as ["a"], a change in every plan.
func ListElemFunc(validate schema.SchemaValidateFunc) *schema.Schema {
	return listElem(validate, strings.TrimSpace)
}

// TextListElem is ListElem for free text, such as the variables of a
// container: RouterOS keeps a space at the end and drops only the one in
// front.
func TextListElem() *schema.Schema {
	return listElem(nil, func(s string) string { return strings.TrimLeft(s, " \t\r\n") })
}

// SecretListElem is TextListElem for values that hold a secret, or that can come
// from a sensitive variable: Terraform shows the message of a validation as it
// is, so it has no value.
func SecretListElem() *schema.Schema {
	return withoutValue(TextListElem())
}

// withoutValue replaces the message of a list element, which has the value.
func withoutValue(elem *schema.Schema) *schema.Schema {
	validate := elem.ValidateFunc
	elem.ValidateFunc = func(i interface{}, k string) ([]string, []error) {
		warnings, errs := validate(i, k)
		if v, ok := i.(string); ok && v != "" && len(errs) != 0 {
			errs = []error{fmt.Errorf("%s holds a comma or has a space around the value, which RouterOS does not keep: "+
				`write each value as an element of its own, ["a", "b"] and not ["a,b"]`, k)}
		}
		return warnings, errs
	}
	return elem
}

// listElem refuses a value that trim changes.
func listElem(validate schema.SchemaValidateFunc, trim func(string) string) *schema.Schema {
	return &schema.Schema{
		Type: schema.TypeString,
		ValidateFunc: func(i interface{}, k string) ([]string, []error) {
			v, ok := i.(string)
			switch {
			case !ok:
				return nil, []error{fmt.Errorf("expected type of %s to be string", k)}
			case v == "":
				return nil, []error{fmt.Errorf("%s is empty: write [] for no values", k)}
			case strings.Contains(v, ","):
				return nil, []error{fmt.Errorf("%s holds a comma (%q): write each value as an element of its own, "+
					`["a", "b"] and not ["a,b"]`, k, v)}
			case trim(v) != v:
				return nil, []error{fmt.Errorf("%s has a space around the value (%q), which RouterOS drops: write %q",
					k, v, trim(v))}
			case validate == nil:
				return nil, nil
			}
			return validate(v, k)
		},
	}
}

// ListEqual is a DiffSuppressFunc for a (top-level) list or set of strings
// that RouterOS reads back in another form than written: the two are the same
// when their elements are after normalize, in order for a list. The SDK calls
// it for every key (address.#, address.0), so it compares the whole lists.
func ListEqual(normalize func(string) string) schema.SchemaDiffSuppressFunc {
	return func(k, old, new string, d *schema.ResourceData) bool {
		attr, _, _ := strings.Cut(k, ".")
		if !configuredAndKnown(d, attr) {
			return false
		}
		o, n := d.GetChange(attr)
		return slices.Equal(normalizedList(o, normalize), normalizedList(n, normalize))
	}
}

// configuredAndKnown is false when a DiffSuppressFunc cannot compare the
// values of the list attr. GetChange shows a list with a value that is not
// known yet as empty, and one removed from the configuration with the values
// of the state: comparing those would hide the removal.
func configuredAndKnown(d *schema.ResourceData, attr string) bool {
	config := d.GetRawConfig()
	if config.IsNull() {
		return false
	}
	value := config.GetAttr(attr)
	return !value.IsNull() && value.IsWhollyKnown()
}

func normalizedList(v interface{}, normalize func(string) string) []string {
	var elems []interface{}
	set, isSet := v.(*schema.Set)
	if isSet {
		elems = set.List()
	} else {
		elems, _ = v.([]interface{})
	}
	res := make([]string, 0, len(elems))
	for _, e := range elems {
		res = append(res, normalize(fmt.Sprint(e)))
	}
	if isSet {
		slices.Sort(res)
		res = slices.Compact(res)
	}
	return res
}

// NotUserProvidedOr is AlwaysPresentNotUserProvided (an attribute that is not
// configured keeps the value of the router), or else suppress. Next to a Default
// it hides that one from the first plan, and an empty text goes to the router:
// defaultThenKept.
func NotUserProvidedOr(suppress schema.SchemaDiffSuppressFunc) schema.SchemaDiffSuppressFunc {
	return func(k, old, new string, d *schema.ResourceData) bool {
		return AlwaysPresentNotUserProvided(k, old, new, d) || suppress(k, old, new, d)
	}
}

// defaultThenKept is NotUserProvidedOr for an attribute with a Default: a new
// resource without the attribute gets the Default, and a line that is removed
// later keeps the value of the router. TimeEqual, BitsEqual, BytesEqual and
// HexEqual do the same.
func defaultThenKept(suppress schema.SchemaDiffSuppressFunc) schema.SchemaDiffSuppressFunc {
	kept := NotUserProvidedOr(suppress)
	return func(k, old, new string, d *schema.ResourceData) bool {
		return old != "" && kept(k, old, new, d)
	}
}

// PrefixListEqual is ListEqual for IPv4 and IPv6 addresses and prefixes.
var PrefixListEqual = ListEqual(normalizePrefix)

// networkListEqual is ListEqual for what validateNetwork takes.
var networkListEqual = ListEqual(func(s string) string { return cmp.Or(networkForm{first6: true}.normal(s), s) })

// addressListEqual is ListEqual for addresses without a length, also with an interface (fe80::1%ether1).
var addressListEqual = ListEqual(func(s string) string {
	if a, err := netip.ParseAddr(s); err == nil {
		return a.String()
	}
	return s
})

// normalizePrefix writes a host with its full prefix length, as RouterOS
// does: 192.0.2.1 becomes 192.0.2.1/32 and 2001:db8::1 2001:db8::1/128. Host
// bits are kept: 192.0.2.1/24 differs from 192.0.2.0/24, so a mistyped prefix
// shows as a change (and RouterOS rejects it). IPv6 is written in its short
// form (2001:DB8::0:1 becomes 2001:db8::1). Anything else stays as it is.
func normalizePrefix(s string) string {
	if p, err := netip.ParsePrefix(s); err == nil {
		return p.String()
	}
	if a, err := netip.ParseAddr(s); err == nil {
		return netip.PrefixFrom(a, a.BitLen()).String()
	}
	return s
}

// upgradeStringsToLists adds a schema version to the resource r in which the
// attributes keys, strings of comma-separated values until then, are lists or
// sets: the state upgrader turns "a,b" into ["a", "b"], and an empty or a
// missing value into no values. A key of a block is written "block.attribute".
// The upgraders r already has stay in front of it.
func upgradeStringsToLists(r *schema.Resource, keys ...string) *schema.Resource {
	types := make(map[string]schema.ValueType, len(keys))
	for _, k := range keys {
		types[k] = schema.TypeString
	}
	// The older upgraders took the type of these attributes from the schema of
	// today; they were strings in every earlier version.
	for i := range r.StateUpgraders {
		r.StateUpgraders[i].Type = stateTypeListsToStrings(r.StateUpgraders[i].Type, keys)
	}
	upgrade := stateMigrationScalarToList(keys...)
	if negated := sortedFields(r.Schema[MetaNegatedFields]); len(negated) > 0 {
		upgrade = negatedListsUpgrade(negated, upgrade)
	}
	r.StateUpgraders = append(r.StateUpgraders, schema.StateUpgrader{
		Version: r.SchemaVersion,
		Type:    stateTypeWithOldTypes(r.Schema, types),
		Upgrade: upgrade,
	})
	r.SchemaVersion++
	return r
}

// stateTypeListsToStrings is the state type t with the lists and sets of
// strings among keys as strings.
func stateTypeListsToStrings(t cty.Type, keys []string) cty.Type {
	if !t.IsObjectType() {
		return t
	}
	attrs := make(map[string]cty.Type, len(t.AttributeTypes()))
	for k, v := range t.AttributeTypes() {
		attrs[k] = v
	}
	for _, key := range keys {
		block, attr, nested := strings.Cut(key, ".")
		at, ok := attrs[block]
		if !ok || !(at.IsListType() || at.IsSetType()) {
			continue
		}
		switch elem := at.ElementType(); {
		case nested && at.IsListType():
			attrs[block] = cty.List(stateTypeListsToStrings(elem, []string{attr}))
		case !nested && elem.IsPrimitiveType():
			attrs[block] = cty.String
		}
	}
	return cty.Object(attrs)
}
