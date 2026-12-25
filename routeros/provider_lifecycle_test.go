package routeros

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	sdkterraform "github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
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
	// first creates the item, the second changes it. Write them as RouterOS does
	// (1m30s, not 90s): the test compares them with what the router reports.
	values map[string]pair
	// settings: the menu has set and no add. A destroy leaves it alone, and the
	// test puts back the values from before.
	settings bool
	needs    needs
}

// pair is the value of an attribute at the creation and after the change: a
// string, int, bool, []string, []int, or map[string]any for a map or a block.
// Two more kinds are for lifecycleOwn: ref and lookup.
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

	// The exceptions, attributes by reason.
	untested    why // no value at all
	required    why // RouterOS refuses an item without it, and the schema has it as optional
	fixed       why // the same value in every step, also in those that leave others out, unless it is in cleared
	replaced    why // a change replaces the item
	cleared     why // left out, the value on the router goes away; other attributes keep it (ADR-0003, decision 8)
	refused     why // left out, the update fails: RouterOS refuses the empty value that the provider sends; also for a fixed one
	preset      why // on the router before the resource, and not in the configuration: the plan is not empty after the apply
	notReported why // RouterOS does not show the value: neither compared nor imported
	notImported why // compared, and not imported

	// refusedAs is the error of RouterOS for an attribute in refused, where it
	// does not name the argument.
	refusedAs map[string]string

	// onlyValue is for an attribute in refused that some routers take the empty
	// value for, and set to the only value that is possible there.
	onlyValue map[string]ownCondition

	// skip leaves out a step, by its name.
	skip map[lifecycleStep]string

	before       []ownFunc // before the first step, on the router
	beforeImport []ownStep // between the change and the import
	after        []ownFunc // after the item is removed
}

// why has attributes by the reason of an exception.
type why map[string][]string

// planShowsIt is the usual reason for cleared: the schema has neither a default
// nor AlwaysPresentNotUserProvided, so the plan shows value -> null, and the
// update sends an empty value.
const planShowsIt = "the plan shows the removal, and the update sends an empty value"

// refusesEmpty is the usual reason for refused: as planShowsIt, but RouterOS has
// no empty value for the argument.
const refusesEmpty = "the plan shows the removal, and RouterOS refuses the empty value that the update sends"

// staysOnPlan is the usual reason for preset: a value from the factory, or set
// by hand, is a removal for the plan. The apply that creates the resource leaves
// it, so that the plan after it is not empty, and the next one clears it. That
// contradicts decision 8 of ADR-0003.
const staysOnPlan = "the plan shows the removal of a value that was never in the configuration, and only the second apply sends it"

// ownCondition is something that is true on some routers only.
type ownCondition struct {
	why string
	on  func(t *testing.T) bool
}

type ownValue struct {
	pair pair
	why  string
}

type ownConfig struct{ hcl, why string }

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
	stepMinimal lifecycleStep = "minimal"  // only what is required, on its own
	stepUpdate  lifecycleStep = "update"   // the second values
	stepImport  lifecycleStep = "import"   // compared with the state
	stepLeftOut lifecycleStep = "left out" // optional attributes removed from the configuration
)

var lifecycleSteps = []lifecycleStep{stepMinimal, stepUpdate, stepImport, stepLeftOut}

// testLifecycle runs the standard test of a resource, over the API and REST:
//
//  1. only what is required, created and removed; in a settings menu with
//     values in preset on the router
//  2. created with the first values
//  3. changed in place to the second values
//  4. replaced, where an attribute needs that
//  5. the own steps
//  6. imported and compared
//  7. without the optional attributes: the router keeps their values
//  8. removed
//
// One without an attribute in refused has to fail, before step 7.
//
// After each step the values on the router are compared, and the test framework
// plans again, which has to be empty.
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
		testFakeRouter(t, r)
		r.run(t)
		return
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testAccPreCheck(t)
			testSetTransportEnv(t, name)
			r.run(t)
		})
	}
}

// lifecycleRun is a lifecycle whose data has been checked.
type lifecycleRun struct {
	lifecycle
	own     lifecycleOwn
	schema  map[string]*schema.Schema
	field   func(attribute string) string
	unsets  []string // the arguments that some release can unset
	offline bool
	// Attributes by exception.
	fixed, required, replaced, cleared, refused, preset, notReported, notImported map[string]bool
}

func (l lifecycle) address() string { return l.resource + ".test" }

