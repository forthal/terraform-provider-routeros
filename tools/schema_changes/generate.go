package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/format"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
	"gopkg.in/yaml.v3"
)

// The generator of resources (ADR-0007). A resource is built from two things:
//
//   - the standard part: what the dumps say about its menu. The names, types,
//     ranges and keywords of the arguments (syntax/), lists and what add
//     requires (lists/, added/), the commands, the read-only fields and those
//     that can be unset (menus/), and two values of each argument for the test
//     (samples.txt);
//   - the own part: resources/<resource>.yaml, written by a person. It has the
//     descriptions, the answers to what no dump says, and what is different in
//     this menu, each with a reason (why).
//
// What is not in either is a gap: the generator names it and writes nothing.
const resourcesDir = "tools/schema_changes/resources"

// ownPart is resources/<resource>.yaml.
type ownPart struct {
	Resource    string `yaml:"resource"`
	Menu        string `yaml:"menu"`
	Function    string `yaml:"function"` // where it is not the resource's name in camel case
	Docs        string `yaml:"docs"`
	Description string `yaml:"description"`

	// The answers no dump has. Each has to be there, also when it is empty.
	Required []string          `yaml:"required"` // where the probe has not added an item to the menu
	Replaced map[string]string `yaml:"replaced"` // attribute: why a change needs a new item
	Secrets  map[string]string `yaml:"secrets"`  // attribute: why, where the name does not tell
	// NotSecrets sound like a secret and are none.
	NotSecrets map[string]string `yaml:"not_secrets"`
	// Ordered: the order of the items means something, so that the resource has
	// place_before. Asked where the menu has move.
	Ordered *bool `yaml:"ordered"`
	// Removal: what clears a field when its value is removed from the
	// configuration, where RouterOS has no unset for it and the probe could not
	// measure it: empty, or the value to send (none, no). keep: the value of the
	// router stays, and the plan shows nothing. unknown: the plan refuses the
	// removal.
	Removal map[string][]string `yaml:"removal"`
	// Skipped are read-only fields without an attribute: counters.
	Skipped map[string]string `yaml:"skipped"`

	// Example is the text of examples/resources/<resource>/resource.tf.
	Example string `yaml:"example"`
	// Needs is what a router needs for the tests, where a CHR lacks it.
	Needs ownNeeds `yaml:"needs"`
	// Setup is what the probe and the tests need to add an item.
	Setup ownSetup `yaml:"setup"`
	// Careful are the attributes that the probe and the tests write only some
	// values of.
	Careful map[string]ownCareful `yaml:"careful"`

	Attributes map[string]ownAttribute `yaml:"attributes"`
	// Extra are fields of schema.Resource, such as StateUpgraders: a call of a
	// function in resource_<name>_own.go.
	Extra []ownChange `yaml:"extra"`
}

// ownNeeds is needs of the lifecycle test (routeros/provider_lifecycle_test.go),
// without the release: the dumps have that.
type ownNeeds struct {
	Package    string `yaml:"package"`
	Arch       string `yaml:"arch"`
	DeviceMode string `yaml:"device_mode"`
	Hardware   string `yaml:"hardware"`
}

// ownSetup has the names and values of RouterOS, not of Terraform.
type ownSetup struct {
	Needs []setupItem       `yaml:"needs"` // items of other menus, in this order
	Set   map[string]string `yaml:"set"`   // arguments that add needs, and does not name in its error, or that refer to needs
	// Other are arguments for a second item of another kind, where a default can
	// depend on them: a /128 next to a /64.
	Other map[string]string `yaml:"other"`
}

type setupItem struct {
	Menu string            `yaml:"menu"`
	Set  map[string]string `yaml:"set"`
}

// probeParts is what the probe reads in the own parts.
type probeParts struct {
	menus   []string
	setups  map[string]ownSetup
	careful map[string]map[string]ownCareful
}

// loadProbeParts takes parts with a TODO, as the probe runs before the gaps are
// filled. A key that nobody knows is an error: it could be a misspelled careful.
func loadProbeParts(dir string) (*probeParts, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, field := range reflect.VisibleFields(reflect.TypeFor[ownPart]()) {
		known[field.Tag.Get("yaml")] = true
	}
	out := &probeParts{setups: map[string]ownSetup{}, careful: map[string]map[string]ownCareful{}}
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		var keys map[string]any
		var own struct {
			Menu    string                `yaml:"menu"`
			Setup   *ownSetup             `yaml:"setup"`
			Careful map[string]ownCareful `yaml:"careful"`
		}
		if err := errors.Join(yaml.Unmarshal(b, &keys), yaml.Unmarshal(b, &own)); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		for _, key := range slices.Sorted(maps.Keys(keys)) {
			if !known[key] {
				return nil, fmt.Errorf("%s: an own part has no key %s", file, key)
			}
		}
		out.menus = append(out.menus, own.Menu)
		if own.Setup != nil {
			out.setups[own.Menu] = *own.Setup
		}
		if own.Careful != nil {
			out.careful[own.Menu] = own.Careful
		}
	}
	return out, nil
}

type ownAttribute struct {
	Description string `yaml:"description"`
	ReadOnly    string `yaml:"read_only"` // the type of a field that only reading shows
	List        *bool  `yaml:"list"`      // one value or several, where neither the syntax nor the probe tells
	Order       string `yaml:"order"`     // of a list: matters, or nothing
	Words       string `yaml:"words"`     // closed: the words of the console are all there are; or open
	// Own is what differs from the standard.
	Own []ownChange `yaml:"own"`
}

