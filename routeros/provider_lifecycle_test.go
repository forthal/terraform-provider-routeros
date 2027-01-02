package routeros

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// lifecycle is the standard part of the test of a resource: what a tool can
// write from the menu alone. It has a file of its own, <resource
// file>_lifecycle_test.go, that can be written again when RouterOS gets new
// arguments. What only this menu needs is in lifecycleOwn, in the test function.
//
// testLifecycle does the rest, the same for every resource. TESTING.md, "Tests
// of a whole resource", has the steps.
type lifecycle struct {
	resource, path string
	// values has two different values of every argument that can be set: the
	// first creates the item, the second changes it, and is removed again: not the
	// default. Write them as RouterOS does (1m30s, not 90s): the test compares them
	// with what the router reports.
	values map[string]pair
	// settings: the menu has set and no add. A destroy leaves it alone, and the
	// test puts back the values from before.
	settings bool
	// by is the attribute that says which item it is, in a menu where the router makes
	// the items: the interface in /queue/interface. It has one value.
	by    string
	needs needs
}

// pair is the value of an attribute at the creation and after the change: a
// string, int, bool, []string, []int, or map[string]any for a map or a block.
// Two more kinds are what the standard part does not know: ref and lookup.
type pair [2]any

// needs is what a router needs for the test. One without it skips the test.
type needs struct {
	since      string // the first release with the menu
	pkg        string // a package that is not part of RouterOS itself
	arch       string // as in testRequireArch
	deviceMode string // as in testRequireDeviceMode
	hardware   string // as in testRequireHardware
	item       string // what a router without an item in the menu lacks: "a mode button"
	menu       string // where to look for the item, if not in the menu itself
}

// lifecycleOwn is what is different in one menu. It adds to the standard test
// and never replaces it, and every entry says why. The same entry in several
// menus belongs into the standard.
type lifecycleOwn struct {
	// values are used instead of the standard ones.
	values map[string]ownValue
	// config is the HCL of other resources that the values refer to.
	config ownConfig
	// from has other values for a release and newer ones, such as a word that an
	// older one lacks. In the order of the releases.
	from []ownFrom
	// spelled has another way to write the second value: the plan has to be empty.
	spelled map[string]ownSpelling
	// defaults are what RouterOS shows after an unset, where it is not nothing.
	defaults map[string]ownSpelling

	// The exceptions, attributes by reason.
	untested    why // no value at all
	required    why // RouterOS refuses an item without it, and the schema has it as optional
	fixed       why // the same value in every step, also in those that leave others out
	replaced    why // a change replaces the item
	notReported why // RouterOS does not show the value: neither compared nor imported
	notImported why // compared, and not imported

	// skip leaves out a step, by its name.
	skip map[lifecycleStep]string

	before       []ownFunc // before the first step, on the router
	beforeImport []ownStep // between the change and the import
	after        []ownFunc // after the item is removed
}

// why has attributes by the reason of an exception.
type why map[string][]string

type ownValue struct {
	pair pair
	why  string
}

type ownConfig struct{ hcl, why string }

type ownFrom struct {
	release, why string
	values       map[string]pair
}

type ownSpelling struct {
	as  any
	why string
}

// ownFunc runs next to the steps of Terraform. A t.Cleanup in it runs after
// the test, and after the values of a settings menu are back.
type ownFunc struct {
	why string
	run func(t *testing.T)
}

// ownStep applies the changed configuration with other values, and compares
// them. An attribute with the value nil is left out. replaced says that this creates the item again.
type ownStep struct {
	why      string
	values   map[string]any
	replaced bool
	check    resource.TestCheckFunc // optional
}

// lifecycleCertificates are two certificates of the router, for the values of
// lifecycleCertificate.
var lifecycleCertificates = ownConfig{why: "certificates that exist", hcl: `
resource "routeros_system_certificate" "a" {
  name        = "lifecycle-a"
  common_name = "lifecycle-a"
  key_size    = "prime256v1"
  trusted     = true
  sign {}
}
resource "routeros_system_certificate" "b" {
  name        = "lifecycle-b"
  common_name = "lifecycle-b"
  key_size    = "prime256v1"
  trusted     = true
  sign {}
}
`}

// lifecycleCertificate is the name of the one and then of the other.
var lifecycleCertificate = ownValue{pair{
	ref{"routeros_system_certificate.a.name", "lifecycle-a"},
	ref{"routeros_system_certificate.b.name", "lifecycle-b"},
}, "a certificate that exists"}

// ref is a value from another resource: the HCL expression and what it is.
type ref struct{ hcl, value string }

// lookup is a value that only the router knows, such as the name of its radio.
// offline is the one for the tests without a router.
type lookup struct {
	offline any
	find    func(t *testing.T) any
}

type lifecycleStep string

const (
	stepMinimal      lifecycleStep = "minimal"        // only what is required, on its own
	stepUpdate       lifecycleStep = "update"         // the second values
	stepDrift        lifecycleStep = "drift"          // back to them after a change by hand
	stepSeveral      lifecycleStep = "several"        // a second item of the menu next to it
	stepImport       lifecycleStep = "import"         // by the ID, compared with the state
	stepImportByName lifecycleStep = "import by name" // the same by the name, or by the comment
	stepLeftOut      lifecycleStep = "left out"       // optional attributes removed from the configuration
)

var lifecycleSteps = []lifecycleStep{stepMinimal, stepUpdate, stepDrift, stepSeveral, stepImport, stepImportByName, stepLeftOut}

// testLifecycle runs the standard test of a resource, over the API and REST:
//
//  1. only what is required, created and removed; in a settings menu with other
//     values on the router, which have to stay
//  2. created with the first values
//  3. changed in place to the second values, or replaced where an attribute needs
//     that
//  4. in the other spellings of a value, with an empty plan
//  5. put back to the second values after somebody else has changed the item on the
//     router, next to a second item, which has the first values
//  6. the own steps
//  7. imported by the ID and by the name, and compared
//  8. without the optional attributes: the router loses the values whose removal
//     the plan shows, and keeps the others (ADR-0003, decision 8)
//  9. removed
//  10. with place_before in the schema: created before another item, and still
//     there after a change
//  11. with a secret that has a write-only twin: through the twin (provider_lifecycle_write_only_test.go)
//
// One that RouterOS cannot clear is an error in the plan, before step 8.
//
// After each step the values on the router are compared, and the test framework
// plans again, which has to be empty.
//
// The generated data source of the menu, if there is one, reads the item after each step, too,
// and has to show what the router reports (provider_lifecycle_datasource_test.go).
//
// A request that RouterOS does not answer ends the test, which names it and tidies up
// (provider_lifecycle_hang_test.go).
//
// Without TF_ACC the same steps run once, against a fake router
// (provider_lifecycle_fake_test.go): that checks the data and what the provider
// sends, not what RouterOS makes of it.
func testLifecycle(t *testing.T, l lifecycle, own ...lifecycleOwn) {
	t.Helper()
	r, err := newLifecycleRun(t, l, own...)
	if err != nil {
		t.Fatalf("the test of %s:\n%v", l.resource, err)
	}
	if os.Getenv(resource.EnvTfAcc) == "" {
		r.offline = true
		if testing.Short() {
			t.Skip("runs Terraform against a fake router")
		}
		if os.Getenv(envFakeProcess) == "" {
			t.Parallel()
			if out, err := testFakeProcess(t, ""); err != nil {
				t.Errorf("%v\n%s", err, out)
			}
			return
		}
		for _, version := range r.fakeVersions() {
			r.fake = testFakeRouter(t, r)
			r.fake.version = version
			r.run(t)
		}
		return
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testAccPreCheck(t)
			testSetTransportEnv(t, name)
			r.withNewNumbers()
			r.run(t)
		})
	}
}

