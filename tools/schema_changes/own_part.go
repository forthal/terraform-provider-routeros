package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
	"gopkg.in/yaml.v3"
)

// The own part of a resource that was written by hand (ADR-0007). The program
// fills in what follows from the schema and from the source, lets the generator
// write the resource, and compares the two. Each difference becomes an entry
// "old" with an open reason, so that what is left without an entry is what the
// standard makes anyway. At the end it compares again: without a difference the
// own part is proven, and only the reasons are missing.
//
// Nothing in routeros/ changes. The move itself is a commit of a person: the own
// part with its reasons, and the resource by hand taken away.

// moved is one resource on its way.
type moved struct {
	name    string
	aliases []string // older names of the same function
	hand    *handmade
	schema  *schema.Resource
	own     *ownPart
	made    *generated
	stops   []string     // what the command cannot do
	left    []difference // what is still not the same
	tried   map[string]int
	fresh   map[string]bool // the habits of this round
	open    []string        // what the tests lack
}

// preparedTests has a file for a resource whose test values are written already:
// the keys needs, careful, setup and test of an own part.
const preparedTests = "test_values/own"

func (o *ownPart) takePrepared(dir string) error {
	file := filepath.Join(dir, preparedTests, o.Resource+".yaml")
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var p struct {
		Resource string                `yaml:"resource"`
		Menu     string                `yaml:"menu"`
		Needs    ownNeeds              `yaml:"needs"`
		Careful  map[string]ownCareful `yaml:"careful"`
		Setup    ownSetup              `yaml:"setup"`
		Test     ownTest               `yaml:"test"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&p); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	if p.Resource != o.Resource || p.Menu != o.Menu {
		return fmt.Errorf("%s is of %s %s, not of %s %s", file, p.Resource, p.Menu, o.Resource, o.Menu)
	}
	if _, err := withRisky(o.Menu, p.Careful); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	o.Needs, o.Careful, o.Setup, o.Test = p.Needs, p.Careful, p.Setup, p.Test
	return nil
}

const (
	todoWhy  = "TODO why it is not the standard"
	todoTest = "TODO two values in test.values instead of this line, or why there are none"
)

// newMoved fills in the own part of a resource, before the first comparison.
func (f *facts) newMoved(src *sources, name string, provider *schema.Provider, known map[string]string) (*moved, error) {
	m := &moved{name: name, schema: provider.ResourcesMap[name], tried: map[string]int{}}
	if m.schema == nil || src.resources[name] == "" {
		return nil, fmt.Errorf("provider.go has no %s", name)
	}
	for _, other := range src.order {
		if other != name && src.resources[other] == src.resources[name] {
			m.aliases = append(m.aliases, other)
		}
	}
	var err error
	if m.hand, err = src.handmade(src.resources[name]); err != nil {
		return nil, err
	}
	m.stops = slices.Clone(m.hand.stops)
	s := m.schema.Schema
	if s[routeros.MetaResourcePath] == nil {
		m.stops = append(m.stops, "no menu: it makes something in the provider")
		return m, nil
	}
	menu := s[routeros.MetaResourcePath].Default.(string)
	info, ok := f.info(menu)
	args := f.arguments(menu)
	if !ok || len(args) == 0 {
		m.stops = append(m.stops, "no dump has the menu")
		return m, nil
	}
	o := &ownPart{Resource: name, Menu: menu, Docs: m.hand.docs, Existing: true, Attributes: map[string]ownAttribute{}, Secrets: map[string]string{},
		NotSecrets: map[string]string{}, Skipped: map[string]string{}, LeftOut: map[string]string{}, Rename: map[string]string{},
		Blocks: map[string]ownBlock{}, Removal: map[string][]string{}}
	m.own = o
	if err := o.takePrepared(f.dir); err != nil {
		return nil, err
	}
	if o.function() != m.hand.function {
		o.Function = m.hand.function
	}
	if o.Docs == "" {
		o.Docs = "TODO the page of the manual"
	}
	since := func(text, version string) string {
		return strings.TrimSpace(strings.TrimSuffix(text, "RouterOS "+version+"+."))
	}
	o.Description = since(m.schema.Description, f.menuSince(menu))
	o.Example = exampleOf(name)
	o.ImportBy = importByOf(name, o.exampleValue)
	if m.hand.wrap != "" {
		o.Wrap = ownWrap{To: m.hand.wrap, Why: whyOfOld("Wrap", m.hand.wrap)}
	}

	// The names, and the blocks that they are in.
	list := func(key string) (out []string) {
		if sf := s[key]; sf != nil {
			for _, w := range regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(sf.Default.(string), -1) {
				out = append(out, w[1])
			}
		}
		return out
	}
	hasBlock := func(name string) bool {
		inBlock := func(arg string) bool { return strings.HasPrefix(arg, strings.ReplaceAll(name, "_", "-")+".") }
		return slices.ContainsFunc(slices.Collect(maps.Keys(args)), inBlock)
	}
	for _, name := range slices.Sorted(maps.Keys(s)) {
		a := s[name]
		_, block := a.Elem.(*schema.Resource)
		if (a.Type == schema.TypeMap || a.Type == schema.TypeList && block) && hasBlock(name) {
			b := ownBlock{Type: map[bool]string{true: "list", false: "map"}[block], Description: a.Description}
			if b.Description == "" {
				b.Description = "TODO"
			}
			o.Blocks[name] = b
		}
	}
	for _, pair := range list(routeros.MetaTransformSet) {
		attribute, arg, _ := strings.Cut(pair, ":")
		if arg = strings.TrimSpace(arg); !strings.Contains(attribute, ".") {
			if _, ok := args[arg]; ok || slices.Contains(info.Read, arg) {
				o.Rename[attribute] = arg
			}
		}
	}
	always, _ := f.translated(menu)
	for attribute, arg := range always {
		if _, ok := args[arg]; ok && s[attribute] != nil {
			o.Rename[attribute] = arg
		}
	}
	skip := list(routeros.MetaSkipFields)

	// What the menu says.
	fresh, measured := f.added(menu)
	item := info.has("add")
	if item && info.has("set") {
		o.Replaced = map[string]string{}
	}
	if item && !measured {
		o.Required = []string{}
	}
	if info.has("move") {
		ordered := s["place_before"] != nil
		o.Ordered = &ordered
	}
	if !item && info.has("find") {
		o.Adopted = ownAdopted{By: "name", Why: "The router makes the items."}
		if numbers := s["numbers"]; numbers != nil && numbers.Required {
			o.Adopted.By = "numbers"
		}
	}

	// The fields of the resource: by their text.
	made := &generated{own: o, info: info, since: f.menuSince(menu)}
	standard := map[string]string{}
	for _, field := range made.resourceFields() {
		standard[field.name] = field.value
	}
	delete(standard, "Description")
	for _, name := range slices.Sorted(maps.Keys(m.hand.resource)) {
		value := m.hand.resource[name]
		if name == "Description" {
			continue // The comparison looks at the text itself.
		}
		if oneLine(value) != oneLine(standard[name]) {
			o.Extra = append(o.Extra, ownChange{Kind: "old", Set: name, To: oneLine(value), Why: whyOfOld(name, value)})
		}
		delete(standard, name)
	}
	for _, name := range slices.Sorted(maps.Keys(standard)) {
		o.Extra = append(o.Extra, ownChange{Kind: "old", Set: name, Why: todoWhy})
	}

	// The attributes.
	attributes := map[string]string{}
	for _, arg := range slices.Sorted(maps.Keys(args)) {
		attributes[o.nameOf(arg)] = arg
	}
	read := map[string]string{}
	for _, arg := range info.Read {
		read[o.nameOf(arg)] = arg
	}
	have := map[string]*schema.Schema{}
	for name, a := range s {
		if strings.HasPrefix(name, "___") || name == "place_before" && o.Ordered != nil {
			continue
		}
		b, block := o.Blocks[name]
		if !block {
			have[name] = a
			continue
		}
		if b.Type == "map" { // The names in it are no attributes.
			maps.DeleteFunc(attributes, func(attribute, _ string) bool { return strings.HasPrefix(attribute, name+".") })
			continue
		}
		for field, inside := range a.Elem.(*schema.Resource).Schema {
			have[name+"."+field] = inside
		}
	}
	for _, name := range slices.Sorted(maps.Keys(have)) {
		a, arg := have[name], attributes[name]
		if a.ForceNew && o.Replaced != nil {
			o.Replaced[name] = "TODO why a change needs a new item"
		}
		if a.Required && o.Required != nil && arg != "" {
			o.Required = append(o.Required, name)
		}
		switch byName := reSecretName.MatchString(strings.ReplaceAll(name, ".", "_")); {
		case a.Sensitive && !byName:
			o.Secrets[name] = "TODO why it is a secret"
		case !a.Sensitive && byName && (arg != "" || read[name] != ""):
			o.NotSecrets[name] = "TODO why it is none"
		}
		var entry ownAttribute
		switch {
		case arg != "":
			entry = f.answers(o, info, name, arg, args[arg], a, s)
		case read[name] != "":
			if _, shared := readHelpers[name]; !shared || m.hand.whole[name] == "" {
				entry = ownAttribute{ReadOnly: strings.TrimPrefix(a.Type.String(), "Type"), Description: describeOr(a.Description)}
			}
		default:
			entry = ownAttribute{Absent: "TODO why there is an attribute"}
			for _, key := range []string{menu + " *", menu + " ", menu + " " + name} {
				if known[key] != "" {
					entry.Absent = known[key]
				}
			}
			switch {
			case m.hand.whole[name] != "":
				m.takeWhole(f, &entry, name)
			case a.Computed && !a.Optional:
				entry.ReadOnly = strings.TrimPrefix(a.Type.String(), "Type")
			default:
				entry.Type = strings.TrimPrefix(a.Type.String(), "Type")
			}
			if entry.Use == "" && len(entry.Own) == 0 {
				entry.Description = describeOr(a.Description)
			}
		}
		if name == "name" && o.adoptsByName() {
			entry.ReadOnly = ""
		}
		if !reflect.ValueOf(entry).IsZero() || arg != "" && name != "comment" && name != "disabled" {
			o.Attributes[name] = entry
		}
	}
	if measured && item { // What the probe says add requires is in every resource.
		for _, arg := range fresh.Required {
			if have[o.nameOf(arg)] == nil {
				m.own.Required = nil // left_out has the open reason
			}
		}
	}
	for name := range attributes {
		if have[name] == nil {
			o.LeftOut[name] = "TODO why the resource does not have it"
		}
	}
	var counters []string
	for name := range read {
		switch {
		case have[name] != nil || attributes[name] != "":
		case slices.Contains(skip, name):
			o.Skipped[name] = "TODO why it is not shown"
			counters = append(counters, name)
		default:
			o.LeftOut[name] = "TODO why the resource does not show it"
		}
	}
	if o.adoptsByName() && read["name"] != "" {
		counters = append(counters, o.Adopted.By)
	}

	// The fields of the provider's own.
	for _, meta := range m.hand.meta {
		switch meta.name {
		case "MetaResourcePath":
			continue
		case "MetaId":
			if meta.value == "PropId(Id)" {
				continue
			}
		case "MetaSkipFields":
			if slices.Equal(uniqueSorted(slices.Clone(skip)), uniqueSorted(counters)) {
				continue
			}
		case "MetaTransformSet":
			if len(o.Rename)+len(o.Blocks) > 0 {
				continue
			}
		}
		why := whyOfOld(meta.name, meta.value)
		if meta.name == "MetaId" && !item && !info.has("find") {
			why = whySettingsID
		}
		o.Meta = append(o.Meta, ownChange{Kind: "old", Set: meta.name, To: oneLine(meta.value), Why: why})
	}
	return m, nil
}

func describeOr(text string) string {
	if strings.TrimSpace(text) == "" {
		return "TODO"
	}
	return strings.TrimSpace(text)
}

// oneLine is an expression of Go on one line, as far as it can be.
func oneLine(text string) string {
	if strings.Contains(text, "//") || strings.Contains(text, "`") || strings.Contains(text, "func(") {
		return strings.TrimSpace(text)
	}
	var texts []string // stay as they are
	text = reGoText.ReplaceAllStringFunc(text, func(s string) string { texts = append(texts, s); return "\x00" })
	text = strings.Join(strings.Fields(text), " ")
	text = strings.NewReplacer("{ ", "{", ", }", "}", " }", "}", "( ", "(", ", )", ")").Replace(text)
	for _, s := range texts {
		text = strings.Replace(text, "\x00", s, 1)
	}
	return text
}

// exampleOf is the example in the documentation, or a first one.
func exampleOf(name string) string {
	b, err := os.ReadFile(filepath.Join("examples", "resources", name, "resource.tf"))
	o := &ownPart{Resource: name, Example: string(hclwrite.Format(b))}
	if _, bad := o.exampleLabel(); err != nil || bad != nil {
		return fmt.Sprintf("# TODO an example that works\nresource %q \"test\" {\n}\n", name)
	}
	return o.Example
}

// importByOf is the attribute that import.sh of a resource by hand uses, where that is not name and the example has it.
func importByOf(name string, inExample func(string) string) string {
	b, err := os.ReadFile(filepath.Join("examples", "resources", name, importCommandFile))
	if err != nil {
		return ""
	}
	for _, m := range reImportBy.FindAllStringSubmatch(string(b), -1) {
		if m[1] != "name" && inExample(m[1]) != "" {
			return m[1]
		}
	}
	return ""
}

var reImportBy = regexp.MustCompile(`"([a-z_]+)=`)

// answers has what the generator asks about an argument, as the schema has it.
func (f *facts) answers(o *ownPart, info menuInfo, name, arg, since string, a *schema.Schema, s map[string]*schema.Schema) ownAttribute {
	entry := ownAttribute{Description: describeOr(a.Description)}
	if since != "" {
		entry.Description = describeOr(strings.TrimSuffix(entry.Description, " RouterOS "+since+"+."))
	}
	if (name == "comment" || name == "disabled") && o.Adopted.By == "" {
		entry.Description = ""
	}
	t, _ := f.typeOf(o.Menu, arg)
	p, probed := f.probe(o.Menu, arg)
	several := a.Type == schema.TypeList || a.Type == schema.TypeSet
	list := t.List
	switch verdict := p.verdict(); {
	case probed && (verdict == obsList || verdict == obsSingle):
		list = verdict == obsList
	case t.Unknown || t.asksList():
		entry.List, list = &several, several
	}
	if list && p.Order != "sorted" && p.Dup != "dropped" {
		entry.Order = map[bool]string{true: "matters", false: "nothing"}[a.Type == schema.TypeList]
	}
	if t.Open && !t.Bool && len(t.Words) > 0 && !t.Names && !t.Other {
		entry.Words = "open"
		if (a.ValidateFunc != nil || a.ValidateDiagFunc != nil) && a.Type == schema.TypeString && !validates(a, "not-one-of-them") {
			entry.Words = "closed"
		}
	}
	// What a removal does. The first comparison corrects it.
	if name == "name" && s[name] != nil && a.Optional && !a.ForceNew && routeros.RemovalOf(s, name) == "empty" {
		o.setRemoval(name, "empty")
	}
	if s[name] == nil || a.Required || name == "comment" || a.ForceNew || name == "name" || name == "disabled" || name == "enabled" && t.Bool {
		return entry
	}
	way := routeros.RemovalOf(s, name)
	hides := ""
	if t.Time || len(t.Ints) > 0 && len(t.Words) > 0 {
		hides = "a comparison"
	}
	if _, err := f.clearRuleOf(o.Menu, arg, nil, hides); err != nil && !t.List || way == "keep" {
		o.setRemoval(name, f.removalWord(o.Menu, arg, way))
	}
	return entry
}

// argumentOf is the argument of RouterOS that an attribute stands for.
func (f *facts) argumentOf(o *ownPart, attribute string) string {
	for _, arg := range slices.Sorted(maps.Keys(f.arguments(o.Menu))) {
		if o.nameOf(arg) == attribute {
			return arg
		}
	}
	return ""
}

// removalWord is a way to clear an argument, as removal has it.
func (f *facts) removalWord(menu, arg, way string) string {
	switch {
	case way == "depends", way == "replace", way == "", strings.HasPrefix(way, "unset since"), f.checkRemoval(menu, arg, way) == nil:
		return way
	}
	return removalOther + way
}

// setRemoval puts an attribute under the word for what a removal does.
func (o *ownPart) setRemoval(name, way string) {
	switch {
	case way == "unknown", way == "depends", way == "replace", way == "", strings.HasPrefix(way, "unset since"):
		way = "old"
	case way == "keep": // Nobody has decided that: with a measurement, the provider sets what a new item has (resets).
		way = "hidden"
	}
	for w, names := range o.Removal {
		if o.Removal[w] = slices.DeleteFunc(names, func(n string) bool { return n == name }); len(o.Removal[w]) == 0 {
			delete(o.Removal, w)
		}
	}
	o.Removal[way] = uniqueSorted(append(o.Removal[way], name))
}

// takeWhole takes the expression of the source for an attribute: one that the
// resources share, or an own one.
func (m *moved) takeWhole(f *facts, entry *ownAttribute, name string) {
	whole := oneLine(m.hand.whole[name])
	*entry = ownAttribute{Absent: entry.Absent}
	if shared, _, _ := strings.Cut(whole, "("); isShared(shared) && f.shared[shared] != "" {
		entry.Use = whole
		return
	}
	entry.Own = []ownChange{{Kind: "old", Set: "Schema", To: whole, Why: todoWhy}}
	if s := m.attributeSchema(name); s != nil {
		entry.Type = strings.TrimPrefix(s.Type.String(), "Type")
	}
}

// attributeSchema is the schema by hand, also of an attribute in a block.
func (m *moved) attributeSchema(name string) *schema.Schema {
	block, field, inside := strings.Cut(name, ".")
	s := m.schema.Schema[block]
	if !inside || s == nil {
		return s
	}
	if r, ok := s.Elem.(*schema.Resource); ok {
		return r.Schema[field]
	}
	return nil
}

func isShared(name string) bool { return regexp.MustCompile(`^[pP]rop[A-Z]\w*$`).MatchString(name) }

// take makes an entry of each difference. It tells whether there was something
// to take.
func (m *moved) take(f *facts, d difference) bool {
	o := m.own
	extra := func(set, to string) bool {
		i := slices.IndexFunc(o.Extra, func(c ownChange) bool { return c.Set == set })
		if i >= 0 && o.Extra[i].To == to {
			return false
		}
		if i >= 0 {
			o.Extra[i].To = to
			return true
		}
		o.Extra = append(o.Extra, ownChange{Kind: "old", Set: set, To: to, Why: todoWhy})
		return true
	}
	if d.attribute == "" {
		if d.field != "Description" {
			return false
		}
		return extra("Description", oneLine(m.hand.resource["Description"]))
	}
	if strings.HasPrefix(d.attribute, "___") {
		return false
	}
	if block, _, inside := strings.Cut(d.attribute, "."); inside {
		if _, ok := o.Blocks[block]; !ok { // a block that no dump has is taken whole
			d.attribute, d.field = block, "Elem"
		}
	}
	if b, ok := o.Blocks[d.attribute]; ok {
		set := schemaFieldOf(d.field)
		to := oneLine(m.hand.fields[d.attribute][set])
		if slices.ContainsFunc(b.Own, func(c ownChange) bool { return c.Set == set }) {
			return false
		}
		b.Own = append(b.Own, ownChange{Kind: "old", Set: set, To: to, Why: todoWhy})
		o.Blocks[d.attribute] = b
		return true
	}
	entry := o.Attributes[d.attribute]
	switch d.field {
	case "Removal":
		// First without an answer, as the dumps can know it; then with the one of
		// the resource by hand.
		if m.tried[d.attribute] >= 3 {
			return false
		}
		m.tried[d.attribute]++
		if m.tried[d.attribute] < 3 {
			o.setRemoval(d.attribute, "old")
		}
		switch m.tried[d.attribute] {
		case 1:
			if o.Removal["old"] = slices.DeleteFunc(o.Removal["old"], func(n string) bool { return n == d.attribute }); len(o.Removal["old"]) == 0 {
				delete(o.Removal, "old")
			}
			return true
		case 2:
			o.setRemoval(d.attribute, f.removalWord(o.Menu, f.argumentOf(o, d.attribute), d.byHand))
			return true
		case 3: // The comparison hides the removal, whatever its name is.
			if m.hand.fields[d.attribute]["DiffSuppressFunc"] == "" {
				return false
			}
			return m.take(f, difference{resource: d.resource, attribute: d.attribute, field: "DiffSuppressFunc", byHand: d.byHand})
		}
		return false
	case "Since":
		if entry.Since != "" {
			return false
		}
		if entry.Since = d.byHand; entry.Since == "" {
			entry.Since = "none"
		}
		o.Attributes[d.attribute] = entry
		return true
	}
	if entry.Use != "" {
		return false
	}
	if _, ok := entry.sets("Schema"); ok {
		return false
	}
	if m.hand.whole[d.attribute] != "" {
		m.takeWhole(f, &entry, d.attribute)
		o.Attributes[d.attribute] = entry
		return true
	}
	fields := m.hand.fields[d.attribute]
	if fields == nil {
		return false
	}
	if schemaFieldOf(d.field) == "DiffSuppressFunc" && m.tried[d.attribute] < 3 {
		m.tried[d.attribute] = 0 // another comparison can show the removal
	}
	if d.field == "Description" && d.byHand != "" { // of the source, before a call around the resource adds to it
		if v, err := types.Eval(token.NewFileSet(), nil, token.NoPos, fields["Description"]); err == nil && v.Value != nil &&
			v.Value.Kind() == constant.String {
			since := regexp.MustCompile(` RouterOS [\d.]+\+\.$`).FindString(d.generated) // the generator adds it
			if text := describeOr(strings.TrimSuffix(constant.StringVal(v.Value), since)); text != entry.Description {
				entry.Description = text
				o.Attributes[d.attribute] = entry
				return true
			}
		}
	}
	if m.habit(&entry, d, fields) {
		o.Attributes[d.attribute] = entry
		return true
	}
	took := false
	sets := []string{schemaFieldOf(d.field)}
	switch d.field {
	case "Validation", "Validation" + sourceText, "Validated":
		sets = []string{"ValidateFunc", "ValidateDiagFunc"}
	case "Items":
		sets = []string{"MinItems", "MaxItems"}
	}
	for _, set := range sets {
		if _, ok := entry.sets(set); ok || len(sets) > 1 && fields[set] == "" && set != "ValidateFunc" {
			continue
		}
		if set == "Description" {
			fields[set] = strings.TrimSpace(fields[set])
		}
		entry.Own = append(entry.Own, ownChange{Kind: "old", Set: set, To: oneLine(fields[set]), Why: todoWhy})
		took = true
	}
	o.Attributes[d.attribute] = entry
	return took
}

// habit takes a difference as one of the habits, if it is one.
func (m *moved) habit(entry *ownAttribute, d difference, fields map[string]string) bool {
	name := ""
	const plain = "&schema.Schema{Type: schema.TypeString}"
	switch schemaFieldOf(d.field) {
	case "Validation", "Validated", "Elem":
		if fields["Computed"] == "true" && fields["Optional"]+fields["Required"] == "" {
			name = "read_only" // which leaves it out
		} else if elem := oneLine(fields["Elem"]); fields["ValidateFunc"]+fields["ValidateDiagFunc"] == "" && (elem == "" || elem == plain) {
			name = "unchecked"
		}
	case "Computed", "Optional", "Required":
		switch {
		case fields["Computed"] == "true" && fields["Optional"]+fields["Required"] == "":
			name = "read_only"
		case fields["Computed"] == "true":
			name = "computed"
		case fields["Required"] == "true":
			name = "required"
		case fields["Optional"] == "true":
			name = "optional"
		}
	case "Description":
		if d.byHand == "" {
			name = "no_description"
		}
	case "Default":
		value := fields["Default"]
		if text, err := strconv.Unquote(value); err == nil {
			value = text
		} else if !regexp.MustCompile(`^(-?\d+|true|false)$`).MatchString(value) {
			return false
		}
		if entry.Default != nil {
			return false
		}
		entry.Default = &value
		return true
	case "DiffSuppressFunc":
		switch {
		case fields["DiffSuppressFunc"] == "" && entry.Default == nil && fields["Default"] == "":
			name = "uncompared"
		case fields["DiffSuppressFunc"] == "AlwaysPresentNotUserProvided" && !slices.Contains(m.own.Removal["hidden"], d.attribute) &&
			fields["Default"] == "" && fields["Required"] == "" && entry.ReadOnly == "" && m.tried[d.attribute] != neverRemoved:
			m.own.setRemoval(d.attribute, "hidden")
			m.tried[d.attribute] = 3 // the comparison has the last word about the removal
			return true
		}
	}
	if name == "" {
		return false
	}
	if slices.Contains(entry.Habits, name) { // a habit can explain two differences of a round
		return m.fresh[d.attribute+" "+name]
	}
	m.fresh[d.attribute+" "+name] = true
	if name == "optional" {
		m.tried[d.attribute] = 0 // now it can be removed
	}
	entry.Habits = uniqueSorted(append(entry.Habits, name))
	return true
}

// whySettingsID is the reason of a MetaId in a menu of settings, where it does nothing
// (SystemResourceRead).
const whySettingsID = "Kept as the default in the schema. The ID in the state comes from the path of the menu."

// whyOfOld is the reason of an entry whose meaning is always the same.
func whyOfOld(set, to string) string {
	for _, known := range []struct{ set, to, why string }{
		{"SchemaVersion", "", "States of older versions are upgraded."},
		{"StateUpgraders", "", "States of older versions are upgraded."},
		{"Wrap", `^(upgrade(Strings|Numbers|Bools)?To\w+\()+_`, "States of an older version, where the attributes had another type, are upgraded."},
		{"Wrap", `^firewallRule\(`, "What the rules of all firewall menus have in common."},
		{"MetaSetUnsetFields", `^firewallRuleSetUnsetFields\(`, "What the rules of all firewall menus have in common."},
		{"MetaId", `^PropId\(Name\)$`, "The ID in the state is the name, not the number that RouterOS gives the item."},
		{"Importer", `ImportStatePassthroughContext`, "The import takes the ID only, and no name=x."},
		{"Importer", `importStatic\(`, "RouterOS has items of its own in the menu, which nobody can import."},
		{"DeleteContext", `deleteStatic\(`, "RouterOS has items of its own in the menu: only the one of the resource goes."},
	} {
		if known.set == set && regexp.MustCompile(known.to).MatchString(to) {
			return known.why
		}
	}
	return todoWhy
}

// schemaFieldOf is the field of schema.Schema for one of describeSchema.
func schemaFieldOf(field string) string {
	field, _, _ = strings.Cut(field, ".")
	return field
}

// makeAll lets the generator write the resources, and takes from the source what
// it asks for.
func (f *facts) makeAll(all []*moved) {
	for _, m := range all {
		if m.own == nil || len(m.stops) > 0 {
			continue
		}
		var err error
		for range 4 {
			if m.made, err = f.generate(m.own); err == nil {
				break
			}
			if !m.answer(f, err) {
				break
			}
		}
		if err != nil {
			m.made = nil
			for _, line := range strings.Split(err.Error(), "\n") {
				m.stops = append(m.stops, "gap: "+strings.TrimPrefix(strings.TrimPrefix(line, m.name+": "), "gap: "))
			}
		}
	}
}

var reFieldGap = regexp.MustCompile(`gap: ([a-z0-9_.]+): (Type|Elem|ValidateFunc): `)
var reRemovalError = regexp.MustCompile(`(?m)^\w+: (?:gap: )?([a-z0-9_.]+): (?:removal: |RouterOS \S+ offers an unset)`)
var reNeverRemoved = regexp.MustCompile(`removal: \S+: ([a-z0-9_.]+) is never removed alone`)
var reIdleHarmless = regexp.MustCompile(`harmless: ([a-z0-9_]+) is protective here, or nothing clears it`)
var reUndecidedReset = regexp.MustCompile(`gap: ([a-z0-9_]+): a removed line sets it back`)

// neverRemoved is for m.tried: the question about the removal does not come up.
const neverRemoved = 4

// answer takes from the source what a gap asks for.
func (m *moved) answer(f *facts, err error) bool {
	took := false
	for _, g := range reFieldGap.FindAllStringSubmatch(err.Error(), -1) {
		took = m.take(f, difference{attribute: g[1], field: strings.Replace(g[2], "ValidateFunc", "Validation", 1)}) || took
	}
	for _, g := range reRemovalError.FindAllStringSubmatch(err.Error(), -1) {
		if !slices.Contains(m.own.Removal["old"], g[1]) {
			m.own.setRemoval(g[1], "")
			took = true
		}
	}
	for _, g := range reUndecidedReset.FindAllStringSubmatch(err.Error(), -1) {
		if m.own.Harmless[g[1]] == "" {
			if m.own.Harmless == nil {
				m.own.Harmless = map[string]string{}
			}
			m.own.Harmless[g[1]] = "TODO why it lets nothing in or through without the line. If it protects, put it into protectiveAttributes instead"
			took = true
		}
	}
	for _, g := range reIdleHarmless.FindAllStringSubmatch(err.Error(), -1) {
		if strings.HasPrefix(m.own.Harmless[g[1]], "TODO") { // The question went away with another answer.
			delete(m.own.Harmless, g[1])
			took = true
		}
	}
	for _, g := range reNeverRemoved.FindAllStringSubmatch(err.Error(), -1) {
		m.tried[g[1]] = neverRemoved
		for way, names := range m.own.Removal {
			if i := slices.Index(names, g[1]); i >= 0 {
				if m.own.Removal[way] = slices.Delete(names, i, i+1); len(m.own.Removal[way]) == 0 {
					delete(m.own.Removal, way)
				}
				took = true
			}
		}
	}
	return took
}

// proveAll compares what the generator makes with the resources by hand, and
// takes the differences into the own parts, until nothing is left to take.
func (f *facts) proveAll(root string, all []*moved) error {
	const rounds = 8
	for round := 0; ; {
		f.makeAll(all)
		var made []*generated
		byName := map[string]*moved{}
		lifted := map[string]string{}
		for _, m := range all {
			if m.made == nil || len(m.stops) > 0 {
				continue
			}
			made = append(made, m.made)
			byName[m.name] = m
			if src, err := m.ownFile(); err != nil {
				return err
			} else if src != "" {
				lifted[strings.TrimPrefix(m.name, "routeros_")+"_own.go"] = src
			}
		}
		if len(made) == 0 {
			return nil
		}
		dir, remove, err := tempDir("own-part")
		if err != nil {
			return err
		}
		differences, err := f.compareGenerated(root, dir, made, lifted)
		remove()
		if err != nil {
			// The compiler names the files: those resources stop, the others go on.
			found := false
			for _, m := range all {
				short := strings.TrimPrefix(m.name, "routeros_")
				if i := strings.Index(err.Error(), "resource_"+short+".go:"); i >= 0 && byName[m.name] != nil {
					line, _, _ := strings.Cut(err.Error()[i:], "\n")
					m.stops, found = append(m.stops, "does not compile: "+line), true
				} else if i := strings.Index(err.Error(), "zz_"+short+"_own.go:"); i >= 0 && byName[m.name] != nil {
					line, _, _ := strings.Cut(err.Error()[i:], "\n")
					m.stops, found = append(m.stops, "does not compile: "+line), true
				}
			}
			if !found {
				return err
			}
			continue // Not a round: the others are not compared yet.
		}
		took := false
		for _, m := range byName {
			m.left, m.fresh = nil, map[string]bool{}
		}
		for _, d := range differences {
			m := byName[d.resource]
			// A function inside the one of the resource has its name, until it is one of its own.
			if d.byHand == "routeros."+m.hand.function && m.hand.lifted[strings.TrimPrefix(d.generated, "routeros.")] != "" {
				continue
			}
			m.left = append(m.left, d)
			if m.take(f, d) {
				took = true
				if round == rounds-1 {
					m.stops = append(m.stops, "does not settle: "+d.String())
				}
			}
		}
		if round++; !took || round == rounds {
			return nil
		}
	}
}

// tempDir is a temporary folder that goes also when somebody stops the command.
func tempDir(name string) (dir string, remove func(), err error) {
	if dir, err = os.MkdirTemp("", name); err != nil {
		return "", nil, err
	}
	sig, done := make(chan os.Signal, 1), make(chan struct{})
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		select {
		case <-sig:
			_ = os.RemoveAll(dir)
			os.Exit(130)
		case <-done:
		}
	}()
	return dir, func() {
		signal.Stop(sig)
		close(done)
		_ = os.RemoveAll(dir)
	}, nil
}