// ownChange sets one field of the schema to a Go expression.
type ownChange struct {
	// Kind is why it differs. dump: the dumps do not have it, or have it wrong;
	// own: this menu needs it; old: a mistake or a habit of the provider that a
	// configuration may rely on, to go with the next major release.
	Kind string `yaml:"kind"`
	Set  string `yaml:"set"`
	To   string `yaml:"to"` // empty: the field goes away
	Why  string `yaml:"why"`
}

func (c ownChange) check() error {
	if c.Set == "" || strings.TrimSpace(c.Why) == "" || !slices.Contains([]string{"dump", "own", "old"}, c.Kind) {
		return fmt.Errorf("an own entry needs kind (dump, own or old), set and why: %+v", c)
	}
	return nil
}

func (c ownChange) comment() string {
	return fmt.Sprintf("// %s (%s): %s\n", c.Set, c.Kind, strings.Join(strings.Fields(c.Why), " "))
}

// field is a field of a schema.Schema and its Go expression.
type field struct{ name, value string }

// genAttribute is one attribute of the resource to write.
type genAttribute struct {
	name, arg string
	helper    string  // the whole schema: PropCommentRw
	fields    []field // or its fields
	values    string  // two values for the test, "" without
	fixed     bool    // both are the same: careful has no other
	since     string  // the first release with it, "" where long-term or the first release of the menu has it
	clear     clearRule
}

type generated struct {
	own        *ownPart
	info       menuInfo
	since      string // the first release with the menu, where long-term lacks it
	attributes []genAttribute
}

// facts is what the dumps say.
type facts struct {
	syntax  map[string]syntaxDump
	menus   map[string]map[string]menuInfo
	probes  map[string]probeDump
	cleared map[string]map[string]clearBehavior
	samples []sampleLine
}

// syntaxOrder: what the first of these says about an argument is used, and the
// words and ranges of the others are added to it.
var syntaxOrder = []string{"7.25.3", "7.25.3-arm64", "7.25.3-hapax3", "7.25.3-hapac3", "7.26rc2", "7.24.8"}

// loadFacts reads the files below dir (tools/schema_changes).
func loadFacts(dir string) (*facts, error) {
	f := &facts{menus: map[string]map[string]menuInfo{}}
	var err error
	if f.syntax, err = loadSyntaxDumps(filepath.Join(dir, "syntax")); err != nil {
		return nil, err
	}
	for _, v := range syntaxOrder {
		if f.syntax[v] == nil {
			return nil, fmt.Errorf("no syntax dump of %s", v)
		}
	}
	files, err := filepath.Glob(filepath.Join(dir, "menus", "*.txt"))
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		if f.menus[strings.TrimSuffix(filepath.Base(file), ".txt")], err = loadMenus(file); err != nil {
			return nil, err
		}
	}
	if f.probes, err = loadProbeDumps(filepath.Join(dir, "lists"), filepath.Join(dir, "added")); err != nil {
		return nil, err
	}
	if f.cleared, err = loadClearedDumps(filepath.Join(dir, "cleared")); err != nil {
		return nil, err
	}
	f.samples, err = loadSamples(filepath.Join(dir, "samples.txt"))
	return f, err
}

// info joins what the releases say about a menu.
func (f *facts) info(menu string) (menuInfo, bool) {
	var out menuInfo
	found := false
	for _, v := range slices.Sorted(maps.Keys(f.menus)) {
		if m, ok := f.menus[v][menu]; ok {
			found = true
			out.Commands = uniqueSorted(append(out.Commands, m.Commands...))
			out.Read = uniqueSorted(append(out.Read, m.Read...))
			out.Unset = uniqueSorted(append(out.Unset, m.Unset...))
		}
	}
	return out, found
}

// arguments lists the arguments of a menu, with the first release that has one
// the first release with the menu lacks. That a real router has one more does not
// tell since when.
func (f *facts) arguments(menu string) map[string]string {
	out := map[string]string{}
	first := ""
	for _, v := range sortedVersions(f.syntax) {
		args := f.syntax[v].args(menu)
		if strings.Contains(v, "-") || len(args) == 0 {
			continue
		}
		since := minorOf(v)
		if first == "" || first == since {
			first, since = minorOf(v), ""
		}
		for _, arg := range args {
			if _, ok := out[arg]; !ok {
				out[arg] = since
			}
		}
	}
	for _, v := range syntaxOrder {
		for _, arg := range f.syntax[v].args(menu) {
			if strings.Contains(v, "-") && (out[arg] == minorOf(v) || !slices.Contains(slices.Collect(maps.Keys(out)), arg)) {
				out[arg] = ""
			}
		}
	}
	return out
}

// menuSince is the first release with a menu that long-term lacks, or "".
func (f *facts) menuSince(menu string) string {
	since := ""
	for i, v := range slices.DeleteFunc(sortedVersions(f.syntax), func(v string) bool { return strings.Contains(v, "-") }) {
		if len(f.syntax[v].args(menu)) > 0 {
			if i > 0 {
				since = minorOf(v)
			}
			break
		}
	}
	return since
}

