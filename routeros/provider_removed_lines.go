package routeros

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/convert"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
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
// was removed: what a new item has. The enabled of an item is not there.
func resetsOf(s map[string]*schema.Schema) map[string]cty.Value {
	return resetsIn(s, hiddenWhenLeftOut(s))
}

func resetsIn(s map[string]*schema.Schema, hidden []string) map[string]cty.Value {
	resets := map[string]cty.Value{}
	for _, name := range switches(s) {
		resets[name] = cty.False
	}
	path, _ := s[MetaResourcePath].Default.(string)
	fields := attributeFields(s)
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
		if name == KeyDisabled && r.madeByRouter(prior) {
			continue // It never was a new item.
		}
		if slices.ContainsFunc(r.schema[name].ConflictsWith, func(other string) bool {
			return r.stateType.HasAttribute(other) && !config.GetAttr(other).IsNull()
		}) {
			continue // The line has another name now, as password_authentication of /ip/ssh.
		}
		if before.Type() == cty.String && isHidden(before.AsString()) {
			continue // The asterisks of a secret.
		}
		if value.IsNull() && !before.Type().IsPrimitiveType() && isZeroCty(before) || value.IsNull() && before.RawEquals(cty.StringVal("")) {
			continue // Already none, and the plan would show a change without saying which.
		}
		if r.lacks(name) {
			continue // The value is from before a downgrade: the router has no such field, and refuses the whole update for it.
		}
		reset[name] = value
	}
	return reset
}

// lacks tells whether the release of the router is older than the attribute.
func (r leftOutResource) lacks(name string) bool {
	min, newer := minVersionAttributes[r.path()][name]
	return newer && routerLacks(min)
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
	// removalRefused is in that of one that the plan does not let go: the router cannot clear it.
	removalRefused = "Removing the line gives an error in the plan"
	// removalReplaces is in that of one that only a new item can be without.
	removalReplaces = "Removing the line deletes the object and creates it again without the attribute."
	// removalReplacesWith is in that of one that the provider then has a default for.
	removalReplacesWith = "Removing the line deletes the object and creates it again with `%s`."
)

// describeRemovals adds to the description of each attribute what a removed line does. One
// without a sentence goes back to what means none: no value, false, 0.
func (r leftOutResource) describeRemovals(block *tfprotov5.SchemaBlock) {
	sentence, back := r.removalSentences(), []string{}
	for _, attr := range block.Attributes {
		if known, ok := r.schema[attr.Name]; !ok || !known.Optional || reMetadataFields.MatchString(attr.Name) {
			continue
		}
		if says := sentence(attr.Name); says != "" && !strings.Contains(attr.Description, "Removing the line") {
			attr.Description = withSentence(attr.Description, says)
		}
		if _, ok := r.resets[attr.Name]; ok && !slices.Contains(offWhenRemoved, attr.Name) && (attr.Name != KeyEnabled || serviceOf(r.schema) == "") {
			back = append(back, attr.Name)
		}
	}
	if len(back) > 0 {
		slices.Sort(back)
		block.Description = strings.TrimSpace(block.Description + "\n\n" + fmt.Sprintf(removalNeedsRecord, "`"+strings.Join(back, "`, `")+"`"))
	}
}

// removalNeedsRecord is on the page of a resource with attributes of resetsOf.
const removalNeedsRecord = "-> The plan shows that a line was removed only if an apply of release 2.24 or later has created or changed the " +
	"resource with this line in it: %s. Otherwise it shows no change, and the value stays: write the value that you want. " +
	"See [Removing a line](../guides/removing_a_line.md)."

// removalSentences returns what says what a removed line does, or "" where that is no value, a false or a 0.
func (r leftOutResource) removalSentences() func(name string) string {
	fields, clears := attributeFields(r.schema), clearingsOf(r.schema)
	return func(name string) string { return r.removalSentence(name, fields, clears) }
}

