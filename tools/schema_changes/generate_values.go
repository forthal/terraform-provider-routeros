package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
	"gopkg.in/yaml.v3"
)

// testObject is an item that other resources refer to, such as a bridge.
type testObject struct {
	What string `yaml:"what"`
	Ref  string `yaml:"ref"`
	Is   string `yaml:"is"`
	HCL  string `yaml:"hcl"`
}

func loadObjects(dir string) (map[string]testObject, error) {
	file := filepath.Join(dir, "objects.yaml")
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	out := map[string]testObject{}
	if err := yaml.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	for menu, o := range out {
		if o.What == "" || o.Ref == "" || o.HCL == "" {
			return nil, fmt.Errorf("%s: %s needs what, ref and hcl", file, menu)
		}
		if o.Is == "" {
			o.Is = "lifecycle-@"
			out[menu] = o
		}
	}
	return out, nil
}

func objectItem(text, item string) string {
	return strings.NewReplacer("@", item, "%", map[string]string{"a": "1", "b": "2"}[item]).Replace(text)
}

// objectNode is {object: menu, item: a}.
func objectNode(menu, item string) yaml.Node {
	return yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{textNode("object"), textNode(menu), textNode("item"), textNode(item)}}
}

// objectOf reads {object: menu} and {object: menu, item: b}.
func objectOf(n *yaml.Node) (menu, item string, ok bool) {
	if n.Kind != yaml.MappingNode {
		return "", "", false
	}
	item = "a"
	for i := 0; i+1 < len(n.Content); i += 2 {
		switch n.Content[i].Value {
		case "object":
			menu = n.Content[i+1].Value
		case "item":
			item = n.Content[i+1].Value
		default:
			return "", "", false
		}
	}
	return menu, item, menu != ""
}

// withObjects writes the objects that the test refers to into its configuration,
// and the references to them.
func (f *facts) withObjects(g *generated) (*generated, error) {
	own := *g.own
	t := &own.Test
	used := map[string]bool{}
	var errs []error
	var resolve func(where, name string, n yaml.Node) yaml.Node
	resolve = func(where, name string, n yaml.Node) yaml.Node {
		if n.Kind == yaml.SequenceNode {
			n.Content = slices.Clone(n.Content)
			for i, c := range n.Content {
				c := resolve(where, name, *c)
				n.Content[i] = &c
			}
			return n
		}
		menu, item, ok := objectOf(&n)
		if !ok {
			return n
		}
		o, known := f.objects[menu]
		if !known || item != "a" && item != "b" {
			errs = append(errs, fmt.Errorf("%s: %s: %s: objects.yaml has no item %s of %s", own.Resource, where, name, item, menu))
			return n
		}
		used[menu] = true
		return yaml.Node{Kind: yaml.MappingNode, Line: n.Line, Content: []*yaml.Node{textNode("ref"), textNode(objectItem(o.Ref, item)),
			textNode("is"), textNode(objectItem(o.Is, item))}}
	}
	// For a list, one object is a list of one, and the second of a pair has both.
	listed := func(name string, nodes ...yaml.Node) yaml.Node {
		if a, _ := g.attribute(name); a.kind != "List" && a.kind != "Set" {
			return nodes[len(nodes)-1]
		}
		list := yaml.Node{Kind: yaml.SequenceNode, Line: nodes[0].Line}
		for _, n := range nodes {
			list.Content = append(list.Content, &n)
		}
		return list
	}
	pairs := func(where string, in map[string]ownPair) map[string]ownPair {
		out := maps.Clone(in)
		for name, p := range out {
			_, _, one := objectOf(&p[0])
			_, _, two := objectOf(&p[1])
			p[0], p[1] = resolve(where, name, p[0]), resolve(where, name, p[1])
			if one && two {
				p[0], p[1] = listed(name, p[0]), listed(name, p[0], p[1])
			}
			out[name] = p
		}
		return out
	}
	single := func(where string, in map[string]yaml.Node) map[string]yaml.Node {
		out := maps.Clone(in)
		for name, n := range out {
			_, _, object := objectOf(&n)
			if n = resolve(where, name, n); object {
				n = listed(name, n)
			}
			out[name] = n
		}
		return out
	}
	t.Values = pairs("test.values", t.Values)
	t.Apart, t.From, t.BeforeImport = slices.Clone(t.Apart), slices.Clone(t.From), slices.Clone(t.BeforeImport)
	for i := range t.Apart {
		t.Apart[i].Values, t.Apart[i].With = pairs("test.apart", t.Apart[i].Values), single("test.apart", t.Apart[i].With)
	}
	for i := range t.From {
		t.From[i].Values = pairs("test.from", t.From[i].Values)
	}
	for i := range t.BeforeImport {
		t.BeforeImport[i].Values = single("test.before_import", t.BeforeImport[i].Values)
	}
	var hcl, what []string
	for _, menu := range slices.Sorted(maps.Keys(used)) {
		o := f.objects[menu]
		what = append(what, o.What)
		hcl = append(hcl, strings.TrimSpace(objectItem(o.HCL, "a")), strings.TrimSpace(objectItem(o.HCL, "b")))
	}
	if len(hcl) > 0 {
		if t.Config.HCL != "" {
			hcl = append([]string{strings.TrimSpace(t.Config.HCL)}, hcl...)
			what = append([]string{strings.TrimSuffix(strings.TrimSpace(t.Config.Why), ".")}, what...)
		} else {
			what[0] = strings.ToUpper(what[0][:1]) + what[0][1:]
		}
		t.Config.HCL = strings.Join(hcl, "\n")
		t.Config.Why = strings.Join(what, ", ") + ", which the values refer to."
	}
	if err := sameInterfaceName(t.Config.HCL); err != nil {
		errs = append(errs, fmt.Errorf("%s: test.config: %w", own.Resource, err))
	}
	out := *g
	out.own = &own
	return &out, errors.Join(errs...)
}