// typeOf joins the types that the releases give an argument.
func (f *facts) typeOf(menu, arg string) (rosType, argSyntax) {
	var t rosType
	var first argSyntax
	found := false
	for _, v := range syntaxOrder {
		a, ok := f.syntax[v].get(menu, arg)
		if !ok {
			continue
		}
		next := classify(arg, a)
		if !found {
			t, first, found = next, a, true
			continue
		}
		t.Words = uniqueSorted(append(slices.Clone(t.Words), next.Words...))
		for _, r := range next.Ints {
			if len(t.Ints) > 0 && !slices.Contains(t.Ints, r) {
				t.Ints = append(t.Ints, r)
			}
		}
	}
	return t, first
}

// probe is the verdict of the list probe on an argument: the first release
// that has one.
func (f *facts) probe(menu, arg string) (argBehavior, bool) {
	for _, v := range syntaxOrder {
		if b, ok := f.probes[v].Args[menu+" "+arg]; ok && b.verdict() != obsUnknown {
			return b, true
		}
	}
	return argBehavior{}, false
}

// added is what the probe saw when it added an item.
func (f *facts) added(menu string) (menuFresh, bool) {
	for _, v := range syntaxOrder {
		if m, ok := f.probes[v].Menus[menu]; ok && m.Added {
			return m, true
		}
	}
	return menuFresh{}, false
}

// reSecretName is reSecretAttribute of the tests of the provider, which decide
// in the end: a name that sounds like a secret is one until not_secrets says why
// it is not.
var reSecretName = regexp.MustCompile(`(^|_)(password|passphrase|passwd|secrets?|psk|ppk|pin|otp|[a-z0-9]*keys?|` +
	`tokens?|credentials?|cookies?|signature|private|identity|contents|file_content|pem|qr|raw_value)(_|$)`)

// readHelpers are the read-only fields that are the same in every menu.
var readHelpers = map[string]string{
	"default": "KeyDefault: PropDefaultRo", "dynamic": "KeyDynamic: PropDynamicRo", "inactive": "KeyInactive: PropInactiveRo",
	"invalid": "KeyInvalid: PropInvalidRo", "running": "KeyRunning: PropRunningRo",
}

func snake(arg string) string { return strings.NewReplacer("-", "_", ".", "_").Replace(arg) }

// readOwnPart reads an own part and lists its gaps: every TODO in it.
func readOwnPart(name string, b []byte) (*ownPart, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(b, &root); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	var errs []error
	var gaps func(path string, n *yaml.Node)
	gaps = func(path string, n *yaml.Node) {
		if n.Kind == yaml.ScalarNode && strings.HasPrefix(n.Value, "TODO") {
			errs = append(errs, fmt.Errorf("%s:%d: gap: %s: %s", name, n.Line, path, strings.TrimPrefix(n.Value, "TODO ")))
		}
		for i, c := range n.Content {
			p := path
			if n.Kind == yaml.MappingNode {
				if i%2 == 0 {
					continue
				}
				p = strings.TrimPrefix(path+"."+n.Content[i-1].Value, ".")
			}
			gaps(p, c)
		}
	}
	gaps("", &root)
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	own := &ownPart{}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(own); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return own, nil
}

// standardOnly returns the own part without what differs from the standard:
// what is left is what the dumps and the answers alone make.
func (o *ownPart) standardOnly() *ownPart {
	out := *o
	out.Extra = nil
	out.Attributes = map[string]ownAttribute{}
	for name, a := range o.Attributes {
		a.Own = nil
		out.Attributes[name] = a
	}
	return &out
}

