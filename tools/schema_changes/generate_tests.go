package main

import (
	"errors"
	"fmt"
	"go/format"
	"maps"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// ownTest is what the tests of a resource need and the standard cannot know. The
// names are those of lifecycleOwn (routeros/provider_lifecycle_test.go). With it
// one run of the generator writes the whole test, which goes against a fake router
// without TF_ACC, and against RouterOS with it.
type ownTest struct {
	Config struct {
		Why string `yaml:"why"`
		HCL string `yaml:"hcl"`
	} `yaml:"config"` // other resources that the values refer to
	// Values are two for each argument, instead of the made-up ones. The second is
	// the one that the test removes again, so it is not the default.
	Values map[string]ownPair `yaml:"values"`

	// The exceptions: attribute and why.
	Untested    map[string]string `yaml:"untested"`
	Fixed       map[string]string `yaml:"fixed"`
	Required    map[string]string `yaml:"required"`
	Replaced    map[string]string `yaml:"replaced"`
	NotReported map[string]string `yaml:"not_reported"`
	NotImported map[string]string `yaml:"not_imported"`
	Skip        map[string]string `yaml:"skip"` // a step

	// Apart are values that cannot be in one item with the others: a test each.
	Apart []ownApart `yaml:"apart"`

	Before       []ownCall `yaml:"before"`
	BeforeImport []ownStep `yaml:"before_import"`
	After        []ownCall `yaml:"after"`
}

type ownApart struct {
	Why    string               `yaml:"why"`
	With   map[string]yaml.Node `yaml:"with"` // what the values need next to them
	Values map[string]ownPair   `yaml:"values"`
}

// ownCall is a function in a test file of the own part, func(*testing.T).
type ownCall struct {
	Why  string `yaml:"why"`
	Func string `yaml:"func"`
}

type ownStep struct {
	Why      string               `yaml:"why"`
	Values   map[string]yaml.Node `yaml:"values"`
	Replaced bool                 `yaml:"replaced"`
	Check    string               `yaml:"check"` // a function
}

type ownPair [2]yaml.Node

func (p *ownPair) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.SequenceNode || len(n.Content) != 2 {
		return fmt.Errorf("line %d: a value for the creation and one for the change: [one, two]", n.Line)
	}
	p[0], p[1] = *n.Content[0], *n.Content[1]
	return nil
}

// goValue is a value of the own part in Go, for an attribute of this type: a text,
// a number, yes or no, a list, a map, {ref: expression, is: value}, or
// {lookup: function, offline: value}.
func goValue(n *yaml.Node, kind string) (string, error) {
	bad := fmt.Errorf("line %d: no value for a %s: %s", n.Line, kind, n.Value)
	switch n.Kind {
	case yaml.MappingNode:
		keys := map[string]*yaml.Node{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			keys[n.Content[i].Value] = n.Content[i+1]
		}
		switch {
		case len(keys) == 2 && keys["ref"] != nil && keys["is"] != nil:
			return fmt.Sprintf("ref{%q, %q}", keys["ref"].Value, keys["is"].Value), nil
		case len(keys) == 2 && keys["lookup"] != nil && keys["offline"] != nil:
			offline, err := goValue(keys["offline"], kind)
			return fmt.Sprintf("lookup{offline: %s, find: %s}", offline, keys["lookup"].Value), err
		case kind != "Map" && kind != "Block":
			return "", bad
		}
		var b strings.Builder
		for _, k := range slices.Sorted(maps.Keys(keys)) {
			v, err := goValue(keys[k], "")
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&b, "%q: %s, ", k, v)
		}
		return "map[string]any{" + strings.TrimSuffix(b.String(), ", ") + "}", nil
	case yaml.SequenceNode:
		if kind != "List" && kind != "Set" && kind != "" {
			return "", bad
		}
		var words []string
		for _, c := range n.Content {
			if c.Kind != yaml.ScalarNode {
				return "", bad
			}
			words = append(words, c.Value)
		}
		return "[]string{" + goWords(words) + "}", nil
	case yaml.ScalarNode:
		if kind == "" { // a field of a block or a map
			kind = map[string]string{"!!int": "Int", "!!bool": "Bool"}[n.Tag]
		}
		switch kind {
		case "Int":
			if _, err := strconv.Atoi(n.Value); err != nil {
				return "", bad
			}
			return n.Value, nil
		case "Bool":
			if yesNo(n.Value) != "yes" && yesNo(n.Value) != "no" {
				return "", bad
			}
			return strconv.FormatBool(yesNo(n.Value) == "yes"), nil
		case "List", "Set", "Map", "Block":
			return "", bad
		}
		return strconv.Quote(n.Value), nil
	}
	return "", bad
}

