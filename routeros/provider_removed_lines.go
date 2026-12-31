package routeros

import (
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/convert"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// A plan hides the removal of the attributes of hiddenWhenLeftOut, as the state has the
// value of the router. When hiddenKey says that the configuration had one, and somebody
// has measured what a new item has there (generatedNewValues), the plan sets it to that.
// Without a measurement it stays on the router, and its description says so
// (describeRemovals).

// notReported stands in generatedNewValues for a field that RouterOS does not report for a
// new item. The attribute then goes to null, and clearingOf has what the update sends.
const notReported = "-"

// resetsOf returns what a plan sets the hidden attributes of the schema to when their line
// was removed: what a new item has. disabled and the enabled of an item are not there.
func resetsOf(s map[string]*schema.Schema) map[string]cty.Value {
	resets := map[string]cty.Value{}
	for _, name := range switches(s) {
		resets[name] = cty.False
	}
	path, _ := s[MetaResourcePath].Default.(string)
	fields, hidden := attributeFields(s), hiddenWhenLeftOut(s)
	for value, of := range generatedNewValues[path] {
		for _, name := range hidden {
			if attr := s[name]; slices.Contains(of, fields[name]) && attr.Default == nil && !attr.ForceNew {
				if v, err := newValueOf(attr, value); err == nil && (!v.IsNull() || !attr.Computed) { // The SDK removes no Computed one.
					resets[name] = v
				}
			}
		}
	}
	return resets
}

// newValueOf is a value of RouterOS as the state has it.
func newValueOf(attr *schema.Schema, value string) (cty.Value, error) {
	ty := schema.InternalMap{"it": attr}.CoreConfigSchema().ImpliedType().AttributeType("it")
	if value == notReported {
		return cty.NullVal(ty), nil
	}
	if !ty.IsCollectionType() || ty.IsMapType() {
		return convert.Convert(cty.StringVal(value), ty)
	}
	items := []cty.Value{}
	if value != "" {
		for _, item := range strings.Split(value, ",") {
			items = append(items, cty.StringVal(item))
		}
	}
	return convert.Convert(cty.TupleVal(items), ty)
}

// reset returns what the plan sets because the line was removed: the last apply had the
// attribute, and the router has another value than a new item.
func (r leftOutResource) reset(private []byte, prior, config cty.Value) map[string]cty.Value {
	reset := map[string]cty.Value{}
	if prior.IsNull() {
		return reset
	}
	recorded := recordedHidden(private)
	for name, value := range r.resets {
		on, was := recorded[name]
		before := prior.GetAttr(name)
		if !was || !config.GetAttr(name).IsNull() || before.IsNull() || r.same(name, before, value) {
			continue
		}
		if before.Type() == cty.Bool && (on == nil || *on != before.True()) {
			continue // Somebody has switched it since.
		}
		if slices.ContainsFunc(r.schema[name].ConflictsWith, func(other string) bool {
			return r.stateType.HasAttribute(other) && !config.GetAttr(other).IsNull()
		}) {
			continue // The line has another name now, as password_authentication of /ip/ssh.
		}
		if before.Type() == cty.String && isHidden(before.AsString()) {
			continue // The asterisks of a secret.
		}
		reset[name] = value
	}
	return reset
}

// same tells whether two values are the same for the router: 5m and 00:05:00.
func (r leftOutResource) same(name string, a, b cty.Value) bool {
	attr := r.schema[name]
	if a.RawEquals(b) || b.IsNull() || attr.DiffSuppressFunc == nil || !a.Type().IsPrimitiveType() {
		return a.RawEquals(b)
	}
	text := func(v cty.Value) string {
		v, _ = convert.Convert(v, cty.String)
		return v.AsString()
	}
	inConfig := cty.ObjectVal(map[string]cty.Value{name: b})
	d, err := schema.InternalMap(r.schema).Data(nil, &terraform.InstanceDiff{RawConfig: inConfig})
	return err == nil && attr.DiffSuppressFunc(name, text(a), text(b), d)
}

// wasReset returns what reset has put into a plan, as the SDK has to find it in the
// configuration: it asks the DiffSuppressFunc again, which hides what is not configured.
// One that goes to null is unknown there, which no other attribute is in an apply
// (removedFromConfig).
func (r leftOutResource) wasReset(prior, planned, config cty.Value) map[string]cty.Value {
	reset := map[string]cty.Value{}
	if prior.IsNull() || planned.IsNull() {
		return reset
	}
	for name, value := range r.resets {
		now := planned.GetAttr(name)
		if !config.GetAttr(name).IsNull() || !now.RawEquals(value) || now.RawEquals(prior.GetAttr(name)) {
			continue
		}
		if reset[name] = value; value.IsNull() {
			reset[name] = cty.UnknownVal(value.Type())
		}
	}
	return reset
}

const (
	// removalBringsBack is in the description of an attribute whose removal brings a value
	// back that is not "none", as the generator writes it for the new resources.
	removalBringsBack = "Removing the line sets it back to `%s`."
	// removalChangesNothing is in that of an attribute that a removal leaves on the router.
	removalChangesNothing = "Removing the line changes nothing on the router."
)

// describeRemovals adds to the description of each hidden attribute what a removed line does.
// Not in Provider: the generator compares the resources there with those by hand, for which
// the tables have other values.
func describeRemovals(resources map[string]*schema.Resource) {
	for _, r := range resources {
		if _, ok := r.Schema[MetaResourcePath]; !ok {
			continue
		}
		resets := resetsOf(r.Schema)
		for _, name := range hiddenWhenLeftOut(r.Schema) {
			attr := r.Schema[name]
			sentence := removalChangesNothing
			if value, ok := resets[name]; ok {
				sentence = ""
				if text := shownValue(value); text != "" {
					sentence = fmt.Sprintf(removalBringsBack, text)
				}
			}
			if sentence == "" || strings.Contains(attr.Description, "Removing the line") {
				continue
			}
			described := *attr // Resources share some of them.
			described.Description = strings.TrimSpace(described.Description + " " + sentence)
			if last := strings.TrimSpace(attr.Description); last != "" && !strings.HasSuffix(last, ".") {
				described.Description = last + ". " + sentence
			}
			r.Schema[name] = &described
		}
	}
}

// shownValue is a value for the documentation, or "" for one that means none.
func shownValue(v cty.Value) string {
	if v.IsNull() {
		return ""
	}
	if v.Type().IsCollectionType() {
		var items []string
		for _, item := range v.AsValueSlice() {
			text := shownValue(item)
			if item.Type() == cty.String {
				text = fmt.Sprintf("%q", item.AsString())
			}
			items = append(items, text)
		}
		if len(items) == 0 {
			return ""
		}
		return "[" + strings.Join(items, ", ") + "]"
	}
	text, err := convert.Convert(v, cty.String)
	if err != nil || slices.Contains([]string{"", "0", "none", "no", "false", "disabled", "::", "0.0.0.0"}, text.AsString()) {
		return ""
	}
	return text.AsString()
}