// numbersOfOneRun are attributes that get another number in each run of this process, by the menu, and numbersTaken the
// runs so far. Another process starts from the beginning, also on the same router.
//
// RouterOS rarely keeps something of a VXLAN that was changed and then removed. It refuses its VNI from then on, for the
// same IP version and port, with "Failed to create iface vxlan337", where 337 is the number of the item. That does not
// pass: it was so for 35 minutes. Another VNI works. 7.24.8, 7.25.3 and 7.26rc4 did so after a change of
// vteps-ip-version, in 4 of about 6000 rounds, and in none of 8400 rounds that only added and removed.
var (
	numbersOfOneRun = map[string]string{"/interface/vxlan": "vni"}
	numbersTaken    int
)

func (r *lifecycleRun) withNewNumbers() {
	if name, ok := numbersOfOneRun[r.path]; ok {
		numbersTaken++
		if r.numbers == nil {
			r.numbers = new(r.values[name])
		}
		v := *r.numbers
		r.values[name] = pair{v[0].(int) + 10*numbersTaken, v[1].(int) + 10*numbersTaken}
	}
}

// lifecycleRun is a lifecycle whose data has been checked.
type lifecycleRun struct {
	lifecycle
	own     lifecycleOwn
	schema  map[string]*schema.Schema
	field   func(attribute string) string
	offline bool
	fake    *fakeRouter // where offline
	numbers *pair       // what numbersOfOneRun has before the first run
	// The item in the state, after the step before.
	id    string
	state map[string]string
	asked map[string]bool // the fields that the configurations had so far
	// Attributes by exception.
	fixed, required, replaced, notReported, notImported map[string]bool
}

func (l lifecycle) address() string { return l.resource + ".test" }