// testPair is what the test has for one attribute.
type testPair struct {
	values [2]string // in Go
	fixed  string    // why both are the same
}

func (p testPair) String() string { return "{" + p.values[0] + ", " + p.values[1] + "}" }

// plan has the values of every attribute, or what is missing. An attribute without
// two values and without a reason is a gap: there is no resource without its tests.
func (f *facts) testPlan(g *generated) (map[string]testPair, error) {
	o := g.own
	var errs []error
	fail := func(format string, a ...any) {
		errs = append(errs, fmt.Errorf("%s: "+format, append([]any{o.Resource}, a...)...))
	}
	byName := map[string]genAttribute{}
	for _, a := range g.attributes {
		if a.settable() {
			byName[a.name] = a
		}
	}
	apart := map[string]bool{}
	for i, part := range o.Test.Apart {
		if strings.TrimSpace(part.Why) == "" || len(part.Values) == 0 {
			fail("test.apart: entry %d has no reason or no values", i+1)
		}
		for name := range part.Values {
			apart[name] = true
		}
	}
	for kind, names := range map[string]map[string]string{"untested": o.Test.Untested, "fixed": o.Test.Fixed, "required": o.Test.Required,
		"replaced": o.Test.Replaced, "not_reported": o.Test.NotReported, "not_imported": o.Test.NotImported} {
		for name, why := range names {
			if attribute, _, _ := strings.Cut(name, "."); byName[attribute].name == "" {
				fail("test.%s: no argument %s", kind, name)
			}
			if strings.TrimSpace(why) == "" {
				fail("test.%s: no reason for %s", kind, name)
			}
		}
	}
	for name := range o.Test.Values {
		if byName[name].name == "" {
			fail("test.values: no argument %s", name)
		}
	}
	if o.Test.Config.HCL != "" && o.Test.Config.Why == "" {
		fail("test.config: no reason")
	}

	plan := map[string]testPair{}
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		a := byName[name]
		own, given := o.Test.Values[name]
		pair := testPair{fixed: o.Test.Fixed[name]}
		untested := o.Test.Untested[name] != ""
		switch {
		case given && untested:
			fail("test: %s has values and is untested", name)
			continue
		case given:
			var err error
			if pair, err = f.ownPair(o, a, own); err != nil {
				fail("test.values: %s: %w", name, err)
				continue
			}
		case untested || apart[name] || name == "place_before":
			continue
		case a.values != [2]string{}:
			pair.values = a.values
			if a.fixed {
				pair.fixed = o.Careful[name].Why
			}
			// The second is removed again: with the default nobody would see that.
			if fresh := f.freshValue(o.Menu, a.arg); fresh != "" && goPlain(pair.values[1]) == fresh && goPlain(pair.values[0]) != fresh {
				pair.values[0], pair.values[1] = pair.values[1], pair.values[0]
			}
		default:
			fail("gap: test.values: two values for %s, or a reason in test.untested", name)
			continue
		}
		switch same := pair.values[0] == pair.values[1]; {
		case same && pair.fixed == "":
			fail("test: %s has the same value twice: another one, or a reason in test.fixed", name)
		case !same && pair.fixed != "":
			fail("test: %s is fixed and has two values", name)
		}
		plan[name] = pair
	}
	return plan, errors.Join(errs...)
}