// newLifecycleRun checks the data: every argument has two values or a reason
// why not. It returns all that is wrong.
func newLifecycleRun(t *testing.T, l lifecycle, own ...lifecycleOwn) (*lifecycleRun, error) {
	res, ok := testAccProvider.ResourcesMap[l.resource]
	if !ok {
		return nil, fmt.Errorf("the provider has no resource %q", l.resource)
	}
	r := &lifecycleRun{lifecycle: l, schema: res.Schema, field: routerOSField(res)}
	if len(own) > 1 {
		return nil, errors.New("more than one lifecycleOwn")
	}
	if len(own) == 1 {
		r.own = own[0]
	}
	files, err := filepath.Glob(unsetDir + "/*.txt")
	if err != nil || len(files) == 0 {
		return nil, fmt.Errorf("no files in %s: %v", unsetDir, err)
	}
	for _, file := range files {
		r.unsets = append(r.unsets, readUnsetFile(t, file)[l.path]...)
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
	r.cleared = exception("cleared", r.own.cleared)
	r.refused = exception("refused", r.own.refused)
	for name, message := range r.own.refusedAs {
		if !r.refused[name] || strings.TrimSpace(message) == "" {
			wrong("refusedAs: %s is not in refused, or has no message", name)
		}
	}
	for name, c := range r.own.onlyValue {
		if !r.refused[name] || strings.TrimSpace(c.why) == "" || c.on == nil {
			wrong("onlyValue: %s is not in refused, or has no reason or no function", name)
		}
	}
	r.preset = exception("preset", r.own.preset)
	r.notReported = exception("notReported", r.own.notReported)
	r.notImported = exception("notImported", r.own.notImported)

	for _, name := range slices.Sorted(maps.Keys(r.schema)) {
		attr := r.schema[name]
		if !settable(r.schema, name) {
			continue
		}
		v, ok := r.values[name]
		switch {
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
		if r.required[name] && (attr.Required || r.fixed[name]) {
			wrong("required: %s needs no entry: it is in every step anyway", name)
		}
		if r.refused[name] && (attr.Required || attr.Default != nil || r.keeps(name) || r.cleared[name]) {
			wrong("refused: %s cannot be: nothing empty is sent for it, or cleared says that RouterOS takes it", name)
		}
		if !attr.Required && !attr.Computed && attr.Default == nil && !r.replaced[name] &&
			!r.keeps(name) && !r.clearedByStandard(name) && !r.cleared[name] && !r.refused[name] {
			// A no on the router does not tell a value that was kept from one that was cleared, the schema does.
			wrong("%s goes away when it is left out, as the schema has neither a default nor AlwaysPresentNotUserProvided: "+
				"add a reason to cleared, or to refused if RouterOS takes no empty value", name)
		}
		if r.cleared[name] && (attr.Required || attr.Default != nil || r.keeps(name) || r.clearedByStandard(name)) {
			wrong("cleared: %s needs no entry: it keeps its value, goes back to its default, or is cleared anyway", name)
		}
		switch stays := r.settings && !r.inEveryStep(name) && !attr.Computed && attr.Default == nil && !r.keeps(name); {
		case stays && !r.preset[name]:
			wrong("%s: the plan shows the removal of a value that the router has already, as the schema has neither a default "+
				"nor AlwaysPresentNotUserProvided: add a reason to preset", name)
		case !stays && r.preset[name]:
			wrong("preset: %s needs no entry: a value that the router has already is not on the plan", name)
		}
	}
	for name := range r.values {
		if !settable(r.schema, name) {
			wrong("values: no argument %s", name)
		}
	}
	first, second := map[string]any{}, map[string]any{}
	for name, v := range r.values {
		if settable(r.schema, name) {
			first[name], second[name] = plain(v[0]), plain(v[1])
		}
	}
	if left, changeable := r.leftOut(first, second); len(left) > 0 && len(changeable) == 0 && r.own.skip[stepLeftOut] == "" {
		wrong("cleared: no update leaves out %s, as no other argument changes: give one two values, or skip %q with a reason",
			strings.Join(left, ", "), stepLeftOut)
	}
	return r, errors.Join(errs...)
}

// inEveryStep tells whether every configuration of the test has the attribute.
func (r *lifecycleRun) inEveryStep(name string) bool {
	return r.schema[name].Required || r.fixed[name] || r.required[name]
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
	case schema.TypeInt:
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
func (r *lifecycleRun) keeps(name string) bool {
	attr := r.schema[name]
	if attr.DiffSuppressFunc == nil {
		return false
	}
	leftOut := cty.ObjectVal(map[string]cty.Value{name: cty.NullVal(cty.DynamicPseudoType)})
	d, err := schema.InternalMap(r.schema).Data(nil, &sdkterraform.InstanceDiff{RawConfig: leftOut})
	return err == nil && attr.DiffSuppressFunc(name, "1", "2", d)
}

// clearedByStandard tells whether an attribute that is left out loses its value
// on the router, without a reason of its own: the plan shows it, and RouterOS
// has no value for a comment, an argument it can unset, or a block (ADR-0003,
// decision 8, amended 2026-12-20).
func (r *lifecycleRun) clearedByStandard(name string) bool {
	attr := r.schema[name]
	if _, block := attr.Elem.(*schema.Resource); block && !attr.Computed {
		return true
	}
	if attr.Computed || r.keeps(name) {
		return false
	}
	return name == KeyComment || slices.Contains(r.unsets, r.field(name))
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

	test := func(steps ...resource.TestStep) {
		t.Helper()
		run := resource.Test
		if r.offline {
			run = resource.UnitTest
		}
		run(t, resource.TestCase{
			ProtoV5ProviderFactories: testAccProviderFactories,
			Steps:                    steps,
			CheckDestroy:             r.checkDestroyed,
		})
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
		if len(r.preset) > 0 {
			for _, steps := range r.presetSteps(t, minimal, values) {
				test(steps...)
			}
		} else {
			test(r.step(minimal, r.expectSet(minimal)))
		}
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
		steps = append(steps, r.step(update, r.expectSet(update)))
	}

	if r.runs(t, stepImport) {
		steps = append(steps, resource.TestStep{
			ResourceName:      r.address(),
			ImportState:       true,
			ImportStateVerify: true,
			ImportStateVerifyIgnore: slices.Concat(slices.Sorted(maps.Keys(r.notReported)),
				slices.Sorted(maps.Keys(r.notImported))),
		})
	}
	if r.runs(t, stepLeftOut) {
		steps = append(steps, r.refusedSteps(t, update)...)
		steps = append(steps, r.leftOutSteps(create, update)...)
	}
	test(steps...)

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
	for name, v := range r.values {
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
func (r *lifecycleRun) hcl(values map[string]any) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\nresource %q \"test\" {\n", r.resource)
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
	none    bool // no value: left out of the reply, empty, or the no or 0 that the provider sends for it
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
		return !reported || slices.Contains([]string{"", "false", "no", "0"}, got)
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
	return yesNoAs(got) == yesNoAs(e.value)
}

// expect adds what the router reports for the value v of an attribute.
func (r *lifecycleRun) expect(want map[string]expected, name string, v any, because string) {
	if r.notReported[name] && !r.offline {
		return // The fake router reports it, and shows that the provider sends it.
	}
	field := r.field(name)
	switch v := v.(type) {
	case ref:
		want[field] = expected{value: v.value, because: because}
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
			want[SnakeToKebab(name)+"."+SnakeToKebab(k)] = e[field]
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

// expectLeftOut adds what the router reports for an attribute that is not in
// the configuration any more, and was v.
func (r *lifecycleRun) expectLeftOut(want map[string]expected, name string, v any) {
	switch attr := r.schema[name]; {
	case attr.Default != nil && !r.keeps(name):
		r.expect(want, name, attr.Default, "left out, and the default of the provider")
	case r.cleared[name] || r.clearedByStandard(name):
		r.expect(want, name, v, "")
		cleared := map[string]expected{}
		r.expect(cleared, name, v, "")
		for field := range cleared {
			want[field] = expected{none: true, because: "left out, and the plan showed that it goes away"}
		}
	default:
		r.expect(want, name, v, "left out: the router keeps it (ADR-0003, decision 8), or cleared says why not")
	}
}

// presetSteps create a settings resource with only what is required, on a router
// with values that are not in the configuration. The values are set here: the
// ones from the factory differ, show-dummy-rule of /ip/upnp is on, and other
// menus have none. The first apply has to leave them, with their removal, and
// nothing else, on the plan. The second clears them. Those in refused would make
// it fail (refusedSteps), so they have a test of their own before that, without
// the second apply, and are unset by hand after it. An entry in preset that is
// not true any more fails the test.
func (r *lifecycleRun) presetSteps(t *testing.T, minimal map[string]any, values map[string]pair) [][]resource.TestStep {
	t.Helper()
	var all, clearable []string
	unset := MikrotikItem{}
	for _, name := range slices.Sorted(maps.Keys(r.preset)) {
		if _, ok := values[name]; !ok {
			continue // The release does not have it yet.
		}
		all = append(all, name)
		if r.refused[name] {
			unset["!"+r.field(name)] = ""
		} else {
			clearable = append(clearable, name)
		}
	}
	created := func(names []string, before ...MikrotikItem) resource.TestStep {
		want, set := r.expectSet(minimal), MikrotikItem{}
		for _, name := range names {
			value := values[name][0]
			if r.schema[name].Type == schema.TypeBool {
				value = true // A no is not on the plan.
			}
			r.expect(want, name, value, "set by hand, and not in the configuration")
			set[r.field(name)] = want[r.field(name)].value
			if value == true {
				set[r.field(name)] = "yes"
			}
		}
		step := r.staysOnPlan(r.step(minimal, want), names...)
		step.PreConfig = func() {
			for _, item := range append(before, set) {
				r.setByHand(t, item, values)
			}
		}
		return step
	}

	var tests [][]resource.TestStep
	var before []MikrotikItem
	if len(clearable) < len(all) {
		var steps []resource.TestStep
		if r.own.config.hcl != "" {
			steps = append(steps, resource.TestStep{Config: providerConfig + r.own.config.hcl}) // What the values refer to.
		}
		tests = append(tests, append(steps, created(all)))
		before = append(before, unset)
	}
	if len(clearable) == 0 {
		return tests
	}
	want := r.expectSet(minimal)
	for _, name := range clearable {
		want[r.field(name)] = expected{none: true, because: "not in the configuration, and the plan showed that it goes away"}
	}
	return append(tests, []resource.TestStep{created(clearable, before...), r.step(minimal, want)})
}

// setByHand sets values in a settings menu without Terraform. An item among
// others is found as in restoreSettings.
func (r *lifecycleRun) setByHand(t *testing.T, item MikrotikItem, values map[string]pair) {
	t.Helper()
	item = maps.Clone(item)
	if name, ok := values[KeyName]; ok {
		found, err := testReadItem(r.path, []string{KeyName + "=" + fmt.Sprint(name[0])})
		if err != nil {
			t.Fatal(err)
		}
		item[".id"] = found[".id"]
	}
	if err := testSet(r.path, item); err != nil {
		t.Fatalf("setting %s by hand: %v", r.path, err)
	}
}

// staysOnPlan demands that the plan after the step still removes the attributes,
// and changes nothing else: a known bug of the provider.
func (r *lifecycleRun) staysOnPlan(s resource.TestStep, names ...string) resource.TestStep {
	s.ExpectNonEmptyPlan = true
	s.ConfigPlanChecks.PostApplyPostRefresh = append(s.ConfigPlanChecks.PostApplyPostRefresh, removals{r.address(), names})
	return s
}

// removals is a plan that updates a resource in place, removes these attributes
// of it, in this order, and changes nothing else.
type removals struct {
	address string
	names   []string
}

func (p removals) CheckPlan(_ context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	empty := func(v any) bool {
		list, isList := v.([]any)
		return v == nil || v == "" || v == false || v == float64(0) || isList && len(list) == 0
	}
	var got []string
	for _, change := range req.Plan.ResourceChanges {
		actions := change.Change.Actions
		if own := change.Address == p.address; own && !actions.Update() || !own && !actions.NoOp() && !actions.Read() {
			resp.Error = fmt.Errorf("the plan after the apply has %v for %s, want an update of %s and nothing else", actions, change.Address, p.address)
			return
		}
		before, _ := change.Change.Before.(map[string]any)
		after, _ := change.Change.After.(map[string]any)
		for _, name := range slices.Sorted(maps.Keys(before)) {
			switch {
			case empty(before[name]) && empty(after[name]) || reflect.DeepEqual(before[name], after[name]):
			case change.Address == p.address && empty(after[name]):
				got = append(got, name)
			default:
				got = append(got, change.Address+"."+name+" (changed)")
			}
		}
	}
	if !slices.Equal(got, p.names) {
		resp.Error = fmt.Errorf("the plan after the apply removes %v, want %v", got, p.names)
	}
}

// refusedSteps removes the attributes in refused from the configuration, one at
// a time: the update has to fail, and an entry that is not true any more fails
// the test. On a router with only one possible value (onlyValue), RouterOS takes
// that one, and the removal stays on the plan.
func (r *lifecycleRun) refusedSteps(t *testing.T, update map[string]any) []resource.TestStep {
	t.Helper()
	var steps []resource.TestStep
	for _, name := range slices.Sorted(maps.Keys(r.refused)) {
		if _, ok := update[name]; !ok {
			continue // The release does not have it yet.
		}
		body := maps.Clone(update)
		delete(body, name)
		if c, ok := r.own.onlyValue[name]; ok && c.on(t) {
			t.Logf("%s is not refused on this router: %s", name, c.why)
			want := r.expectSet(body)
			r.expect(want, name, update[name], "left out, and the only possible value")
			steps = append(steps, r.staysOnPlan(r.step(body, want), name))
			continue
		}
		steps = append(steps, resource.TestStep{
			Config:      providerConfig + r.own.config.hcl + r.hcl(body),
			ExpectError: r.refusal(name),
		})
	}
	return steps
}

// refusal is the error of RouterOS for the empty value of an attribute. It names
// the argument: "invalid value for argument src-address", "ambiguous value of
// next-pool". Otherwise refusedAs has it. Terraform wraps the lines of an error.
func (r *lifecycleRun) refusal(name string) *regexp.Regexp {
	message := `value\s+(of|for(\s+argument)?)\s+` + regexp.QuoteMeta(r.field(name))
	if own := r.own.refusedAs[name]; own != "" {
		message = strings.Join(strings.Fields(regexp.QuoteMeta(own)), `\s+`)
	}
	return regexp.MustCompile(`(?s)(from\s+RouterOS\s+device|returned\s+response\s+code).*` + message + `([\s:,']|$)`)
}

// leftOut has the attributes that leftOutSteps removes from the configuration,
// and those of which it can change one meanwhile.
func (r *lifecycleRun) leftOut(create, update map[string]any) (left, changeable []string) {
	for _, name := range slices.Sorted(maps.Keys(update)) {
		if !r.schema[name].Required && (!r.fixed[name] || r.cleared[name]) && !r.replaced[name] && !r.refused[name] {
			left = append(left, name)
		}
		if !r.fixed[name] && !r.replaced[name] && !r.refused[name] && !reflect.DeepEqual(create[name], update[name]) {
			changeable = append(changeable, name)
		}
	}
	return left, changeable
}

// leftOutSteps removes the optional attributes from the configuration. The
// first step still changes one attribute, so that an update is sent, which has
// to leave the others alone. The second removes that one, too.
func (r *lifecycleRun) leftOutSteps(create, update map[string]any) []resource.TestStep {
	left, changeable := r.leftOut(create, update)
	base := maps.Clone(update)
	for _, name := range left {
		delete(base, name)
	}
	if len(left) == 0 || len(changeable) == 0 {
		return nil
	}
	// A required attribute rather than an optional one: it saves a step.
	changed := changeable[0]
	for _, name := range changeable {
		if r.schema[name].Required {
			changed = name
			break
		}
	}

	first := maps.Clone(base)
	first[changed] = create[changed]
	want := r.expectSet(first)
	for _, name := range left {
		if name != changed {
			r.expectLeftOut(want, name, update[name])
		}
	}
	steps := []resource.TestStep{r.step(first, want)}
	if r.schema[changed].Required {
		return steps
	}
	want = r.expectSet(base)
	for _, name := range left {
		v := update[name]
		if name == changed {
			v = create[name]
		}
		r.expectLeftOut(want, name, v)
	}
	return append(steps, r.step(base, want))
}

// checkRouter reads the item from the router and compares it with want.
func (r *lifecycleRun) checkRouter(want map[string]expected) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		var item MikrotikItem
		if err := testCheckResourceExists(r.address(), r.path, &item)(s); err != nil {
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
				r.address(), field, got, reported, value, e.because))
		}
		return errors.Join(errs...)
	}
}

// checkDestroyed reads the menu after the resource is destroyed: the item has
// to be gone. The one of a settings menu stays.
func (r *lifecycleRun) checkDestroyed(s *terraform.State) error {
	rs, ok := s.RootModule().Resources[r.address()]
	if !ok {
		return fmt.Errorf("%s is not in the state from before the destroy", r.address())
	}
	items, err := ReadItems(nil, r.path, testAccProvider.Meta().(Client))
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
	if name, ok := values[KeyName]; ok {
		find = []string{KeyName + "=" + fmt.Sprint(name[0])}
	}
	before, err := testReadItem(r.path, find)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]expected{}
	for name, v := range values {
		if name != KeyName {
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
