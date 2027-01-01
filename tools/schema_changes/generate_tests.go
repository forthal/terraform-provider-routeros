package main

import (
	"cmp"
	"errors"
	"fmt"
	"go/format"
	"go/token"
	"maps"
	"regexp"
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
	// {object: menu} stands for two items of objects.yaml.
	Values map[string]ownPair `yaml:"values"`
	// From has other values for a release and the newer ones.
	From []ownFrom `yaml:"from"`
	// Spelled is another way to write the second value: the plan is empty then.
	Spelled map[string]ownSpelling `yaml:"spelled"`
	// Defaults are what RouterOS shows after an unset, where it shows a default then.
	Defaults map[string]ownSpelling `yaml:"defaults"`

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
	// NextTo are the arguments that RouterOS takes one only together with, in the same write, for the
	// test of what clears it. The probe sets with= of samples.txt before it, which RouterOS refuses then.
	NextTo map[string]map[string]string `yaml:"next_to"`

	Before       []ownCall `yaml:"before"`
	BeforeImport []ownStep `yaml:"before_import"`
	After        []ownCall `yaml:"after"`
}

// lifecycleSteps are the steps that skip can name, as in the common test.
var lifecycleSteps = []string{"minimal", "update", "drift", "several", "import", "import by name", "left out"}

type ownApart struct {
	Why    string               `yaml:"why"`
	With   map[string]yaml.Node `yaml:"with"` // what the values need next to them
	Values map[string]ownPair   `yaml:"values"`
}

type ownFrom struct {
	Release string             `yaml:"release"`
	Why     string             `yaml:"why"`
	Values  map[string]ownPair `yaml:"values"`
}

type ownSpelling struct {
	As  yaml.Node `yaml:"as"`
	Why string    `yaml:"why"`
}

// apartTest is a test of values that cannot be in one item with the others.
type apartTest struct {
	why    string
	with   map[string]string // in Go
	values map[string]testPair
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
	if menu, _, ok := objectOf(n); ok && len(n.Content) == 2 { // for a list: withObjects
		p[0], p[1] = objectNode(menu, "a"), objectNode(menu, "b")
		return nil
	}
	if n.Kind != yaml.SequenceNode || len(n.Content) != 2 {
		return fmt.Errorf("line %d: a value for the creation and one for the change: [one, two]", n.Line)
	}
	p[0], p[1] = *n.Content[0], *n.Content[1]
	return nil
}