// ownPair checks two values of the own part against careful and the ranges.
func (f *facts) ownPair(o *ownPart, a genAttribute, own ownPair) (testPair, error) {
	pair := testPair{fixed: o.Test.Fixed[a.name]}
	for i := range own {
		v, err := goValue(&own[i], a.kind)
		if err != nil {
			return pair, err
		}
		if err := o.safeInTest(a.name, own[i].Value, own[i].Kind == yaml.ScalarNode, nil); err != nil {
			return pair, err
		}
		pair.values[i] = v
	}
	if fresh := f.freshValue(o.Menu, a.arg); fresh != "" && goPlain(pair.values[1]) == fresh && goPlain(pair.values[0]) != fresh {
		return pair, fmt.Errorf("%s is the default, and the second value is the one that the test removes: put it first", own[1].Value)
	}
	return pair, nil
}

// safeInTest refuses a value that the own part calls careful. with are the other
// values of the item.
func (o *ownPart) safeInTest(name, v string, scalar bool, with map[string]yaml.Node) error {
	c, ok := o.Careful[name]
	if !ok || !scalar {
		return nil
	}
	off := func(n yaml.Node) bool { return n.Kind == yaml.ScalarNode && yesNo(n.Value) == "yes" }
	always := o.Test.Values["disabled"]
	disabled := off(with["disabled"]) || off(always[0]) && off(always[1])
	if !c.allows(v, disabled) {
		return fmt.Errorf("careful does not allow %s", v)
	}
	return nil
}

// freshValue is what a new item has, where the probe measured it.
func (f *facts) freshValue(menu, arg string) string {
	for _, v := range slices.Backward(slices.Sorted(maps.Keys(f.cleared))) {
		if b := f.cleared[v][menu+" "+arg]; len(b.New) > 0 && b.New[0] != "-" && !slices.ContainsFunc(b.New, func(n string) bool { return n != b.New[0] }) {
			return yesNo(b.New[0])
		}
	}
	return ""
}

// goPlain is a value in Go as RouterOS has it.
func goPlain(v string) string {
	if s, err := strconv.Unquote(v); err == nil {
		v = s
	}
	return yesNo(v)
}

func (a genAttribute) settable() bool { return a.kind != "" }

func (a genAttribute) required() bool {
	return a.helper != "" && strings.HasPrefix(a.helper, "KeyName:") ||
		slices.ContainsFunc(a.fields, func(f field) bool { return f.name == "Required" })
}

// whyOf writes exceptions by reason.
func whyOf(name string, names map[string]string) string {
	if len(names) == 0 {
		return ""
	}
	byWhy := map[string][]string{}
	for attribute, why := range names {
		why = strings.TrimSpace(why)
		byWhy[why] = append(byWhy[why], attribute)
	}
	var b strings.Builder
	b.WriteString(name + ": why{\n")
	for _, why := range slices.Sorted(maps.Keys(byWhy)) {
		slices.Sort(byWhy[why])
		fmt.Fprintf(&b, "%s: {%s},\n", goText(why), goWords(byWhy[why]))
	}
	return b.String() + "},\n"
}

