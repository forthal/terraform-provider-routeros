package main

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"go/build"
	"go/format"
	"io"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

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
	File        string `yaml:"file"` // resource_<file>.go, where that name of the resource is taken by a file by hand
	Description string `yaml:"description"`
	// Existing: the resource was there before the generator. Only then can it have
	// old entries, habits and defaults: a new one starts without.
	Existing bool `yaml:"existing"`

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
	// removal. unset: RouterOS offers one that nobody has measured. A value that the syntax does not offer is "value 0.0.0.0".
	Removal map[string][]string `yaml:"removal"`
	// Skipped are read-only fields without an attribute: counters.
	Skipped map[string]string `yaml:"skipped"`
	// LeftOut are arguments, and read-only fields, that the resource does not have
	// at all, by the name the attribute would have: a gap that is known. In a new
	// resource reading one is no warning.
	LeftOut map[string]string `yaml:"left_out"`
	// NotShown are arguments that RouterOS takes and never shows, and how that is
	// known. The state keeps the value of the configuration, the documentation says
	// what follows from it, and the test does not look for it on a router.
	NotShown map[string]string `yaml:"not_shown"`
	// InUse are attributes that name an item of another menu, in a resource whose destroy
	// leaves the values: what RouterOS does when that item is removed meanwhile.
	InUse map[string]string `yaml:"in_use"`
	// Harmless are attributes that protect the router in another menu, and why they do
	// not in this one (routeros/provider_protective_attributes.go).
	Harmless map[string]string `yaml:"harmless"`
	// Rename: attribute and argument, where the name does not follow from it.
	Rename map[string]string `yaml:"rename"`
	// Blocks are what the arguments with a dot are in: export.filter-chain.
	Blocks map[string]ownBlock `yaml:"blocks"`
	// Adopted: the router makes the items (a menu without add). The resource takes
	// the one that has this attribute, a name or an interface, and leaves it there when
	// it goes.
	Adopted ownAdopted `yaml:"adopted"`
	// Wrap is a call around the resource, with _ in the place of the resource:
	// upgradeStringsToLists(_, "address").
	Wrap ownWrap `yaml:"wrap"`
	// Meta are the fields of the provider's own in the schema: MetaSetUnsetFields.
	Meta []ownChange `yaml:"meta"`

	// Example is the text of examples/resources/<resource>/resource.tf.
	Example string `yaml:"example"`
	// ImportBy is the attribute that the example of the import finds the item by, instead of name.
	ImportBy string `yaml:"import_by"`
	// Needs is what a router needs for the tests, where a CHR lacks it.
	Needs ownNeeds `yaml:"needs"`
	// Setup is what the probe and the tests need to add an item.
	Setup ownSetup `yaml:"setup"`
	// Careful are the attributes that the probe and the tests write only some
	// values of.
	Careful map[string]ownCareful `yaml:"careful"`
	// Test is what the tests need that the standard cannot know.
	Test ownTest `yaml:"test"`
	// Probe are open questions for a measurement, by attribute. They have no effect:
	// once the answer is there, it is in the files of the probe, and the entry goes.
	Probe map[string]string `yaml:"probe"`

	Attributes map[string]ownAttribute `yaml:"attributes"`
	// Extra are fields of schema.Resource, such as StateUpgraders: a call of a
	// function in resource_<name>_own.go.
	Extra []ownChange `yaml:"extra"`
}

type ownAdopted struct {
	By  string `yaml:"by"`
	Why string `yaml:"why"`
}

type ownWrap struct {
	To  string `yaml:"to"`
	Why string `yaml:"why"`
}

// ownBlock: a list is a block of one item with an attribute for each argument
// (export.filter_chain in attributes), a map takes the names as they are.
type ownBlock struct {
	Type        string      `yaml:"type"` // list or map
	Description string      `yaml:"description"`
	Own         []ownChange `yaml:"own"`
}

// ownNeeds is needs of the lifecycle test (routeros/provider_lifecycle_test.go),
// without the release: the dumps have that.
type ownNeeds struct {
	Package    string `yaml:"package"`
	Arch       string `yaml:"arch"`
	DeviceMode string `yaml:"device_mode"`
	Hardware   string `yaml:"hardware"`
	Item       string `yaml:"item"` // what a router without an item in the menu lacks
	Menu       string `yaml:"menu"` // where to look for it, if not in the menu itself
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
	items   map[string]ownItems
}

// ownItems are the items of the router that the probe may change in a menu without
// add: careful of the attribute that says which one it is.
type ownItems struct {
	arg  string
	only []string
}

