package main

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"gopkg.in/yaml.v3"

	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// The converter writes the start of an own part (ADR-0007) for each existing
// resource with plain functions: `careful`, `setup` and `test`. The rest of an own
// part follows from the schema and the source, not from here.

// target is a menu that needs= names, in Terraform.
type target struct {
	What string `yaml:"what"`
	Ref  string `yaml:"ref"`
	Is   string `yaml:"is"` // what Ref is, if not lifecycle-@
	HCL  string `yaml:"hcl"`
}

// carefulRule is an argument that can restart, reset or lock out a router.
type carefulRule struct {
	Only     []string `yaml:"only,flow"`
	Disabled []string `yaml:"disabled,flow,omitempty"`
	Why      string   `yaml:"why"`
}

// extraTest is what no other file says about the test of a resource.
type extraTest struct {
	Config       string               `yaml:"config"` // menus of ../objects.yaml, with a space between
	Values       map[string]yaml.Node `yaml:"values"`
	Untested     map[string]string    `yaml:"untested"`
	Fixed        map[string]string    `yaml:"fixed"`
	Required     map[string]string    `yaml:"required"`
	Replaced     map[string]string    `yaml:"replaced"`
	NotReported  map[string]string    `yaml:"not_reported"`
	NotImported  map[string]string    `yaml:"not_imported"`
	Skip         map[string]string    `yaml:"skip"`
	Before       yaml.Node            `yaml:"before"`
	BeforeImport yaml.Node            `yaml:"before_import"`
}

type converter struct {
	data     *testData
	targets  map[string]target
	careful  map[string]map[string]carefulRule
	extra    map[string]extraTest
	needs    map[string]yaml.Node // by the start of a menu
	required map[string][]string  // by menu, from ../added
	common   map[string]map[string][2]*yaml.Node
}

func newConverter(root string) (*converter, error) {
	dir := filepath.Join(root, "tools", "schema_changes")
	c := &converter{required: map[string][]string{}}
	var err error
	if c.data, err = loadData(filepath.Join(dir, "test_values", "data")); err != nil {
		return nil, err
	}
	data := filepath.Join("test_values", "data")
	for file, into := range map[string]any{
		"objects.yaml":                      &c.targets, // of the generator, too
		filepath.Join(data, "careful.yaml"): &c.careful,
		filepath.Join(data, "extra.yaml"):   &c.extra,
		filepath.Join(data, "needs.yaml"):   &c.needs,
	} {
		b, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			return nil, err
		}
		d := yaml.NewDecoder(bytes.NewReader(b))
		d.KnownFields(true)
		if err := d.Decode(into); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
	}
	files, err := filepath.Glob(filepath.Join(dir, "added", "*.txt"))
	if err != nil {
		return nil, err
	}
	re := regexp.MustCompile(`(?m)^(\S+) \*(?: .*)? required=(\S+)`)
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			c.required[m[1]] = append(c.required[m[1]], strings.Split(m[2], ",")...)
		}
	}
	if c.common, err = commonValues(filepath.Join(root, "routeros")); err != nil {
		return nil, err
	}
	return c, nil
}

// commonValues reads the data of the common life cycle test, by resource.
func commonValues(dir string) (map[string]map[string][2]*yaml.Node, error) {
	files, err := filepath.Glob(filepath.Join(dir, "resource_*_lifecycle_test.go"))
	if err != nil {
		return nil, err
	}
	out := map[string]map[string][2]*yaml.Node{}
	for _, file := range files {
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			return nil, err
		}
		var bad error
		ast.Inspect(parsed, func(n ast.Node) bool {
			l, ok := n.(*ast.CompositeLit)
			if !ok || fmt.Sprint(l.Type) != "lifecycle" {
				return true
			}
			resource, values := "", map[string][2]*yaml.Node{}
			for _, e := range l.Elts {
				kv := e.(*ast.KeyValueExpr)
				switch fmt.Sprint(kv.Key) {
				case "resource":
					resource, _ = strconv.Unquote(kv.Value.(*ast.BasicLit).Value)
				case "values":
					for _, e := range kv.Value.(*ast.CompositeLit).Elts {
						kv := e.(*ast.KeyValueExpr)
						name, _ := strconv.Unquote(kv.Key.(*ast.BasicLit).Value)
						pair := kv.Value.(*ast.CompositeLit).Elts
						one, err1 := literalNode(pair[0])
						two, err2 := literalNode(pair[1])
						bad = errors.Join(bad, err1, err2)
						values[name] = [2]*yaml.Node{one, two}
					}
				}
			}
			out[resource] = values
			return false
		})
		if bad != nil {
			return nil, fmt.Errorf("%s: %w", file, bad)
		}
	}
	return out, nil
}