// ownFile is resource_<name>_own.go: the functions that were inside the function
// of the resource.
func (m *moved) ownFile() (string, error) {
	used := map[string]bool{}
	b, err := yaml.Marshal(m.own)
	if err != nil {
		return "", err
	}
	text := string(b)
	for again := true; again; {
		again = false
		for name, src := range m.hand.lifted {
			if !used[name] && regexp.MustCompile(`\b`+name+`\(`).MatchString(text) {
				used[name], again = true, true
				text += src
			}
		}
	}
	if len(used) == 0 {
		return "", nil
	}
	var body strings.Builder
	for _, name := range slices.Sorted(maps.Keys(used)) {
		body.WriteString("\n" + m.hand.lifted[name])
	}
	src, err := goFile("package routeros\n\n", body.String(), m.hand.imports...)
	return string(src), err
}

// ownPartCmd writes the own parts of existing resources to a folder, with a
// report, or that of one resource to the screen.
func ownPartCmd(names, out string) error {
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	f, err := loadFacts("tools/schema_changes")
	if err != nil {
		return err
	}
	src, err := loadSources("routeros")
	if err != nil {
		return err
	}
	all, err := f.ownPartsOf(root, src, *knownFile, names)
	if err != nil {
		return err
	}
	if out != "" {
		if err := os.MkdirAll(out, 0o755); err != nil {
			return err
		}
	}
	for _, m := range all {
		text, err := m.text()
		if err != nil {
			return err
		}
		if out == "" {
			fmt.Print(text)
			if src, err := m.ownFile(); err != nil {
				return err
			} else if src != "" {
				fmt.Printf("---\n# routeros/resource_%s_own.go\n%s", strings.TrimPrefix(m.name, "routeros_"), src)
			}
			continue
		}
		if m.own == nil {
			continue
		}
		if err := os.WriteFile(filepath.Join(out, m.name+".yaml"), []byte(text), 0o644); err != nil {
			return err
		}
		if src, err := m.ownFile(); err != nil {
			return err
		} else if src != "" {
			if err := os.WriteFile(filepath.Join(out, "resource_"+strings.TrimPrefix(m.name, "routeros_")+"_own.go"), []byte(src), 0o644); err != nil {
				return err
			}
		}
	}
	if out != "" {
		fmt.Print(ownPartReport(all))
	}
	return nil
}