// testData is the whole test of a resource: the data and the functions.
func (f *facts) testData(g *generated) ([]byte, error) {
	plan, err := f.testPlan(g)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	o, t := g.own, g.own.Test
	fmt.Fprintf(&b, generatedMark+"resources/%s.yaml; DO NOT EDIT.\n\npackage routeros\n\nimport \"testing\"\n\n", o.Resource)
	data := func(name string, values map[string]string) {
		fmt.Fprintf(&b, "var %s = lifecycle{\nresource: %q,\npath: %q,\n", name, o.Resource, o.Menu)
		if !g.info.has("add") {
			b.WriteString("settings: true,\n")
		}
		var needs []string
		for _, n := range [][2]string{{"since", g.since}, {"pkg", o.Needs.Package}, {"arch", o.Needs.Arch},
			{"deviceMode", o.Needs.DeviceMode}, {"hardware", o.Needs.Hardware}, {"item", o.Needs.Item}, {"menu", o.Needs.Menu}} {
			if n[1] != "" {
				needs = append(needs, fmt.Sprintf("%s: %q", n[0], n[1]))
			}
		}
		if len(needs) > 0 {
			b.WriteString("needs: needs{" + strings.Join(needs, ", ") + "},\n")
		}
		b.WriteString("values: map[string]pair{\n")
		for _, k := range slices.Sorted(maps.Keys(values)) {
			fmt.Fprintf(&b, "%q: %s,\n", k, values[k])
		}
		b.WriteString("},\n}\n")
	}
	run := func(function, data, own string) {
		if own != "" {
			own = ", lifecycleOwn{\n" + own + "}"
		}
		fmt.Fprintf(&b, "\nfunc %s(t *testing.T) { testLifecycle(t, %s%s) }\n\n", function, data, own)
	}
	config := ""
	if t.Config.HCL != "" {
		if strings.Contains(t.Config.HCL, "`") {
			return nil, fmt.Errorf("%s: test.config: a ` in it", o.Resource)
		}
		config = fmt.Sprintf("config: ownConfig{why: %s, hcl: `\n%s\n`},\n", goText(t.Config.Why), strings.TrimSpace(t.Config.HCL))
	}

	values, fixed, untested := map[string]string{}, map[string]string{}, maps.Clone(t.Untested)
	if untested == nil {
		untested = map[string]string{}
	}
	for name, p := range plan {
		values[name] = p.String()
		if p.fixed != "" {
			fixed[name] = p.fixed
		}
	}
	for _, a := range g.attributes {
		if _, ok := plan[a.name]; ok || !a.settable() || untested[a.name] != "" || a.name == "place_before" {
			continue // The test has a step for the order.
		}
		untested[a.name] = "it does not go together with the others: it has a test of its own"
	}
	basic := whyOf("untested", untested) + whyOf("fixed", fixed) + whyOf("required", t.Required) + whyOf("replaced", t.Replaced) +
		whyOf("notReported", t.NotReported) + whyOf("notImported", t.NotImported)
	if len(t.Skip) > 0 {
		basic += "skip: map[lifecycleStep]string{\n"
		for _, step := range slices.Sorted(maps.Keys(t.Skip)) {
			basic += fmt.Sprintf("%q: %s,\n", step, goText(t.Skip[step]))
		}
		basic += "},\n"
	}
	calls := func(name string, calls []ownCall) string {
		if len(calls) == 0 {
			return ""
		}
		out := name + ": []ownFunc{\n"
		for _, c := range calls {
			out += fmt.Sprintf("{why: %s, run: %s},\n", goText(c.Why), c.Func)
		}
		return out + "},\n"
	}
	steps := ""
	for i, s := range t.BeforeImport {
		text := ""
		for _, name := range slices.Sorted(maps.Keys(s.Values)) {
			a, ok := g.attribute(name)
			n := s.Values[name]
			if !ok {
				return nil, fmt.Errorf("%s: test.before_import: step %d: no argument %s", o.Resource, i+1, name)
			}
			v := "nil"
			if n.Tag != "!!null" {
				if v, err = goValue(&n, a.kind); err == nil {
					err = o.safeInTest(name, n.Value, n.Kind == yaml.ScalarNode, s.Values)
				}
				if err != nil {
					return nil, fmt.Errorf("%s: test.before_import: step %d: %s: %w", o.Resource, i+1, name, err)
				}
			}
			text += fmt.Sprintf("%q: %s,\n", name, v)
		}
		steps += "{\nwhy: " + goText(s.Why) + ",\n"
		if text != "" {
			steps += "values: map[string]any{\n" + text + "},\n"
		}
		if s.Replaced {
			steps += "replaced: true,\n"
		}
		if s.Check != "" {
			steps += "check: " + s.Check + ",\n"
		}
		steps += "},\n"
	}
	if steps != "" {
		steps = "beforeImport: []ownStep{\n" + steps + "},\n"
	}
	name := strings.TrimPrefix(o.lifecycleName(), "lifecycle")
	data(o.lifecycleName(), values)
	run("TestAcc"+name+"Test_basic", o.lifecycleName(), config+basic+calls("before", t.Before)+steps+calls("after", t.After))

	for i, part := range t.Apart {
		values, fixed, others := map[string]string{}, map[string]string{}, []string{}
		for _, a := range g.attributes {
			if !a.settable() || a.name == "place_before" {
				continue
			}
			own, given := part.Values[a.name]
			with, needed := part.With[a.name]
			switch {
			case given && needed:
				return nil, fmt.Errorf("%s: test.apart: entry %d: %s is in with and in values", o.Resource, i+1, a.name)
			case given:
				for j := range own {
					err := o.safeInTest(a.name, own[j].Value, own[j].Kind == yaml.ScalarNode, part.With)
					if err != nil {
						return nil, fmt.Errorf("%s: test.apart: entry %d: %s: %w", o.Resource, i+1, a.name, err)
					}
				}
				one, err1 := goValue(&own[0], a.kind)
				two, err2 := goValue(&own[1], a.kind)
				if err := errors.Join(err1, err2); err != nil {
					return nil, fmt.Errorf("%s: test.apart: entry %d: %s: %w", o.Resource, i+1, a.name, err)
				}
				values[a.name] = "{" + one + ", " + two + "}"
			case needed:
				v, err := goValue(&with, a.kind)
				if err == nil {
					err = o.safeInTest(a.name, with.Value, with.Kind == yaml.ScalarNode, part.With)
				}
				if err != nil {
					return nil, fmt.Errorf("%s: test.apart: entry %d: %s: %w", o.Resource, i+1, a.name, err)
				}
				values[a.name], fixed[a.name] = "{"+v+", "+v+"}", part.Why
			case a.required() || t.Required[a.name] != "":
				p, ok := plan[a.name]
				if !ok {
					return nil, fmt.Errorf("%s: test.apart: entry %d: a value of %s, which add requires", o.Resource, i+1, a.name)
				}
				values[a.name], fixed[a.name] = "{"+p.values[0]+", "+p.values[0]+"}", "add requires it"
			default:
				others = append(others, a.name)
			}
		}
		for _, name := range slices.Concat(slices.Collect(maps.Keys(part.With)), slices.Collect(maps.Keys(part.Values))) {
			if values[name] == "" {
				return nil, fmt.Errorf("%s: test.apart: entry %d: no argument %s", o.Resource, i+1, name)
			}
		}
		untested := map[string]string{}
		for _, other := range others {
			untested[other] = "in the other tests of the resource"
		}
		varName := fmt.Sprintf("%sApart%d", o.lifecycleName(), i+1)
		fmt.Fprintf(&b, "// %s\n", strings.ReplaceAll(strings.TrimSpace(part.Why), "\n", " "))
		data(varName, values)
		run(fmt.Sprintf("TestAcc%sTest_apart%d", name, i+1), varName, config+whyOf("untested", untested)+whyOf("fixed", fixed))
	}
	return format.Source([]byte(b.String()))
}

func (g *generated) attribute(name string) (genAttribute, bool) {
	i := slices.IndexFunc(g.attributes, func(a genAttribute) bool { return a.name == name })
	if i < 0 {
		return genAttribute{}, false
	}
	return g.attributes[i], true
}