// literalNode is a value of Go in YAML.
func literalNode(e ast.Expr) (*yaml.Node, error) {
	switch e := e.(type) {
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			s, err := strconv.Unquote(e.Value)
			return text(s), err
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Value: e.Value}, nil
	case *ast.UnaryExpr: // a negative number
		if n, ok := e.X.(*ast.BasicLit); ok && e.Op == token.SUB && (n.Kind == token.INT || n.Kind == token.FLOAT) {
			return &yaml.Node{Kind: yaml.ScalarNode, Value: "-" + n.Value}, nil
		}
	case *ast.Ident:
		return &yaml.Node{Kind: yaml.ScalarNode, Value: e.Name}, nil
	case *ast.CompositeLit:
		n := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
		for _, e := range e.Elts {
			if kv, ok := e.(*ast.KeyValueExpr); ok {
				n.Kind = yaml.MappingNode
				k, err := literalNode(kv.Key)
				if err != nil {
					return nil, err
				}
				n.Content = append(n.Content, k)
				e = kv.Value
			}
			v, err := literalNode(e)
			if err != nil {
				return nil, err
			}
			n.Content = append(n.Content, v)
		}
		return n, nil
	}
	return nil, fmt.Errorf("no value: %T", e)
}

func text(s string) *yaml.Node {
	n := &yaml.Node{}
	n.SetString(s)
	if s == "yes" || s == "no" { // A word here, and a bool in older YAML.
		n.Style = yaml.DoubleQuotedStyle
	}
	return n
}

func scalar(s string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Value: s} }

func mapping(flow bool) *yaml.Node {
	n := &yaml.Node{Kind: yaml.MappingNode}
	if flow {
		n.Style = yaml.FlowStyle
	}
	return n
}

func put(m *yaml.Node, key string, v *yaml.Node) { m.Content = append(m.Content, scalar(key), v) }

func sequence(v ...*yaml.Node) *yaml.Node {
	return &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle, Content: v}
}

// value is a value of RouterOS as an own part has it, for an attribute. needs are
// the menus with the item that a name can be of.
func (c *converter) value(s *schema.Schema, v string, needs []string) (*yaml.Node, error) {
	switch s.Type {
	case schema.TypeBool:
		if v != "yes" && v != "no" {
			return nil, fmt.Errorf("%q is not yes or no", v)
		}
		return scalar(strconv.FormatBool(v == "yes")), nil
	case schema.TypeInt, schema.TypeFloat:
		return scalar(v), nil
	case schema.TypeMap:
		m := mapping(true)
		for _, pair := range strings.Split(v, ";") {
			key, value, ok := strings.Cut(pair, "=")
			if !ok {
				key, value = "config", pair
			}
			n, err := c.value(&schema.Schema{Type: schema.TypeString}, value, needs)
			if err != nil {
				return nil, err
			}
			put(m, key, n)
		}
		return m, nil
	case schema.TypeList, schema.TypeSet:
		elem, ok := s.Elem.(*schema.Schema)
		if !ok {
			return nil, errors.New("a block: add it to extra.yaml")
		}
		var list []*yaml.Node
		for _, one := range strings.Split(v, ",") {
			n, err := c.value(elem, one, needs)
			if err != nil {
				return nil, err
			}
			list = append(list, n)
		}
		return sequence(list...), nil
	}
	if len(needs) > 0 && reNamed.MatchString(v) {
		t := c.targets[needs[len(needs)-1]]
		letter := reNamed.FindStringSubmatch(v)[1]
		m := mapping(true)
		put(m, "ref", text(strings.ReplaceAll(t.Ref, "@", letter)))
		put(m, "is", text(cmp.Or(strings.ReplaceAll(t.Is, "@", letter), v)))
		return m, nil
	}
	return text(v), nil
}

// selectors decide which other arguments an item can have: a value that needs one
// of them is only valid with exactly that. Of others any value does.
var selectors = map[string]bool{
	"action": true, "protocol": true, "mac-protocol": true, "ip-protocol": true, "type": true, "auth-method": true, "mode": true,
	"protocol-mode": true, "l2tp-proto-version": true, "private-algo": true, "static-algo-0": true, "static-algo-1": true,
	"static-algo-2": true, "static-algo-3": true, "static-sta-private-algo": true, "system-dns": true, "responder": true,
	"allow-fast-path": true, "use-ipsec": true, "add-default-route": true, "vlan-filtering": true,
	"transparent-proxy": true, "advertise": true, "dst-mac-address": true, "tcp-flags": true, "template": true,
}