// ownPartsOf makes and proves the own parts of these resources (all, or names
// with commas).
func (f *facts) ownPartsOf(root string, src *sources, knownFile, names string) ([]*moved, error) {
	list := strings.Split(names, ",")
	if names == "all" {
		list = nil
		seen := map[string]bool{}
		for _, name := range src.order {
			if !seen[src.resources[name]] && !strings.Contains(src.resources[name], "(") { // Not one that takes arguments, such as ResourceMoveItems.
				seen[src.resources[name]] = true
				list = append(list, name)
			}
		}
		slices.Sort(list)
	}
	known, err := loadKnown(knownFile)
	if err != nil {
		return nil, err
	}
	provider := routeros.Provider()
	var all []*moved
	for _, name := range list {
		m, err := f.newMoved(src, name, provider, known)
		if err != nil {
			return nil, err
		}
		all = append(all, m)
	}
	if err := f.proveAll(root, all); err != nil {
		return nil, err
	}
	for _, m := range all {
		if m.own != nil && m.made != nil {
			f.openTests(m)
		}
	}
	return all, nil
}

// text is the own part as YAML, with what is proven in front.
func (m *moved) text() (string, error) {
	var b bytes.Buffer
	switch {
	case len(m.stops) > 0:
		fmt.Fprintf(&b, "# %s: not finished, as the command cannot do this:\n", m.name)
		for _, s := range m.stops {
			fmt.Fprintf(&b, "#   %s\n", strings.ReplaceAll(s, "\n", " "))
		}
	case len(m.left) > 0:
		fmt.Fprintf(&b, "# %s: not the same schema yet:\n", m.name)
		for _, d := range m.left {
			fmt.Fprintf(&b, "#   %s\n", strings.ReplaceAll(d.String(), "\n", " "))
		}
	default:
		b.WriteString("# The schema is the one of the resource by hand. Each TODO needs a person; the entries old and the\n" +
			"# habits can go with the next major release.\n")
	}
	if len(m.aliases) > 0 {
		fmt.Fprintf(&b, "# Also %s: the line in provider.go stays.\n", strings.Join(m.aliases, ", "))
	}
	if m.own == nil {
		return b.String(), nil
	}
	for _, line := range m.open {
		fmt.Fprintf(&b, "# TODO %s\n", line)
	}
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(toNode(reflect.ValueOf(*m.own), false)); err != nil {
		return "", err
	}
	return b.String(), enc.Close()
}