// loadProbeParts takes parts with a TODO, as the probe runs before the gaps are
// filled. A key that nobody knows is an error: it could be a misspelled careful.
func loadProbeParts(dir string) (*probeParts, error) {
	files, err := ownPartFiles(dir)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, field := range reflect.VisibleFields(reflect.TypeFor[ownPart]()) {
		known[field.Tag.Get("yaml")] = true
	}
	out := &probeParts{setups: map[string]ownSetup{}, careful: map[string]map[string]ownCareful{}, items: map[string]ownItems{}}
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
			Adopted ownAdopted            `yaml:"adopted"`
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
		if c, ok := own.Careful[own.Adopted.By]; ok { // It picks the item, and nobody writes it.
			out.items[own.Menu] = ownItems{strings.ReplaceAll(own.Adopted.By, "_", "-"), c.Only}
			delete(own.Careful, own.Adopted.By)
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
	// Quiet: an add leaves the list out when it is empty, only where the probe could not
	// add an item.
	Quiet *bool `yaml:"quiet"`
	// Use is an attribute that the resources share (routeros/provider_schema_helpers.go),
	// with its description and everything: PropVrfRw.
	Use string `yaml:"use"`
	// Type, where an own entry for Schema does not show it.
	Type string `yaml:"type"`
	// Since: the first release with it, or none, where the dumps say it otherwise.
	Since string `yaml:"since"`
	// Absent: no dump has it. Why there is an attribute; its type is in type, or in
	// read_only.
	Absent string `yaml:"absent"`
	// Habits and Default are what the provider has always done and the standard does
	// not (habits.go).
	Habits  []string `yaml:"habits"`
	Default *string  `yaml:"default"`
	// Reads: a value that RouterOS shows otherwise after a write, and why that is no
	// change in every plan: a check refuses it, or a comparison knows it. "?", by@? and
	// by@* are about what nobody has read, and what other settings do (notAnswered).
	Reads map[string]string `yaml:"reads"`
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
	// Despite is what the generator would take from the answers about addresses, where
	// another comparison or check is right all the same: its Go, or none.
	Despite string `yaml:"despite"`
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
	helper    string    // the whole schema: PropCommentRw
	fields    []field   // or its fields
	kind      string    // the type: String, Int, Bool, List, Set, Map or Block; "" of a field that is only read
	values    [2]string // two values for the test in Go, "" without
	fixed     bool      // both are the same: careful has no other
	since     string    // the first release with it, "" where long-term or the first release of the menu has it
	clear     clearRule
	presence  bool           // RouterOS shows it, without a value, when it is on
	block     []genAttribute // the attributes inside
	within    []genAttribute // the arguments of a block or a map
}

type generated struct {
	own        *ownPart
	info       menuInfo
	since      string // the first release with the menu, where long-term lacks it
	attributes []genAttribute
	late       map[string]string     // as in menuFresh
	unstable   []string              // read-only fields that the resource leaves out by itself
	quiet      []string              // lists that an add leaves out when they are empty
	refused    []string              // optional attributes that add refuses to go without
	translated []string              // attributes in rename that the provider translates by itself
	used       map[string]usedAnswer // attributes whose item was removed while in use
}

// refusedWithout is what the documentation of such an attribute says.
const refusedWithout = "RouterOS refuses to add an item without it."

// unstable are read-only fields that RouterOS changes on its own, some time after a
// change of the item or of another one. Each would be a difference that nobody made.
var unstable = []string{"inactive", "invalid"}

// facts is what the dumps say.
type facts struct {
	dir     string // tools/schema_changes
	syntax  map[string]syntaxDump
	args    map[string]map[string][]string // the arguments in syntax, by release and menu
	menus   map[string]map[string]menuInfo
	probes  map[string]probeDump
	cleared map[string]map[string]clearBehavior
	// addresses is what RouterOS made of the ways to write an address.
	addresses map[string]map[string]addressAnswers
	// reads is what it shows of an argument after a write (reads.go).
	reads   map[string]map[string]readAnswers
	samples []sampleLine
	// newItems is what it shows as disabled for a new item (new_items.go).
	newItems map[string]newItem
	objects  map[string]testObject
	shared   map[string]string // the attributes that the resources share: name and type
	known    map[string]knownType
	source   func() (*sources, error) // the functions of the provider (hidesRemoval)
}

// syntaxOrder: what the first of these says about an argument is used, and the
// words and ranges of the others are added to it.
var syntaxOrder = []string{"7.25.3", "7.25.3-arm64", "7.25.3-hapax3", "7.25.3-hapac3", "7.26rc2", "7.24.8"}

// loadFacts reads the files below dir (tools/schema_changes).
func loadFacts(dir string) (*facts, error) {
	f := &facts{dir: dir, args: map[string]map[string][]string{}, menus: map[string]map[string]menuInfo{}}
	var err error
	if f.syntax, err = loadSyntaxDumps(filepath.Join(dir, "syntax")); err != nil {
		return nil, err
	}
	for _, v := range syntaxOrder {
		if f.syntax[v] == nil {
			return nil, fmt.Errorf("no syntax dump of %s", v)
		}
	}
	for v, dump := range f.syntax {
		f.args[v] = dump.byMenu()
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
	if f.addresses, err = loadAddressDumps(filepath.Join(dir, "addresses")); err != nil {
		return nil, err
	}
	if f.reads, err = loadReadDumps(filepath.Join(dir, "reads")); err != nil {
		return nil, err
	}
	if f.samples, err = loadSamples(filepath.Join(dir, "samples.txt")); err != nil {
		return nil, err
	}
	if f.newItems, err = loadNewItems(filepath.Join(dir, "new_items.txt")); err != nil {
		return nil, err
	}
	if f.objects, err = loadObjects(dir); err != nil {
		return nil, err
	}
	if f.known, err = loadKnownTypes(filepath.Join(dir, "known_types.txt")); err != nil {
		return nil, err
	}
	provider := filepath.Join(dir, "..", "..", "routeros")
	f.source = sync.OnceValues(func() (*sources, error) { return loadSources(provider) })
	f.shared, err = loadShared(provider)
	return f, err
}

var reShared = regexp.MustCompile(`(?ms)^(?:func |var |\t)([pP]rop[A-Z]\w*)(?: +=|\().*?Type: +schema\.Type(\w+)`)

// loadShared finds the attributes that the resources share, and their types.
func loadShared(dir string) (map[string]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		for _, m := range reShared.FindAllStringSubmatch(string(b), -1) {
			out[m[1]] = m[2]
		}
	}
	if out["PropVrfRw"] != "String" {
		return nil, fmt.Errorf("no PropVrfRw in %s", dir)
	}
	return out, nil
}

var reLiteralType = regexp.MustCompile(`Type:\s*schema\.Type(\w+)`)

// kindOf is the type of an attribute by its Go expression.
func (f *facts) kindOf(expression string) string {
	name, _, _ := strings.Cut(expression, "(")
	if kind := f.shared[name]; kind != "" {
		return kind
	}
	if m := reLiteralType.FindStringSubmatch(expression); m != nil {
		return m[1]
	}
	return ""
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

// argsOf lists the arguments of a menu in a release. To look through the whole dump for each menu took a third of the time
// of the generator.
func (f *facts) argsOf(version, menu string) []string {
	if byMenu, ok := f.args[version]; ok {
		return byMenu[menu]
	}
	return f.syntax[version].args(menu)
}

// arguments lists the arguments of a menu, with the first release that has one
// the first release with the menu lacks. That a real router has one more, or has one in a
// release before that, does not tell since when.
func (f *facts) arguments(menu string) map[string]string {
	out := map[string]string{}
	first := ""
	for _, v := range sortedVersions(f.syntax) {
		args := f.argsOf(v, menu)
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
		for _, arg := range f.argsOf(v, menu) {
			if since, ok := out[arg]; strings.Contains(v, "-") && (!ok || since != "" && versionAfter(since, minorOf(v))) {
				out[arg] = ""
			}
		}
	}
	return out
}

// menuSince is the first release with a menu that long-term lacks, or "". An older release can
// have the menu without its add, and then no item.
func (f *facts) menuSince(menu string) string {
	since := ""
	versions := slices.DeleteFunc(sortedVersions(f.syntax), func(v string) bool { return strings.Contains(v, "-") })
	adds := func(v string) bool { return f.menus[v][menu].has("add") }
	for i, v := range versions {
		if len(f.argsOf(v, menu)) > 0 && (adds(v) || !slices.ContainsFunc(versions[i:], adds)) {
			if i > 0 {
				since = minorOf(v)
			}
			break
		}
	}
	return since
}

// translated are the attributes that the provider itself gives the name that RouterOS uses now
// (mikrotik_resource_drift.yaml): on every release of the dumps, and on the newest one.
func (f *facts) translated(menu string) (always, now map[string]string) {
	versions := sortedVersions(f.syntax)
	name := func(v string) map[string]string { return routeros.AttributeDrift(reNumeric.FindString(v), menu) }
	return name(versions[0]), name(versions[len(versions)-1])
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
	why := ""
	for _, v := range syntaxOrder {
		b, ok := f.probes[v].Args[menu+" "+arg]
		if ok && b.verdict() != obsUnknown {
			return b, true
		}
		why = cmp.Or(why, b.Why)
	}
	return argBehavior{Why: why}, false
}

// added is what the probe saw when it added an item, or only why it added none.
func (f *facts) added(menu string) (menuFresh, bool) {
	why := ""
	for _, v := range syntaxOrder {
		m, ok := f.probes[v].Menus[menu]
		if ok && m.Added {
			return m, true
		}
		why = cmp.Or(why, m.Why)
	}
	return menuFresh{Why: why}, false
}

// lateOf are the references that any release did not take from a new item at once.
func (f *facts) lateOf(menu string) (map[string]string, error) {
	out := map[string]string{}
	for _, v := range syntaxOrder {
		for arg, of := range f.probes[v].Menus[menu].Late {
			if was := out[arg]; was != "" && was != of {
				return nil, fmt.Errorf("late: %s is an item of %s on one release and of %s on RouterOS %s", arg, was, of, v)
			}
			out[arg] = of
		}
	}
	return out, nil
}

// alwaysEmpty tells whether a new item had no value for an argument on any release.
func (f *facts) alwaysEmpty(menu, arg string) bool {
	for _, p := range f.probes {
		if p.Menus[menu].Values[arg].Value != "" {
			return false
		}
	}
	return true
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

// ownPartFiles are the own parts of a folder. Anything else in it is an error: the
// generator and the probe would leave it out without a word, and its careful, too.
func ownPartFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil // no generated resource
	}
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		switch name := e.Name(); {
		case strings.HasPrefix(name, "."), name == "README.md":
		case filepath.Ext(name) != ".yaml" || e.IsDir():
			err = errors.Join(err, fmt.Errorf("%s: an own part is a file <resource>.yaml", filepath.Join(dir, name)))
		default:
			files = append(files, filepath.Join(dir, name))
		}
	}
	return files, err
}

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
	switch err := dec.Decode(own); {
	case errors.Is(err, io.EOF):
		return nil, fmt.Errorf("%s: the file is empty", name)
	case err != nil:
		return nil, fmt.Errorf("%s: %w", name, err)
	case !regexp.MustCompile(`^routeros_\w+$`).MatchString(own.Resource):
		return nil, fmt.Errorf("%s: resource: the name of it (routeros_x)", name)
	case !strings.HasPrefix(own.Menu, "/"):
		return nil, fmt.Errorf("%s: menu: the menu of %s (/x)", name, own.Resource)
	case own.File != "" && (!regexp.MustCompile(`^[a-z0-9]+(_[a-z0-9]+)*$`).MatchString(own.File) || strings.HasSuffix(own.File, "_test")):
		return nil, fmt.Errorf("%s: file: the part between resource_ and .go, such as tool_graphing_settings", name)
	case !everySystem(cmp.Or(own.File, strings.TrimPrefix(own.Resource, "routeros_"))):
		return nil, fmt.Errorf("%s: file: a name that Go builds on every system: this one ends with the name of a system or a processor", name)
	case own.File != "" && "routeros_"+own.File == own.Resource:
		return nil, fmt.Errorf("%s: file: this is the name without it: leave it out", name)
	case strings.Contains(strings.TrimSpace(own.Docs), "\n"):
		return nil, fmt.Errorf("%s: docs: one line, it goes into a comment", name)
	}
	return own, nil
}

// everySystem tells whether Go builds resource_<file>.go everywhere: it leaves out one
// such as resource_a_linux.go on other systems, without a word.
func everySystem(file string) bool {
	none := build.Default
	none.GOOS, none.GOARCH = "none", "none"
	none.OpenFile = func(string) (io.ReadCloser, error) { return io.NopCloser(strings.NewReader("package routeros\n")), nil }
	ok, err := none.MatchFile("", "resource_"+file+".go")
	return ok && err == nil
}