// group is a test apart: values that need the same other values.
type group struct {
	with  map[string]string
	not   []string // left out
	lines []valueLine
}

// goesWith tells whether the values can be in one item, and adds them.
func (g *group) take(v valueLine, conflict func(a, b string) bool) bool {
	with, not := splitWith(v.With)
	if !slices.Equal(not, g.not) || g.conflicts(v.Arg, with, conflict) {
		return false
	}
	values := map[string]valueLine{}
	for _, l := range g.lines {
		values[l.Arg] = l
	}
	merged := maps.Clone(g.with)
	for k, value := range with {
		if have, ok := merged[k]; ok && have != value && selectors[k] {
			return false
		}
		if _, ok := values[k]; ok {
			if selectors[k] {
				return false
			}
			continue
		}
		merged[k] = cmp.Or(merged[k], value)
	}
	if _, ok := merged[v.Arg]; ok {
		if selectors[v.Arg] {
			return false
		}
		delete(merged, v.Arg)
	}
	g.with = merged
	g.lines = append(g.lines, v)
	return true
}

// conflicts tells whether the schema refuses the argument, or what it needs, next
// to the values of the group.
func (g *group) conflicts(arg string, with map[string]string, conflict func(a, b string) bool) bool {
	have := slices.Collect(maps.Keys(g.with))
	for _, l := range g.lines {
		have = append(have, l.Arg)
	}
	for _, a := range append(slices.Collect(maps.Keys(with)), arg) {
		if slices.ContainsFunc(have, func(b string) bool { return conflict(a, b) }) {
			return true
		}
	}
	return false
}

func splitWith(with []string) (map[string]string, []string) {
	values, not := map[string]string{}, []string(nil)
	for _, w := range with {
		if name, ok := strings.CutPrefix(w, "!"); ok {
			not = append(not, name)
			continue
		}
		k, v, _ := strings.Cut(w, "=")
		values[k] = v
	}
	return values, not
}

// split sorts the values: those of the item with everything, and the groups apart.
func split(lines []valueLine, conflict func(a, b string) bool) (all []valueLine, apart []*group) {
	main := map[string][]string{}
	for _, l := range lines {
		if len(l.With) == 0 {
			main[l.Arg] = l.Values
		}
	}
	for changed := true; changed; { // A value may need one that needs another.
		changed = false
		for _, l := range lines {
			with, not := splitWith(l.With)
			if main[l.Arg] != nil || len(not) > 0 {
				continue
			}
			fits := true
			for k, v := range with {
				values := main[k]
				peer := slices.IndexFunc(lines, func(o valueLine) bool { return o.Arg == k })
				switch {
				case selectors[k]:
					fits = fits && len(values) > 0 && !slices.ContainsFunc(values, func(o string) bool { return o != v })
				case values == nil:
					// Two that need each other go together, if nothing else stops them.
					fits = fits && peer >= 0 && !needsSelector(lines, lines[peer], main, nil)
				}
			}
			if fits {
				main[l.Arg], changed = l.Values, true
			}
		}
	}
	for _, l := range lines {
		refused := slices.ContainsFunc(all, func(o valueLine) bool { return conflict(l.Arg, o.Arg) })
		if main[l.Arg] != nil && !refused {
			all = append(all, l)
			continue
		}
		taken := slices.ContainsFunc(apart, func(g *group) bool { return g.take(l, conflict) })
		if !taken {
			g := &group{with: map[string]string{}}
			_, g.not = splitWith(l.With)
			g.take(l, conflict)
			apart = append(apart, g)
		}
	}
	return all, apart
}

func needsSelector(lines []valueLine, l valueLine, main map[string][]string, seen []string) bool {
	if slices.Contains(seen, l.Arg) {
		return false
	}
	with, not := splitWith(l.With)
	if len(not) > 0 {
		return true
	}
	for k, v := range with {
		if selectors[k] {
			if len(main[k]) == 0 || slices.ContainsFunc(main[k], func(o string) bool { return o != v }) {
				return true
			}
			continue
		}
		if i := slices.IndexFunc(lines, func(o valueLine) bool { return o.Arg == k }); i >= 0 && needsSelector(lines, lines[i], main, append(seen, l.Arg)) {
			return true
		}
	}
	return false
}