// noInterface are the resources of /interface whose names are not among those of the
// interfaces.
var noInterface = regexp.MustCompile(`^routeros_interface_(ethernet_switch.*|lte_apn|wireguard_peer|wireless_security_profiles)$`)

// sameInterfaceName finds two resources of a configuration that RouterOS refuses next
// to each other: interfaces, VRFs and interface lists have one set of names together.
func sameInterfaceName(config string) error {
	file, diags := hclsyntax.ParseConfig([]byte(config), "config", hcl.InitialPos)
	if diags.HasErrors() {
		return diags
	}
	var errs []error
	seen := map[string]string{}
	for _, b := range file.Body.(*hclsyntax.Body).Blocks {
		if b.Type != "resource" || len(b.Labels) != 2 || noInterface.MatchString(b.Labels[0]) ||
			!strings.HasPrefix(b.Labels[0], "routeros_interface_") && b.Labels[0] != "routeros_ip_vrf" {
			continue
		}
		attr, ok := b.Body.Attributes["name"]
		if !ok {
			continue
		}
		v, diags := attr.Expr.Value(nil)
		if diags.HasErrors() || v.Type() != cty.String { // a reference
			continue
		}
		label := strings.Join(b.Labels, ".")
		if first := seen[v.AsString()]; first != "" {
			errs = append(errs, fmt.Errorf("%s and %s are both %s: interfaces, VRFs and interface lists have one set of names in RouterOS",
				first, label, v.AsString()))
		}
		seen[v.AsString()] = label
	}
	return errors.Join(errs...)
}

// reObjectName is the name of an item of objects.yaml.
var reObjectName = regexp.MustCompile(`^lifecycle-((list|vrf|vxlan)-)?[ab]$`)

// aloneValues takes the values out of the plan that RouterOS accepts only next to
// others, by samples.txt, where the item does not have those. The made-up ones get
// a test of their own. One of the own part is an error: it has to be moved.
func (f *facts) aloneValues(g *generated, plan map[string]testPair) ([]apartTest, error) {
	o := g.own
	var errs []error
	byArg := map[string]genAttribute{}
	for _, a := range g.attributes {
		if a.settable() && a.arg != "" {
			byArg[a.arg] = a
		}
	}
	byWith := map[string]*apartTest{}
	for _, name := range slices.Sorted(maps.Keys(plan)) {
		a, _ := g.attribute(name)
		line, ok := samplesFor(f.samples, o.Menu, a.arg)
		if !ok || len(line.with) == 0 {
			continue
		}
		_, given := o.Test.Values[name]
		_, careful := o.safe()[name]
		given = given || careful
		missing, texts := false, []string{}
		with := map[string]string{}
		for _, w := range line.with {
			arg, unset := strings.CutPrefix(w[0], "!")
			partner, ok := byArg[arg]
			if !ok || arg == a.arg {
				continue
			}
			p, planned := plan[partner.name]
			if unset {
				missing = missing || planned
				texts = append(texts, "no "+partner.name)
				continue
			}
			value := testText(w[1], partner)
			texts = append(texts, partner.name+" = "+value)
			n := textNode(value)
			if partner.kind == "List" || partner.kind == "Set" {
				n = &yaml.Node{Kind: yaml.SequenceNode}
				for _, v := range strings.Split(value, ",") {
					n.Content = append(n.Content, textNode(v))
				}
			}
			v, err := goValue(n, partner.kind)
			if err == nil {
				steps := stepValues{partner.name: {v}}
				if p := plan["disabled"]; partner.name != "disabled" && p.values[0] != "" {
					steps["disabled"] = p.values[:]
				}
				err = o.safeValues("samples.txt", steps)
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: gap: %s needs %s next to it: values in test.apart: %w", o.Resource, name, texts[len(texts)-1], err))
				continue
			}
			with[partner.name] = v
			t, _ := f.typeOf(o.Menu, arg)
			switch word := partner.kind == "Bool" || slices.Contains(t.Words, w[1]); {
			case !given:
				missing = missing || p.values != [2]string{v, v}
			case word:
				missing = missing || p.values[0] != v && p.values[1] != v
			default:
				missing = missing || !planned
			}
		}
		if !missing {
			continue
		}
		needs := strings.Join(texts, ", ")
		if given {
			errs = append(errs, fmt.Errorf("%s: test.values: RouterOS takes %s only with %s (samples.txt): put it in test.apart", o.Resource, name, needs))
			continue
		}
		if byWith[needs] == nil {
			byWith[needs] = &apartTest{why: "These need " + needs + ".", with: with, values: map[string]testPair{}}
		}
		byWith[needs].values[name] = plan[name]
	}
	var out []apartTest
	for _, needs := range slices.Sorted(maps.Keys(byWith)) {
		out = append(out, *byWith[needs])
		for name := range byWith[needs].values {
			delete(plan, name)
		}
	}
	return out, errors.Join(errs...)
}