// generate builds a resource, or says what is missing.
func (f *facts) generate(own *ownPart) (*generated, error) {
	g := &generated{own: own}
	var errs []error
	gap := func(format string, a ...any) {
		errs = append(errs, fmt.Errorf("%s: gap: "+format, append([]any{own.Resource}, a...)...))
	}
	wrong := func(format string, a ...any) {
		errs = append(errs, fmt.Errorf("%s: "+format, append([]any{own.Resource}, a...)...))
	}
	info, ok := f.info(own.Menu)
	args := f.arguments(own.Menu)
	if !ok || len(args) == 0 {
		return nil, fmt.Errorf("%s: no dump has the menu %s", own.Resource, own.Menu)
	}
	g.info, g.since = info, f.menuSince(own.Menu)
	item := info.has("add")
	if !item && info.has("find") {
		return nil, fmt.Errorf("%s: gap: %s has items and no add: the router makes them, and the standard has no create "+
			"for that", own.Resource, own.Menu)
	}

	if !info.has("set") {
		return nil, fmt.Errorf("%s: gap: %s has no set: comment and disabled would have to replace the item, and the "+
			"standard has nothing for that", own.Resource, own.Menu)
	}
	if info.has("move") != (own.Ordered != nil) {
		gap("ordered: true or false where the menu has move, and only there")
	}
	if own.Ordered != nil && *own.Ordered {
		g.attributes = append(g.attributes, genAttribute{name: "place_before", helper: "KeyPlaceBefore: PropPlaceBefore"})
	}

	required := map[string]bool{}
	fresh, measured := f.added(own.Menu)
	switch {
	case !item:
		if own.Required != nil {
			wrong("required: a settings menu requires nothing")
		}
	case measured && own.Required != nil:
		wrong("required: the probe has measured it (%s): leave it out", strings.Join(fresh.Required, ", "))
	case !measured && own.Required == nil:
		gap("required: which arguments add refuses to go without; the probe has not added an item to %s", own.Menu)
	}
	for _, arg := range fresh.Required {
		required[snake(arg)] = true
	}
	for _, name := range own.Required {
		required[name] = true
	}
	if own.Replaced == nil && item {
		gap("replaced: which changes need a new item")
	}
	if own.Example == "" {
		gap("example: the text of resource.tf")
	} else if _, err := own.exampleLabel(); err != nil {
		wrong("%w", err)
	}
	if own.Secrets == nil {
		gap("secrets: arguments that are a secret although the name does not tell")
	}

	// Every name in the own part has to be an attribute.
	attributes := map[string]string{} // attribute: argument
	for arg := range args {
		attributes[snake(arg)] = arg
	}
	read := map[string]string{}
	for _, arg := range info.Read {
		read[snake(arg)] = arg
	}
	known := func(where string, names ...string) {
		for _, n := range names {
			if attributes[n] == "" {
				wrong("%s: %s has no argument for %s", where, own.Menu, n)
			}
		}
	}
	reasons := func(where string, m map[string]string) {
		for _, n := range slices.Sorted(maps.Keys(m)) {
			if strings.TrimSpace(m[n]) == "" {
				wrong("%s: no reason for %s", where, n)
			}
			if where != "skipped" {
				known(where, n)
			} else if read[n] == "" {
				wrong("skipped: %s has no read-only field for %s", own.Menu, n)
			}
		}
	}
	known("required", own.Required...)
	for _, n := range slices.Sorted(maps.Keys(own.Careful)) {
		known("careful", n)
		if err := own.Careful[n].check(); err != nil {
			wrong("careful: %s: %w", n, err)
		}
	}
	for _, way := range slices.Sorted(maps.Keys(own.Removal)) {
		known("removal: "+way, own.Removal[way]...)
	}
	reasons("replaced", own.Replaced)
	reasons("secrets", own.Secrets)
	reasons("not_secrets", own.NotSecrets)
	reasons("skipped", own.Skipped)
	for n, a := range own.Attributes {
		if attributes[n] == "" && read[n] == "" {
			wrong("attributes: no release has %s in %s", n, own.Menu)
		}
		for _, c := range a.Own {
			if err := c.check(); err != nil {
				wrong("attributes: %s: %w", n, err)
			}
		}
	}
	for _, c := range own.Extra {
		if err := c.check(); err != nil {
			wrong("extra: %w", err)
		}
	}

	for _, name := range slices.Sorted(maps.Keys(attributes)) {
		a, err := f.argument(own, info, name, attributes[name], args[attributes[name]], required[name])
		if err != nil {
			errs = append(errs, err)
			continue
		}
		g.attributes = append(g.attributes, *a)
	}
	for _, name := range slices.Sorted(maps.Keys(read)) {
		a := own.Attributes[name]
		if own.Skipped[name] != "" {
			continue
		}
		if h := readHelpers[name]; h != "" && len(a.Own) == 0 {
			g.attributes = append(g.attributes, genAttribute{name: name, helper: h})
			continue
		}
		if a.ReadOnly == "" || a.Description == "" {
			gap("%s is read-only: give its type and a description, or a reason to skipped", name)
			continue
		}
		g.attributes = append(g.attributes, genAttribute{name: name, arg: read[name], fields: changed([]field{
			{"Type", "schema.Type" + a.ReadOnly}, {"Computed", "true"}, {"Description", goText(a.Description)}}, a.Own)})
	}
	slices.SortFunc(g.attributes, func(a, b genAttribute) int { return strings.Compare(a.name, b.name) })
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return g, nil
}

// changed puts the own entries over the standard fields.
func changed(fields []field, own []ownChange) []field {
	for _, c := range own {
		i := slices.IndexFunc(fields, func(f field) bool { return f.name == c.Set })
		switch {
		case i < 0 && c.To != "":
			fields = append(fields, field{c.Set, c.To})
		case i >= 0 && c.To == "":
			fields = slices.Delete(fields, i, i+1)
		case i >= 0:
			fields[i].value = c.To
		}
	}
	return fields
}