// convert writes the file of a resource.
func (c *converter) convert(name string, s map[string]*schema.Schema) ([]byte, error) {
	menu := s[routeros.MetaResourcePath].Default.(string)
	extra := c.extra[name]
	arg := argOf(s, menu)
	attrs := map[string]string{} // by argument
	for attr, v := range s {
		if !reMetadata.MatchString(attr) && (v.Required || v.Optional) && v.Deprecated == "" {
			attrs[arg(attr)] = attr
		}
	}
	never := map[string]string{}
	for attr, v := range s {
		if !reMetadata.MatchString(attr) && (v.Required || v.Optional) && v.Deprecated != "" && attr != "place_before" {
			never[attr] = "It is deprecated, and no configuration should have it."
		}
	}
	// What no configuration can set, and no test: each is a fault of the provider.
	skipped := ""
	if v := s[routeros.MetaSkipFields]; v != nil {
		skipped = v.Default.(string)
	}
	for _, attr := range attrs {
		if strings.Contains(skipped, strconv.Quote(attr)) {
			never[attr] = "The provider never sends it: MetaSkipFields has it."
		}
		if attr[0] >= '0' && attr[0] <= '9' {
			never[attr] = "HCL takes no name that starts with a digit, so no configuration can have it."
		}
	}
	var errs []error
	fail := func(format string, a ...any) { errs = append(errs, fmt.Errorf(name+": "+format, a...)) }
	needed := map[string]bool{}
	node := func(attr, v string, needs []string) *yaml.Node {
		n, err := c.value(s[attr], v, needs)
		if err != nil {
			fail("%s: %w", attr, err)
			return scalar("null")
		}
		for _, need := range needs {
			if c.targets[need].Ref == "" {
				fail("%s: objects.yaml has no %s", attr, need)
			}
			needed[need] = true
		}
		return n
	}

	test := mapping(false)
	values, fixed, untested := map[string]*yaml.Node{}, map[string]string{}, map[string]string{}
	maps.Copy(fixed, extra.Fixed)
	maps.Copy(untested, never)
	maps.Copy(untested, extra.Untested)
	pair := func(l valueLine) *yaml.Node {
		attr := attrs[l.Arg]
		list := []*yaml.Node{node(attr, l.Values[0], l.Needs), node(attr, l.Values[len(l.Values)-1], l.Needs)}
		if t := s[attr].Type; len(l.Needs) > 0 && (t == schema.TypeList || t == schema.TypeSet) && s[attr].MaxItems != 1 && len(l.Values) == 2 {
			list[1].Content = slices.Concat(list[0].Content, list[1].Content) // one, and then both
		}
		if len(l.Values) == 1 {
			fixed[attr] = sentence(strings.TrimPrefix(l.Source, "fixed: "))
		}
		return sequence(list...)
	}
	var lines []valueLine
	for _, l := range c.data.Values {
		if l.Path == menu && attrs[l.Arg] != "" && extra.Values[attrs[l.Arg]].Kind == 0 && untested[attrs[l.Arg]] == "" {
			lines = append(lines, l)
		}
	}
	conflict := func(a, b string) bool {
		a, b = attrs[a], attrs[b]
		if a == b || s[a] == nil || s[b] == nil {
			return false
		}
		return slices.Contains(s[a].ConflictsWith, b) || slices.Contains(s[b].ConflictsWith, a) || slices.Contains(s[a].ExactlyOneOf, b)
	}
	all, apart := split(lines, conflict)
	for _, l := range all {
		values[attrs[l.Arg]] = pair(l)
	}
	for attr, v := range c.common[name] {
		if extra.Untested[attr] == "" {
			values[attr] = sequence(v[0], v[1])
		}
	}
	for attr, v := range extra.Values {
		values[attr] = whole(&v)
	}
	for _, need := range strings.Fields(extra.Config) {
		needed[need] = true
	}
	for _, l := range c.data.None {
		if attr := attrs[l.Arg]; l.Path == menu && attr != "" && attr != "place_before" && values[attr] == nil {
			untested[attr] = sentence(l.Source)
		}
	}

	groups := &yaml.Node{Kind: yaml.SequenceNode}
	inApart := map[string]bool{}
	for _, g := range apart {
		entry, with, own := mapping(false), mapping(true), mapping(false)
		var why []string
		for _, k := range slices.Sorted(maps.Keys(g.with)) {
			attr := attrs[k]
			if attr == "" {
				fail("no attribute for with=%s", k)
				continue
			}
			var needs []string
			for _, l := range g.lines {
				for _, need := range l.Needs {
					if reNamed.MatchString(g.with[k]) && !strings.HasPrefix(l.Source, "fixed") && len(l.Needs) == 1 {
						needs = []string{need}
					}
				}
			}
			put(with, attr, node(attr, g.with[k], needs))
			why = append(why, "`"+attr+" = "+g.with[k]+"`")
		}
		for _, l := range g.lines {
			put(own, attrs[l.Arg], pair(l))
			inApart[attrs[l.Arg]] = true
		}
		for _, k := range g.not {
			why = append(why, "no `"+cmp.Or(attrs[k], k)+"`")
		}
		if len(why) > 0 {
			put(entry, "why", text("These need "+strings.Join(why, " and ")+"."))
		} else {
			put(entry, "why", text("The schema refuses these next to another one of the first test."))
		}
		if len(with.Content) > 0 {
			put(entry, "with", with)
		}
		put(entry, "values", own)
		groups.Content = append(groups.Content, entry)
	}

	replaced := map[string]string{}
	maps.Copy(replaced, extra.Replaced)
	required := map[string]string{}
	maps.Copy(required, extra.Required)
	for _, attr := range attrs {
		if attr == "place_before" {
			continue
		}
		if s[attr].ForceNew && fixed[attr] == "" && values[attr] != nil && replaced[attr] == "" {
			replaced[attr] = "The schema has it so."
		}
		if values[attr] == nil && untested[attr] == "" && !inApart[attr] {
			fail("%s has no values", attr)
		}
	}
	for attr := range values {
		if s[attr] != nil && len(s[attr].AtLeastOneOf) > 0 && fixed[attr] == "" {
			required[attr] = "The schema wants at least one of " + strings.Join(s[attr].AtLeastOneOf, " and ") + "."
		}
	}
	for _, k := range c.required[menu] {
		if attr := attrs[k]; attr != "" && !s[attr].Required && fixed[attr] == "" && values[attr] != nil {
			required[attr] = "RouterOS refuses an item without it."
		}
	}

	if len(needed) > 0 {
		config := mapping(false)
		var what, hcl []string
		have := map[string]bool{}
		for _, t := range slices.Sorted(maps.Keys(needed)) {
			if menu := c.targets[t]; !have[menu.HCL] {
				have[menu.HCL] = true
				what = append(what, menu.What)
				for i, letter := range []string{"a", "b"} {
					hcl = append(hcl, strings.NewReplacer("@", letter, "%", strconv.Itoa(i+1)).Replace(menu.HCL))
				}
			}
		}
		put(config, "why", text(sentence(enumerate(what)+" that the values name")))
		block := text(strings.Join(hcl, ""))
		block.Style = yaml.LiteralStyle
		put(config, "hcl", block)
		put(test, "config", config)
	}
	own := mapping(false)
	for _, attr := range slices.Sorted(maps.Keys(values)) {
		put(own, attr, values[attr])
	}
	if len(own.Content) > 0 {
		put(test, "values", own)
	}
	for _, e := range []struct {
		key  string
		whys map[string]string
	}{{"untested", untested}, {"fixed", fixed}, {"required", required}, {"replaced", replaced}, {"not_reported", extra.NotReported},
		{"not_imported", extra.NotImported}, {"skip", extra.Skip}} {
		if len(e.whys) > 0 {
			m := mapping(false)
			for _, k := range slices.Sorted(maps.Keys(e.whys)) {
				put(m, k, text(e.whys[k]))
			}
			put(test, e.key, m)
		}
	}
	if len(groups.Content) > 0 {
		put(test, "apart", groups)
	}
	if extra.Before.Kind != 0 {
		put(test, "before", whole(&extra.Before))
	}
	if extra.BeforeImport.Kind != 0 {
		put(test, "before_import", whole(&extra.BeforeImport))
	}

	doc := mapping(false)
	put(doc, "resource", scalar(name))
	put(doc, "menu", scalar(menu))
	if needs := c.needsOf(name, menu); needs != nil {
		put(doc, "needs", needs)
	}
	if rules := c.careful[menu]; len(rules) > 0 {
		m := mapping(false)
		for _, attr := range slices.Sorted(maps.Keys(rules)) {
			if s[attr] == nil {
				fail("careful.yaml: no attribute %s", attr)
			}
			var n yaml.Node
			if err := n.Encode(rules[attr]); err != nil {
				return nil, err
			}
			put(m, attr, &n)
		}
		put(doc, "careful", m)
	}
	if setup := c.setup(menu); setup != nil {
		put(doc, "setup", setup)
	}
	put(doc, "test", test)
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	var b bytes.Buffer
	b.WriteString("# Written by tools/schema_changes/test_values, the start of an own part: see its README.md.\n")
	e := yaml.NewEncoder(&b)
	e.SetIndent(2)
	if err := e.Encode(doc); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// needsOf is what a router needs for the tests of a menu: the entry with the
// longest start of its path.
func (c *converter) needsOf(name, menu string) *yaml.Node {
	best := ""
	for start := range c.needs {
		if (menu == start || strings.HasPrefix(menu, start+"/")) && len(start) > len(best) {
			best = start
		}
	}
	n, ok := c.needs[name]
	if !ok {
		n = c.needs[best]
	}
	if len(n.Content) == 0 {
		return nil
	}
	return whole(&n)
}

// whole is a node without anchors and aliases.
func whole(n *yaml.Node) *yaml.Node {
	if n.Kind == yaml.AliasNode {
		return whole(n.Alias)
	}
	out := *n
	out.Anchor, out.Content = "", nil
	out.HeadComment, out.LineComment, out.FootComment = "", "", ""
	for _, c := range n.Content {
		out.Content = append(out.Content, whole(c))
	}
	return &out
}

// setup is what the probe needs: the items to point at, an item, and the
// arguments of a second one of another kind.
func (c *converter) setup(menu string) *yaml.Node {
	var two []itemLine
	for _, i := range c.data.Items {
		if i.Path == menu {
			two = append(two, i)
		}
	}
	if len(two) != 2 {
		return nil
	}
	args := func(i itemLine) *yaml.Node {
		m := mapping(true)
		for _, k := range slices.Sorted(maps.Keys(i.Args)) {
			// The probe has a name of its own, and items that are off anyway.
			if _, rule := c.careful[menu]["disabled"]; k != "name" && (k != "disabled" || rule) {
				put(m, k, text(i.Args[k]))
			}
		}
		return m
	}
	out := mapping(false)
	needs := &yaml.Node{Kind: yaml.SequenceNode}
	have := map[string]bool{}
	for _, menu := range uniqueNeeds(two) {
		for _, i := range c.data.Setup {
			if i.For != menu || have[i.Where] {
				continue
			}
			have[i.Where] = true
			item, set := mapping(true), mapping(true)
			for _, k := range slices.Sorted(maps.Keys(i.Args)) {
				put(set, k, text(i.Args[k]))
			}
			put(item, "menu", scalar(i.Path))
			put(item, "set", set)
			needs.Content = append(needs.Content, item)
		}
	}
	if len(needs.Content) > 0 {
		put(out, "needs", needs)
	}
	for i, key := range []string{"set", "other"} {
		if m := args(two[i]); len(m.Content) > 0 {
			put(out, key, m)
		}
	}
	if len(out.Content) == 0 {
		return nil
	}
	return out
}

func uniqueNeeds(items []itemLine) (out []string) {
	for _, i := range items {
		for _, n := range i.Needs {
			if !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	return out
}

func sentence(s string) string {
	if s == "" {
		return s
	}
	if first := strings.ToUpper(s[:1]); !strings.HasPrefix(s, "the word ") {
		s = first + s[1:]
	}
	return strings.TrimSuffix(s, ".") + "."
}

func enumerate(l []string) string {
	if len(l) < 2 {
		return strings.Join(l, "")
	}
	return strings.Join(l[:len(l)-1], ", ") + " and " + l[len(l)-1]
}

// convertAll returns the files by resource, of those with plain functions. One
// that has its own part already is left out: from then on that is the only place.
func convertAll(root string) (map[string][]byte, error) {
	c, err := newConverter(root)
	if err != nil {
		return nil, err
	}
	src, err := readSource(root)
	if err != nil {
		return nil, err
	}
	provider := routeros.Provider()
	out := map[string][]byte{}
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(provider.ResourcesMap)) {
		if _, old := src.oldNames[name]; old {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, "tools", "schema_changes", "resources", name+".yaml")); err == nil {
			continue
		}
		res := provider.ResourcesMap[name]
		if kind, _ := src.functions(src.constructors[name], res); !strings.HasPrefix(kind, "plain") {
			continue
		}
		b, err := c.convert(name, res.Schema)
		errs = append(errs, err)
		out[name] = b
	}
	return out, errors.Join(errs...)
}