func (r leftOutResource) removalSentence(name string, fields map[string]string, clears func(string, cty.Value) clearing) string {
	back := func(v cty.Value, and string) string {
		if text := shownValue(v); text != "" {
			return fmt.Sprintf(removalBringsBack, text) + and
		}
		return ""
	}
	attr, path, field := r.schema[name], r.path(), fields[name]
	if e := encryptions[path]; e.by == name && r.takenAway(name) {
		return "Removing the line " + e.page + ", and the plan warns."
	}
	if value, ok := r.resets[name]; ok {
		if name == KeyDisabled {
			return r.switchedSentence(value)
		}
		if name == KeyAllowFastPath && slices.Contains(fastPathOrIpsec, path) {
			return back(value, " With `ipsec_secret` in the resource, that is an error in the plan: write `allow_fast_path = false`.")
		}
		return back(value, "")
	}
	switch {
	case slices.Contains(r.hidden, name), !slices.Contains(r.names, name) && keptWhenLeftOut(r.schema, name): // Also of what is only in the provider.
		return removalChangesNothing
	case attr.ForceNew && attr.Default != nil:
		return fmt.Sprintf(removalReplacesWith, fmt.Sprint(attr.Default))
	case attr.ForceNew, slices.Contains(replacedWithout[path], field):
		return removalReplaces
	case attr.Default != nil:
		v, err := convert.Convert(cty.StringVal(fmt.Sprint(attr.Default)), r.stateType.AttributeType(name))
		if err != nil {
			return ""
		}
		return back(v, "")
	case !slices.Contains(r.names, name) && !slices.Contains(alwaysManaged[path], name):
		return "" // A block, or Computed.
	}
	if n, ok := neededWith[path][field]; ok {
		return removalRefused + " " + n.text(fields) + "."
	}
	if d, ok := defaultBy[path][field]; ok {
		return d.text
	}
	c := clears(name, cty.NullVal(cty.DynamicPseudoType))
	if n := unsetIsNotNew[path][field]; n.before != "" {
		c = clearing{value: n.value} // The page is for every release.
	}
	switch {
	case slices.Contains(unsettableFields[path], field) && unsettableSince[path][field] != "":
		return "" // TestDescriptionsOfRemovals
	case c.refused != "":
		return removalRefused + "."
	case c.value != "":
		value, as := c.value, *attr
		if yes := map[string]string{"yes": "true", "no": "false"}[value]; yes != "" && as.Type == schema.TypeBool {
			value = yes
		}
		if as.Type == schema.TypeSet {
			as.Type = schema.TypeList // In the order of RouterOS.
		}
		if v, err := newValueOf(&as, value); err == nil {
			return back(v, "")
		}
	}
	return ""
}

// takenAway tells whether the removal of a line takes the value off the router, and does not leave it there.
func (r leftOutResource) takenAway(name string) bool {
	_, reset := r.resets[name]
	return reset || !slices.Contains(r.hidden, name)
}

// text says for the documentation when RouterOS does not clear the field.
func (n need) text(fields map[string]string) string {
	attribute := n.field
	for name, field := range fields {
		if field == n.field {
			attribute = name
		}
	}
	var is []string
	for _, v := range n.values {
		if v == "" {
			is = append(is, "not set")
		} else {
			is = append(is, "`"+v+"`")
		}
	}
	return "while `" + attribute + "` is " + strings.Join(is, " or ")
}

// reListItem is a line of a list, or of a quote.
var reListItem = regexp.MustCompile(`^[ \t]*(?:[*>-]|\d+[.)])[ \t]`)

// withSentence adds a sentence to a description, and after a list or a quote not to the last item of it.
func withSentence(description, sentence string) string {
	description = strings.TrimSpace(description)
	switch last := strings.TrimRight(description, "*`\")"); {
	case description == "":
		return sentence
	case reListItem.MatchString(description[strings.LastIndex(description, "\n")+1:]):
		return description + "\n\n  " + sentence
	case !strings.HasSuffix(last, ".") && !strings.HasSuffix(last, "!"):
		description += "."
	}
	return description + " " + sentence
}

var reDigits = regexp.MustCompile(`^[0-9]+$`)

// shownValue is a value for the documentation, or "" for one that means none.
func shownValue(v cty.Value) string {
	if v.IsNull() {
		return ""
	}
	if v.Type().IsCollectionType() {
		var items []string
		for _, item := range v.AsValueSlice() {
			text := shownValue(item)
			if item.Type() == cty.String && !reDigits.MatchString(text) {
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