// argument builds the attribute of one argument.
func (f *facts) argument(own *ownPart, info menuInfo, name, arg, since string, required bool) (*genAttribute, error) {
	a, entry := own.Attributes[name]
	var errs []error
	gap := func(format string, v ...any) {
		errs = append(errs, fmt.Errorf("%s: gap: %s: "+format, append([]any{own.Resource, name}, v...)...))
	}
	t, syntax := f.typeOf(own.Menu, arg)
	b, probed := f.probe(own.Menu, arg)
	out := &genAttribute{name: name, arg: arg, since: since}

	secret := own.Secrets[name] != "" || reSecretName.MatchString(name) && own.NotSecrets[name] == ""
	replaced := own.Replaced[name] != ""

	switch name { // the same in every menu
	case "comment":
		out.helper = "KeyComment: PropCommentRw"
		out.values = `{"lifecycle", "lifecycle changed"}`
	case "disabled":
		out.helper = "KeyDisabled: PropDisabledRw"
		out.values = "{true, false}"
	}
	safe, careful := own.Careful[name]
	if out.helper != "" && len(a.Own) == 0 {
		if careful {
			out.values, out.fixed = safe.testValues("Bool", secret)
		}
		return out, nil
	}
	out.helper = ""
	sets := func(field string) (string, bool) { // what the own part has for a field
		i := slices.IndexFunc(a.Own, func(c ownChange) bool { return c.Set == field })
		if i < 0 {
			return "", false
		}
		return a.Own[i].To, true
	}
	if (!entry || a.Description == "") && (name != "name" || !replaced) {
		gap("no entry with a description")
	}

	// The type.
	add := func(name, value string) { out.fields = append(out.fields, field{name, value}) }
	var validate, compare, elem string
	list := t.List
	switch {
	case probed && b.verdict() == obsList:
		list = true
	case probed && b.verdict() == obsSingle:
		list = false
	case a.List != nil:
		list = *a.List
	case t.Unknown:
		gap("list: the dumps say nothing about the value")
	case t.asksList():
		gap("list: one value or several; the probe has not written %s of %s", arg, own.Menu)
	}
	words := t.closedEnum()
	if t.Open && !t.Bool && len(t.Words) > 0 && !t.Names && !t.Other {
		switch a.Words {
		case "closed":
			words = true
		case "open":
		default:
			gap("words: closed, if %s are all it takes, or open", strings.Join(t.Words, ", "))
		}
	}
	quoted := func() string { return goWords(t.Words) }
	mac := strings.Contains(syntaxText(syntax), "(MAC address)")
	hides := false // the comparison also hides a removal
	kind := "String"
	switch {
	case t.Bool:
		kind = "Bool"
		out.values = "{true, false}"
	case list:
		switch {
		case b.Order == "sorted" || b.Dup == "dropped":
			kind = "Set"
		case a.Order == "nothing":
			kind = "Set"
		case a.Order == "matters":
			kind = "List"
		default:
			gap("order: matters or nothing; RouterOS keeps the order given, or was not asked")
		}
		elem = "ListElem()"
		if words {
			elem = "ListElem(" + quoted() + ")"
		}
		switch {
		case secret:
			elem = "SecretListElem()"
		case mac:
			elem = "ListElemFunc(validateMac)"
		}
	case t.onlyInts():
		kind = "Int"
		lo, hi := bounds(t.Ints)
		switch {
		case lo == 0 && hi == math.MaxUint16:
			validate = "Validation64k"
		case hi > math.MaxInt32:
			validate = fmt.Sprintf("ValidationInt(%d, %d)", lo, hi)
		default:
			validate = fmt.Sprintf("validation.IntBetween(%d, %d)", lo, hi)
		}
	case t.Time:
		validate, compare, hides = "ValidationTime", "TimeEqual", true
		if len(t.Words) > 0 {
			validate = "ValidationTimeOr(" + quoted() + ")"
		}
	case len(t.Ints) > 0 && !t.Other && !t.String && !t.Open:
		lo, hi := bounds(t.Ints)
		validate, compare, hides = fmt.Sprintf("ValidationNumber(%d, %d, %s)", lo, hi, quoted()), "HexEqual", true
	case words:
		validate = "validation.StringInSlice([]string{" + quoted() + "}, false)"
	case mac:
		validate, compare = "validateMac", "MacAddressEqual"
	default:
		validate = addressValidation(syntax)
	}

	// Where the syntax says more than the standard reads, it would write a type or
	// a validation that refuses what RouterOS takes.
	_, ownType := sets("Type")
	_, ownValidate := sets("ValidateFunc")
	_, ownElem := sets("Elem")
	_, ownCompare := sets("DiffSuppressFunc")
	if kind == "Int" && t.Plural && !ownType {
		gap("Type: the syntax has only %s, which can be a part of the value: is it a number? Say so in own", syntax.Syntax[0].Symbol)
	}
	if strings.Contains(syntaxText(syntax), "[!]") {
		switch {
		case elem != "" && elem != "ListElem()" && !ownElem:
			gap("Elem: RouterOS takes a value with !, and %s refuses it: one in own that does not", elem)
		case kind == "Int" && !ownType:
			gap("Type: RouterOS takes a value with !, which a number cannot have: a Type and a ValidateFunc in own")
		case validate != "" && !ownValidate:
			gap("ValidateFunc: RouterOS takes a value with !, and %s refuses it: one in own that does not", validate)
		}
	}

	// What happens to it.
	var ways []string
	for _, way := range slices.Sorted(maps.Keys(own.Removal)) {
		if slices.Contains(own.Removal[way], name) {
			ways = append(ways, way)
		}
	}
	keep := slices.Contains(ways, "keep")
	switch never := required || replaced || name == "name"; {
	case never && len(ways) > 0:
		errs = append(errs, fmt.Errorf("%s: removal: %s: %s is never removed alone", own.Resource, ways[0], name))
	case never, name == "enabled" && t.Bool && len(a.Own) == 0: // PropEnabled keeps the value, as PropDisabledRw
	default:
		hiddenBy := ""
		if hides && !ownCompare {
			hiddenBy = compare
		}
		var err error
		if out.clear, err = f.clearRuleOf(own.Menu, arg, ways, hiddenBy); err != nil {
			if text, ok := strings.CutPrefix(err.Error(), "gap: "); ok {
				gap("%s", text)
			} else {
				errs = append(errs, fmt.Errorf("%s: %s: %w", own.Resource, name, err))
			}
		}
	}

	switch {
	case name == "name" && len(a.Own) == 0 && !secret:
		if replaced {
			out.helper = "KeyName: PropNameForceNewRw"
		} else {
			out.helper = "KeyName: PropName(" + goText(a.Description) + ")"
		}
		out.values = `{"lifecycle", "lifecycle-changed"}`
	case name == "enabled" && t.Bool && len(a.Own) == 0:
		out.helper = "KeyEnabled: PropEnabled(" + goText(a.Description) + ")"
	}
	if out.helper == "" {
		add("Type", "schema.Type"+kind)
		if required || name == "name" {
			add("Required", "true")
		} else {
			add("Optional", "true")
		}
		if replaced {
			add("ForceNew", "true")
		}
		if secret {
			add("Sensitive", "true")
		}
		description := a.Description
		if since != "" {
			description += " RouterOS " + since + "+."
		}
		add("Description", goText(description))
		if elem != "" {
			add("Elem", elem)
		}
		if validate != "" {
			add("ValidateFunc", validate)
		}
		switch {
		case compare != "" && keep && !hides:
			add("DiffSuppressFunc", "NotUserProvidedOr("+compare+")")
		case compare != "":
			add("DiffSuppressFunc", compare)
		case keep:
			add("DiffSuppressFunc", "AlwaysPresentNotUserProvided")
		}
		out.fields = changed(out.fields, a.Own)
	}
	if to, ok := sets("Type"); ok {
		kind = strings.TrimPrefix(to, "schema.Type")
	}
	switch {
	case careful:
		out.values, out.fixed = safe.testValues(kind, secret)
	case out.values == "":
		out.values = f.testValues(own.Menu, name, arg, kind, secret, t, syntax)
	}
	return out, errors.Join(errs...)
}

