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

// PortListElem is the element of a list of ports: a port or a range, with or
// without a "!". RouterOS takes no service names. What it takes but writes in
// another form (0x50 and 80-80 for 80) would show a change in every plan, so
// that is refused too, as is a port below min: the walled garden drops port 0
// without an error (but takes a range from 0). A range with the higher port
// first is an error of RouterOS itself, in the firewall and in the walled
// garden: "start value of range should be less than end value" (7.25.3).
func PortListElem(min int) *schema.Schema {
	return ListElemFunc(func(i interface{}, k string) ([]string, []error) {
		from, to, isRange := strings.Cut(strings.TrimPrefix(i.(string), "!"), "-")
		f, ok := parsePort(from)
		if ok && !isRange && f < min {
			return nil, []error{fmt.Errorf("%s: RouterOS ignores port %d here", k, f)}
		}
		if ok && isRange {
			var t int
			t, ok = parsePort(to)
			ok = ok && f < t
		}
		if ok {
			return nil, nil
		}
		return nil, []error{fmt.Errorf("%s: %q is neither a port, such as \"443\", nor a range, such as \"1000-2000\" "+
			"(0 to 65535, the lower port first)", k, i)}
	})
}

// parsePort reads a port as RouterOS writes it: decimal, no leading zero.
func parsePort(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 0 && n <= 65535 && strconv.Itoa(n) == s
}

// joinNegatable writes the values as RouterOS takes them, with one "!" for
// all. Ranges come first: the time matcher takes the hours only in front of
// the days, and for ports the order means nothing.
//
// A mix does not get here, NegatableLists refuses it. Should one do so all the
// same, it is not turned into a rule nobody wrote: the values go out as they
// are, those without a "!" first, which RouterOS refuses for every matcher.
func joinNegatable(list []interface{}) string {
	var with, without []string
	for _, e := range list {
		if v, negated := strings.CutPrefix(fmt.Sprint(e), "!"); negated {
			with = append(with, v)
		} else {
			without = append(without, v)
		}
	}
	rangesFirst := func(a, b string) int {
		switch ra, rb := strings.Contains(a, "-"), strings.Contains(b, "-"); {
		case ra && !rb:
			return -1
		case rb && !ra:
			return 1
		}
		return 0
	}
	slices.SortStableFunc(with, rangesFirst)
	slices.SortStableFunc(without, rangesFirst)
	switch {
	case len(with) == 0:
		return strings.Join(without, ",")
	case len(without) == 0:
		return "!" + strings.Join(with, ",")
	}
	return strings.Join(without, ",") + ",!" + strings.Join(with, ",!")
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
			var with, without, negated, plain []string
			for _, v := range values {
				switch {
				case v == "":
					continue
				case strings.HasPrefix(v, "!"):
					with = append(with, v)
				default:
					without = append(without, v)
				}
				p := strings.TrimPrefix(v, "!")
				negated = append(negated, "!"+p)
				plain = append(plain, p)
			}
			if len(with) == 0 || len(without) == 0 {
				return "", ""
			}
			return "negates only some of its values", fmt.Sprintf("RouterOS negates all the values or none. "+
				"To negate them, write \"!\" in front of every value: %s = %s. Without it: %s.", f, hclList(negated), hclList(plain))
		})
	}
	return r
}

// validateList adds a check of the list or set attr to the resource r, which
// runs at validate and at plan. check gets the values, "" for one that is not
// known yet (allKnown is false then), and returns what is wrong, if anything.
// An empty list and one that is not known at all are not checked.
func validateList(r *schema.Resource, attr string, check func(values []string, allKnown bool) (summary, detail string)) {
	checkList(r, attr, diag.Error, check)
}

// checkList is validateList with a severity: diag.Warning lets the plan go on.
func checkList(r *schema.Resource, attr string, severity diag.Severity,
	check func(values []string, allKnown bool) (summary, detail string)) {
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
					Severity:      severity,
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
// takes one match mode, on the last header. Without one there is a warning:
// see HeadersEqual.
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
	checkList(r, "headers", diag.Warning, func(values []string, _ bool) (summary, detail string) {
		last := values[len(values)-1]
		if last == "" || slices.ContainsFunc(values, func(v string) bool { return strings.Contains(v, ":") }) {
			return "", ""
		}
		// A "!" on some values only is an error of NegatableLists. The form this warning shows would keep
		// the mix, and be refused too.
		negated := strings.HasPrefix(last, "!")
		if slices.ContainsFunc(values, func(v string) bool { return v != "" && strings.HasPrefix(v, "!") != negated }) {
			return "", ""
		}
		withMode := func(mode string) string {
			return hclList(append(slices.Clone(values[:len(values)-1]), last+":"+mode))
		}
		if slices.Contains(values, "") { // not known yet
			withMode = func(mode string) string { return fmt.Sprintf("[..., %q]", last+":"+mode) }
		}
		return "has no match mode", fmt.Sprintf("RouterOS keeps the mode a rule already has when the headers come without "+
			"one, so a rule with another mode than you expect shows no change. Write the mode on the last header: "+
			"headers = %s or %s.", withMode("exact"), withMode("contains"))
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
// hours and the days: 08:00:00-16:00:00 and 8:00-16:00 are 8h-16h.
var TimeMatcherEqual = ListEqual(func(s string) string {
	v, negated := strings.CutPrefix(s, "!")
	from, to, isRange := strings.Cut(v, "-")
	if !isRange {
		return s
	}
	f, errFrom := parseTimeOfDay(from)
	t, errTo := parseTimeOfDay(to)
	if errFrom != nil || errTo != nil {
		return s
	}
	v = f.String() + "-" + t.String()
	if negated {
		v = "!" + v
	}
	return v
})

// parseTimeOfDay is ParseDuration that also takes hh:mm.
func parseTimeOfDay(s string) (time.Duration, error) {
	if strings.Count(s, ":") == 1 {
		s += ":00"
	}
	return ParseDuration(s, time.Second)
}

// HeadersEqual compares the extension headers of an IPv6 rule, of which
// RouterOS sorts the names and keeps the mode at the end: ["dst",
// "hop:exact"] is ["hop", "dst:exact"].
//
// No mode stands for no particular one. Measured on 7.25.3: a new rule without
// a mode reads back without one, and a rule that has had one keeps it when the
// headers are written without, also with other headers or after an unset. A
// configuration without a mode can therefore not be brought about on such a
// rule, and takes the mode of the router; validateHeaders warns about that.
func HeadersEqual(k, old, new string, d *schema.ResourceData) bool {
	if !configuredAndKnown(d, "headers") {
		return false
	}
	o, n := d.GetChange("headers")
	return headersEqual(o.([]interface{}), n.([]interface{}))
}

func headersEqual(router, config []interface{}) bool {
	routerNames, routerMode := normalizeHeaders(router)
	names, mode := normalizeHeaders(config)
	return routerNames == names && (mode == "" || mode == routerMode)
}

// normalizeHeaders returns the sorted names, with a "!" when negated, and the
// match mode.
func normalizeHeaders(list []interface{}) (names, mode string) {
	value, mode, _ := strings.Cut(joinNegatable(list), ":")
	value, negated := strings.CutPrefix(value, "!")
	sorted := strings.Split(value, ",")
	slices.Sort(sorted)
	names = strings.Join(slices.Compact(sorted), ",")
	if negated {
		names = "!" + names
	}
	return names, mode
}
