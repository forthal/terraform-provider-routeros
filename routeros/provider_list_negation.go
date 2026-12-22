package routeros

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// Lists that RouterOS negates as a whole. It writes one "!" in front of all
// the values and refuses a second one: connection-state=!established,related
// matches neither. A configuration has the "!" on every value, so that the
// order of a set means nothing and no value reads as if it were not negated:
//
//	connection_state = ["!established", "!related"]
//
// MetaNegatedFields names these attributes. The hotspot matcher is not one of
// them: there RouterOS takes a "!" per value, mixed as one likes.

// negationNote ends the description of such an attribute.
const negationNote = " To match everything else, write `!` in front of every value: `[\"!a\", \"!b\"]`."

// NegatableListElem is ListElem for a list whose values can have a "!".
func NegatableListElem(keywords ...string) *schema.Schema {
	all := slices.Clone(keywords)
	for _, k := range keywords {
		all = append(all, "!"+k)
	}
	return ListElem(all...)
}

// joinNegatable writes the values as RouterOS takes them, with one "!" for
// all. Ranges come first: the time matcher takes the hours only in front of
// the days, and for ports the order means nothing.
func joinNegatable(list []interface{}) string {
	values := make([]string, 0, len(list))
	negated := false
	for _, e := range list {
		v, not := strings.CutPrefix(fmt.Sprint(e), "!")
		negated = negated || not
		values = append(values, v)
	}
	slices.SortStableFunc(values, func(a, b string) int {
		isRange := func(s string) int {
			if strings.Contains(s, "-") {
				return 0
			}
			return 1
		}
		return isRange(a) - isRange(b)
	})
	res := strings.Join(values, ",")
	if negated {
		res = "!" + res
	}
	return res
}

// splitNegatable is the reverse: "!a,b" is ["!a", "!b"].
func splitNegatable(s string) []string {
	s, negated := strings.CutPrefix(s, "!")
	values := strings.Split(s, ",")
	if negated {
		for i, v := range values {
			values[i] = "!" + v
		}
	}
	return values
}

// NegatableLists adds the check of the MetaNegatedFields of the resource r: a
// "!" on every value or on none.
func NegatableLists(r *schema.Resource) *schema.Resource {
	for _, f := range sortedFields(r.Schema[MetaNegatedFields]) {
		validateList(r, f, func(values []string, _ bool) (summary, detail string) {
			var with, without, negated []string
			for _, v := range values {
				switch {
				case v == "":
					continue
				case strings.HasPrefix(v, "!"):
					with = append(with, v)
				default:
					without = append(without, v)
				}
				negated = append(negated, "!"+strings.TrimPrefix(v, "!"))
			}
			if len(with) == 0 || len(without) == 0 {
				return "", ""
			}
			return "negates only some of its values", fmt.Sprintf("RouterOS negates all the values or none. "+
				"To negate them, write \"!\" in front of every value: %s = %s. Without it: %s.", f, hclList(negated), hclList(without))
		})
	}
	return r
}

// validateList adds a check of the list or set attr to the resource r, which
// runs at validate and at plan. check gets the values, "" for one that is not
// known yet (allKnown is false then), and returns what is wrong, if anything.
// An empty list and one that is not known at all are not checked.
func validateList(r *schema.Resource, attr string, check func(values []string, allKnown bool) (summary, detail string)) {
	r.ValidateRawResourceConfigFuncs = append(r.ValidateRawResourceConfigFuncs,
		func(_ context.Context, req schema.ValidateResourceConfigFuncRequest, resp *schema.ValidateResourceConfigFuncResponse) {
			if req.RawConfig.IsNull() || !req.RawConfig.IsKnown() {
				return
			}
			list := req.RawConfig.GetAttr(attr)
			if list.IsNull() || !list.IsKnown() || list.LengthInt() == 0 {
				return
			}
			var values []string
			allKnown := true
			for _, e := range list.AsValueSlice() {
				v := ""
				if e.IsKnown() && !e.IsNull() {
					v = e.AsString()
				} else {
					allKnown = false
				}
				values = append(values, v)
			}
			if summary, detail := check(values, allKnown); summary != "" {
				resp.Diagnostics = append(resp.Diagnostics, diag.Diagnostic{
					Severity:      diag.Error,
					Summary:       attr + " " + summary,
					Detail:        detail,
					AttributePath: cty.GetAttrPath(attr),
				})
			}
		})
}