func syntaxText(a argSyntax) string {
	var s strings.Builder
	for _, n := range a.Syntax {
		s.WriteString(n.Text + "\n")
	}
	return s.String()
}

// addressValidation is for an argument that takes an IP address and nothing
// else.
func addressValidation(a argSyntax) string {
	const v4, v6 = "A.B.C.D    (IP address)", "see documentation"
	var texts []string
	for _, n := range a.Syntax {
		texts = append(texts, n.Text)
	}
	switch {
	case slices.Equal(texts, []string{v4}):
		return "validation.IsIPv4Address"
	case len(texts) == 3 && slices.Contains([]string{"IpAddress | Ipv6Address", "Address | Ipv6Address", "Ip | Ipv6"}, texts[0]) &&
		slices.Equal(texts[1:], []string{v4, v6}),
		slices.Equal(texts, []string{"Ipv6 | Ip", v6, v4}):
		return "validation.IsIPAddress"
	}
	return ""
}

func bounds(ranges []intRange) (int64, int64) {
	lo, hi := ranges[0].Min, ranges[0].Max
	for _, r := range ranges {
		lo, hi = min(lo, r.Min), max(hi, r.Max)
	}
	return lo, hi
}

// testValues are two values for the lifecycle test, or nothing: the test then
// asks for them, or for a reason.
func (f *facts) testValues(menu, name, arg, kind string, secret bool, t rosType, syntax argSyntax) string {
	if secret {
		return `{"lifecycle-Test-1", "lifecycle-Test-2"}`
	}
	var v []string
	line, given := samplesFor(f.samples, menu, arg)
	switch {
	case given:
		v = line.values
	case t.Time:
		v = []string{"5s", "10s"}
	case t.String && !t.Other && !t.Part:
		v = []string{"lifecycle", "lifecycle-changed"}
	default:
		v = sampleValues(arg, syntax)
	}
	return valuePair(kind, v)
}

// testValues are those that are safe, and whether there is only one.
func (c ownCareful) testValues(kind string, secret bool) (pair string, fixed bool) {
	switch {
	case len(c.Only) == 0 || secret:
		return "", false
	case kind == "Bool" && len(c.Only) == 1:
		v := yesNo(c.Only[0]) == "yes"
		return fmt.Sprintf("{%[1]t, %[1]t}", v), true
	case kind == "Bool":
		return "{true, false}", false
	case len(c.Only) == 1:
		return "", false // The test asks for a second one, or for a reason.
	}
	return valuePair(kind, c.Only), false
}

func valuePair(kind string, v []string) string {
	if len(v) < 2 || v[0] == v[1] {
		return ""
	}
	switch kind {
	case "Int":
		if _, err := strconv.Atoi(v[0] + v[1]); err != nil {
			return ""
		}
		return fmt.Sprintf("{%s, %s}", v[0], v[1])
	case "List", "Set":
		return fmt.Sprintf("{[]string{%q}, []string{%q, %q}}", v[0], v[0], v[1])
	}
	return fmt.Sprintf("{%q, %q}", v[0], v[1])
}

func goWords(words []string) string {
	q := make([]string, len(words))
	for i, w := range words {
		q[i] = strconv.Quote(w)
	}
	return strings.Join(q, ", ")
}

// goText is a string in Go, a long one broken after words.
func goText(s string) string {
	s = strings.TrimSpace(s)
	const width = 95
	var lines []string
	for len(s) > width {
		i := strings.LastIndex(s[:width], " ")
		if i < 0 {
			break
		}
		lines = append(lines, strconv.Quote(s[:i+1]))
		s = s[i+1:]
	}
	return strings.Join(append(lines, strconv.Quote(s)), " +\n")
}

func (o *ownPart) function() string {
	if o.Function != "" {
		return o.Function
	}
	return "Resource" + camel(strings.ReplaceAll(strings.TrimPrefix(o.Resource, "routeros_"), "_", "-"))
}