// openTests asks for the values that neither the standard nor the prepared ones
// have, and says what the generator refuses.
func (f *facts) openTests(m *moved) {
	t := &m.own.Test
	open := maps.Clone(t.Untested)
	if open == nil {
		open = map[string]string{}
	}
	for _, a := range m.made.attributes {
		_, given := t.Values[a.name]
		apart := slices.ContainsFunc(t.Apart, func(p ownApart) bool { _, ok := p.Values[a.name]; return ok })
		if a.settable() && a.values == [2]string{} && a.name != "place_before" && !given && !apart && open[a.name] == "" {
			open[a.name] = todoTest
		}
	}
	if len(open) > 0 {
		t.Untested = open
	}
	if _, err := f.testData(m.made); err != nil {
		for _, line := range strings.Split(err.Error(), "\n") {
			m.open = append(m.open, strings.TrimPrefix(line, m.name+": "))
		}
	}
}

// toNode is a value without its empty fields. A map or a list that is there and
// empty is an answer, and stays.
func toNode(v reflect.Value, flow bool) *yaml.Node {
	n := &yaml.Node{}
	switch v.Kind() {
	case reflect.Pointer:
		return toNode(v.Elem(), flow)
	case reflect.Struct:
		if raw, ok := v.Interface().(yaml.Node); ok {
			return &raw
		}
		n.Kind = yaml.MappingNode
		for _, f := range reflect.VisibleFields(v.Type()) {
			key := f.Tag.Get("yaml")
			field := v.FieldByIndex(f.Index)
			if key == "" || field.IsZero() || isOpenOnly(key) && field.Len() == 0 {
				continue
			}
			n.Content = append(n.Content, textNode(key), toNode(field, false))
		}
		if v.Type() == reflect.TypeFor[ownChange]() {
			n.Style = yaml.FlowStyle
		}
	case reflect.Map:
		n.Kind = yaml.MappingNode
		keys := v.MapKeys()
		slices.SortFunc(keys, func(a, b reflect.Value) int { return strings.Compare(a.String(), b.String()) })
		for _, k := range keys {
			n.Content = append(n.Content, textNode(k.String()), toNode(v.MapIndex(k), false))
		}
	case reflect.Slice, reflect.Array:
		n.Kind = yaml.SequenceNode
		for i := range v.Len() {
			n.Content = append(n.Content, toNode(v.Index(i), false))
		}
		if v.Type().Elem().Kind() == reflect.String {
			n.Style = yaml.FlowStyle
		}
	default:
		_ = n.Encode(v.Interface())
		if strings.Contains(n.Value, "\n") {
			n.Style = yaml.LiteralStyle
		}
	}
	return n
}