// testText is a value of samples.txt without the names that only the probe uses.
func testText(v string, a genAttribute) string {
	switch {
	case !strings.HasPrefix(v, "t012"):
		return v
	case slices.Contains(a.fields, field{"Sensitive", "true"}):
		return "lifecycle-Test-1"
	}
	return "lifecycle"
}

// addressPairs are attributes that RouterOS takes only with addresses of the same
// kind, IPv4 or IPv6.
var addressPairs = [][2]string{
	{"address", "src_address"}, {"host", "src_address"}, {"remote", "src_address"},
	{"src_address", "dst_address"}, {"local_address", "remote_address"},
}

var (
	reIPv6 = regexp.MustCompile(`^"(::|[0-9a-fA-F]{1,4}:([0-9a-fA-F]{1,4}:)*:)[0-9a-fA-F:.]*(/\d+)?"$`)
	reIPv4 = regexp.MustCompile(`^"\d+(\.\d+){3}(/\d+|-[\d.]+)?"$`)
)

func (g *generated) sameFamily(where string, values map[string]testPair) error {
	var errs []error
	for _, names := range addressPairs {
		one, two := values[names[0]], values[names[1]]
		for i := range one.values {
			if reIPv6.MatchString(one.values[i]) && reIPv4.MatchString(two.values[i]) || reIPv4.MatchString(one.values[i]) && reIPv6.MatchString(two.values[i]) {
				errs = append(errs, fmt.Errorf("%s: %s: %s is %s and %s is %s: RouterOS takes only two of the same kind", g.own.Resource, where,
					names[0], one.values[i], names[1], two.values[i]))
				break
			}
		}
	}
	return errors.Join(errs...)
}

var reTakesIPv4 = regexp.MustCompile(`A\.B\.C\.D|IPv4`)

// madeUp are two values from the syntax for a test: words that every release has,
// IPv4 where the argument takes both kinds, and nothing that only the probe has.
func (f *facts) madeUp(menu, arg string, syntax argSyntax) []string {
	v := sampleValues(arg, syntax)
	if slices.ContainsFunc(v, func(s string) bool { return isTestItem(arg, s) && !strings.HasPrefix(s, "ether") }) &&
		!slices.ContainsFunc(v, func(s string) bool { return slices.Contains(classify(arg, syntax).Words, s) }) {
		return nil // The names of items on the router of the dump: {object: menu}.
	}
	if words := classify(arg, syntax).Words; len(v) == 2 && slices.Contains(words, v[0]) {
		words = slices.DeleteFunc(slices.Clone(words), func(w string) bool {
			return routerObjects[w] || slices.ContainsFunc(slices.Collect(maps.Values(f.syntax)), func(d syntaxDump) bool {
				s, ok := d.get(menu, arg)
				return ok && !slices.Contains(classify(arg, s).Words, w)
			})
		})
		if len(words) >= 2 {
			return words[:2]
		}
	}
	if len(v) == 2 && strings.HasPrefix(v[0], "2001:") && !strings.HasPrefix(menu, "/ipv6/") && reTakesIPv4.MatchString(syntaxText(syntax)) {
		if strings.Contains(v[0], "/") {
			return []string{"192.0.2.0/24", "198.51.100.0/24"}
		}
		return []string{"192.0.2.1", "192.0.2.2"}
	}
	return v
}

// notOfTheProbe leaves out items that only the probe makes, or the setup of an own part
// (the names of objects.yaml), and its texts.
func notOfTheProbe(v []string) []string {
	switch {
	case slices.ContainsFunc(v, func(s string) bool { return strings.Contains(s, "t012-") || reObjectName.MatchString(s) }):
		return nil
	case slices.ContainsFunc(v, func(s string) bool { return strings.HasPrefix(s, "t012") }):
		return []string{"lifecycle", "lifecycle-changed"}
	}
	return v
}