// source is the Go file of the resource, as routeros/resource_<name>.go.
func (g *generated) source() ([]byte, error) {
	var b strings.Builder
	o := g.own
	fmt.Fprintf(&b, generatedMark+"resources/%s.yaml; DO NOT EDIT.\n\npackage routeros\n\n", o.Resource)
	body := g.body()
	b.WriteString("import (\n\"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema\"\n")
	if strings.Contains(body, "validation.") {
		b.WriteString("\"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation\"\n")
	}
	b.WriteString(")\n\n" + body)
	return format.Source([]byte(b.String()))
}

func (g *generated) body() string {
	var b strings.Builder
	o := g.own
	system, importer := "System", "schema.ImportStatePassthroughContext"
	if g.info.has("add") {
		system, importer = "", "ImportStateCustomContext(resSchema)"
	}
	fmt.Fprintf(&b, "// %s is the menu %s: %s\nfunc %s() *schema.Resource {\n", o.function(), o.Menu, o.Docs, o.function())
	fmt.Fprintf(&b, "resSchema := map[string]*schema.Schema{\nMetaResourcePath: PropResourcePath(%q),\nMetaId: PropId(Id),\n", o.Menu)
	if len(o.Skipped) > 0 {
		fmt.Fprintf(&b, "MetaSkipFields: PropSkipFields(%s),\n", goWords(slices.Sorted(maps.Keys(o.Skipped))))
	}
	b.WriteString("\n")
	for _, a := range g.attributes {
		for _, c := range o.Attributes[a.name].Own {
			b.WriteString(c.comment())
		}
		if a.helper != "" {
			b.WriteString(a.helper + ",\n")
			continue
		}
		key := strconv.Quote(a.name)
		if a.name == "name" {
			key = "KeyName"
		}
		b.WriteString(key + ": {\n")
		for _, f := range a.fields {
			fmt.Fprintf(&b, "%s: %s,\n", f.name, f.value)
		}
		b.WriteString("},\n")
	}
	b.WriteString("}\n\nreturn &schema.Resource{\n")
	description := o.Description
	if g.since != "" {
		description = strings.TrimSpace(description + " RouterOS " + g.since + "+.")
	}
	if description != "" {
		fmt.Fprintf(&b, "Description: %s,\n", goText(description))
	}
	for _, c := range []string{"Create", "Read", "Update", "Delete"} {
		function := "Default" + system + c
		if c == "Update" && o.Ordered != nil && *o.Ordered {
			function = "DefaultUpdateSkipPlaceBefore"
		}
		fmt.Fprintf(&b, "%sContext: %s(resSchema),\n", c, function)
	}
	fmt.Fprintf(&b, "\nImporter: &schema.ResourceImporter{\nStateContext: %s,\n},\n\nSchema: resSchema,\n", importer)
	for _, c := range o.Extra {
		fmt.Fprintf(&b, "%s%s: %s,\n", c.comment(), c.Set, c.To)
	}
	b.WriteString("}\n}\n")
	return b.String()
}

// testData is the file of the lifecycle test. function: also the test itself.
func (g *generated) testData(function bool) ([]byte, error) {
	var b strings.Builder
	o := g.own
	fmt.Fprintf(&b, generatedMark+"resources/%s.yaml; DO NOT EDIT.\n\npackage routeros\n\n", o.Resource)
	if function {
		b.WriteString("import \"testing\"\n\n")
	}
	fmt.Fprintf(&b, "var %s = lifecycle{\nresource: %q,\npath: %q,\n", o.lifecycleName(), o.Resource, o.Menu)
	if !g.info.has("add") {
		b.WriteString("settings: true,\n")
	}
	var needs []string
	for _, n := range [][2]string{{"since", g.since}, {"pkg", o.Needs.Package}, {"arch", o.Needs.Arch},
		{"deviceMode", o.Needs.DeviceMode}, {"hardware", o.Needs.Hardware}} {
		if n[1] != "" {
			needs = append(needs, fmt.Sprintf("%s: %q", n[0], n[1]))
		}
	}
	if len(needs) > 0 {
		b.WriteString("needs: needs{" + strings.Join(needs, ", ") + "},\n")
	}
	b.WriteString("values: map[string]pair{\n")
	for _, a := range g.attributes {
		if a.values != "" {
			fmt.Fprintf(&b, "%q: %s,\n", a.name, a.values)
		}
	}
	b.WriteString("},\n}\n")
	if function {
		var fixed strings.Builder
		for _, a := range g.attributes {
			if a.fixed {
				fmt.Fprintf(&fixed, "%s: {%q},\n", goText(a.name+": "+o.Careful[a.name].Why), a.name)
			}
		}
		own := ""
		if fixed.Len() > 0 {
			own = ", lifecycleOwn{fixed: why{\n" + fixed.String() + "}}"
		}
		fmt.Fprintf(&b, "\nfunc TestAcc%sTest_basic(t *testing.T) { testLifecycle(t, %s%s) }\n",
			strings.TrimPrefix(o.lifecycleName(), "lifecycle"), o.lifecycleName(), own)
	}
	return format.Source([]byte(b.String()))
}

func (o *ownPart) lifecycleName() string {
	return "lifecycle" + camel(strings.ReplaceAll(strings.TrimPrefix(o.Resource, "routeros_"), "_", "-"))
}