// newLifecycleRun checks the data: every argument has two values or a reason
// why not. It returns all that is wrong.
func newLifecycleRun(t *testing.T, l lifecycle, own ...lifecycleOwn) (*lifecycleRun, error) {
	res, ok := testAccProvider.ResourcesMap[l.resource]
	if !ok {
		return nil, fmt.Errorf("the provider has no resource %q", l.resource)
	}
	// The names depend on the release, which the provider knows only later.
	field := func(attribute string) string { return routerOSField(res)(attribute) }
	r := &lifecycleRun{lifecycle: l, schema: res.Schema, field: field}
	if len(own) > 1 {
		return nil, errors.New("more than one lifecycleOwn")
	}
	if len(own) == 1 {
		r.own = own[0]
	}
	var errs []error
	wrong := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }

	if path := res.Schema[MetaResourcePath].Default.(string); l.path != path {
		wrong("path is %q, the one of the resource is %q", l.path, path)
	}
	r.values = maps.Clone(l.values)
	if r.values == nil {
		r.values = map[string]pair{}
	}
	for name, v := range r.own.values {
		if v.why == "" {
			wrong("values: no reason for %s", name)
		}
		r.values[name] = v.pair
	}
	if r.own.config.hcl != "" && r.own.config.why == "" {
		wrong("config: no reason")
	}
	for step, reason := range r.own.skip {
		if !slices.Contains(lifecycleSteps, step) {
			wrong("skip: no step %q", step)
		}
		if reason == "" {
			wrong("skip: no reason for %q", step)
		}
	}
	if r.own.skip[stepUpdate] != "" && r.own.skip[stepLeftOut] == "" {
		wrong("skip: %q needs the changed values of %q: skip it, too, with a reason", stepLeftOut, stepUpdate)
	}
	for i, f := range slices.Concat(r.own.before, r.own.after) {
		if f.why == "" || f.run == nil {
			wrong("before and after: entry %d has no reason or no function", i+1)
		}
	}
	for i, s := range r.own.beforeImport {
		if s.why == "" {
			wrong("beforeImport: no reason for step %d", i+1)
		}
		for name, v := range s.values {
			if v == nil && settable(r.schema, name) && !r.schema[name].Required {
				continue
			}
			if err := r.checkValue(name, v); err != nil {
				wrong("beforeImport: step %d: %v", i+1, err)
			}
		}
	}

	var release uint64
	for i, f := range r.own.from {
		if f.why == "" || len(f.values) == 0 {
			wrong("from: entry %d has no reason or no values", i+1)
		}
		n, err := parseRouterOSVersion(f.release)
		if err != nil || n <= release {
			wrong("from: %q is no release, or not after the one before it: %v", f.release, err)
			break
		}
		release = n
		for _, name := range slices.Sorted(maps.Keys(f.values)) {
			base, ok := r.values[name]
			if !ok {
				wrong("from: %s has no values for the releases before %s", name, f.release)
				continue
			}
			v := f.values[name]
			for _, v := range v {
				if err := r.checkValue(name, v); err != nil {
					wrong("from: %s: %v", f.release, err)
				}
			}
			if same := reflect.DeepEqual(plain(v[0]), plain(v[1])); same != reflect.DeepEqual(plain(base[0]), plain(base[1])) {
				wrong("from: %s: %s has two values, and before the release the same one twice, or the other way round", f.release, name)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(r.own.spelled)) {
		s := r.own.spelled[name]
		if s.why == "" {
			wrong("spelled: no reason for %s", name)
		}
		v, ok := r.values[name]
		if !ok {
			wrong("spelled: %s has no values", name)
			continue
		}
		if err := r.checkValue(name, s.as); err != nil {
			wrong("spelled: %v", err)
		}
		if reflect.DeepEqual(plain(v[1]), plain(s.as)) {
			wrong("spelled: %s is written as in the second value", name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(r.own.defaults)) {
		d := r.own.defaults[name]
		if d.why == "" {
			wrong("defaults: no reason for %s", name)
		}
		v, ok := r.values[name]
		if !ok {
			wrong("defaults: %s has no values", name)
			continue
		}
		if err := r.checkValue(name, d.as); err != nil {
			wrong("defaults: %v", err)
		}
		if reflect.DeepEqual(plain(v[1]), plain(d.as)) {
			wrong("defaults: %s is the second value, so nothing would tell that it was removed", name)
		}
		if how := r.clearing(name, nil); !strings.HasPrefix(how.key, "!") {
			wrong("defaults: a removal of %s is no unset", name)
		}
	}

	exception := func(kind string, w why) map[string]bool {
		names := map[string]bool{}
		for reason, attrs := range w {
			if strings.TrimSpace(reason) == "" {
				wrong("%s: no reason for %s", kind, strings.Join(attrs, ", "))
			}
			for _, name := range attrs {
				if !settable(r.schema, name) {
					wrong("%s: no argument %s", kind, name)
				}
				if _, ok := r.values[name]; !ok && kind != "untested" {
					wrong("%s: %s has no values", kind, name)
				}
				names[name] = true
			}
		}
		return names
	}
	untested := exception("untested", r.own.untested)
	r.fixed = exception("fixed", r.own.fixed)
	r.replaced = exception("replaced", r.own.replaced)
	r.required = exception("required", r.own.required)
	r.notReported = exception("notReported", r.own.notReported)
	r.notImported = exception("notImported", r.own.notImported)

	for _, name := range slices.Sorted(maps.Keys(r.schema)) {
		attr := r.schema[name]
		if !settable(r.schema, name) {
			continue
		}
		v, ok := r.values[name]
		switch {
		case name == KeyPlaceBefore && (ok || untested[name]):
			wrong("%s has a step of its own: no values, and no reason", name)
			continue
		case name == KeyPlaceBefore:
			continue
		case ok && untested[name]:
			wrong("%s has values and is untested", name)
			continue
		case !ok && !untested[name] && attr.Deprecated == "":
			wrong("%s has no values: add two, or a reason to untested", name)
		}
		if !ok {
			continue
		}
		for _, v := range v {
			if err := r.checkValue(name, v); err != nil {
				wrong("%v", err)
			}
		}
		if block, ok := attr.Elem.(*schema.Resource); ok {
			for _, field := range slices.Sorted(maps.Keys(block.Schema)) {
				if untested[name+"."+field] || !settable(block.Schema, field) || block.Schema[field].Deprecated != "" {
					continue
				}
				if fields, ok := v[0].(map[string]any); ok && fields[field] == nil {
					wrong("%s.%s has no values: add two, or a reason to untested", name, field)
				}
			}
		}
		switch same := reflect.DeepEqual(plain(v[0]), plain(v[1])); {
		case same && !r.fixed[name]:
			wrong("%s has the same value twice: use another one, or add a reason to fixed", name)
		case !same && r.fixed[name]:
			wrong("%s is fixed and has two values", name)
		}
		if attr.ForceNew != r.replaced[name] && !r.fixed[name] {
			wrong("%s: ForceNew is %v in the schema, and replaced says %v", name, attr.ForceNew, r.replaced[name])
		}
		if values, ok := unreportedValues[r.path][r.field(name)]; ok && values == nil && !r.notReported[name] {
			wrong("%s: RouterOS takes it and does not report it (unreportedValues): add a reason to notReported", name)
		}
		if r.required[name] && (attr.Required || r.fixed[name]) {
			wrong("required: %s needs no entry: it is in every step anyway", name)
		}
	}
	for name := range r.values {
		if !settable(r.schema, name) {
			wrong("values: no argument %s", name)
		}
	}
	if _, ok := r.values[r.by]; r.by != "" && (!r.settings || !ok || !r.fixed[r.by]) {
		wrong("by: %s says which item of a settings menu it is: one value, twice, and why in fixed", r.by)
	}
	first, second := map[string]any{}, map[string]any{}
	for name, v := range r.values {
		if settable(r.schema, name) {
			first[name], second[name] = plain(v[0]), plain(v[1])
		}
	}
	if left, _, changeable := r.leftOut(first, second); len(left) > 0 && len(changeable) == 0 && r.own.skip[stepLeftOut] == "" {
		wrong("no update leaves out %s, as no other argument changes: give one two values, or skip %q with a reason",
			strings.Join(left, ", "), stepLeftOut)
	}
	return r, errors.Join(errs...)
}

// named tells whether the settings are those of one item among others, such as an
// interface: the key says which one, and is the same in every step.
func (r *lifecycleRun) named() bool { return r.key() != "" }

// key is the attribute that says which item of a settings menu it is, or "".
func (r *lifecycleRun) key() string {
	if r.by == "" && r.settings && r.fixed[KeyName] {
		return KeyName
	}
	return r.by
}

// inEveryStep tells whether every configuration of the test has the attribute.
func (r *lifecycleRun) inEveryStep(name string) bool {
	return r.schema[name].Required || r.fixed[name] || r.required[name] || r.oneOf(name)
}

// oneOf tells whether the schema wants the attribute, or another one in its place.
func (r *lifecycleRun) oneOf(name string) bool {
	return len(r.schema[name].ExactlyOneOf)+len(r.schema[name].AtLeastOneOf) > 0
}

// settable tells whether name is an attribute that a configuration can have.
// "export.filter_chain" is one of a block.
func settable(s map[string]*schema.Schema, name string) bool {
	if block, field, ok := strings.Cut(name, "."); ok && s[block] != nil {
		if elem, ok := s[block].Elem.(*schema.Resource); ok {
			return settable(elem.Schema, field)
		}
	}
	attr, ok := s[name]
	return ok && !reMetadataFields.MatchString(name) && (attr.Required || attr.Optional)
}

// plain makes a value comparable: functions are not.
func plain(v any) any {
	if v, ok := v.(lookup); ok {
		return v.offline
	}
	return v
}

// checkValue tells whether v fits the type of the attribute.
func (r *lifecycleRun) checkValue(name string, v any) error {
	attr, ok := r.schema[name]
	if !ok {
		return fmt.Errorf("no argument %s", name)
	}
	switch l := v.(type) {
	case ref:
		return nil
	case lookup:
		return r.checkValue(name, l.offline)
	}
	fits := false
	switch attr.Type {
	case schema.TypeString:
		_, fits = v.(string)
	case schema.TypeInt, schema.TypeFloat:
		_, fits = v.(int)
	case schema.TypeBool:
		_, fits = v.(bool)
	case schema.TypeMap:
		_, fits = v.(map[string]any)
	case schema.TypeList, schema.TypeSet:
		if _, block := attr.Elem.(*schema.Resource); block {
			_, fits = v.(map[string]any)
			break
		}
		switch v.(type) {
		case []string, []int:
			fits = true
		}
	}
	if !fits {
		return fmt.Errorf("%s is a %s, and the value %v a %T", name, attr.Type, v, v)
	}
	return nil
}

// keeps tells whether the schema hides the removal of an attribute from the
// configuration (AlwaysPresentNotUserProvided, TimeEqual and others): nothing is
// sent then, also where the attribute has a default.
func (r *lifecycleRun) keeps(name string) bool { return keptWhenLeftOut(r.schema, name) }

// clearedOnRemoval tells whether an attribute that is removed from the
// configuration loses its value on the router: the plan shows it.
func (r *lifecycleRun) clearedOnRemoval(name string) bool {
	if _, block := r.schema[name].Elem.(*schema.Resource); block && !r.schema[name].Computed {
		return true
	}
	return slices.Contains(shownWhenLeftOut(r.schema), name) || slices.Contains(alwaysManaged[r.path], name)
}

// clearing is how the provider clears an attribute, with the others in values.
// A block has no rule.
func (r *lifecycleRun) clearing(name string, values map[string]any) clearing {
	if _, block := r.schema[name].Elem.(*schema.Resource); block {
		return clearing{key: name}
	}
	planned := map[string]cty.Value{}
	for name := range r.schema {
		v, ok := values[name]
		if !ok {
			v = r.schema[name].Default
		}
		switch v := plain(v).(type) {
		case string:
			planned[name] = cty.StringVal(v)
		case bool:
			planned[name] = cty.BoolVal(v)
		case ref:
			planned[name] = cty.StringVal(v.value)
			if kind := r.schema[name].Type; kind == schema.TypeList || kind == schema.TypeSet {
				planned[name] = cty.ListVal([]cty.Value{cty.StringVal(v.value)})
			}
		case []string:
			planned[name] = cty.ListValEmpty(cty.String)
			if len(v) > 0 {
				list := []cty.Value{}
				for _, e := range v {
					list = append(list, cty.StringVal(e))
				}
				planned[name] = cty.ListVal(list)
			}
		default:
			planned[name] = cty.NullVal(cty.String)
		}
	}
	return clearingOf(r.schema, name, cty.ObjectVal(planned))
}

// run is the test on one router, over one transport.
func (r *lifecycleRun) run(t *testing.T) {
	t.Helper()
	c, closeClient, err := testRouterClient() // This also learns the version of RouterOS.
	if err != nil {
		t.Fatal(err)
	}
	r.require(t, c)
	closeClient()

	for _, f := range r.own.before {
		f.run(t)
	}
	values := r.valuesOnRouter(t)
	if r.settings {
		r.restoreSettings(t, values)
	}
	watched := watchHangs(t, r.path)

	test := func(steps ...resource.TestStep) {
		t.Helper()
		c := resource.TestCase{
			// Without clearedServer: the steps check every attribute on the router themselves.
			ProtoV5ProviderFactories: protoFactories{
				"routeros": func() (tfprotov5.ProviderServer, error) { return providerServer(watched(testAccProvider)), nil },
			},
			Steps:        steps,
			CheckDestroy: r.checkDestroyed,
		}
		if r.offline {
			testUnitTest(t, c)
		} else {
			testWithUsed(t, c)
		}
		if t.Failed() {
			t.FailNow()
		}
	}

	create, update := map[string]any{}, map[string]any{}
	minimal := map[string]any{}
	for name, v := range values {
		create[name], update[name] = v[0], v[1]
		if r.inEveryStep(name) {
			minimal[name] = v[0]
		}
	}
	if r.runs(t, stepMinimal) && len(minimal) < len(create) {
		test(r.minimalSteps(t, minimal, values)...)
	}

	steps := []resource.TestStep{r.step(create, r.expectSet(create))}
	if r.runs(t, stepUpdate) {
		inPlace := maps.Clone(update)
		for name := range r.replaced {
			inPlace[name] = create[name]
		}
		if !sameValues(inPlace, create) {
			steps = append(steps, r.action(r.step(inPlace, r.expectSet(inPlace)), plancheck.ResourceActionUpdate))
		}
		if !sameValues(inPlace, update) {
			steps = append(steps, r.action(r.step(update, r.expectSet(update)), plancheck.ResourceActionReplace))
		}
	} else {
		update = create
	}
	if len(r.own.spelled) > 0 {
		body := maps.Clone(update)
		for name, s := range r.own.spelled {
			if _, ok := body[name]; ok { // not an attribute of a newer release
				body[name] = s.as
			}
		}
		steps = append(steps, resource.TestStep{Config: providerConfig + r.own.config.hcl + r.hcl(body), PlanOnly: true})
	}
	var drift []resource.TestStep
	if r.runs(t, stepDrift) {
		drift = r.driftStep(t, create, update)
	}
	several := r.runs(t, stepSeveral) && r.hasOther(t, create, update)
	if several {
		drift = r.withOther(drift, create, update)
	}
	steps = append(steps, drift...)
	for _, s := range r.own.beforeImport {
		body := maps.Clone(update)
		maps.Copy(body, s.values)
		maps.DeleteFunc(body, func(_ string, v any) bool { return v == nil })
		step := r.step(body, r.expectSet(body))
		if s.check != nil {
			step.Check = resource.ComposeAggregateTestCheckFunc(step.Check, s.check)
		}
		if s.replaced {
			step = r.action(step, plancheck.ResourceActionReplace)
		}
		steps = append(steps, step)
	}
	if len(r.own.beforeImport) > 0 {
		back := r.step(update, r.expectSet(update))
		if several { // The import has two items to choose from.
			back = r.nextToOther(back, create)
		}
		steps = append(steps, back)
	}
	steps = append(steps, r.importSteps(t, update)...)
	if r.runs(t, stepLeftOut) {
		for _, name := range slices.Sorted(maps.Keys(update)) {
			if r.oneOf(name) {
				t.Logf("the step %q keeps %s: the schema wants it, or another one in its place", stepLeftOut, name)
			}
		}
		steps = append(steps, r.leftOutSteps(create, update)...)
	}
	test(steps...)
	if steps := r.writeOnlySteps(t, create, update); len(steps) > 0 && os.Getenv(envOlderTerraform) == "" {
		test(steps...)
	}
	if settable(r.schema, KeyPlaceBefore) {
		test(r.orderSteps(t, create, update)...)
	}

	for _, f := range r.own.after {
		f.run(t)
	}
}

// runs tells whether a step is not skipped, and logs the reason if it is.
func (r *lifecycleRun) runs(t *testing.T, step lifecycleStep) bool {
	reason, skipped := r.own.skip[step]
	if skipped {
		t.Logf("without the step %q: %s", step, reason)
	}
	return !skipped
}

// reRouterError is an error that RouterOS answered with, over the API or REST,
// not one of the connection.
var reRouterError = regexp.MustCompile(`from RouterOS device|returned response code`)

// require skips the test on a router that lacks something it needs. Only an
// answer of RouterOS does that: a router that does not answer fails the test.
func (r *lifecycleRun) require(t *testing.T, c Client) {
	t.Helper()
	if r.offline {
		return
	}
	n := r.needs
	if n.since != "" && !testCheckMinVersion(t, n.since) {
		t.Skipf("needs RouterOS %s", n.since)
	}
	if n.arch != "" {
		testRequireArch(t, n.arch)
	}
	if n.deviceMode != "" {
		testRequireDeviceMode(t, n.deviceMode)
	}
	if n.hardware != "" {
		testRequireHardware(t, n.hardware)
	}
	if n.pkg != "" {
		packages, err := ReadItems(nil, "/system/package", c)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(*packages, func(p MikrotikItem) bool {
			return p["name"] == n.pkg && p["disabled"] != "true" && p["available"] != "true"
		}) {
			t.Skipf("needs the package %s", n.pkg)
		}
	}
	if n.item != "" {
		testRequireItem(t, cmp.Or(n.menu, r.path), n.item)
	}
}

// testItems returns the items of a menu.
func testItems(t *testing.T, path string) []MikrotikItem {
	t.Helper()
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	defer closeClient()
	res, err := ReadItems(nil, path, c)
	if err != nil {
		t.Fatal(err)
	}
	return *res
}

// testRequireItem returns the items of a menu, and skips the test on a router
// without the menu or without an item in it: what is what such a router lacks.
func testRequireItem(t *testing.T, path, what string) []MikrotikItem {
	t.Helper()
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	defer closeClient()
	res, err := ReadItems(nil, path, c)
	switch {
	case err != nil && reRouterError.MatchString(err.Error()):
		t.Skipf("needs a router with %s: %v", what, err)
	case err != nil:
		t.Fatal(err)
	case len(*res) == 0:
		t.Skipf("needs a router with %s: %s is empty", what, path)
	}
	return *res
}

// valuesOnRouter looks up what only the router knows, and leaves out the
// attributes that its release does not have yet.
func (r *lifecycleRun) valuesOnRouter(t *testing.T) map[string]pair {
	t.Helper()
	values := map[string]pair{}
	all := maps.Clone(r.values)
	for _, f := range r.own.from {
		if testCheckMinVersion(t, f.release) {
			maps.Copy(all, f.values)
		}
	}
	for name, v := range all {
		if min := minVersionAttributes[r.path][name]; min != "" && !testCheckMinVersion(t, min) {
			t.Logf("without %s, which needs RouterOS %s", name, min)
			continue
		}
		var found any
		for i := range v {
			l, ok := v[i].(lookup)
			switch {
			case !ok:
				continue
			case r.offline:
				v[i] = l.offline
			default:
				if found == nil {
					found = l.find(t) // once: both values of a fixed attribute are the same
				}
				v[i] = found
			}
		}
		values[name] = v
	}
	return values
}

func sameValues(a, b map[string]any) bool { return reflect.DeepEqual(a, b) }

// step applies the values and compares what the router has afterwards.
func (r *lifecycleRun) step(values map[string]any, want map[string]expected) resource.TestStep {
	return resource.TestStep{
		Config: providerConfig + r.own.config.hcl + r.hcl(values),
		Check:  r.checkRouter(want),
	}
}

func (r *lifecycleRun) action(s resource.TestStep, action plancheck.ResourceActionType) resource.TestStep {
	s.ConfigPlanChecks.PreApply = append(s.ConfigPlanChecks.PreApply, plancheck.ExpectResourceAction(r.address(), action))
	return s
}

// hcl is the resource with the values.
func (r *lifecycleRun) hcl(values map[string]any) string { return r.hclOf("test", values) }

func (r *lifecycleRun) hclOf(label string, values map[string]any) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\nresource %q %q {\n", r.resource, label)
	for _, name := range slices.Sorted(maps.Keys(values)) {
		block, isBlock := r.schema[name].Elem.(*schema.Resource)
		if !isBlock {
			fmt.Fprintf(&b, "  %s = %s\n", name, hclValue(values[name]))
			continue
		}
		fields := values[name].(map[string]any)
		fmt.Fprintf(&b, "  %s {\n", name)
		for _, field := range slices.Sorted(maps.Keys(fields)) {
			if _, ok := block.Schema[field]; ok {
				fmt.Fprintf(&b, "    %s = %s\n", field, hclValue(fields[field]))
			}
		}
		b.WriteString("  }\n")
	}
	b.WriteString("}\n")
	return b.String()
}

func hclValue(v any) string {
	quote := func(s string) string {
		return strings.NewReplacer("${", "$${", "%{", "%%{").Replace(fmt.Sprintf("%q", s))
	}
	list := func(n int, at func(i int) string) string {
		values := make([]string, n)
		for i := range values {
			values[i] = at(i)
		}
		return "[" + strings.Join(values, ", ") + "]"
	}
	switch v := v.(type) {
	case ref:
		return v.hcl
	case string:
		return quote(v)
	case []string:
		return list(len(v), func(i int) string { return quote(v[i]) })
	case []int:
		return list(len(v), func(i int) string { return fmt.Sprint(v[i]) })
	case map[string]any:
		var fields []string
		for _, k := range slices.Sorted(maps.Keys(v)) {
			fields = append(fields, fmt.Sprintf("%s = %s", quote(k), hclValue(v[k])))
		}
		return "{ " + strings.Join(fields, ", ") + " }"
	}
	return fmt.Sprint(v)
}

// expected is what the router has to report for an argument.
type expected struct {
	value   string
	list    bool // of values with commas, in any order
	none    bool // no value: left out of the reply, empty, or value, the one that clears it; without value also no and 0
	because string
}

// yesNoAs makes RouterOS's two spellings of a yes and a no the same.
func yesNoAs(v string) string {
	switch v {
	case "yes":
		return "true"
	case "no":
		return "false"
	}
	return v
}

func (e expected) matches(item MikrotikItem, field string) bool {
	got, reported := item[field]
	if e.none {
		return !reported || got == "" || yesNoAs(got) == yesNoAs(e.value) || e.value == "" && slices.Contains([]string{"false", "no", "0"}, got)
	}
	if e.list {
		g, w := strings.Split(got, ","), strings.Split(e.value, ",")
		slices.Sort(g)
		slices.Sort(w)
		return slices.Equal(g, w)
	}
	// A flag is there without a value when it is set, and missing when not.
	if e.value == "true" && reported && got == "" || e.value == "false" && !reported {
		return true
	}
	// RouterOS shows some numbers in another base: 16 as 0x10. Where the provider does not know that, the plan after the
	// step is not empty.
	return yesNoAs(got) == yesNoAs(e.value) || maskedNumberEqual("", got, e.value, nil)
}

// expect adds what the router reports for the value v of an attribute.
func (r *lifecycleRun) expect(want map[string]expected, name string, v any, because string) {
	if r.notReported[name] && (!r.offline || onlyInProvider(r.schema, name)) {
		return // The fake router reports what the provider sends, and shows that it does.
	}
	field := r.field(name)
	switch v := v.(type) {
	case ref:
		kind := r.schema[name].Type
		want[field] = expected{value: v.value, list: kind == schema.TypeList || kind == schema.TypeSet, because: because}
	case []string:
		want[field] = expected{value: strings.Join(v, ","), list: true, because: because}
	case []int:
		want[field] = expected{value: strings.ReplaceAll(strings.Trim(fmt.Sprint(v), "[]"), " ", ","), list: true, because: because}
	case map[string]any:
		for k, sub := range v {
			if list, ok := sub.(string); ok && strings.Contains(list, ",") {
				sub = strings.Split(list, ",")
			}
			e := map[string]expected{}
			r.expect(e, name, sub, because)
			want[r.field(name+"."+k)] = e[field]
		}
	default:
		want[field] = expected{value: fmt.Sprint(v), because: because}
	}
}

// expectSet is what the router reports for values of the configuration.
func (r *lifecycleRun) expectSet(values map[string]any) map[string]expected {
	want := map[string]expected{}
	for name, v := range values {
		r.expect(want, name, v, "set to it")
	}
	return want
}

// isReset tells whether the provider sets an attribute to what a new item has when its line was removed.
func (r *lifecycleRun) isReset(name string) bool {
	_, ok := resetsOf(r.schema)[name]
	return ok
}

// newItemHas is that value, as RouterOS reports it.
func (r *lifecycleRun) newItemHas(name string) string {
	for value, fields := range generatedNewValues[r.path] {
		if slices.Contains(fields, attributeFields(r.schema)[name]) {
			return value
		}
	}
	return "false" // One of switches.
}

// expectLeftOut adds what the router reports for an attribute that is not in
// the configuration any more, and was v. values are the ones that stay.
func (r *lifecycleRun) expectLeftOut(want map[string]expected, name string, v any, values map[string]any) {
	switch attr := r.schema[name]; {
	case attr.Default != nil && !r.keeps(name):
		r.expect(want, name, attr.Default, "left out, and the default of the provider")
	case r.clearedOnRemoval(name):
		how := r.clearing(name, values)
		if how.key == "" {
			return // Nothing is sent: RouterOS does not report it any more.
		}
		if d, ok := r.own.defaults[name]; ok {
			how.value = fmt.Sprint(plain(d.as))
		}
		cleared := map[string]expected{}
		r.expect(cleared, name, v, "")
		for field := range cleared {
			want[field] = expected{none: true, value: how.value, because: "left out, and the plan showed that it goes away"}
		}
	case r.isReset(name):
		value, because := r.newItemHas(name), "left out, and set to what a new item has"
		if e := (expected{value: value, list: strings.Contains(value, ","), because: because}); value != notReported {
			want[r.field(name)] = e
		} else {
			want[r.field(name)] = expected{none: true, because: because}
		}
	default:
		r.expect(want, name, v, "left out: the router keeps it (ADR-0003, decision 8)")
	}
}

// minimalSteps create the resource with only what is required. In a settings
// menu the router then has other values, set by hand here, as the ones from the
// factory differ. They were never in the configuration, so they have to stay,
// and the plan after the apply is empty.
func (r *lifecycleRun) minimalSteps(t *testing.T, minimal map[string]any, values map[string]pair) []resource.TestStep {
	t.Helper()
	want, set := r.expectSet(minimal), MikrotikItem{}
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if _, block := r.schema[name].Elem.(*schema.Resource); block || !r.settings || r.inEveryStep(name) || !r.clearedOnRemoval(name) {
			continue
		}
		value := values[name][0]
		if r.schema[name].Type == schema.TypeBool {
			value = true // What the factory has for most is no.
		}
		r.expect(want, name, value, "set by hand, and not in the configuration")
		set[r.field(name)] = want[r.field(name)].value
		if value == true {
			set[r.field(name)] = "yes"
		}
	}
	step := r.step(minimal, want)
	if len(set) == 0 {
		return []resource.TestStep{step}
	}
	step.PreConfig = func() { r.setByHand(t, set, values) }
	if r.own.config.hcl == "" {
		return []resource.TestStep{step}
	}
	return []resource.TestStep{{Config: providerConfig + r.own.config.hcl}, step} // First what the values refer to.
}

// setByHand sets values in a settings menu without Terraform. An item among
// others is found as in restoreSettings.
func (r *lifecycleRun) setByHand(t *testing.T, item MikrotikItem, values map[string]pair) {
	t.Helper()
	item = maps.Clone(item)
	if key, ok := values[r.key()]; ok {
		found, err := testReadItem(r.path, []string{r.field(r.key()) + "=" + fmt.Sprint(plain(key[0]))})
		if err != nil {
			t.Fatal(err)
		}
		item[".id"] = found[".id"]
	}
	if err := testSet(r.path, item); err != nil {
		t.Fatalf("setting %s by hand: %v", r.path, err)
	}
}

// leftOut has the attributes that leftOutSteps removes from the configuration,
// those that it cannot, as RouterOS cannot clear them, and those of which it can
// change one meanwhile.
func (r *lifecycleRun) leftOut(create, update map[string]any) (left, refused, changeable []string) {
	stays := map[string]any{}
	for name, v := range update {
		if r.inEveryStep(name) || r.replaced[name] {
			stays[name] = v
		}
	}
	for _, name := range slices.Sorted(maps.Keys(update)) {
		_, stay := stays[name]
		switch {
		case r.replaced[name] || r.oneOf(name):
			continue
		case !r.schema[name].Required && !r.required[name] && r.clearedOnRemoval(name) && r.clearing(name, stays).refused != "":
			refused = append(refused, name) // Also a fixed one: nothing but a plan is made.
			continue
		case !stay:
			left = append(left, name)
		}
		if !r.fixed[name] && !reflect.DeepEqual(create[name], update[name]) {
			changeable = append(changeable, name)
		}
	}
	return left, refused, changeable
}

// leftOutSteps removes the optional attributes from the configuration. One that
// RouterOS cannot clear is an error in the plan, and stays. The next step still
// changes one attribute, so that an update is sent, which has to leave alone
// those that the router keeps. The last removes that one, too.
func (r *lifecycleRun) leftOutSteps(create, update map[string]any) (steps []resource.TestStep) {
	left, refused, changeable := r.leftOut(create, update)
	base := maps.Clone(update)
	for _, name := range left {
		delete(base, name)
	}
	for _, name := range refused {
		body := maps.Clone(base)
		delete(body, name)
		steps = append(steps, resource.TestStep{
			Config:      providerConfig + r.own.config.hcl + r.hcl(body),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(regexp.QuoteMeta(name) + `\s+cannot\s+be\s+removed\s+from\s+the\s+configuration`),
		})
	}
	if len(left) == 0 || len(changeable) == 0 {
		return steps
	}
	// One that stays rather than one that goes: it saves a step.
	changed := changeable[0]
	for _, name := range changeable {
		if r.schema[name].Required || r.required[name] {
			changed = name
			break
		}
	}

	first := maps.Clone(base)
	first[changed] = create[changed]
	want := r.expectSet(first)
	for _, name := range left {
		if name != changed {
			r.expectLeftOut(want, name, update[name], first)
		}
	}
	steps = append(steps, r.step(first, want))
	if r.schema[changed].Required || r.required[changed] {
		return steps
	}
	want = r.expectSet(base)
	for _, name := range left {
		v := update[name]
		if name == changed {
			v = create[name]
		}
		r.expectLeftOut(want, name, v, base)
	}
	return append(steps, r.step(base, want))
}

// fakeVersions are the releases of the fake router: with other values from a
// release, that one, too, and the oldest that the provider supports.
func (r *lifecycleRun) fakeVersions() []string {
	versions := []string{fakeVersion}
	for _, f := range r.own.from {
		versions = append(versions, "7.24.8", f.release)
	}
	slices.Sort(versions)
	return slices.Compact(versions)
}

// importName is what the import finds the item by instead of the ID: its name, or
// a comment. A settings menu has no other item, or the key says which one it is.
func (r *lifecycleRun) importName(values map[string]any) string {
	if v, ok := plain(values[r.by]).(string); ok {
		return r.by + "=" + v
	}
	if r.settings {
		return ""
	}
	for _, name := range []string{KeyName, KeyComment} {
		if v, ok := values[name].(string); ok && !r.notReported[name] {
			if name == KeyName {
				return v
			}
			return name + "=" + v
		}
	}
	return ""
}

// importSteps import the item that the step before has made, with these values: by its
// ID, and by its name.
func (r *lifecycleRun) importSteps(t *testing.T, values map[string]any) []resource.TestStep {
	t.Helper()
	var untested []string // The state has none of them, and the import has what the router has.
	for _, names := range r.own.untested {
		untested = append(untested, names...)
	}
	slices.Sort(untested)
	readOnly := readOnlyNames(r.schema, "")
	ignored := slices.Concat(slices.Sorted(maps.Keys(r.notReported)), slices.Sorted(maps.Keys(r.notImported)),
		untested, readOnly, []string{KeyPlaceBefore}) // No field of the item.
	// RouterOS shows nothing of a switch that is off, so the import has none where the state has false.
	if switches, ok := r.schema[MetaSetUnsetFields]; ok {
		for _, name := range slices.Sorted(maps.Keys(loadSkipFields(switches.Default.(string)))) {
			if values[name] == false {
				ignored = append(ignored, name)
			}
		}
	}
	imported := resource.TestStep{
		ResourceName:            r.address(),
		ImportState:             true,
		ImportStateVerify:       true,
		ImportStateVerifyIgnore: ignored,
		ImportStateCheck: func(states []*terraform.InstanceState) error {
			if err := r.isImported(states); err != nil {
				return err
			}
			for _, d := range stateDifferences(r.state, states[0].Attributes) {
				if inAttributes(readOnly, d.key) {
					t.Logf("the import is not compared in what only RouterOS sets: %s", d)
				}
			}
			return importDifferences(r.state, states[0].Attributes, ignored)
		},
	}
	var steps []resource.TestStep
	if r.runs(t, stepImport) {
		steps = append(steps, imported)
	}
	if r.runs(t, stepImportByName) {
		switch id := r.importName(values); {
		case id != "":
			imported.ImportStateId = id
			steps = append(steps, imported)
		case !r.settings:
			t.Logf("without the step %q: the values have no name and no comment that RouterOS shows", stepImportByName)
		}
	}
	return steps
}

// readOnlyNames has the attributes that no configuration can have, also those in a block. What
// they show is the state of the router at that moment (running, invalid, a counter), which
// RouterOS changes on its own after a write: an import a moment later can have another value.
func readOnlyNames(s map[string]*schema.Schema, in string) (names []string) {
	for _, name := range slices.Sorted(maps.Keys(s)) {
		attr := s[name]
		block, isBlock := attr.Elem.(*schema.Resource)
		switch {
		case attr.Computed && !attr.Optional:
			names = append(names, in+name)
		case isBlock && attr.MaxItems == 1:
			names = append(names, readOnlyNames(block.Schema, in+name+".0.")...)
		}
	}
	return names
}

// inAttributes tells whether a key of a state, such as "servers.0", is of one of the attributes.
func inAttributes(names []string, key string) bool {
	return slices.ContainsFunc(names, func(name string) bool { return key == name || strings.HasPrefix(key, name+".") })
}

// stateDifference is a key of two states with another value, or in one of them only.
type stateDifference struct{ key, before, after string }

func (d stateDifference) String() string {
	show := func(v string) string { return cmp.Or(v, "nothing") }
	return fmt.Sprintf("%s was %s, and is %s", d.key, show(d.before), show(d.after))
}

// stateDifferences compares two states. An empty list is none.
func stateDifferences(before, after map[string]string) (out []stateDifference) {
	value := func(state map[string]string, key string) string {
		v := state[key]
		if v == "0" && (strings.HasSuffix(key, ".#") || strings.HasSuffix(key, ".%")) {
			return ""
		}
		return v
	}
	keys := slices.Collect(maps.Keys(before))
	for key := range after {
		if _, ok := before[key]; !ok {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	for _, key := range keys {
		if d := (stateDifference{key, value(before, key), value(after, key)}); d.before != d.after {
			out = append(out, d)
		}
	}
	return out
}

// importDifferences compares what ImportStateVerify leaves out without being told: it takes an
// ignored name for the start of a name, so that master leaves out master_interface, too.
func importDifferences(before, after map[string]string, ignored []string) error {
	var errs []error
	for _, d := range stateDifferences(before, after) {
		start := slices.ContainsFunc(ignored, func(name string) bool { return strings.HasPrefix(d.key, name) })
		if start && !inAttributes(ignored, d.key) {
			errs = append(errs, fmt.Errorf("the import has another value: %s", d))
		}
	}
	return errors.Join(errs...)
}

// isImported checks that an import has the item of the test, and not the second
// one next to it: that is in the state, too, and ImportStateVerify would compare it
// with itself.
func (r *lifecycleRun) isImported(states []*terraform.InstanceState) error {
	switch {
	case len(states) != 1:
		return fmt.Errorf("the import has %d items, want 1", len(states))
	case r.id == "":
		return errors.New("no step before the import has the ID of the item")
	case states[0].ID != r.id:
		return fmt.Errorf("the import has another item: %s, and the one of the test is %s", states[0].ID, r.id)
	}
	return nil
}

// hasOther tells whether there can be a second item with the first values next to the
// one of the test. A menu whose items have an order has it in orderSteps.
func (r *lifecycleRun) hasOther(t *testing.T, create, update map[string]any) bool {
	t.Helper()
	if r.settings || settable(r.schema, KeyPlaceBefore) {
		return false
	}
	without := func(why string) bool {
		t.Logf("without the step %q: %s", stepSeveral, why)
		return false
	}
	if sameValues(create, update) {
		return without("every argument has one value, and a second item would be the same")
	}
	if name, ok := create[KeyName]; ok && reflect.DeepEqual(name, update[KeyName]) {
		return without("two items cannot have one name")
	}
	return true
}

// withOther adds a second item with the first values, to the step of the drift
// where there is one: each step takes ten runs of Terraform. The provider must not
// take the one item for the other: the second one is there first, and then this one
// is changed. Without a step of the drift it is changed here, and back.
func (r *lifecycleRun) withOther(drift []resource.TestStep, create, update map[string]any) []resource.TestStep {
	if len(drift) == 0 {
		drift = []resource.TestStep{r.step(update, r.expectSet(update))}
		for _, name := range slices.Sorted(maps.Keys(update)) {
			if name != KeyName && !r.replaced[name] && !reflect.DeepEqual(create[name], update[name]) {
				changed := maps.Clone(update)
				changed[name] = create[name]
				drift = []resource.TestStep{r.step(changed, r.expectSet(changed)), drift[0]}
				break
			}
		}
	}
	for i, step := range drift {
		drift[i] = r.nextToOther(step, create)
	}
	return drift
}

// nextToOther adds the second item to a step. The item of the test depends on it, so
// that Terraform removes the second one before it changes this one: the next step can
// give it the name that the second one has, and RouterOS takes no name twice.
func (r *lifecycleRun) nextToOther(step resource.TestStep, create map[string]any) resource.TestStep {
	other := r.resource + ".other"
	step.Config = strings.TrimSuffix(step.Config, "}\n") + "  depends_on = [" + other + "]\n}\n" + r.hclOf("other", create)
	step.Check = resource.ComposeAggregateTestCheckFunc(step.Check, r.checkItem(other, r.expectSet(create)))
	return step
}

// driftStep changes the item behind the back of Terraform, back to the values of
// the creation: the plan has to show that, and the apply to put it right. The name
// stays, as some resources find their item by it. The fake router has no rules, and
// gets all of them. On RouterOS it is one that needs no other: the comment, or else a
// yes or no.
func (r *lifecycleRun) driftStep(t *testing.T, create, update map[string]any) []resource.TestStep {
	t.Helper()
	before, after := map[string]any{}, map[string]any{}
	for name, v := range create {
		_, block := r.schema[name].Elem.(*schema.Resource)
		if !block && !r.replaced[name] && !r.fixed[name] && r.schema[name].Type != schema.TypeMap && name != KeyName {
			before[name], after[name] = v, update[name]
		}
	}
	if sameValues(before, after) {
		return nil
	}
	step := r.action(r.step(update, r.expectSet(update)), plancheck.ResourceActionUpdate)
	if r.fake == nil {
		change := ""
		for _, name := range slices.Sorted(maps.Keys(before)) {
			_, yesNo := before[name].(bool)
			if sameValues(map[string]any{"": before[name]}, map[string]any{"": after[name]}) || r.notReported[name] {
				continue
			}
			if name == KeyComment || yesNo && change == "" {
				change = name
			}
		}
		if change == "" {
			t.Logf("without the step %q: no comment, and no argument with yes and no", stepDrift)
			return nil
		}
		step.PreConfig = func() { r.driftOnRouter(t, change, before[change], update) }
		return []resource.TestStep{step}
	}
	step.PreConfig = func() {
		other := MikrotikItem{}
		for field, e := range r.expectSet(before) {
			other[field] = e.value
		}
		r.fake.drift(r.path, r.expectSet(after), other)
	}
	return []resource.TestStep{step}
}

// driftOnRouter sets an argument of the item with these values to another one.
func (r *lifecycleRun) driftOnRouter(t *testing.T, name string, to any, values map[string]any) {
	t.Helper()
	want := r.expectSet(values)
	var found []MikrotikItem
	for _, item := range testItems(t, r.path) {
		if !slices.ContainsFunc(slices.Collect(maps.Keys(want)), func(field string) bool { return !want[field].matches(item, field) }) {
			found = append(found, item)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%s has %d items with the values of the configuration, want 1", r.path, len(found))
	}
	change := MikrotikItem{r.field(name): fmt.Sprint(to)}
	if yes, ok := to.(bool); ok {
		change[r.field(name)] = BoolToMikrotikJSON(yes)
		if switches, ok := r.schema[MetaSetUnsetFields]; ok && !yes {
			if _, ok := loadSkipFields(switches.Default.(string))[name]; ok { // RouterOS takes a no as on, too.
				change = MikrotikItem{"!" + r.field(name): ""}
			}
		}
	}
	if id := found[0][".id"]; id != "" {
		change[".id"] = id
	}
	if err := testSet(r.path, change); err != nil {
		t.Fatalf("setting %s of %s by hand: %v", name, r.path, err)
	}
}

// orderSteps create the item before another one, and then change it: the order has
// to stay, and the update must not send place-before, which RouterOS refuses.
func (r *lifecycleRun) orderSteps(t *testing.T, create, update map[string]any) []resource.TestStep {
	t.Helper()
	other := r.resource + ".other"
	inOrder := func(s *terraform.State) error {
		c, closeClient, err := testRouterClient()
		if err != nil {
			return err
		}
		defer closeClient()
		items, err := ReadItems(nil, r.path, c)
		if err != nil {
			return err
		}
		at := func(address string) int {
			return slices.IndexFunc(*items, func(i MikrotikItem) bool {
				return s.RootModule().Resources[address].Primary.ID == i[".id"]
			})
		}
		if one, two := at(r.address()), at(other); one < 0 || two < 0 || one > two {
			return fmt.Errorf("%s is at %d on the router, not before %s at %d", r.address(), one, other, two)
		}
		return nil
	}
	step := func(values map[string]any) resource.TestStep {
		values = maps.Clone(values)
		want := r.expectSet(values)
		values[KeyPlaceBefore] = ref{hcl: other + ".id"}
		s := r.step(values, want)
		s.Config += r.hclOf("other", update)
		s.Check = resource.ComposeAggregateTestCheckFunc(s.Check, inOrder)
		return s
	}
	steps, last := []resource.TestStep{step(create)}, create
	// The comment only if there is nothing else: the import finds the item by it, and
	// the other one has that of update.
	names := slices.DeleteFunc(slices.Sorted(maps.Keys(create)), func(name string) bool { return name == KeyComment })
	for _, name := range append(names, KeyComment) {
		if _, ok := create[name]; ok && !r.fixed[name] && !r.replaced[name] {
			last = maps.Clone(create)
			last[name] = update[name]
			steps = append(steps, r.action(step(last), plancheck.ResourceActionUpdate))
			break
		}
	}
	if r.importName(last) == r.importName(update) { // It is of both.
		last = maps.Clone(last)
		delete(last, KeyComment)
	}
	return append(steps, r.importSteps(t, last)...)
}

// checkRouter reads the item from the router and compares it with want.
func (r *lifecycleRun) checkRouter(want map[string]expected) resource.TestCheckFunc {
	check := r.checkItem(r.address(), want)
	return func(s *terraform.State) error {
		if item := s.RootModule().Resources[r.address()]; item != nil && item.Primary != nil {
			r.id, r.state = item.Primary.ID, item.Primary.Attributes
		}
		if err := check(s); err != nil {
			return err
		}
		return r.checkDataSource(s)
	}
}

func (r *lifecycleRun) checkItem(address string, want map[string]expected) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		var item MikrotikItem
		var err error
		if r.settings && !r.named() { // The menu has one item, and the ID is no name in it.
			item, err = testReadItem(r.path, nil)
		} else {
			err = testCheckResourceExists(address, r.path, &item)(s)
		}
		if err != nil {
			return err
		}
		var errs []error
		for _, field := range slices.Sorted(maps.Keys(want)) {
			e := want[field]
			if e.matches(item, field) {
				continue
			}
			got, reported := item[field]
			value := fmt.Sprintf("%q", e.value)
			if e.none {
				value = "no value"
			}
			errs = append(errs, fmt.Errorf("%s: RouterOS reports %s = %q (in the reply: %v), want %s: %s",
				address, field, got, reported, value, e.because))
		}
		if r.fake != nil { // It has what it was sent, and no values of its own.
			errs = append(errs, r.nothingElse(address, item, want))
		}
		return errors.Join(errs...)
	}
}

// nothingElse tells which fields were sent that nobody asked for: they are in no
// configuration so far (the router keeps some that are left out), and are no default of
// the provider, also in a block.
func (r *lifecycleRun) nothingElse(address string, item MikrotikItem, want map[string]expected) error {
	if r.asked == nil {
		r.asked = map[string]bool{}
	}
	for field := range want {
		r.asked[field] = true
	}
	known := map[string]bool{".id": true, "run-count": r.path == "/system/script"} // The fake router counts the runs.
	for name, attr := range r.schema {
		if attr.Default != nil {
			known[r.field(name)] = true
		}
		if block, ok := attr.Elem.(*schema.Resource); ok {
			for sub, attr := range block.Schema {
				if attr.Default != nil {
					known[r.field(name+"."+sub)] = true
				}
			}
		}
	}
	var errs []error
	for _, field := range slices.Sorted(maps.Keys(item)) {
		if !r.asked[field] && !known[field] {
			errs = append(errs, fmt.Errorf("%s: the provider sent %s = %q, which the configuration does not have", address, field, item[field]))
		}
	}
	return errors.Join(errs...)
}

// checkDestroyed reads the menu after the resource is destroyed: the item has
// to be gone. The one of a settings menu stays.
func (r *lifecycleRun) checkDestroyed(s *terraform.State) error {
	rs, ok := s.RootModule().Resources[r.address()]
	if !ok {
		return fmt.Errorf("%s is not in the state from before the destroy", r.address())
	}
	c, err := testProviderClient()
	if err != nil {
		return err
	}
	items, err := ReadItems(nil, r.path, c)
	if err != nil {
		return fmt.Errorf("reading %s after the destroy: %w", r.path, err)
	}
	if r.settings {
		if len(*items) == 0 {
			return fmt.Errorf("%s is empty after the destroy, and the settings always exist", r.path)
		}
		return nil
	}
	idName := IdType(r.schema[MetaId].Default.(int)).String()
	for _, item := range *items {
		if item[idName] == rs.Primary.ID {
			return fmt.Errorf("%s: %s=%s is still on the router after the destroy", r.address(), idName, rs.Primary.ID)
		}
	}
	return nil
}

// restoreSettings puts the values of a settings menu back when the test ends,
// and compares them: an argument that was not reported is unset. An item among
// others, such as an interface, is the one with the name in the values.
func (r *lifecycleRun) restoreSettings(t *testing.T, values map[string]pair) {
	t.Helper()
	var find []string
	if key, ok := values[r.key()]; ok {
		find = []string{r.field(r.key()) + "=" + fmt.Sprint(plain(key[0]))}
	}
	before, err := testReadItem(r.path, find)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]expected{}
	for name, v := range values {
		if name != r.key() {
			r.expect(want, name, v[0], "")
			r.expect(want, name, v[1], "")
		}
	}
	differ := func() (fields []string, err error) {
		now, err := testReadItem(r.path, find)
		for _, field := range slices.Sorted(maps.Keys(want)) {
			_, was := before[field]
			if _, is := now[field]; is != was || now[field] != before[field] {
				fields = append(fields, field)
			}
		}
		return fields, err
	}
	t.Cleanup(func() {
		fields, err := differ()
		if err != nil {
			t.Errorf("putting back %s: %v", r.path, err)
			return
		}
		for _, lost := range lostFields[r.path] { // The write of another field clears it: it comes last.
			if i := slices.Index(fields, lost); i >= 0 || before[lost] != "" {
				fields = append(slices.DeleteFunc(fields, func(field string) bool { return field == lost }), lost)
			}
		}
		for _, field := range fields {
			item := MikrotikItem{field: before[field]}
			if _, ok := before[field]; !ok {
				item = MikrotikItem{"!" + field: ""}
			}
			if find != nil {
				item[".id"] = before[".id"]
			}
			if err := testSet(r.path, item); err != nil {
				t.Errorf("putting back %s %s: %v", r.path, field, err)
			}
		}
		if fields, err := differ(); err != nil || len(fields) > 0 {
			t.Errorf("%s is not as it was before the test: %v %v", r.path, fields, err)
		}
	})
}

// testSet runs set in a menu, with a connection of its own: the one of a test
// may be gone in a clean-up.
func testSet(path string, item MikrotikItem) error {
	c, closeClient, err := testRouterClient()
	if err != nil {
		return err
	}
	defer closeClient()
	if c.GetTransport() == TransportREST {
		path += "/set"
	}
	return c.SendRequest(crudPost, &URL{Path: path}, item, nil)
}

func TestLifecycleWithNewNumbers(t *testing.T) {
	seen := map[any]string{}
	for _, l := range []struct {
		name string
		vni  pair
	}{{"basic", pair{4711, 4712}}, {"apart1", pair{4711, 4711}}, {"apart2", pair{4711, 4711}}} {
		r := &lifecycleRun{lifecycle: lifecycle{path: "/interface/vxlan", values: map[string]pair{"vni": l.vni}}}
		for _, transport := range testNames {
			r.withNewNumbers()
			run := l.name + " " + transport
			for _, v := range r.values["vni"] {
				if other := seen[v]; other != "" && other != run {
					t.Errorf("%v is in %s and in %s", v, other, run)
				}
				seen[v] = run
			}
		}
	}
}