// hclList writes the values as in a configuration.
func hclList(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = strconv.Quote(v)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

var timeMatcherDays = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

// TimeMatcherElem is the element of the time of a rule or a simple queue:
// hours, or a day.
func TimeMatcherElem() *schema.Schema {
	return ListElemFunc(func(i interface{}, k string) ([]string, []error) {
		v := strings.TrimPrefix(i.(string), "!")
		if strings.Contains(v, "-") || slices.Contains(timeMatcherDays, v) {
			return nil, nil
		}
		return nil, []error{fmt.Errorf("%s: %q is neither hours, such as \"8h-16h\", nor a day (%s)", k, i,
			strings.Join(timeMatcherDays, ", "))}
	})
}

// validateTimeMatcher checks the time of a rule or a simple queue: RouterOS
// refuses hours without days, days without hours, and hours given twice.
func validateTimeMatcher(r *schema.Resource) *schema.Resource {
	validateList(r, "time", func(values []string, allKnown bool) (summary, detail string) {
		const form = ` Write the hours once and every day they apply to: time = ["8h-16h", "mon", "tue"].`
		var hours, days []string
		for _, v := range values {
			switch {
			case strings.Contains(v, "-"):
				hours = append(hours, v)
			case v != "":
				days = append(days, v)
			}
		}
		switch {
		case len(hours) > 1:
			return "has more than one range of hours", fmt.Sprintf("RouterOS takes one, not %s.", hclList(hours)) + form
		case allKnown && len(hours) == 0:
			return "has days without the hours", "RouterOS does not take days alone. For whole days write \"0s-1d\"." + form
		case allKnown && len(days) == 0:
			return "has hours without a day", "RouterOS does not take hours alone. For every day write all seven." + form
		}
		return "", ""
	})
	return r
}

// validateHeaders checks the extension headers of an IPv6 rule: RouterOS
// takes one match mode, on the last header.
func validateHeaders(r *schema.Resource) *schema.Resource {
	validateList(r, "headers", func(values []string, _ bool) (summary, detail string) {
		for _, v := range values[:len(values)-1] {
			if strings.Contains(v, ":") {
				return "has a match mode before the last value", fmt.Sprintf("RouterOS takes one mode for all the headers, "+
					"on the last one, but %q is not the last. Write it once: headers = [\"hop\", \"dst:contains\"].", v)
			}
		}
		return "", ""
	})
	return r
}

// sortedFields are the names in a metadata field such as MetaNegatedFields.
func sortedFields(p *schema.Schema) []string {
	if p == nil {
		return nil
	}
	var fields []string
	for f := range loadSkipFields(p.Default.(string)) {
		fields = append(fields, f)
	}
	slices.Sort(fields)
	return fields
}

// negatedListsUpgrade negates every value of the MetaNegatedFields of a state
// in which stateMigrationScalarToList made ["!a", "b"] of "!a,b".
func negatedListsUpgrade(fields []string, upgrade schema.StateUpgradeFunc) schema.StateUpgradeFunc {
	return func(ctx context.Context, rawState map[string]interface{}, m interface{}) (map[string]interface{}, error) {
		rawState, err := upgrade(ctx, rawState, m)
		if err != nil {
			return nil, err
		}
		for _, f := range fields {
			list, _ := rawState[f].([]interface{})
			if len(list) == 0 {
				continue
			}
			if first, _ := list[0].(string); !strings.HasPrefix(first, "!") {
				continue
			}
			for i, v := range list {
				list[i] = "!" + strings.TrimPrefix(fmt.Sprint(v), "!")
			}
		}
		return rawState, nil
	}
}

// TimeMatcherEqual is ListEqual for the time of a rule or a simple queue, the
// hours and the days: 08:00:00-16:00:00 is 8h-16h.
var TimeMatcherEqual = ListEqual(func(s string) string {
	v, negated := strings.CutPrefix(s, "!")
	from, to, isRange := strings.Cut(v, "-")
	if !isRange {
		return s
	}
	f, errFrom := ParseDuration(from, time.Second)
	t, errTo := ParseDuration(to, time.Second)
	if errFrom != nil || errTo != nil {
		return s
	}
	v = f.String() + "-" + t.String()
	if negated {
		v = "!" + v
	}
	return v
})

// HeadersEqual compares the extension headers of an IPv6 rule, of which
// RouterOS sorts the names and keeps the mode at the end: ["dst",
// "hop:exact"] is ["hop", "dst:exact"].
func HeadersEqual(k, old, new string, d *schema.ResourceData) bool {
	if !configuredAndKnown(d, "headers") {
		return false
	}
	o, n := d.GetChange("headers")
	return normalizeHeaders(o.([]interface{})) == normalizeHeaders(n.([]interface{}))
}

func normalizeHeaders(list []interface{}) string {
	if len(list) == 0 {
		return ""
	}
	value, mode, _ := strings.Cut(joinNegatable(list), ":")
	value, negated := strings.CutPrefix(value, "!")
	names := strings.Split(value, ",")
	slices.Sort(names)
	return fmt.Sprintf("%v %v %v", negated, slices.Compact(names), mode)
}