// skeleton is the own part of a menu nobody has written yet: every gap is a
// TODO, which readOwnPart refuses.
func (f *facts) skeleton(menu string) ([]byte, error) {
	info, ok := f.info(menu)
	args := f.arguments(menu)
	if !ok || len(args) == 0 {
		return nil, fmt.Errorf("no dump has the menu %s", menu)
	}
	var b strings.Builder
	resource := "routeros_" + strings.NewReplacer("/", "_", "-", "_").Replace(strings.Trim(menu, "/"))
	fmt.Fprintf(&b, "resource: %s\nmenu: %s\ndocs: TODO the page of the manual\n", resource, menu)
	fresh, measured := f.added(menu)
	if info.has("add") && !measured {
		b.WriteString("required: TODO a list; the probe has not added an item to this menu\n")
	}
	if info.has("add") {
		b.WriteString("replaced: TODO attribute and why, or {}\n")
	}
	if info.has("move") {
		b.WriteString("ordered: TODO true, if the order of the items means something, or false\n")
	}
	fmt.Fprintf(&b, "example: TODO the text of examples/resources/%s/resource.tf\n", resource)
	have := descriptions(menu)
	describe := func(name string) string {
		if have[name] == "" || strings.Contains(have[name], "\n") {
			return "TODO"
		}
		b, _ := yaml.Marshal(have[name])
		return strings.TrimSpace(string(b))
	}
	var maybe, keep, open []string
	var attrs strings.Builder
	for _, arg := range slices.Sorted(maps.Keys(args)) {
		name := snake(arg)
		if name != "comment" && name != "name" && !slices.Contains(info.Unset, arg) && !slices.Contains(fresh.Required, arg) {
			t, _ := f.typeOf(menu, arg)
			_, err := f.clearRuleOf(menu, arg, nil, "")
			switch hides := t.Time || len(t.Ints) > 0 && len(t.Words) > 0; {
			case name == "disabled" || name == "enabled":
			case hides:
				keep = append(keep, name)
			case err != nil:
				open = append(open, name)
			}
		}
		if reSecretName.MatchString(name) {
			maybe = append(maybe, name)
		}
		if name == "comment" || name == "disabled" {
			continue
		}
		t, _ := f.typeOf(menu, arg)
		fmt.Fprintf(&attrs, "  %s: # %s\n    description: %s\n", name, t.describe(), describe(name))
		p, probed := f.probe(menu, arg)
		list := t.List || probed && p.verdict() == obsList
		if !probed && (t.Unknown || t.asksList()) {
			attrs.WriteString("    list: TODO true or false\n")
		}
		if list && p.Order != "sorted" && p.Dup != "dropped" {
			attrs.WriteString("    order: TODO matters or nothing\n")
		}
		if t.Open && !t.Bool && len(t.Words) > 0 && !t.Names && !t.Other {
			fmt.Fprintf(&attrs, "    words: TODO closed or open (%s)\n", strings.Join(t.Words, ", "))
		}
	}
	for _, arg := range info.Read {
		if readHelpers[arg] == "" {
			fmt.Fprintf(&attrs, "  %s: # read-only; or a counter, in skipped with the reason\n    read_only: TODO String, Int or Bool\n"+
				"    description: %s\n", snake(arg), describe(snake(arg)))
		}
	}
	fmt.Fprintf(&b, "secrets: TODO attribute and why, or {} # by the name already: %s\n", strings.Join(maybe, " "))
	if len(open)+len(keep) > 0 {
		b.WriteString("removal: # what clears a value: empty, or what to send (none, no, ...); keep or unknown\n")
		if len(open) > 0 {
			fmt.Fprintf(&b, "  empty: TODO of %s # neither an unset nor a measurement\n", strings.Join(open, " "))
		}
		if len(keep) > 0 {
			fmt.Fprintf(&b, "  keep: [%s] # the comparison hides a removal\n", strings.Join(keep, ", "))
		}
	}
	b.WriteString("attributes:\n" + attrs.String())
	return []byte(b.String()), nil
}

// descriptions are those of the resource the provider has for a menu.
func descriptions(menu string) map[string]string {
	out := map[string]string{}
	for _, r := range routeros.Provider().ResourcesMap {
		if p := r.Schema[routeros.MetaResourcePath]; p != nil && p.Default == menu {
			for name, a := range r.Schema {
				if a.Description != "" {
					out[name] = a.Description
				}
			}
		}
	}
	return out
}

// generateCmd writes the skeleton of a menu (/ip/pool) that has no own part, or
// lists what is missing in the own part of a resource; all writes the resources
// with an own part into the provider.
func generateCmd(what string) error {
	if what == "all" {
		root, err := os.Getwd()
		if err != nil {
			return err
		}
		return generateAll(root)
	}
	f, err := loadFacts("tools/schema_changes")
	if err != nil {
		return err
	}
	if strings.HasPrefix(what, "/") {
		b, err := f.skeleton(what)
		if err == nil {
			_, err = os.Stdout.Write(b)
		}
		return err
	}
	g, err := f.fromFile(filepath.Join(resourcesDir, what+".yaml"))
	if err != nil {
		return err
	}
	data := func() ([]byte, error) { return g.testData(true) }
	for _, part := range []func() ([]byte, error){g.source, data, g.importText} {
		b, err := part()
		if err != nil {
			return err
		}
		if _, err := os.Stdout.Write(b); err != nil {
			return err
		}
	}
	return nil
}

func (f *facts) fromFile(file string) (*generated, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	own, err := readOwnPart(filepath.Base(file), b)
	if err != nil {
		return nil, err
	}
	return f.generate(own)
}