// goValue is a value of the own part in Go, for an attribute of this type: a text,
// a number, yes or no, a list, a map, {ref: expression, is: value}, also in a list, or
// {lookup: function, offline: value}. {object: menu} is a ref by now: withObjects.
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
			if err := checkRef(keys["ref"]); err != nil {
				return "", err
			}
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
		var words, expressions []string
		refs := false
		for _, c := range n.Content {
			if c.Kind == yaml.MappingNode && len(c.Content) == 4 && c.Content[0].Value == "ref" && c.Content[2].Value == "is" {
				refs = true
				if err := checkRef(c.Content[1]); err != nil {
					return "", err
				}
				expressions = append(expressions, c.Content[1].Value)
				words = append(words, c.Content[3].Value)
				continue
			}
			if c.Kind != yaml.ScalarNode {
				return "", bad
			}
			words = append(words, c.Value)
			expressions = append(expressions, strconv.Quote(c.Value))
		}
		if refs {
			return fmt.Sprintf("ref{%q, %q}", "["+strings.Join(expressions, ", ")+"]", strings.Join(words, ",")), nil
		}
		return "[]string{" + goWords(words) + "}", nil
	case yaml.ScalarNode:
		if kind == "" { // a field of a block or a map
			kind = map[string]string{"!!int": "Int", "!!bool": "Bool"}[n.Tag]
		}
		switch kind {
		case "Int", "Float":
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

// checkRef refuses a literal: the test compares with "is", and sends the literal.
func checkRef(n *yaml.Node) error {
	if !strings.Contains(regexp.MustCompile(`"([^"$]|\$[^{])*"`).ReplaceAllString(n.Value, ""), ".") {
		return fmt.Errorf("line %d: ref: %s is no attribute of another resource", n.Line, n.Value)
	}
	return nil
}

// testPair is what the test has for one attribute.
type testPair struct {
	values [2]string // in Go
	fixed  string    // why both are the same
}

func (p testPair) String() string { return "{" + p.values[0] + ", " + p.values[1] + "}" }

// testPlan has the values of every attribute, or what is missing. An attribute without
// two values and without a reason is a gap: there is no resource without its tests.
// The second result are the values that need a test of their own.
func (f *facts) testPlan(g *generated) (map[string]testPair, []apartTest, error) {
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
	for _, step := range slices.Sorted(maps.Keys(o.Test.Skip)) {
		if !slices.Contains(lifecycleSteps, step) {
			fail("test.skip: no step %q, only %s", step, strings.Join(lifecycleSteps, ", "))
		}
		if strings.TrimSpace(o.Test.Skip[step]) == "" {
			fail("test.skip: no reason for %s", step)
		}
	}
	for where, calls := range map[string][]ownCall{"before": o.Test.Before, "after": o.Test.After} {
		for i, c := range calls {
			if strings.TrimSpace(c.Why) == "" || !token.IsIdentifier(c.Func) {
				fail("test.%s: entry %d: why, and func: the name of a function in the own test file", where, i+1)
			}
		}
	}
	for i, s := range o.Test.BeforeImport {
		if strings.TrimSpace(s.Why) == "" {
			fail("test.before_import: no reason for step %d", i+1)
		}
		if len(s.Values) == 0 && s.Check == "" {
			fail("test.before_import: step %d has neither values nor a check", i+1)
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

	plan, safe := map[string]testPair{}, o.safe()
	for _, name := range slices.Sorted(maps.Keys(byName)) {
		a := byName[name]
		for _, field := range a.block {
			made := field.values != [2]string{} && len(o.Test.Values[name][0].Content) == 0
			if field.settable() && !made && !inBlock(o.Test.Values[name], field.name) && o.Test.Untested[name+"."+field.name] == "" && !apart[name] {
				fail("gap: test.values: two values for %s.%s, or a reason in test.untested", name, field.name)
			}
		}
		if a.required() && o.Test.Untested[name] != "" {
			fail("gap: test.values: a value of %s, which is required", name)
			continue
		}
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
		case o.neverWritten(name) && !a.required():
			continue // testData says why.
		case a.values != [2]string{}:
			pair.values = a.values
			if a.fixed {
				pair.fixed = safe[name].Why
			}
			// The second is removed again: with the default nobody would see that.
			if fresh := f.freshValue(o.Menu, a.arg); fresh != "" && goPlain(pair.values[1]) == fresh && goPlain(pair.values[0]) != fresh {
				pair.values[0], pair.values[1] = pair.values[1], pair.values[0]
			}
		default:
			fail("gap: test.values: two values for %s ({object: menu} for two items of another menu), or a reason in test.untested", name)
			continue
		}
		if name == o.Adopted.By && !o.makes() && pair.values[0] == pair.values[1] && pair.fixed == "" {
			pair.fixed = "it says which item it is"
		}
		if name == o.Adopted.By && !o.makes() && pair.values[0] != pair.values[1] {
			fail("test.values: %s says which item it is: the same value twice, as the test puts back only that item", name)
			continue
		}
		switch same := pair.values[0] == pair.values[1]; {
		case same && pair.fixed == "":
			fail("test: %s has the same value twice: another one, or a reason in test.fixed", name)
		case !same && pair.fixed != "":
			fail("test: %s is fixed and has two values", name)
		}
		if o.Needs.Hardware == "" && f.onlyOnHardware(o.Menu, a.arg) {
			fail("gap: test.untested: %s: only a real router has it, and the tests run on virtual ones", name)
		}
		plan[name] = pair
	}
	alone, err := f.aloneValues(g, plan)
	return plan, alone, errors.Join(append(errs, err, g.sameFamily("test", plan))...)
}

// onlyOnHardware tells whether a real router has the argument and no virtual one, in a
// menu that the virtual ones have, too.
func (f *facts) onlyOnHardware(menu, arg string) bool {
	menuThere, real := false, false
	for release, args := range f.args {
		has := slices.Contains(args[menu], arg)
		switch _, name, _ := strings.Cut(release, "-"); {
		case hardwareBoards[name] != "":
			real = real || has
		case has:
			return false
		default:
			menuThere = menuThere || len(args[menu]) > 0
		}
	}
	return menuThere && real
}

// hasValues tells whether one of the tests sets the attribute.
func hasValues(plan map[string]testPair, apart []apartTest, name string) bool {
	_, ok := plan[name]
	return ok || slices.ContainsFunc(apart, func(p apartTest) bool { return p.values[name] != testPair{} || p.with[name] != "" })
}

// inBlock tells whether one of the two values of a block has the field.
func inBlock(pair ownPair, name string) bool {
	return slices.ContainsFunc(pair[:], func(n yaml.Node) bool {
		return n.Kind == yaml.MappingNode && slices.ContainsFunc(n.Content, func(c *yaml.Node) bool { return c.Value == name })
	})
}

// ownPair checks two values of the own part against the type and the default.
func (f *facts) ownPair(o *ownPart, a genAttribute, own ownPair) (testPair, error) {
	pair := testPair{fixed: o.Test.Fixed[a.name]}
	for i := range own {
		v, err := goValue(&own[i], a.kind)
		if err != nil {
			return pair, err
		}
		pair.values[i] = v
	}
	if fresh := f.freshValue(o.Menu, a.arg); fresh != "" && goPlain(pair.values[1]) == fresh && goPlain(pair.values[0]) != fresh {
		return pair, fmt.Errorf("%s is the default, and the second value is the one that the test removes: put it first", own[1].Value)
	}
	return pair, nil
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
	g, err := f.withObjects(g)
	if err != nil {
		return nil, err
	}
	plan, alone, err := f.testPlan(g)
	if err != nil {
		return nil, err
	}
	apart, err := f.apartTests(g)
	if err != nil {
		return nil, err
	}
	apart = append(apart, alone...)
	if err := errors.Join(f.checkSpelled(g, plan)...); err != nil {
		return nil, err
	}
	releases, err := f.testReleases(g, plan)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	o, t := g.own, g.own.Test
	t.Required = maps.Clone(t.Required)
	t.Replaced, t.NotReported, t.Skip = maps.Clone(t.Replaced), maps.Clone(t.NotReported), maps.Clone(t.Skip)
	add := func(to *map[string]string, name, why string) {
		if (*to)[name] == "" {
			if *to == nil {
				*to = map[string]string{}
			}
			(*to)[name] = why
		}
	}
	for _, a := range g.attributes {
		if a.settable() && a.replaces() && hasValues(plan, apart, a.name) {
			add(&t.Replaced, a.name, cmp.Or(o.Replaced[a.name], "the schema has ForceNew"))
		}
	}
	for _, name := range g.refused {
		if !hasValues(plan, apart, name) {
			return nil, fmt.Errorf("%s: test.values: %s needs values: %s", o.Resource, name, refusedWithout)
		}
		add(&t.Required, name, refusedWithout+" The schema has always had it as optional.")
	}
	for name, why := range o.NotShown {
		if hasValues(plan, apart, name) {
			add(&t.NotReported, name, why)
		}
	}
	for _, c := range o.Extra {
		if c.Set == "Importer" && (c.To == "" || strings.Contains(c.To, "schema.ImportStatePassthroughContext")) {
			add(&t.Skip, "import by name", c.Why)
			if c.To == "" {
				add(&t.Skip, "import", c.Why)
			}
		}
	}
	fmt.Fprintf(&b, generatedMark+"resources/%s.yaml; DO NOT EDIT.\n\npackage routeros\n\nimport \"testing\"\n\n", o.Resource)
	data := func(name string, values map[string]string) {
		fmt.Fprintf(&b, "var %s = lifecycle{\nresource: %q,\npath: %q,\n", name, o.Resource, o.Menu)
		if !g.info.has("add") && !o.makes() {
			b.WriteString("settings: true,\n")
		}
		if _, ok := plan[o.Adopted.By]; ok && o.Adopted.By != "" && !o.makes() {
			fmt.Fprintf(&b, "by: %q,\n", o.Adopted.By)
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
		if o.neverWritten(a.name) {
			untested[a.name] = "No value is safe: " + o.safe()[a.name].Why + "."
			continue
		}
		untested[a.name] = "it does not go together with the others: it has a test of its own"
	}
	inPlan := stepValues{}
	for name, p := range plan {
		inPlan[name] = p.values[:]
	}
	required, err := o.neededBy("test.values", inPlan, fixed, t.Required)
	if err != nil {
		return nil, err
	}
	basic := whyOf("untested", untested) + whyOf("fixed", fixed) + whyOf("required", required) + whyOf("replaced", t.Replaced) +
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
	levels := o.testLevels(f, g, plan)
	for _, l := range levels {
		if err := o.safeSteps(l.where, l.steps); err != nil {
			return nil, err
		}
	}
	steps := ""
	for i, s := range t.BeforeImport {
		text, set := "", map[string]string{}
		for _, name := range slices.Sorted(maps.Keys(s.Values)) {
			a, ok := g.attribute(name)
			n := s.Values[name]
			if !ok {
				return nil, fmt.Errorf("%s: test.before_import: step %d: no argument %s", o.Resource, i+1, name)
			}
			v := "nil"
			if n.Tag != "!!null" {
				if v, err = goValue(&n, a.kind); err != nil {
					return nil, fmt.Errorf("%s: test.before_import: step %d: %s: %w", o.Resource, i+1, name, err)
				}
			}
			set[name] = v
			text += fmt.Sprintf("%q: %s,\n", name, v)
		}
		for _, l := range levels { // the second values, with these
			body := stepValues{}
			for name, p := range l.plan {
				body[name] = []string{p.values[1]}
			}
			for name, v := range set {
				if body[name] = []string{v}; v == "nil" {
					delete(body, name)
				}
			}
			if err := o.safeSteps(fmt.Sprintf("test.before_import: step %d", i+1), body); err != nil {
				return nil, err
			}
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
	run("TestAcc"+name+"Test_basic", o.lifecycleName(), config+releases+basic+calls("before", t.Before)+steps+calls("after", t.After))

	for i, part := range apart {
		values, fixed, others := map[string]string{}, map[string]string{}, map[string]string{}
		inSteps := stepValues{}
		for _, a := range g.attributes {
			if !a.settable() || a.name == "place_before" {
				continue
			}
			p, given := part.values[a.name]
			with, needed := part.with[a.name]
			switch {
			case given:
				values[a.name], inSteps[a.name] = p.String(), p.values[:]
				if p.values[0] == p.values[1] {
					fixed[a.name] = cmp.Or(p.fixed, part.why)
				}
			case needed:
				values[a.name], fixed[a.name], inSteps[a.name] = "{"+with+", "+with+"}", part.why, []string{with}
			case a.required() || t.Required[a.name] != "":
				p, ok := plan[a.name]
				if !ok {
					return nil, fmt.Errorf("%s: test.apart: entry %d: a value of %s, which add requires", o.Resource, i+1, a.name)
				}
				values[a.name], fixed[a.name], inSteps[a.name] = "{"+p.values[0]+", "+p.values[0]+"}", "add requires it", p.values[:1]
			case a.name == "disabled" && plan["disabled"].fixed != "":
				values[a.name], fixed[a.name], inSteps[a.name] = plan[a.name].String(), plan[a.name].fixed, []string{plan[a.name].values[0]}
			default:
				others[a.name] = "in the other tests of the resource"
			}
		}
		if err := o.safeSteps(fmt.Sprintf("test.apart: entry %d", i+1), inSteps); err != nil {
			return nil, err
		}
		only := func(names map[string]string) map[string]string {
			out := maps.Clone(names)
			maps.DeleteFunc(out, func(name, _ string) bool { return values[name] == "" })
			return out
		}
		required, err := o.neededBy(fmt.Sprintf("test.apart: entry %d", i+1), inSteps, fixed, only(t.Required))
		if err != nil {
			return nil, err
		}
		varName := fmt.Sprintf("%sApart%d", o.lifecycleName(), i+1)
		fmt.Fprintf(&b, "// %s\n", strings.ReplaceAll(strings.TrimSpace(part.why), "\n", " "))
		data(varName, values)
		run(fmt.Sprintf("TestAcc%sTest_apart%d", name, i+1), varName, config+whyOf("untested", others)+whyOf("fixed", fixed)+
			whyOf("required", required)+whyOf("replaced", only(t.Replaced))+whyOf("notReported", only(t.NotReported))+
			whyOf("notImported", only(t.NotImported)))
	}
	return format.Source([]byte(b.String()))
}

// neededWith are the values that RouterOS refuses without another attribute, also
// when the test leaves out what is optional ("no target chain specified").
var neededWith = []struct{ name, value, needs string }{{"action", "jump", "jump_target"}}

// neededBy adds to required what a value of this test needs next to it.
func (o *ownPart) neededBy(where string, values stepValues, fixed, required map[string]string) (map[string]string, error) {
	out := maps.Clone(required)
	maps.DeleteFunc(out, func(name, _ string) bool { return fixed[name] != "" }) // It is in every step anyway.
	for _, n := range neededWith {
		if !slices.Contains(values[n.name], strconv.Quote(n.value)) {
			continue
		}
		if len(values[n.needs]) == 0 {
			return nil, fmt.Errorf("%s: %s: RouterOS refuses %s = %s without %s: a value of it", o.Resource, where, n.name, n.value, n.needs)
		}
		if fixed[n.needs] != "" || out[n.needs] != "" { // It is in every step anyway.
			continue
		}
		if out == nil {
			out = map[string]string{}
		}
		out[n.needs] = fmt.Sprintf("RouterOS refuses %s = %s without it", n.name, n.value)
	}
	return out, nil
}

// testLevel is what the test of the whole item has from a release on.
type testLevel struct {
	where string
	plan  map[string]testPair
	steps stepValues
}

// testLevels are the values of the oldest release, and of each entry of from: the
// ones before it still hold.
func (o *ownPart) testLevels(f *facts, g *generated, plan map[string]testPair) []testLevel {
	levels := []testLevel{{"test.values", plan, stepValues{}.add(plan)}}
	for _, r := range o.Test.From {
		all := maps.Clone(levels[len(levels)-1].plan)
		for name, own := range r.Values {
			if a, ok := g.attribute(name); ok {
				if p, err := f.ownPair(o, a, own); err == nil { // else testReleases says so
					all[name] = p
				}
			}
		}
		levels = append(levels, testLevel{"test.from " + r.Release, all, stepValues{}.add(all)})
	}
	for _, l := range levels {
		for name, s := range o.Test.Spelled {
			if a, ok := g.attribute(name); ok {
				if v, err := goValue(&s.As, a.kind); err == nil {
					l.steps[name] = append(l.steps[name], v)
				}
			}
		}
	}
	return levels
}

// neverWritten tells whether no value of an attribute is safe.
func (o *ownPart) neverWritten(name string) bool {
	c, ok := o.safe()[name]
	return ok && len(c.Only) == 0
}

// apartTests are those that the own part asks for.
func (f *facts) apartTests(g *generated) ([]apartTest, error) {
	o := g.own
	var out []apartTest
	var errs []error
	for i, part := range o.Test.Apart {
		fail := func(name string, err error) {
			errs = append(errs, fmt.Errorf("%s: test.apart: entry %d: %s: %w", o.Resource, i+1, name, err))
		}
		test := apartTest{why: part.Why, with: map[string]string{}, values: map[string]testPair{}}
		settable := func(name string) (genAttribute, bool) {
			a, ok := g.attribute(name)
			if ok = ok && a.settable() && name != "place_before"; !ok {
				fail(name, errors.New("no such argument"))
			}
			return a, ok
		}
		for _, name := range slices.Sorted(maps.Keys(part.With)) {
			n := part.With[name]
			if a, ok := settable(name); ok {
				v, err := goValue(&n, a.kind)
				if err != nil {
					fail(name, err)
				}
				test.with[name] = v
			}
		}
		for _, name := range slices.Sorted(maps.Keys(part.Values)) {
			own := part.Values[name]
			a, ok := settable(name)
			if !ok {
				continue
			}
			if test.with[name] != "" {
				fail(name, errors.New("in with and in values"))
			}
			var p testPair
			for j := range own {
				v, err := goValue(&own[j], a.kind)
				if err != nil {
					fail(name, err)
				}
				p.values[j] = v
			}
			test.values[name] = p
		}
		all := maps.Clone(test.values)
		for name, v := range test.with {
			all[name] = testPair{values: [2]string{v, v}}
		}
		if err := g.sameFamily(fmt.Sprintf("test.apart: entry %d", i+1), all); err != nil {
			errs = append(errs, err)
		}
		out = append(out, test)
	}
	return out, errors.Join(errs...)
}

// testReleases has the values of newer releases, and the other spellings.
func (f *facts) testReleases(g *generated, plan map[string]testPair) (string, error) {
	o := g.own
	var errs []error
	fail := func(format string, a ...any) {
		errs = append(errs, fmt.Errorf("%s: "+format, append([]any{o.Resource}, a...)...))
	}
	in := func(key, name string) (genAttribute, bool) {
		a, ok := g.attribute(name)
		if _, planned := plan[name]; !ok || !planned {
			fail("%s: %s has no values in the test of the whole item", key, name)
			return a, false
		}
		return a, true
	}
	out := ""
	for i, r := range o.Test.From {
		if !regexp.MustCompile(`^\d+\.\d+(\.\d+)?$`).MatchString(r.Release) || strings.TrimSpace(r.Why) == "" || len(r.Values) == 0 {
			fail("test.from: entry %d needs release, why and values", i+1)
		}
		out += fmt.Sprintf("{release: %q, why: %s, values: map[string]pair{\n", r.Release, goText(r.Why))
		all := maps.Clone(plan)
		for _, name := range slices.Sorted(maps.Keys(r.Values)) {
			if a, ok := in("test.from", name); ok {
				p, err := f.ownPair(o, a, r.Values[name])
				if err != nil {
					fail("test.from: %s: %w", name, err)
				}
				all[name] = p
				out += fmt.Sprintf("%q: %s,\n", name, p)
			}
		}
		if err := g.sameFamily("test.from", all); err != nil {
			errs = append(errs, err)
		}
		out += "}},\n"
	}
	if out != "" {
		out = "from: []ownFrom{\n" + out + "},\n"
	}
	spelled := ""
	for _, name := range slices.Sorted(maps.Keys(o.Test.Spelled)) {
		s := o.Test.Spelled[name]
		if strings.TrimSpace(s.Why) == "" {
			fail("test.spelled: no reason for %s", name)
		}
		if a, ok := in("test.spelled", name); ok {
			v, err := goValue(&s.As, a.kind)
			if err != nil {
				fail("test.spelled: %s: %w", name, err)
			}
			spelled += fmt.Sprintf("%q: {as: %s, why: %s},\n", name, v, goText(s.Why))
		}
	}
	if spelled != "" {
		out += "spelled: map[string]ownSpelling{\n" + spelled + "},\n"
	}
	defaults := ""
	for _, name := range slices.Sorted(maps.Keys(o.Test.Defaults)) {
		s := o.Test.Defaults[name]
		if strings.TrimSpace(s.Why) == "" {
			fail("test.defaults: no reason for %s", name)
		}
		if a, ok := in("test.defaults", name); ok {
			v, err := goValue(&s.As, a.kind)
			if err != nil {
				fail("test.defaults: %s: %w", name, err)
			}
			if !a.clear.unset {
				fail("test.defaults: %s: a removal is no unset: leave it out", name)
			}
			defaults += fmt.Sprintf("%q: {as: %s, why: %s},\n", name, v, goText(s.Why))
		}
	}
	if defaults != "" {
		out += "defaults: map[string]ownSpelling{\n" + defaults + "},\n"
	}
	return out, errors.Join(errs...)
}

func (g *generated) attribute(name string) (genAttribute, bool) {
	i := slices.IndexFunc(g.attributes, func(a genAttribute) bool { return a.name == name })
	if i < 0 {
		return genAttribute{}, false
	}
	return g.attributes[i], true
}