// standardOnly returns the own part without what differs from the standard:
// what is left is what the dumps and the answers alone make.
func (o *ownPart) standardOnly() *ownPart {
	out := *o
	out.Extra = nil
	out.Attributes = map[string]ownAttribute{}
	for name, a := range o.Attributes {
		a.Own, a.Habits, a.Default = nil, nil, nil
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
	if (!item && info.has("find")) != (own.Adopted.By != "") {
		gap("adopted: by which attribute the resource finds its item, and why, where the menu has items and no add; and only there")
	}
	if info.has("move") != (own.Ordered != nil) {
		gap("ordered: true or false where the menu has move, and only there")
	}
	if own.Ordered != nil && *own.Ordered {
		g.attributes = append(g.attributes, genAttribute{name: "place_before", helper: "KeyPlaceBefore: PropPlaceBefore", kind: "String"})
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
		gap("required: which arguments add refuses to go without; the probe has not added an item to %s: %s", own.Menu, cmp.Or(fresh.Why, noAnswer))
	}
	for _, arg := range fresh.Required {
		required[own.nameOf(arg)] = true
	}
	var err error
	if g.late, err = f.lateOf(own.Menu); err != nil {
		wrong("%v", err)
	}
	for _, name := range own.Required {
		required[name] = true
	}
	// Also where the probe has no value for what add wants ("missing =options=").
	missing := slices.Clone(own.Required)
	for _, arg := range append(f.missing(own.Menu, measured), fresh.Required...) {
		missing = append(missing, own.nameOf(arg))
	}
	for _, name := range uniqueSorted(missing) {
		a := own.Attributes[name]
		if !own.Existing {
			required[name] = true
		} else if !required[name] || slices.Contains(a.Habits, "optional") {
			// It stays as it is: a configuration without it can be one of an item that is there.
			g.refused = append(g.refused, name)
			if a.Use == "" && !strings.HasPrefix(a.Description, "=") && !strings.Contains(a.Description, refusedWithout) {
				a.Description = strings.TrimSpace(strings.TrimSpace(a.Description) + " " + refusedWithout)
				own.Attributes = maps.Clone(own.Attributes)
				own.Attributes[name] = a
			}
		}
	}
	if item && !own.Existing {
		nothing := f.namesNothing(own.Menu)
		for _, arg := range slices.Sorted(maps.Keys(nothing)) {
			name := own.nameOf(arg)
			if _, ok := own.LeftOut[name]; ok {
				continue
			}
			required[name] = true
			if own.Setup.Set[arg] == "" {
				gap("setup: set: a value of %s: a new item without it has %s there, which names nothing, and the probe has to add one with it", arg, nothing[arg])
			}
		}
	}
	if own.Replaced == nil && item && info.has("set") {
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
	for _, arg := range slices.Sorted(maps.Keys(args)) {
		attributes[own.nameOf(arg)] = arg
	}
	read := map[string]string{}
	for _, arg := range info.Read {
		read[own.nameOf(arg)] = arg
	}
	for _, name := range slices.Sorted(maps.Keys(own.LeftOut)) {
		if strings.TrimSpace(own.LeftOut[name]) == "" {
			wrong("left_out: no reason for %s", name)
		}
		if attributes[name] == "" && read[name] == "" {
			wrong("left_out: %s has nothing for %s", own.Menu, name)
		}
		if _, ok := own.Attributes[name]; ok || required[name] && !own.Existing {
			wrong("left_out: %s has an entry in attributes, or add requires it", name)
		}
		delete(required, name)
		delete(attributes, name)
		delete(read, name)
	}
	for _, name := range slices.Sorted(maps.Keys(own.Rename)) {
		arg := own.Rename[name]
		if attributes[name] != arg && read[name] != arg {
			wrong("rename: %s has no %s", own.Menu, arg)
		}
		always, now := f.translated(own.Menu)
		if now[name] == arg && always[name] != arg {
			wrong("rename: %s: older releases do not call it %s, and the provider sends them the other name", name, arg)
		}
		if always[name] == arg {
			g.translated = append(g.translated, name)
		}
	}
	if own.Adopted.By != "" { // The name is not sent: it picks the item.
		if strings.TrimSpace(own.Adopted.Why) == "" {
			wrong("adopted: no reason")
		}
		if by := own.Adopted.By; own.adopts() {
			required[by] = true
			if attributes[by] == "" && read[by] == "" {
				gap("adopted: %s shows no %s: another attribute, or a CreateContext in extra that finds the item", own.Menu, by)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(own.Blocks)) {
		if b := own.Blocks[name]; b.Type != "list" && b.Type != "map" || b.Description == "" {
			wrong("blocks: %s needs a type (list or map) and a description", name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(attributes)) {
		if block, _, ok := strings.Cut(attributes[name], "."); ok && !strings.Contains(name, ".") && own.Rename[name] == "" {
			gap("blocks: %s: list or map, for %s; or a name for it in rename", snake(block), attributes[name])
		}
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
			switch where {
			case "secrets", "not_secrets":
				if read[n] == "" {
					known(where, n)
				}
			case "skipped":
				if read[n] != "" {
					continue
				}
				wrong("skipped: %s has no read-only field for %s", own.Menu, n)
			}
		}
	}
	known("required", own.Required...)
	if _, err := withRisky(own.Menu, own.Careful); err != nil {
		wrong("%w", err)
	}
	for _, n := range slices.Sorted(maps.Keys(own.Careful)) {
		if n != own.Adopted.By {
			known("careful", n)
		}
		if err := own.Careful[n].check(); err != nil {
			wrong("careful: %s: %w", n, err)
		}
	}
	for _, way := range slices.Sorted(maps.Keys(own.Removal)) {
		for _, n := range own.Removal[way] {
			if own.Attributes[n].Absent != "" {
				if !slices.Contains(removalWords, way) && !strings.HasPrefix(way, removalOther) {
					wrong("%s: removal: %s: no such word, and no dump has the attribute; if RouterOS takes the value: %q", n, way, removalOther+way)
				}
				continue
			}
			known("removal: "+way, n)
			if b := f.clearedBy(own.Menu, attributes[n]); way == "unknown" && attributes[n] != "" && !own.Existing && b.Obs == "" && b.Why == "" {
				gap("removal: unknown: %s was not measured: probe the menu first (make schema-probe NAME=probe MENU=%s, or the workflow \"Menu probe\"); "+
					"unknown is only for what the probe has tried and could not measure", n, own.Menu)
				continue
			}
			if attributes[n] != "" {
				if err := f.checkRemoval(own.Menu, attributes[n], way); err != nil {
					wrong("%s: %w", n, err)
				}
			}
		}
	}
	if !own.Existing && len(own.Removal["old"])+len(own.Removal["hidden"]) > 0 {
		wrong("removal: old and hidden are for a resource that was there before (existing: true)")
	}
	reasons("replaced", own.Replaced)
	reasons("secrets", own.Secrets)
	reasons("not_secrets", own.NotSecrets)
	reasons("skipped", own.Skipped)
	reasons("not_shown", own.NotShown)
	reasons("harmless", own.Harmless)
	reasons("in_use", own.InUse)
	known("in_use", slices.Sorted(maps.Keys(own.InUse))...)
	if len(own.InUse) > 0 && info.has("add") {
		wrong("in_use: a destroy removes the item of %s first, and with it the reference", own.Menu)
	}
	for _, n := range slices.Sorted(maps.Keys(attributes)) {
		if info.has("add") || own.Existing {
			continue
		}
		answer, why, err := f.usedOf(own.Menu, attributes[n])
		a := own.Attributes[n]
		switch byHand := own.InUse[n] != ""; {
		case byHand && answer.menu == "":
			continue
		case answer.menu != "" && (a.Use != "" || strings.HasPrefix(a.Description, "=")):
			if !byHand {
				gap("in_use: %s has the description of other resources, which cannot say it: %s", n, answer.text())
			}
			continue
		case answer.menu != "" && byHand:
			wrong("in_use: the probe has measured %s: leave it out. The description gets: %s", n, answer.text())
		case answer.menu != "":
			if g.used == nil {
				g.used, own.Attributes = map[string]usedAnswer{}, maps.Clone(own.Attributes)
			}
			g.used[n] = answer
			if a.Description != "" {
				a.Description = strings.TrimSpace(a.Description) + " " + answer.text()
				own.Attributes[n] = a
			}
			continue
		}
		if t, _ := f.typeOf(own.Menu, attributes[n]); t.Names || t.Other && t.Open || a.Words == "open" && !t.Bool { // Open words can be names, too.
			if err != nil {
				why = err.Error()
			}
			if why == "" {
				why = noAnswer
			} else {
				why = "the probe: " + why
			}
			gap("in_use: %s seems to name an item of another menu, and a destroy leaves it: what does RouterOS do when that item is removed first, or does it name none (%s); "+
				"to have it measured, put such an item into needs of setup, and its name for %s into other of setup", n, why, attributes[n])
		}
	}
	for _, n := range slices.Sorted(maps.Keys(own.NotShown)) {
		switch {
		case attributes[n] == "":
			wrong("not_shown: no argument %s", n)
		case own.Attributes[n].Use != "":
			wrong("not_shown: %s has use, so its documentation cannot say it", n)
		}
		if own.Test.NotReported[n] != "" {
			wrong("test.not_reported: %s is in not_shown: remove it here", n)
		}
	}
	for _, n := range slices.Sorted(maps.Keys(own.Attributes)) {
		a := own.Attributes[n]
		switch {
		case attributes[n] == "" && read[n] == "" && a.Absent == "":
			wrong("attributes: no release has %s in %s", n, own.Menu)
		case a.Absent != "" && (attributes[n] != "" || read[n] != ""):
			wrong("attributes: %s is not absent: the dumps have it", n)
		case a.Absent != "":
			added, err := f.absent(own, n)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			g.attributes = append(g.attributes, *added)
		}
		for _, c := range a.Own {
			if err := c.check(); err != nil {
				wrong("attributes: %s: %w", n, err)
			}
			if c.Kind == "old" && !own.Existing {
				wrong("attributes: %s: %s: old is for a resource that was there before (existing: true)", n, c.Set)
			}
		}
		if err := a.checkHabits(own.Existing); err != nil {
			wrong("attributes: %s: %w", n, err)
		}
	}
	changes := map[string][]ownChange{"extra": own.Extra, "meta": own.Meta}
	for name, b := range own.Blocks {
		changes["blocks: "+name] = b.Own
	}
	for _, where := range slices.Sorted(maps.Keys(changes)) {
		for _, c := range changes[where] {
			if err := c.check(); err != nil {
				wrong("%s: %w", where, err)
			}
			if c.Kind == "old" && !own.Existing {
				wrong("%s: %s: old is for a resource that was there before (existing: true)", where, c.Set)
			}
		}
	}
	if regexp.MustCompile(`^\w+$`).MatchString(own.Wrap.To) { // the name of a function
		own.Wrap.To += "(_)"
	}
	if own.Wrap.To != "" && (!strings.Contains(own.Wrap.To, "_") || strings.TrimSpace(own.Wrap.Why) == "") {
		wrong("wrap: a call with _ in the place of the resource, and why")
	}

	for _, name := range slices.Sorted(maps.Keys(attributes)) {
		if block, key, ok := strings.Cut(name, "."); ok && own.Blocks[block].Type == "map" {
			// A name in a map: it is sent as it is.
			a := genAttribute{name: name, arg: attributes[name], clear: f.onRouter(own.Menu, attributes[name])}
			if own.secret(key) {
				a.fields = []field{{"Sensitive", "true"}}
			}
			g.attributes = append(g.attributes, a)
			continue
		}
		since := args[attributes[name]]
		if since == g.since {
			since = "" // The whole resource needs that release.
		}
		a, err := f.argument(own, info, name, attributes[name], since, required[name])
		if err != nil {
			errs = append(errs, err)
			continue
		}
		g.attributes = append(g.attributes, *a)
	}
	for _, name := range slices.Sorted(maps.Keys(read)) {
		if attributes[name] != "" {
			continue // read-only in another release
		}
		a, entry := own.Attributes[name]
		if own.Skipped[name] != "" {
			continue
		}
		if !own.Existing && !entry && slices.Contains(unstable, name) {
			g.unstable = append(g.unstable, name)
			continue
		}
		if a.Use != "" {
			g.attributes = append(g.attributes, genAttribute{name: name, arg: read[name], helper: goKey(name) + ": " + a.Use})
			continue
		}
		if to, ok := a.sets("Schema"); ok {
			g.attributes = append(g.attributes, genAttribute{name: name, arg: read[name], helper: goKey(name) + ": " + to})
			continue
		}
		if name == "name" && own.adoptsByName() {
			g.attributes = append(g.attributes, genAttribute{name: name, arg: read[name], kind: "String",
				helper: "KeyName: PropName(" + goText(a.Description) + ")", values: [2]string{`"lifecycle"`, `"lifecycle"`}})
			continue
		}
		if name == own.Adopted.By && !own.Existing {
			if a.Description == "" {
				gap("%s: a description", name)
				continue
			}
			// It says which item it is, and is never sent: another one is another item.
			g.attributes = append(g.attributes, genAttribute{name: name, arg: read[name], kind: "String",
				fields: changed([]field{{"Type", "schema.TypeString"}, {"Required", "true"}, {"ForceNew", "true"}, {"Description", goText(a.Description)}}, a.Own)})
			continue
		}
		if h := readHelpers[name]; h != "" && a.standard() {
			g.attributes = append(g.attributes, genAttribute{name: name, helper: h})
			continue
		}
		if a.ReadOnly == "" || a.Description == "" {
			gap("%s is read-only: give its type and a description, or a reason to skipped", name)
			continue
		}
		fields := []field{{"Type", "schema.Type" + a.ReadOnly}, {"Computed", "true"}}
		if a.ReadOnly == "List" || a.ReadOnly == "Set" {
			fields = append(fields, field{"Elem", "ListElem()"})
		}
		// The raw form of a value can be from a sensitive variable as the value itself, and nobody sees it there.
		copied, raw := strings.CutPrefix(name, "raw_")
		if own.secret(name) || raw && !own.Existing && attributes[copied] != "" && own.NotSecrets[name] == "" {
			fields = append(fields, field{"Sensitive", "true"})
		}
		g.attributes = append(g.attributes, genAttribute{name: name, arg: read[name],
			fields: changed(a.withHabits(append(fields, field{"Description", goText(a.Description)}), a.ReadOnly), a.Own)})
	}
	for i := range g.attributes {
		g.attributes[i].whetherSettable(f.kindOf)
		// A list where a new item has values of its own needs the empty one that the configuration asks for.
		a := g.attributes[i]
		list := (a.kind == "List" || a.kind == "Set") && item && !own.Existing && a.arg != "" && !strings.Contains(a.name, ".")
		switch said := own.Attributes[a.name].Quiet; {
		case said != nil && (!list || measured):
			wrong("quiet: %s is no list, or the probe has measured it: leave it out", a.name)
		case list && !measured && said == nil:
			gap("%s: quiet: true where a new item has no values of its own there, so that an add leaves an empty list out, or false; the probe has not added an item to %s", a.name, own.Menu)
		case list && (measured && f.alwaysEmpty(own.Menu, a.arg) || said != nil && *said):
			g.quiet = append(g.quiet, a.arg)
		}
	}
	if err := g.intoBlocks(); err != nil {
		errs = append(errs, err)
	}
	slices.SortFunc(g.attributes, func(a, b genAttribute) int { return strings.Compare(a.name, b.name) })
	for _, name := range hiddenDefaults(g.attributes) {
		gap("%s: a Default next to a DiffSuppressFunc that hides a line left out: the first plan does not show the Default either, "+
			"and an empty text goes to the router. Compare with defaultThenKept(...) or TimeEqual, or leave the Default out", name)
	}
	for _, a := range g.attributes {
		if d := g.ownDefault(a.arg); d != "" && !own.Existing && a.settable() && !a.required() && (a.clear.way != "" || a.clear.unset) {
			gap("%s: Required (own), as no one value clears it: each item has its own default, in %s", a.name, d)
		}
	}
	for _, a := range g.attributes {
		if own.Existing || a.kind != "String" || slices.ContainsFunc(a.fields, func(x field) bool { return x.name == "ValidateFunc" }) {
			continue
		}
		if err := f.untriedExample(g, a.name, a.arg); err != nil {
			gap("example: %s: %w", a.name, err)
		}
	}
	if err := f.resets(own, g.attributes); err != nil {
		errs = append(errs, err)
	}
	asked := map[string]bool{}
	harmless := func(name string) bool {
		asked[name] = true
		return own.Harmless[name] != ""
	}
	var resets []string
	for _, a := range g.attributes {
		if a.clear.newValue != nil {
			resets = append(resets, a.name)
		}
	}
	for _, problem := range routeros.UndecidedResets(own.Menu, resets, harmless) {
		gap("%s", problem)
	}
	if !own.Existing {
		var clears []string
		for _, a := range g.attributes {
			if a.settable() && !a.required() && (a.clear.way != "" || a.clear.unset) {
				clears = append(clears, a.name)
			}
		}
		_, action := args["action"]
		for _, problem := range routeros.UndecidedProtection(own.Menu, item && action, clears, harmless) {
			gap("%s", problem)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(own.Harmless)) {
		if !asked[name] {
			wrong("harmless: %s is protective here, or nothing clears it", name)
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return g, nil
}

// reHidesLeftOut finds the comparisons that hide each attribute without a line in the configuration, also in a new
// resource. TestDefaultsInFirstPlan of the provider asks the functions themselves.
var reHidesLeftOut = regexp.MustCompile(`\b(AlwaysPresentNotUserProvided|NotUserProvidedOr|leftOutOrUnset)\b`)

// hiddenDefaults are the attributes with a Default and such a comparison. In a block it hides nothing.
func hiddenDefaults(attributes []genAttribute) (names []string) {
	for _, a := range attributes {
		text := map[string]string{}
		for _, f := range a.fields {
			text[f.name] = f.value
		}
		if d := text["Default"]; d != "" && d != `""` && reHidesLeftOut.MatchString(text["DiffSuppressFunc"]) {
			names = append(names, a.name)
		}
	}
	return names
}

// missing are the arguments that add asked for, where the probe has no value for them.
func (f *facts) missing(menu string, measured bool) []string {
	if measured {
		return nil
	}
	for _, v := range syntaxOrder {
		if m := reMissing.FindStringSubmatch(f.probes[v].Menus[menu].Why); m != nil {
			return strings.Split(m[1]+m[2], ",")
		}
	}
	return nil
}

// nameOf is the attribute of an argument.
func (o *ownPart) nameOf(arg string) string {
	for _, name := range slices.Sorted(maps.Keys(o.Rename)) {
		if o.Rename[name] == arg {
			return name
		}
	}
	if block, field, ok := strings.Cut(arg, "."); ok {
		if _, ok := o.Blocks[snake(block)]; ok {
			return snake(block) + "." + snake(field)
		}
	}
	if b, ok := o.Blocks[snake(arg)]; ok && b.Type == "map" {
		return snake(arg) + ".config" // the name of a profile next to its values
	}
	return snake(arg)
}

// argOf is the argument of an attribute, or its name: enough to tell what it is about.
func (o *ownPart) argOf(name string) string { return cmp.Or(o.Rename[name], name) }

// adopts tells whether the standard finds the item, by an attribute that is not sent.
func (o *ownPart) adopts() bool {
	return o.Adopted.By != "" && !slices.ContainsFunc(o.Extra, func(c ownChange) bool { return c.Set == "CreateContext" })
}

// makes tells whether the resource makes the items and removes them, in a menu that has another
// command than add for it: generate-key of /ip/ipsec/key/rsa.
func (o *ownPart) makes() bool {
	has := func(field string) bool {
		return slices.ContainsFunc(o.Extra, func(c ownChange) bool { return c.Set == field && c.To != "" })
	}
	return o.Adopted.By != "" && has("CreateContext") && has("DeleteContext")
}

// adoptsByName is for the resources that were there before: DefaultCreateUpdate looks
// for the name, which is in MetaSkipFields: only an import reads it.
func (o *ownPart) adoptsByName() bool { return o.Existing && o.Adopted.By == "name" && o.adopts() }

// serviceOff is the value that turns off what a menu of settings runs, for its enabled or
// disabled; "" for any other attribute. A removal sends it, also where a new router has the
// service on. A resource by hand keeps what it does: a removal leaves the service running.
func serviceOff(own *ownPart, info menuInfo, name string, yesOrNo bool) string {
	if own.Existing || !yesOrNo || info.has("add") || info.has("find") {
		return ""
	}
	return map[string]string{"enabled": "no", "disabled": "yes"}[name]
}

// service tells whether an attribute is such a switch.
func (g *generated) service(name string) bool {
	return serviceOff(g.own, g.info, name, true) != "" &&
		slices.ContainsFunc(g.attributes, func(a genAttribute) bool { return a.name == name && a.kind == "Bool" })
}

func (o *ownPart) secret(name string) bool {
	return o.Secrets[name] != "" || reSecretName.MatchString(strings.ReplaceAll(name, ".", "_")) && o.NotSecrets[name] == ""
}

// sets is what the own part has for a field.
func (a ownAttribute) sets(field string) (string, bool) {
	i := slices.IndexFunc(a.Own, func(c ownChange) bool { return c.Set == field })
	if i < 0 {
		return "", false
	}
	return a.Own[i].To, true
}

// goKey is the name of an attribute as the resources write it.
func goKey(name string) string {
	switch name {
	case "name", "comment", "disabled", "enabled":
		return "Key" + strings.ToUpper(name[:1]) + name[1:]
	}
	return strconv.Quote(name)
}

// absent is an attribute that no dump has: all of it is in the own part.
func (f *facts) absent(own *ownPart, name string) (*genAttribute, error) {
	a := own.Attributes[name]
	if a.Use == "" {
		a.Use, _ = a.sets("Schema")
	}
	out := &genAttribute{name: name, arg: cmp.Or(own.Rename[name], strings.ReplaceAll(name, "_", "-")), since: strings.TrimSuffix(a.Since, "none")}
	for way, names := range own.Removal {
		if slices.Contains(names, name) && !slices.Contains([]string{"depends", "hidden", "keep", "old", "unknown"}, way) { // They send nothing.
			out.clear = clearRule{way: strings.TrimPrefix(way, removalOther)}
			if way == "never" {
				out.clear = clearRule{never: true}
			}
		}
	}
	if a.Use != "" {
		out.helper = goKey(name) + ": " + a.Use
		if !strings.HasSuffix(a.Use, "Ro") { // read-only
			out.kind = cmp.Or(a.Type, f.kindOf(a.Use))
		}
		return out, nil
	}
	kind := cmp.Or(a.ReadOnly, a.Type)
	if kind == "" || a.Description == "" {
		return nil, fmt.Errorf("%s: gap: %s: no dump has it: use; or type (or read_only) and a description", own.Resource, name)
	}
	fields := []field{{"Type", "schema.Type" + kind}}
	if a.ReadOnly != "" {
		fields = append(fields, field{"Computed", "true"})
	} else {
		out.kind = kind
		fields = append(fields, field{"Optional", "true"})
		if slices.Contains(own.Removal["hidden"], name) || slices.Contains(own.Removal["keep"], name) {
			fields = append(fields, field{"DiffSuppressFunc", "AlwaysPresentNotUserProvided"})
		}
	}
	if kind == "List" || kind == "Set" {
		fields = append(fields, field{"Elem", "ListElem()"})
	}
	if own.secret(name) {
		fields = append(fields, field{"Sensitive", "true"})
	}
	out.fields = changed(a.withHabits(append(fields, field{"Description", goText(a.Description)}), kind), a.Own)
	return out, nil
}

// whetherSettable corrects the type after the own entries: an attribute that the
// resource only shows has none (PropL2MtuRo, the habit read_only), and one of a
// field that RouterOS only shows gets it when the resource takes a value.
func (a *genAttribute) whetherSettable(kindOf func(expression string) string) {
	if _, helper, ok := strings.Cut(a.helper, ": "); ok {
		if name, _, _ := strings.Cut(helper, "("); strings.HasSuffix(name, "Ro") {
			a.kind = ""
		} else if a.kind == "" {
			a.kind = kindOf(helper)
		}
		return
	}
	kind, takes := "", false
	for _, f := range a.fields {
		switch f.name {
		case "Type":
			kind = strings.TrimPrefix(f.value, "schema.Type")
		case "Optional", "Required":
			takes = true
		}
	}
	switch {
	case kind == "": // a whole schema in Go
	case !takes:
		a.kind = ""
	case a.kind == "":
		a.kind = kind
	}
}

// replaces tells whether a change of the attribute needs a new item.
func (a genAttribute) replaces() bool {
	return strings.Contains(a.helper, "ForceNew") || slices.Contains(a.fields, field{"ForceNew", "true"})
}

// intoBlocks puts the attributes export.filter_chain into the block export.
func (g *generated) intoBlocks() error {
	inside := map[string][]genAttribute{}
	var rest []genAttribute
	for _, a := range g.attributes {
		if block, field, ok := strings.Cut(a.name, "."); ok {
			a.name = field
			inside[block] = append(inside[block], a)
		} else {
			rest = append(rest, a)
		}
	}
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(g.own.Blocks)) {
		b := g.own.Blocks[name]
		if len(inside[name]) == 0 {
			errs = append(errs, fmt.Errorf("%s: blocks: %s has no argument %s.x", g.own.Resource, g.own.Menu, name))
			continue
		}
		out := genAttribute{name: name, kind: "Block", block: inside[name], within: inside[name]}
		values := [2]string{}
		sensitive := false
		for _, a := range inside[name] {
			if !strings.Contains(a.arg, ".") {
				out.arg = a.arg
			}
			sensitive = sensitive || slices.Contains(a.fields, field{"Sensitive", "true"})
			for i, v := range a.values {
				if v != "" {
					values[i] += fmt.Sprintf("%q: %s, ", a.name, v)
				}
			}
		}
		for i, v := range values {
			if v != "" {
				out.values[i] = "map[string]any{" + strings.TrimSuffix(v, ", ") + "}"
			}
		}
		if b.Type == "map" {
			out.kind, out.block = "Map", nil
			out.fields = []field{{"Type", "schema.TypeMap"}, {"Optional", "true"}, {"Elem", "&schema.Schema{Type: schema.TypeString}"},
				{"Description", goText(b.Description)}, {"ValidateDiagFunc", "ValidationMapKeyNames"},
				{"DiffSuppressFunc", "AlwaysPresentNotUserProvided"}}
			if sensitive {
				out.fields = append(out.fields, field{"Sensitive", "true"})
			}
		} else {
			out.fields = []field{{"Type", "schema.TypeList"}, {"Optional", "true"}, {"MaxItems", "1"}, {"Description", goText(b.Description)}}
		}
		out.fields = changed(out.fields, b.Own)
		rest = append(rest, out)
	}
	g.attributes = rest
	return errors.Join(errs...)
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

// notShown is what the documentation says about an attribute of not_shown. A comment
// has its own text (PropCommentNotShownRw).
const notShown = "RouterOS does not show it: Terraform cannot see a change of it on the router, and an import does not have it."

// argument builds the attribute of one argument.
func (f *facts) argument(own *ownPart, info menuInfo, name, arg, since string, required bool) (*genAttribute, error) {
	a, entry := own.Attributes[name]
	var errs []error
	gap := func(format string, v ...any) {
		errs = append(errs, fmt.Errorf("%s: gap: %s: "+format, append([]any{own.Resource, name}, v...)...))
	}
	t, syntax := f.typeOf(own.Menu, arg)
	b, probed := f.probe(own.Menu, arg)
	if a.Since != "" {
		since = strings.TrimSuffix(a.Since, "none")
	}
	out := &genAttribute{name: name, arg: arg, since: since}
	if out.presence = !own.Existing && a.Use == "" && f.presence(own.Menu, arg); out.presence {
		t = rosType{Bool: true}
	}

	secret := own.secret(name)
	// Without set every change needs a new item.
	replaced := own.Replaced[name] != "" || !info.has("set")

	if to, ok := a.sets("Schema"); ok {
		a.Use = to
	}
	if a.Use != "" {
		out.helper, out.kind = goKey(name)+": "+a.Use, cmp.Or(a.Type, f.kindOf(a.Use))
	}

	switch name { // the same in every menu
	case "comment":
		out.helper, out.kind = "KeyComment: PropCommentRw", "String"
		if own.NotShown[name] != "" {
			out.helper = "KeyComment: PropCommentNotShownRw"
		}
		out.values = [2]string{`"lifecycle"`, `"lifecycle changed"`}
	case "disabled":
		out.helper, out.kind = "KeyDisabled: PropDisabledRw", "Bool"
		out.values = [2]string{"true", "false"}
	}
	safe, careful := own.safe()[name]
	off := serviceOff(own, info, name, t.Bool)
	if off != "" && own.Attributes[name].Use != "" {
		errs = append(errs, fmt.Errorf("%s: %s: use: nothing would say what a removal does to the service: leave it out; or in own Schema, with a reason", own.Resource, name))
	}
	if a.Use == "" && out.helper != "" && off == "" && a.standard() && info.has("set") {
		if careful {
			out.values, out.fixed = safe.testValues("Bool", secret)
		}
		return out, nil
	}
	if a.Use == "" {
		out.helper = ""
	}
	sets := a.sets
	plain := map[string]string{"comment": "PropCommentRw", "disabled": "PropDisabledRw"}[name]
	if name == "comment" && own.NotShown[name] != "" {
		plain = "PropCommentNotShownRw"
	}
	if off != "" { // It needs a description: what runs.
		plain = ""
	}
	if plain != "" && a.Description == "" { // with an own entry, or replaced
		a.Description, entry = "="+plain+".Description", true
	}
	if a.Use == "" && (!entry || a.Description == "") && (name != "name" || !replaced) {
		gap("no entry with a description")
	}
	if own.NotShown[name] != "" && !strings.HasPrefix(a.Description, "=") {
		a.Description = strings.TrimSpace(a.Description) + " " + notShown
	}

	// The type.
	add := func(name, value string) { out.fields = append(out.fields, field{name, value}) }
	var validate, compare, elem string
	list := t.List
	ask := gap
	if a.Use != "" { // The helper has answered what follows, but for betweenSettings.
		gap = func(string, ...any) {}
	}
	switch {
	case probed && b.verdict() == obsList:
		list = true
	case probed && b.verdict() == obsSingle:
		list = false
	case a.List != nil:
		list = *a.List
	case t.Unknown:
		gap("list: the dumps say nothing about the value: %s", cmp.Or(b.Why, noAnswer))
	case t.asksList():
		gap("list: one value or several; the probe has not written %s of %s: %s", arg, own.Menu, cmp.Or(b.Why, noAnswer))
	}
	words := t.closedEnum()
	if all := t.openWords(!own.Existing); len(all) > 0 {
		ranges := t.numberRanges() // A choice of words would refuse each of these.
		switch {
		case a.Words == "closed" && ranges != "":
			errs = append(errs, fmt.Errorf("%s: %s: words: not closed: it takes the numbers %s, too, next to %s", own.Resource, name, ranges, strings.Join(all, ", ")))
		case a.Words == "closed":
			words, t.Words = true, all
		case a.Words == "open":
		case ranges != "":
			gap("words: open: it takes the numbers %s, too, next to %s", ranges, strings.Join(all, ", "))
		default:
			gap("words: closed, if %s are all it takes, or open", strings.Join(all, ", "))
		}
	}
	quoted := func() string { return goWords(t.Words) }
	mac := strings.Contains(syntaxText(syntax), "(MAC address)")
	hides := false // the comparison also hides a removal
	kind := "String"
	switch {
	case t.Bool:
		kind = "Bool"
		out.values = [2]string{"false", "true"}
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
		case t.onlyInts(): // ADR-0005, decision 1.
			elem = "&schema.Schema{Type: schema.TypeInt, ValidateFunc: " + intValidation(t.Ints) + "}"
		}
	case t.onlyInts():
		kind = "Int"
		validate = intValidation(t.Ints)
	case t.Time:
		validate, compare, hides = "ValidationTime", "TimeEqual", true
		if len(t.Words) > 0 {
			validate = "ValidationTimeOr(" + quoted() + ")"
		}
		validate = cmp.Or(t.timeValidation(), validate)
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

	if m := matcherOf(own.Menu, arg, t, syntax, list, words, mac); m.kind != "" {
		if m.kind != kind {
			out.values = [2]string{}
		}
		kind, validate, compare, elem, hides = m.kind, m.validate, m.compare, m.elem, false
	}
	if lo, hi, ok := lengthOf(syntax); ok && kind == "String" && validate == "" {
		validate = fmt.Sprintf("validation.StringLenBetween(%d, %d)", lo, hi)
		if secret {
			validate = fmt.Sprintf("ValidationSecretLen(%d, %d)", lo, hi)
		}
	}

	if secret && kind == "String" && compare == "" && rePrivateKey.MatchString(arg) && !own.Existing {
		compare = "sameTrimmedKey"
	}

	// Where the syntax says more than the standard reads, it would write a type or
	// a validation that refuses what RouterOS takes.
	_, ownType := sets("Type")
	_, ownValidate := sets("ValidateFunc")
	_, ownElem := sets("Elem")
	_, ownCompare := sets("DiffSuppressFunc")
	ownCompare = ownCompare || slices.Contains(a.Habits, "uncompared")
	if kind == "Int" && t.Plural && !ownType {
		gap("Type: the syntax has only %s, which can be a part of the value: is it a number? Say so in own", syntax.Syntax[0].Symbol)
	}
	if strings.Contains(syntaxText(syntax), "[!]") {
		switch {
		case strings.HasPrefix(elem, "ListElem(") && elem != "ListElem()" && !ownElem:
			gap("Elem: RouterOS takes a value with !, and %s refuses it: one in own that does not", elem)
		case kind == "Int" && !ownType:
			gap("Type: RouterOS takes a value with !, which a number cannot have: a Type and a ValidateFunc in own")
		case validate != "" && !takesNegated(validate) && !ownValidate:
			gap("ValidateFunc: RouterOS takes a value with !, and %s refuses it: one in own that does not", validate)
		}
	}

	if _, name := f.known[own.Menu+" "+name+" abbreviation"]; t.String && len(t.Words) > 0 && !own.Existing && !ownValidate && validate == "" && !name {
		gap("ValidateFunc: RouterOS takes any text next to %s, also a word with a mistake in it: one in own that takes the full words only, "+
			"or abbreviation= in known_types.txt where other text is the name of something", strings.Join(t.Words, ", "))
	}

	// How an address can be written, RouterOS has to say: the syntax does not.
	var answered map[string]string // what its answers give for a field
	if len(addressQuestions(arg, syntax)) > 0 && slices.Contains([]string{"String", "List", "Set"}, kind) && !own.Existing && !secret && a.Use == "" {
		list := kind != "String"
		only := onlyAddresses(syntax) && !list
		var c, v string
		answers, err := f.addressesOf(own.Menu, arg)
		if err != nil { // The standard would be a guess, also where it has a comparison.
			err = fmt.Errorf("DiffSuppressFunc and ValidateFunc: what RouterOS makes of an address: %w; or both in own", err)
		} else {
			c, v, err = addressRules(answers, validate, only)
		}
		switch {
		case err != nil:
			if !ownCompare || !ownValidate && !list {
				gap("%v", err)
			}
		case !list:
			compare, validate = c, v
			answered = map[string]string{"DiffSuppressFunc": c}
			if refusalsCount(answers, only) {
				answered["ValidateFunc"] = v
			}
		// The probe wrote a list with this one value. Its check would be that of an element.
		case c == "" || c == "ipTextEqual":
			if c != "" {
				c = "addressListEqual"
			}
			compare = cmp.Or(compare, c)
			answered = map[string]string{"DiffSuppressFunc": c}
		case compare == "" && !ownCompare:
			gap("DiffSuppressFunc: the list needs %s for each value: one in own", c)
		}
	}
	// One by hand next to an answer was a guess before it, or it has a reason that knows the answer.
	for _, entry := range a.Own {
		switch gives, ok := answered[entry.Set]; {
		case !ok && entry.Despite != "":
			errs = append(errs, fmt.Errorf("%s: %s: %s: despite: no answer of RouterOS about addresses gives one", own.Resource, name, entry.Set))
		case ok && entry.Despite != cmp.Or(gives, "none"):
			gives = cmp.Or(gives, "none")
			errs = append(errs, fmt.Errorf("%s: %s: %s: the answers of RouterOS about addresses give %s: leave this entry of own out, or say in why what they lack, with despite: %s",
				own.Resource, name, entry.Set, gives, gives))
		}
	}

	// What happens to it.
	var ways []string
	for _, way := range slices.Sorted(maps.Keys(own.Removal)) {
		if slices.Contains(own.Removal[way], name) {
			ways = append(ways, strings.TrimPrefix(way, removalOther))
		}
	}
	keep := slices.Contains(ways, "keep") || slices.Contains(ways, "hidden")
	if t.Bool && slices.Contains(ways, "unknown") {
		gap("removal: a yes or no has a value that clears it: measure it")
	}
	mustBe := required && !slices.Contains(a.Habits, "optional") || slices.Contains(a.Habits, "required")
	// RouterOS can do without, and the provider asks for one. An item of the router itself has a value to go back to.
	if to, _ := sets("Required"); to == "true" && !own.Existing && own.Adopted.By == "" {
		mustBe = true
	}
	// The probe never measures a name. A resource by hand can have an optional one, and clear it.
	_, offered := f.offersUnset(own.Menu, arg)
	switch never := mustBe || replaced || name == "name" && (!own.Existing || len(ways) == 0); {
	case replaced && offered && slices.Equal(ways, []string{"old"}):
		// The resource reads the unset itself, so no read has to clear it.
	case never && len(ways) > 0:
		errs = append(errs, fmt.Errorf("%s: removal: %s: %s is never removed alone", own.Resource, ways[0], name))
	case never:
		// Somebody can take it away on the router, and the next plan has to show that.
		out.clear = f.onRouter(own.Menu, arg)
	case off != "":
		if keep {
			gap("removal: keep: the service would run on after %s = %v is gone from the configuration, and no plan would show it: leave it out, and a removal turns it off; "+
				"or, with the reason, in own: {kind: own, set: DiffSuppressFunc, to: AlwaysPresentNotUserProvided, why: ...}", name, yesNo(off) == "no")
		} else if len(ways) > 0 {
			errs = append(errs, fmt.Errorf("%s: removal: %s: %s: a removal turns the service off, whatever a new router has: leave it out", own.Resource, ways[0], name))
		}
		to, _ := sets("DiffSuppressFunc")
		if kept := strings.HasPrefix(a.Use, "PropEnabled(") || a.Use == "PropDisabledRw"; !kept && !strings.Contains(to, "NotUserProvided") {
			b := f.clearedBy(own.Menu, arg)
			out.clear = clearRule{way: off, measured: slices.Contains(b.Ways, off), value: b.Value}
		}
	case name == "enabled" && t.Bool && a.standard(): // PropEnabled keeps the value, as PropDisabledRw
	default:
		hiddenBy := ""
		if hides && !ownCompare {
			hiddenBy = compare
		}
		if out.presence && len(ways) == 0 { // The probe sees no value that a way could clear.
			ways = []string{"unset"}
		}
		// Of these RouterOS wants one, and refuses to clear it alone: the update with another one unsets it.
		if _, oneOf := sets("ExactlyOneOf"); oneOf && len(ways) == 0 && !own.Existing {
			if since, offered := f.offersUnset(own.Menu, arg); offered && since == "" {
				out.clear = clearRule{unset: true, value: f.clearedBy(own.Menu, arg).Value}
				break
			}
		}
		var err error
		if out.clear, err = f.clearRuleOf(own.Menu, arg, ways, hiddenBy); err != nil {
			if text, ok := strings.CutPrefix(err.Error(), "gap: "); ok {
				gap("%s", text)
			} else {
				errs = append(errs, fmt.Errorf("%s: %s: %w", own.Resource, name, err))
			}
		}
		if a.Use != "" && out.clear == (clearRule{}) { // The helper hides a removal, but not that somebody took it away on the router.
			out.clear = f.onRouter(own.Menu, arg)
		}
	}

	switch {
	case a.Use != "":
	case name == "name" && a.standard() && !secret && (own.Existing || validate == ""): // PropName has no check
		if replaced {
			out.helper = "KeyName: PropNameForceNewRw"
		} else {
			out.helper = "KeyName: PropName(" + goText(a.Description) + ")"
		}
		out.values = [2]string{`"lifecycle"`, `"lifecycle-changed"`}
	case name == "enabled" && t.Bool && off == "" && a.standard():
		out.helper = "KeyEnabled: PropEnabled(" + goText(a.Description) + ")"
	case name == "enabled" && t.Bool && a.standard(): // A removal turns the service off, and the plan shows it.
		out.helper = "KeyEnabled: PropEnabledRemovable(" + goText(a.Description) + ")"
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
		suppress := ""
		switch {
		case compare != "" && keep && !hides:
			suppress = "NotUserProvidedOr(" + compare + ")"
		case compare != "":
			suppress = compare
		case keep:
			suppress = "AlwaysPresentNotUserProvided"
		}
		description := a.Description
		_, demanded := sets("Required") // no line of it can be removed
		if sentence := out.clear.backTo(kind); sentence != "" && !own.Existing && !demanded {
			inTheEnd := suppress
			if to, ok := sets("DiffSuppressFunc"); ok {
				inTheEnd = to
			}
			hidden, err := f.hidesRemoval(inTheEnd)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %s: %w", own.Resource, name, err))
			}
			if !hidden {
				description += sentence
			}
		}
		if slices.Contains(ways, "keep") && !own.Existing && !demanded {
			description += removalKeeps
		}
		if since != "" {
			description += " RouterOS " + since + "+."
		}
		if text, ok := strings.CutPrefix(a.Description, "="); ok {
			add("Description", text)
		} else {
			add("Description", goText(description))
		}
		if elem != "" {
			add("Elem", elem)
		}
		// The plan would show the empty list again and again, as RouterOS has another value then.
		if (kind == "List" || kind == "Set") && out.clear.refill != "" && !own.Existing {
			add("MinItems", "1")
		}
		if validate != "" {
			add("ValidateFunc", validate)
		}
		if suppress != "" {
			add("DiffSuppressFunc", suppress)
		}
		out.fields = changed(a.withHabits(out.fields, kind), a.Own)
	}
	if to, ok := sets("Type"); ok {
		kind = strings.TrimPrefix(to, "schema.Type")
	}
	if a.Use != "" {
		if kind = cmp.Or(a.Type, f.kindOf(a.Use)); kind == "" {
			errs = append(errs, fmt.Errorf("%s: %s: %s is nothing the resources share", own.Resource, name, a.Use))
		}
	}
	out.kind = kind
	var gaps, idle []string
	sharedReads := false
	if !own.Existing {
		gaps, idle = f.notAnswered(own, name, arg)
		for v := range a.Reads {
			sharedReads = sharedReads || a.Use != "" && !aboutTheAnswer(v)
		}
	}
	if !own.Existing && a.Use == "" && !out.presence {
		base := compare
		if ownCompare {
			base = ""
		}
		more, unused := f.otherwise(own, name, arg, kind, base, ownCompare)
		gaps, idle = append(gaps, more...), append(idle, unused...)
	} else if len(a.Reads) > 0 && own.Existing || sharedReads {
		errs = append(errs, fmt.Errorf("%s: %s: reads: only in a new resource, and with use only for %s and %q", own.Resource, name, byMark, readNot))
	}
	for _, text := range gaps {
		ask("%s", text)
	}
	for _, v := range idle {
		errs = append(errs, fmt.Errorf("%s: %s: reads: %q makes no change in the plan, or nobody has measured it: leave it out", own.Resource, name, v))
	}
	switch {
	case careful:
		out.values, out.fixed = safe.testValues(kind, secret)
	case out.values == [2]string{}:
		out.values = f.testValues(own.Menu, name, arg, kind, secret, t, syntax)
	}
	return out, errors.Join(errs...)
}

// intValidation is the check of a whole number.
func intValidation(ranges []intRange) string {
	switch lo, hi := bounds(ranges); {
	case lo == 0 && hi == math.MaxUint16:
		return "Validation64k"
	case hi > math.MaxInt32:
		return fmt.Sprintf("ValidationInt(%d, %d)", lo, hi)
	default:
		return fmt.Sprintf("validation.IntBetween(%d, %d)", lo, hi)
	}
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
func (f *facts) testValues(menu, name, arg, kind string, secret bool, t rosType, syntax argSyntax) [2]string {
	if secret {
		return valuePair(kind, []string{"lifecycle-Test-1", "lifecycle-Test-2"})
	}
	var v []string
	line, given := samplesFor(f.samples, menu, arg)
	switch {
	case given:
		v = line.values
	case t.Time:
		v = t.timesWithin("5s", "10s")
	case t.String && !t.Other && !t.Part:
		v = []string{"lifecycle", "lifecycle-changed"}
	default:
		v = f.madeUp(menu, arg, syntax)
	}
	v = slices.DeleteFunc(notOfTheProbe(v), func(v string) bool { return takesEveryInterface(arg, v) })
	return valuePair(kind, v)
}

// testValues are those that are safe, and whether there is only one.
func (c ownCareful) testValues(kind string, secret bool) (pair [2]string, fixed bool) {
	c.Only = slices.DeleteFunc(slices.Clone(c.Only), func(v string) bool { return v == "" }) // what clears it
	switch {
	case len(c.Only) == 0 || secret:
		return pair, false
	case kind == "Bool" && len(c.Only) == 1:
		v := strconv.FormatBool(yesNo(c.Only[0]) == "yes")
		return [2]string{v, v}, true
	case kind == "Bool":
		return [2]string{"false", "true"}, false
	case len(c.Only) == 1:
		// A pair of it and something else, for the way it is written.
		v := valuePair(kind, []string{c.Only[0], "0"})[0]
		return [2]string{v, v}, v != ""
	}
	return valuePair(kind, c.Only), false
}

func valuePair(kind string, v []string) (pair [2]string) {
	if len(v) < 2 || v[0] == v[1] {
		return pair
	}
	switch kind {
	case "Int":
		if _, err := strconv.Atoi(v[0] + v[1]); err != nil {
			return pair
		}
		return [2]string{v[0], v[1]}
	case "List", "Set":
		return [2]string{fmt.Sprintf("[]string{%q}", v[0]), fmt.Sprintf("[]string{%q, %q}", v[0], v[1])}
	}
	return [2]string{strconv.Quote(v[0]), strconv.Quote(v[1])}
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

// reGoText is a comment or a text in Go, where the name of a package is none.
var reGoText = regexp.MustCompile("//[^\n]*|\"(?:[^\"\\\\]|\\\\.)*\"|`[^`]*`")

// source is the Go file of the resource, as routeros/resource_<name>.go.
func (g *generated) source() ([]byte, error) {
	src, err := goFile(fmt.Sprintf(generatedMark+"resources/%s.yaml; DO NOT EDIT.\n\npackage routeros\n\n", g.own.Resource), g.body())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", g.own.Resource, err)
	}
	return src, nil
}

// goFile is a file with the packages that its body uses.
func goFile(head, body string, more ...string) ([]byte, error) {
	const sdk = "github.com/hashicorp/terraform-plugin-sdk/v2/"
	var b strings.Builder
	b.WriteString(head + "import (\n")
	code := reGoText.ReplaceAllString(body, `""`)
	paths := uniqueSorted(append(more, "context", "fmt", "math", "regexp", "strconv", "strings", "time", "github.com/hashicorp/go-cty/cty",
		sdk+"diag", sdk+"helper/customdiff", sdk+"helper/schema", sdk+"helper/validation"))
	outside := func(path string) bool { return strings.Contains(strings.Split(path, "/")[0], ".") }
	for _, path := range slices.Concat(slices.DeleteFunc(slices.Clone(paths), outside), []string{""},
		slices.DeleteFunc(slices.Clone(paths), func(p string) bool { return !outside(p) })) {
		if path == "" {
			b.WriteString("\n")
		} else if regexp.MustCompile(`(^|[^\w."/])` + strings.TrimPrefix(path[strings.LastIndex(path, "/")+1:], "go-") + `\.[A-Z]`).MatchString(code) {
			fmt.Fprintf(&b, "%q\n", path)
		}
	}
	b.WriteString(")\n\n" + body)
	return format.Source([]byte(b.String()))
}

func (g *generated) body() string {
	var b strings.Builder
	o := g.own
	fmt.Fprintf(&b, "// %s is the menu %s: %s\nfunc %s() *schema.Resource {\n", o.function(), o.Menu, o.Docs, o.function())
	fmt.Fprintf(&b, "resSchema := map[string]*schema.Schema{\nMetaResourcePath: PropResourcePath(%q),\nMetaId: PropId(Id),\n", o.Menu)
	skip := slices.Sorted(maps.Keys(o.Skipped))
	if !o.Existing { // Reading a field that the resource does not have is a warning.
		for name := range o.LeftOut {
			if !strings.Contains(name, ".") {
				skip = uniqueSorted(append(skip, name))
			}
		}
	}
	if o.adoptsByName() && slices.Contains(g.info.Read, "name") {
		skip = uniqueSorted(append(skip, "name"))
	}
	skip = uniqueSorted(append(skip, g.unstable...))
	if len(skip) > 0 {
		fmt.Fprintf(&b, "MetaSkipFields: PropSkipFields(%s),\n", goWords(skip))
	}
	var presence []string
	for _, a := range g.attributes {
		if a.presence {
			presence = append(presence, a.name)
		}
	}
	if len(presence) > 0 {
		fmt.Fprintf(&b, "// On or not there: RouterOS shows it without a value, and takes no as on, too.\nMetaSetUnsetFields: PropSetUnsetFields(%s),\n", goWords(presence))
	}
	var pairs []string
	for _, a := range g.attributes {
		if _, ok := o.Blocks[a.name]; ok && a.arg != "" { // channel is in the block channel, too
			pairs = append(pairs, a.name+".config: "+a.arg)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(o.Rename)) {
		if !slices.Contains(g.translated, name) {
			pairs = append(pairs, name+": "+o.Rename[name])
		}
	}
	if len(pairs) > 0 {
		fmt.Fprintf(&b, "MetaTransformSet: PropTransformSet(%s),\n", goWords(pairs))
	}
	b.WriteString("\n")
	g.writeAttributes(&b, "", g.attributes)
	b.WriteString("}\n")
	for _, c := range o.Meta {
		fmt.Fprintf(&b, "%sresSchema[%s] = %s\n", c.comment(), c.Set, c.To)
	}
	b.WriteString("\n")
	if o.Wrap.To != "" {
		fmt.Fprintf(&b, "// %s\n", strings.Join(strings.Fields(o.Wrap.Why), " "))
	}
	before, after, _ := strings.Cut(cmp.Or(o.Wrap.To, "_"), "_")
	if !o.Existing {
		for _, arg := range slices.Sorted(maps.Keys(g.late)) {
			fmt.Fprintf(&b, "// RouterOS does not take the value of %s from a new item at once.\n", arg)
			before, after = "waitForReference("+before, after+fmt.Sprintf(", %q, %q)", arg, g.late[arg])
		}
	}
	b.WriteString("return " + before + "&schema.Resource{\n")
	for _, c := range o.Extra {
		if c.To == "" {
			b.WriteString(c.comment())
		}
	}
	for _, f := range g.resourceFields() {
		i := slices.IndexFunc(o.Extra, func(c ownChange) bool { return c.Set == f.name })
		if i >= 0 {
			b.WriteString(o.Extra[i].comment())
		}
		if f.name == "Importer" { // as the resources by hand have it
			fmt.Fprintf(&b, "\n%s: %s,\n\n", f.name, f.value)
			continue
		}
		fmt.Fprintf(&b, "%s: %s,\n", f.name, f.value)
	}
	b.WriteString("}" + after + "\n}\n")
	return b.String()
}

// destroyLeaves is in the documentation of a new resource that has nothing to remove, and no destroy of its own.
const destroyLeaves = "`terraform destroy` leaves the values on the router."

// resourceFields are the fields of the schema.Resource.
func (g *generated) resourceFields() []field {
	o := g.own
	var fields []field
	description := o.Description
	ownDestroy := slices.ContainsFunc(o.Extra, func(c ownChange) bool { return c.Set == "DeleteContext" })
	if !g.info.has("add") && !o.Existing && !ownDestroy {
		description = strings.TrimSpace(description + " " + destroyLeaves)
	}
	if g.since != "" {
		description = strings.TrimSpace(description + " RouterOS " + g.since + "+.")
	}
	if description != "" {
		fields = append(fields, field{"Description", goText(description)})
	}
	functions := []string{"DefaultCreate", "DefaultRead", "DefaultUpdate", "DefaultDelete"}
	importer := "ImportStateCustomContext(resSchema)"
	switch {
	case g.info.has("add") && o.Ordered != nil && *o.Ordered:
		functions[2] = "DefaultUpdateSkipPlaceBefore"
	case g.info.has("add"):
	case o.Adopted.By != "":
		functions = []string{"DefaultCreateUpdate", "DefaultRead", "DefaultCreateUpdate", "DefaultSystemDelete"}
		if !o.Existing {
			functions[0] = "DefaultCreateUpdateBy"
			functions[2] = "DefaultCreateUpdateBy"
		}
	default:
		functions = []string{"DefaultSystemCreate", "DefaultSystemRead", "DefaultSystemUpdate", "DefaultSystemDelete"}
		importer = "schema.ImportStatePassthroughContext"
	}
	for i, c := range []string{"Create", "Read", "Update", "Delete"} {
		args := "(resSchema)"
		if functions[i] == "DefaultCreateUpdateBy" {
			args = fmt.Sprintf("(resSchema, %q)", o.Adopted.By)
		}
		fields = append(fields, field{c + "Context", functions[i] + args})
	}
	fields = append(fields, field{"Importer", "&schema.ResourceImporter{\nStateContext: " + importer + ",\n}"}, field{"Schema", "resSchema"})
	return changed(fields, o.Extra)
}

// writeAttributes writes the attributes of the resource, or of a block.
func (g *generated) writeAttributes(b *strings.Builder, block string, attributes []genAttribute) {
	for _, a := range attributes {
		own := g.own.Attributes[block+a.name].Own
		if a.block != nil || a.kind == "Map" && len(g.own.Blocks[a.name].Own) > 0 {
			own = g.own.Blocks[a.name].Own
		}
		b.WriteString(g.own.Attributes[block+a.name].comment())
		for _, c := range own {
			b.WriteString(c.comment())
		}
		if a.helper != "" {
			b.WriteString(a.helper + ",\n")
			continue
		}
		key := goKey(a.name)
		if key != "KeyName" { // The resources have the other keys only for a shared attribute.
			key = strconv.Quote(a.name)
		}
		b.WriteString(key + ": {\n")
		for _, f := range a.fields {
			fmt.Fprintf(b, "%s: %s,\n", f.name, f.value)
		}
		if a.block != nil && !slices.ContainsFunc(a.fields, func(f field) bool { return f.name == "Elem" }) {
			b.WriteString("Elem: &schema.Resource{\nSchema: map[string]*schema.Schema{\n")
			g.writeAttributes(b, a.name+".", a.block)
			b.WriteString("},\n},\n")
		}
		b.WriteString("},\n")
	}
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
		if name == "comment" || name == "disabled" && serviceOff(&ownPart{}, info, name, true) == "" {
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
	data := func() ([]byte, error) { return f.testData(g) }
	imports := func() ([]byte, error) {
		e, err := g.importExample()
		if err != nil {
			return nil, err
		}
		return []byte(e.block() + e.command()), nil
	}
	for _, part := range []func() ([]byte, error){g.source, data, imports} {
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
