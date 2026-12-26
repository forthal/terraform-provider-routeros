package main

import (
	"fmt"
	"io"
	"log"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/convert"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// argOf is what the probe saw of an argument, with the JSON type of a new
// item where the probe wrote nothing (added/<version>.txt): on RouterOS 7.26
// an array there is a list too. ok is false when neither has the argument.
func (d probeDump) argOf(path, arg string) (argBehavior, bool) {
	b, ok := d.Args[path+" "+arg]
	if b.JSON == "" {
		if v, inFresh := d.Menus[path].Values[arg]; inFresh && v.JSON != "" {
			if !ok {
				b = argBehavior{Obs: obsUnknown, Why: "not written"}
			}
			b.JSON, ok = v.JSON, true
		}
	}
	return b, ok
}

// behaviorProblems compares a list or string attribute with what the probe
// saw when it wrote the argument: the order and duplicates RouterOS keeps of
// a list, and a value read back in another form.
func behaviorProblems(res *schema.Resource, tf string, attr *schema.Schema, b argBehavior) []typeProblem {
	var out []typeProblem
	switch {
	case attr.Type == schema.TypeSet && b.Order == "kept":
		out = append(out, typeProblem{"set-order", ""})
	case attr.Type == schema.TypeList && (b.Order != "" && b.Order != "kept" || b.Dup == "dropped" || b.Dup == "other"):
		// Any order but the one given shows a change: sorted, another
		// (other), or none at all (refused: another order is refused).
		var what []string
		switch b.Order {
		case "sorted":
			what = append(what, "sorted")
		case "other":
			what = append(what, "another order read back")
		case "refused":
			what = append(what, "another order refused")
		case "ignored":
			what = append(what, "a write that only reorders is ignored")
		}
		switch b.Dup {
		case "dropped":
			what = append(what, "duplicates dropped")
		case "other":
			what = append(what, "duplicates read back otherwise")
		}
		out = append(out, typeProblem{"list-sorted", strings.Join(what, ", ")})
	}
	if b.Fixed && !attr.ForceNew && (attr.Optional || attr.Required) {
		out = append(out, typeProblem{"fixed", ""})
	}
	var uncovered []string
	for i, r := range b.Read {
		w := b.Values[i]
		if r != w && !diffSuppressed(res, tf, attr, r, w) {
			uncovered = append(uncovered, w+" > "+r)
		}
	}
	kind := strings.TrimPrefix(attr.Type.String(), "Type")
	if attr.Type == schema.TypeBool || attr.Type == schema.TypeInt {
		uncovered = nil
	}
	for _, r := range b.After {
		var v any = r.written
		if n, err := strconv.Atoi(r.written); err == nil && attr.Type == schema.TypeInt {
			v = n
		}
		if r.shown == "" || r.shown == readAbsent || r.same(kind, "") || diffSuppressed(res, tf, attr, r.shown, r.written) || !validates(attr, v) {
			continue
		}
		if text := r.written + " > " + r.shown; !slices.Contains(uncovered, text) {
			uncovered = append(uncovered, text)
		}
	}
	if len(uncovered) > 0 {
		out = append(out, typeProblem{"normalised", strings.Join(uncovered, ", ")})
	}
	return out
}

// addProblems compares an attribute with what add required of its menu and
// what a new item got.
func addProblems(res *schema.Resource, tf, arg string, attr *schema.Schema, m menuFresh) []typeProblem {
	if !m.Added || strings.Contains(tf, ".") {
		return nil
	}
	var out []typeProblem
	required := slices.Contains(m.Required, arg)
	switch {
	case required && !attr.Required && attr.Default == nil && attr.DefaultFunc == nil:
		out = append(out, typeProblem{"required", ""})
	case attr.Required && !required && !slices.Contains(m.Filled, arg) && !namesItem(tf):
		detail := ""
		if v, ok := m.Values[arg]; ok {
			detail = "RouterOS: " + v.Value
		}
		out = append(out, typeProblem{"not-required", detail})
	}
	if v, ok := m.Values[arg]; ok && v.Picked && !attr.Computed && !attr.Required &&
		!diffSuppressed(res, tf, attr, v.Value, "") {
		out = append(out, typeProblem{"not-computed", "RouterOS: " + v.Value})
	}
	return out
}

// namesItem is true for the name of an item. RouterOS picks a name where
// none is given (bridge1), but the provider asks for one: a configuration
// names what it manages, and other items refer to it by that name.
func namesItem(tf string) bool {
	return tf == "name"
}

// diffSuppressed is true when the attribute's DiffSuppressFunc (or that of
// its elements) takes old, read from the router, for new, from a
// configuration that sets the attribute to new ("" leaves it out). A
// function that cannot run without a real plan proves nothing, so it counts
// as suppressing.
func diffSuppressed(res *schema.Resource, tf string, attr *schema.Schema, old, new string) (ok bool) {
	// Some log why they do not suppress ("unexpected format"): not news here.
	w := log.Writer()
	log.SetOutput(io.Discard)
	defer func() {
		log.SetOutput(w)
		if recover() != nil {
			ok = true
		}
	}()
	isList := attr.Type == schema.TypeList || attr.Type == schema.TypeSet
	key := tf
	if isList && new != "" {
		key = tf + ".0"
	}
	d := configData(res, tf, attr, new)
	if attr.DiffSuppressFunc != nil && attr.DiffSuppressFunc(key, old, new, d) {
		return true
	}
	if e, isSchema := attr.Elem.(*schema.Schema); isList && isSchema && e.DiffSuppressFunc != nil {
		return e.DiffSuppressFunc(key, old, new, d)
	}
	return false
}

// configData is the data of a resource whose configuration sets only tf,
// to value ("" leaves it out too).
func configData(res *schema.Resource, tf string, attr *schema.Schema, value string) *schema.ResourceData {
	ty := res.CoreConfigSchema().ImpliedType()
	vals := map[string]cty.Value{}
	for name, at := range ty.AttributeTypes() {
		vals[name] = cty.NullVal(at)
		if name != tf || value == "" {
			continue
		}
		v := cty.StringVal(value)
		switch attr.Type {
		case schema.TypeList:
			v = cty.ListVal([]cty.Value{v})
		case schema.TypeSet:
			v = cty.SetVal([]cty.Value{v})
		}
		if c, err := convert.Convert(v, at); err == nil {
			vals[name] = c
		}
	}
	return res.Data(&terraform.InstanceState{RawConfig: cty.ObjectVal(vals)})
}

// zeroValue is true for the value Terraform takes for an attribute left
// out (false, 0): RouterOS giving it shows no change.
func zeroValue(attr *schema.Schema, v string) bool {
	switch attr.Type {
	case schema.TypeBool:
		return v == "false" || v == "no"
	case schema.TypeInt:
		return v == "0"
	}
	return v == ""
}

// jsonDisagreements lists, per argument, the releases on which print .json
// contradicts the probe's verdict. The router wins either way: they are
// shown, not counted as problems.
func jsonDisagreements(probes map[string]probeDump) []string {
	var out []string
	for _, v := range sortVersions(mapKeys(probes)) {
		for k, b := range probes[v].Args {
			if b.jsonDisagrees() {
				out = append(out, fmt.Sprintf("| `%s` | %s | %s | %s |", k, v, b.Obs, b.JSON))
			}
		}
		for path, m := range probes[v].Menus {
			for arg, fv := range m.Values {
				if b, ok := probes[v].Args[path+" "+arg]; ok && b.JSON == "" && fv.JSON != "" {
					b.JSON = fv.JSON
					if b.jsonDisagrees() {
						out = append(out, fmt.Sprintf("| `%s %s` | %s | %s | %s (new item) |", path, arg, v, b.Obs,
							fv.JSON))
					}
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

func mapKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// addedDefaults writes, for ADR-0003 rule 8, the attributes whose Default
// differs from the value RouterOS gives a new item, and those RouterOS
// gives a value of its own that are neither Computed nor have a Default,
// so that a plan may show the value going away. They do not fail the check:
// the provider adds no Defaults (attributes left out never reset the
// router), and a value RouterOS picks is the not-computed kind.
func addedDefaults(out io.Writer, probes map[string]probeDump) {
	differ, unmarked := map[string][]string{}, map[string][]string{}
	for _, v := range sortVersions(mapKeys(probes)) {
		numeric := reNumeric.FindString(v)
		for _, res := range routeros.Provider().ResourcesMap {
			p, ok := res.Schema[routeros.MetaResourcePath]
			if !ok {
				continue
			}
			path := p.Default.(string)
			m, ok := probes[v].Menus[path]
			if !ok || !m.Added {
				continue
			}
			for tf, mt := range providerArgs(res.Schema, routeros.AttributeDrift(numeric, path)) {
				fv, ok := m.Values[mt]
				if !ok || fv.Picked || fv.Value == "" || strings.Contains(tf, ".") {
					continue
				}
				attr := attrSchema(res.Schema, tf)
				switch {
				case attr.Default != nil && !sameDefault(attr, fv.Value) && !diffSuppressed(res, tf, attr, fv.Value,
					fmt.Sprint(attr.Default)):
					k := fmt.Sprintf("| `%s` | `%s` | `%v` | `%s` |", path, tf, attr.Default, fv.Value)
					differ[k] = append(differ[k], v)
				case attr.Default == nil && !attr.Computed && !attr.Required && !zeroValue(attr, fv.Value) &&
					!diffSuppressed(res, tf, attr, fv.Value, ""):
					k := fmt.Sprintf("| `%s` | `%s` | `%s` |", path, tf, fv.Value)
					unmarked[k] = append(unmarked[k], v)
				}
			}
		}
	}
	table := func(title, header string, rows map[string][]string) {
		if len(rows) == 0 {
			return
		}
		fmt.Fprintf(out, "\n#### %s: %d\n\n%s\n", title, len(rows), header)
		for _, k := range slices.Sorted(func(yield func(string) bool) {
			for k := range rows {
				if !yield(k) {
					return
				}
			}
		}) {
			fmt.Fprintf(out, "%s %s |\n", k, strings.Join(rows[k], ", "))
		}
	}
	table("Defaults different from RouterOS (new item)", "| Path | Attribute | Provider | RouterOS | Releases |\n|---|---|---|---|---|", differ)
	table("RouterOS gives a value, the attribute is neither Computed nor has a Default",
		"| Path | Attribute | RouterOS | Releases |\n|---|---|---|---|", unmarked)
}