// isOpenOnly tells whether an empty map says nothing: only secrets, replaced and
// required are questions of the generator.
func isOpenOnly(key string) bool {
	return slices.Contains([]string{"not_secrets", "skipped", "left_out", "not_shown", "rename", "blocks", "removal"}, key)
}

func textNode(s string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Value: s} }

// size counts what is not the standard.
func (m *moved) size() (entries, open int) {
	o := m.own
	entries = len(o.Extra) + len(o.Meta) + len(o.Removal["hidden"]) + len(o.Removal["old"])
	if o.Wrap.To != "" {
		entries++
	}
	for _, a := range o.Attributes {
		entries += len(a.Own) + len(a.Habits)
		if a.Default != nil {
			entries++
		}
		if a.Since != "" {
			entries++
		}
	}
	for _, b := range o.Blocks {
		entries += len(b.Own)
	}
	b, _ := json.Marshal(toMap(o))
	return entries, strings.Count(string(b), "TODO")
}

func toMap(o *ownPart) any {
	var out map[string]any
	b, _ := yaml.Marshal(toNode(reflect.ValueOf(*o), false))
	_ = yaml.Unmarshal(b, &out)
	return out
}

// ownPartReport counts what the move of the resources needs.
func ownPartReport(all []*moved) string {
	var b strings.Builder
	proven, byEntries, stops := 0, map[string]int{}, map[string][]string{}
	for _, m := range all {
		state := "proven"
		switch {
		case len(m.stops) > 0:
			state = "stops: " + strings.ReplaceAll(strings.Join(m.stops, "; "), "\n", " ")
			for _, s := range m.stops {
				stops[s] = append(stops[s], m.name)
			}
		case len(m.left) > 0:
			state = fmt.Sprintf("%d differences: %s", len(m.left), m.left[0])
		default:
			proven++
		}
		if len(m.open) > 0 {
			state += fmt.Sprintf("; tests: %d open: %s", len(m.open), m.open[0])
		}
		entries, open := 0, 0
		if m.own != nil {
			entries, open = m.size()
		}
		if len(m.stops) == 0 && len(m.left) == 0 {
			switch {
			case entries == 0:
				byEntries["0"]++
			case entries <= 5:
				byEntries["1-5"]++
			case entries <= 15:
				byEntries["6-15"]++
			default:
				byEntries["16+"]++
			}
		}
		fmt.Fprintf(&b, "%s | %d | %d | %s\n", m.name, entries, open, state)
	}
	fmt.Fprintf(&b, "\n%d of %d proven; by the number of entries that are not the standard:", proven, len(all))
	for _, k := range []string{"0", "1-5", "6-15", "16+"} {
		fmt.Fprintf(&b, " %s: %d", k, byEntries[k])
	}
	b.WriteString("\n")
	keys := slices.Sorted(maps.Keys(stops))
	slices.SortStableFunc(keys, func(a, b string) int { return len(stops[b]) - len(stops[a]) })
	for _, k := range keys {
		fmt.Fprintf(&b, "%d %s: %s\n", len(stops[k]), strings.ReplaceAll(k, "\n", " "), strings.Join(stops[k], " "))
	}
	return b.String()
}
