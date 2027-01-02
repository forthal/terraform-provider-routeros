package routeros

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-exec/tfexec"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

func TestDeleteApp(t *testing.T) {
	staticTestSetVersion(t)
	s := map[string]*schema.Schema{
		MetaResourcePath: PropResourcePath("/app"),
		MetaId:           PropId(Id),
		KeyDisabled:      PropDisabledRw,
	}
	on, off := MikrotikItem{".id": "*1", "name": "one", "disabled": "false"}, MikrotikItem{".id": "*1", "name": "one", "disabled": "true"}
	for name, tt := range map[string]struct {
		items []MikrotikItem
		fail  error
		want  []crudMethod
	}{
		"on":              {items: []MikrotikItem{on}, want: []crudMethod{crudUpdate, crudDelete}},
		"off":             {items: []MikrotikItem{off}, want: []crudMethod{crudDelete}},
		"gone":            {},
		"cannot turn off": {items: []MikrotikItem{on}, fail: errors.New("failure"), want: []crudMethod{crudUpdate}},
		"cannot remove":   {items: []MikrotikItem{off}, fail: errors.New("failure"), want: []crudMethod{crudDelete}},
	} {
		for _, transport := range []TransportType{TransportREST, TransportAPI} {
			t.Run(name, func(t *testing.T) {
				c := &staticTestClient{transport: transport, items: tt.items, fail: tt.fail}
				d := (&schema.Resource{Schema: s}).TestResourceData() // It does not say that the app is on.
				d.SetId("*1")
				diags := deleteApp(s)(t.Context(), d, c)
				if diags.HasError() != (tt.fail != nil) || (d.Id() == "") != (tt.fail == nil) {
					t.Fatalf("ID %q after %v", d.Id(), diags)
				}
				if strings.Contains(fmt.Sprint(diags), "data") {
					t.Errorf("the plan has the warning about the data, and here is one, too: %v", diags)
				}
				if len(c.writes) != len(tt.want) {
					t.Fatalf("got %v, want %v", c.writes, tt.want)
				}
				for i, w := range c.writes {
					if w.method != tt.want[i] {
						t.Errorf("got %v, want %v", c.writes, tt.want)
					}
					if w.method == crudUpdate && w.item["disabled"] != "yes" {
						t.Errorf("sent %v", w.item)
					}
				}
			})
		}
	}
}

// RouterOS drops the environment of an add, so it comes after it, and the app is off until then.
func TestCreateApp(t *testing.T) {
	staticTestSetVersion(t)
	environment := cty.SetVal([]cty.Value{cty.StringVal("web:ONE=1")})
	added := []MikrotikItem{{".id": "*1", "name": "two", "disabled": "true", "environment": "web:ONE=1"}}
	for name, tt := range map[string]struct {
		values map[string]cty.Value
		want   []MikrotikItem // of each write, what it has of environment and disabled
	}{
		"on":             {map[string]cty.Value{"environment": environment, "disabled": cty.False}, []MikrotikItem{{"disabled": "yes"}, {"environment": "web:ONE=1"}, {"disabled": "no"}}},
		"off":            {map[string]cty.Value{"environment": environment, "disabled": cty.True}, []MikrotikItem{{"disabled": "yes"}, {"environment": "web:ONE=1"}}},
		"left out":       {map[string]cty.Value{"environment": environment}, []MikrotikItem{{"disabled": "yes"}, {"environment": "web:ONE=1"}}},
		"no environment": {map[string]cty.Value{"disabled": cty.False}, []MikrotikItem{{"disabled": "no"}}},
	} {
		for _, transport := range []TransportType{TransportREST, TransportAPI} {
			t.Run(name, func(t *testing.T) {
				c := &staticTestClient{transport: transport, items: added}
				tt.values["yaml"] = cty.StringVal("name: one\n")
				state, diags := staticTestApplyTo(t, ResourceApp(), &terraform.InstanceState{}, tt.values, c)
				if diags.HasError() || state.ID != "*1" {
					t.Fatalf("%v, %v", state, diags)
				}
				testAppWrites(t, c, tt.want)
			})
		}
	}

	t.Run("refused", func(t *testing.T) {
		c := &staticTestClient{items: added, fail: errors.New("failure")}
		if _, diags := staticTestApplyTo(t, ResourceApp(), &terraform.InstanceState{},
			map[string]cty.Value{"environment": environment}, c); !diags.HasError() || len(c.writes) != 1 {
			t.Errorf("%v after %v", diags, c.writes)
		}
	})
}

const testAppText = "name: t055\\ndescr: %s\\nservices:\\n  web:\\n    image: 192.0.2.1/t055:1\\n"

// testApp runs Terraform with one app on a fake router.
type testApp struct {
	terraformCLI
	f *fakeRouter
}

func (a testApp) config(descr, more string) string {
	return fmt.Sprintf("resource \"routeros_app\" \"test\" {\n  yaml = \""+testAppText+"\"\n%s}\n", descr, more)
}

const appOfTest = "routeros_app.test"

// set changes the app on the router by hand.
func (a testApp) set(field, value string) {
	a.f.mu.Lock()
	defer a.f.mu.Unlock()
	a.f.menus["/app"][0][field] = value
}

// has compares the only app on the router.
func (a testApp) has(id, descr, environment string) {
	a.t.Helper()
	a.f.mu.Lock()
	defer a.f.mu.Unlock()
	apps := a.f.menus["/app"]
	if len(apps) != 1 || id != "" && apps[0][".id"] != id || !strings.Contains(apps[0]["yaml"], "descr: "+descr) || apps[0]["environment"] != environment {
		a.t.Errorf("the router has %v, want one app %s with descr: %s and environment=%q", apps, id, descr, environment)
	}
}

// breaks has the router answer each request about this menu with an error, or none for "".
func (a testApp) breaks(menu string) {
	a.f.mu.Lock()
	defer a.f.mu.Unlock()
	a.f.down = menu != ""
}

func (a testApp) id() string {
	a.f.mu.Lock()
	defer a.f.mu.Unlock()
	return a.f.menus["/app"][0][".id"]
}

func newTestApp(t *testing.T) testApp {
	return testApp{newTerraformCLI(t).hiding("by-hand"), testFakeRouter(t, &lifecycleRun{lifecycle: lifecycleApp})}
}

const appReplaced, appDestroyed = "Replacing this routeros_app deletes its data", "Destroying this routeros_app deletes its data"

// byTerraform has one error, and it is not of the provider. What Terraform refuses is for the test to show: the same plan
// without that line works.
func (r terraformResult) byTerraform() {
	r.t.Helper()
	if r.errors().omits(appReplaced, appDestroyed); len(r.errors().said) != 1 {
		r.t.Errorf("Terraform says %q, want one error", r.summaries())
	}
}

// A new YAML text replaces the app, and the plan says what that and a destroy delete.
func TestAppReplaced(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	a := newTestApp(t)
	environment := "  environment = [\"web:ONE=%d\"]\n"
	one := fmt.Sprintf(environment, 1)
	a.apply(a.config("One", one)).does("create " + appOfTest).quiet()
	a.set("name", "t055")
	first := a.id()
	a.plan(a.config("One", one)).does().quiet()
	a.apply(a.config("One", fmt.Sprintf(environment, 2))).does("update " + appOfTest).quiet()
	a.has(first, "One", "web:ONE=2")
	a.planFails(a.config("Two", one+"  lifecycle {\n    prevent_destroy = true\n  }\n")).byTerraform()
	a.plan(a.config("Two", one)).does("replace "+appOfTest).because(appOfTest, "cannot_update").forcedBy(appOfTest, "yaml").warns(appOfTest, appReplaced, "the directory apps/t055 on", "prevent_destroy").omits(appDestroyed)
	a.apply(a.config("Two", one)).does("delete "+appOfTest, "create "+appOfTest).warns(appOfTest, appReplaced)
	a.has("", "Two", "web:ONE=1")
	if a.id() == first {
		t.Error("the app was changed in place")
	}
	second := a.id()
	a.applyFails(strings.Replace(a.config("Three", one), "image:", "picture:", 1)).refuses(appOfTest, "yaml has no image for one of its services").does()
	a.has(second, "Two", "web:ONE=1")
	a.set("name", "t055")
	// Only Terraform wants these, so the provider cannot warn. prevent_destroy refuses them, too.
	guarded := a.config("Two", one+"  lifecycle {\n    prevent_destroy = true\n  }\n")
	a.plan(a.config("Two", one), tfexec.Replace(appOfTest)).does("replace "+appOfTest).because(appOfTest, "requested").omits(appReplaced, appDestroyed)
	a.planFails(guarded, tfexec.Replace(appOfTest)).byTerraform()
	a.taint(appOfTest)
	a.plan(a.config("Two", one)).does("replace "+appOfTest).because(appOfTest, "tainted").omits(appReplaced, appDestroyed)
	a.planFails(guarded).byTerraform()
	a.untaint(appOfTest)
	// Nor does prevent_destroy help when the block is gone or has another name, and then the warning has no address.
	a.plan(strings.Replace(guarded, "\"test\"", "\"other\"", 1)).does("create routeros_app.other", "delete "+appOfTest).warns("", appDestroyed)
	a.plan(a.config("Two", one), tfexec.Destroy(true)).does("delete "+appOfTest).warns(appOfTest, appDestroyed, "the directory apps/t055 on").omits(appReplaced)
	a.plan("").does("delete "+appOfTest).warns("", appDestroyed)
	a.destroy(a.config("Two", one), tfexec.Refresh(false)).does("delete "+appOfTest).warns(appOfTest, appDestroyed)
}

// The capability that the warning needs changes no plan of another resource.
func TestDestroyPlanOfOthers(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	a := newTestApp(t)
	const pool = "resource \"routeros_ip_pool\" \"test\" {\n  name = \"%s\"\n  ranges = [\"192.0.2.1-192.0.2.9\"]\n}\n"
	a.apply(fmt.Sprintf(pool, "one")).does("create routeros_ip_pool.test")
	a.apply(fmt.Sprintf(pool, "two")).does("delete routeros_ip_pool.test", "create routeros_ip_pool.test").quiet()
	a.plan(fmt.Sprintf(pool, "two"), tfexec.Destroy(true)).does("delete routeros_ip_pool.test").quiet()
	a.apply("").does("delete routeros_ip_pool.test").quiet()
}

// An environment that only the router has would go with the old app: the plan is refused.
func TestAppReplacedEnvironment(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	a := newTestApp(t)
	const refused = "the new one would not have the environment that this one has on the router"
	unknown := "resource \"terraform_data\" \"new\" {\n  input = \"Two\"\n}\n" + a.config("${terraform_data.new.output}", "%s")
	a.apply(a.config("One", "")).does("create " + appOfTest)
	first := a.id()
	for _, hand := range []string{"web:ONE=by-hand", hiddenSecret} {
		a.set("environment", hand)
		a.plan(a.config("One", "")).does()
		a.planFails(a.config("Two", "")).refuses(appOfTest, refused, "deletes its data", "write it into environment")
		a.applyFails(a.config("Two", "")).refuses(appOfTest, refused)
		a.planFails(fmt.Sprintf(unknown, "")).refuses(appOfTest, refused)
		a.plan(fmt.Sprintf(unknown, "  environment = [\"web:ONE=1\"]\n")).does("create terraform_data.new", "replace "+appOfTest)
		a.plan(a.config("Two", "  environment = []\n")).does("replace " + appOfTest)
		a.has(first, "One", hand)
	}
	a.breaks("/app")
	a.planFails(a.config("Two", ""), tfexec.Refresh(false)).refuses(appOfTest, "reading the apps of the router failed")
	a.breaks("")
	a.set("environment", "")
	a.plan(fmt.Sprintf(unknown, "")).does("create terraform_data.new", "replace "+appOfTest)
	a.set("environment", "web:ONE=by-hand")
	a.apply(a.config("Two", "  environment = [\"web:ONE=1\"]\n")).does("delete "+appOfTest, "create "+appOfTest)
	a.has("", "Two", "web:ONE=1")
	a.plan(a.config("Three", "")).includes(appOfTest, planned{"environment": {[]string{"web:ONE=1"}, nil}}) // It was in the configuration.
	a.apply(a.config("Three", "")).does("delete "+appOfTest, "create "+appOfTest)
	a.has("", "Three", "")
	a.apply(a.config("Four", "  environment = []\n")).does("delete "+appOfTest, "create "+appOfTest)
	a.plan(a.config("Four", "  environment = []\n")).does()
}

// Another app has the new name: the plan is refused, as the old app would be gone when RouterOS says so.
func TestAppReplacedNameTaken(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	a := newTestApp(t)
	named := func(name string) string {
		return strings.Replace(a.config("Two", ""), "name: t055", "name: "+name, 1)
	}
	a.apply(a.config("One", "")).does("create " + appOfTest)
	a.set("name", "t055-2") // The other app had the name t055 before, and this is what RouterOS made of it.
	first := a.id()
	other := func(name, custom string) {
		a.f.mu.Lock()
		defer a.f.mu.Unlock()
		a.f.menus["/app"] = append(a.f.menus["/app"][:1:1], MikrotikItem{".id": "*99", "name": name, "custom": custom, "disabled": "true"})
	}
	other("t055", "true")
	a.plan(a.config("One", "")).does()
	for _, r := range []terraformResult{a.planFails(a.config("Two", "")), a.applyFails(a.config("Two", ""))} {
		r.refuses(appOfTest, "the router has another app with the name \"t055\"", "only with two applies", "destroy -refresh=false").omits("Destroying")
	}
	a.plan(named("free")).does("replace " + appOfTest)
	a.plan(named("t055-2")).does("replace " + appOfTest) // Its own name.
	a.planFails(named("\\\"t055\\\"")).refuses(appOfTest, "the router has another app")
	other("code-server", "false")
	a.planFails(named("code-server")).refuses(appOfTest, "the name \"code-server\" in yaml is the one of an app from a catalog, which nobody can remove").omits("import")
	a.plan(a.config("Two", "")).does("replace " + appOfTest)
	if a.id() != first {
		t.Error("the app was replaced")
	}
	a.apply(a.config("Two", "")).does("delete "+appOfTest, "create "+appOfTest)
}

// An app that was imported with a login that does not see the YAML text: the plan cannot tell whether it is the one in the
// configuration, and does not replace the app for that. No advice of an error leads to a plan that does.
func TestAppHiddenText(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	a := newTestApp(t)
	const hidden = "RouterOS hides the YAML text of this app"
	seen := strings.NewReplacer("\\n", "\n").Replace(fmt.Sprintf(testAppText, "One"))
	a.f.mu.Lock()
	a.f.menus["/app"] = []MikrotikItem{{".id": "*1", "name": "t055", "yaml": hiddenSecret, "environment": hiddenSecret, "custom": "true", "disabled": "true"}}
	a.f.mu.Unlock()
	a.imports(a.config("One", ""), appOfTest, "*1")
	for _, environment := range []string{"", "  environment = []\n", "  environment = [\"web:ONE=1\"]\n"} {
		for _, descr := range []string{"One", "Two"} {
			a.planFails(a.config(descr, environment)).refuses(appOfTest, hidden, "ignore_changes = [yaml]", "policy sensitive").omits("into environment")
		}
	}
	unknown := "resource \"terraform_data\" \"new\" {\n  input = \"Two\"\n}\n" + a.config("${terraform_data.new.output}", "")
	a.planFails(unknown).refuses(appOfTest, hidden)
	kept := "  lifecycle {\n    ignore_changes = [yaml]\n  }\n"
	a.plan(a.config("Two", kept)).does()
	a.apply(a.config("Two", "  auto_update = true\n"+kept)).does("update " + appOfTest)
	a.f.mu.Lock()
	if app := a.f.menus["/app"][0]; app[".id"] != "*1" || app["yaml"] != hiddenSecret || app["environment"] != hiddenSecret || app["auto-update"] != "yes" {
		t.Errorf("the router has %v", app)
	}
	a.f.mu.Unlock()
	a.set("environment", "") // A login that sees both.
	a.set("yaml", seen)
	a.plan(a.config("One", "  auto_update = true\n")).does()
	a.plan(a.config("Two", "  auto_update = true\n")).does("replace "+appOfTest).warns(appOfTest, appReplaced)
}

// No update writes the YAML text: a login that does not see it cannot tell that somebody has changed it on the router, and
// the text of the state would delete the data of that app.
func TestAppUpdateWithoutText(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	a := newTestApp(t)
	a.apply(a.config("One", "")).does("create " + appOfTest)
	first := a.id()
	a.set("yaml", hiddenSecret)
	a.apply(a.config("One", "  auto_update = true\n  environment = [\"web:ONE=1\"]\n")).does("update " + appOfTest)
	a.plan(a.config("Two", "  environment = [\"web:ONE=1\"]\n")).does("replace "+appOfTest).warns(appOfTest, appReplaced) // The state has the text, and it is another one.
	a.f.mu.Lock()
	defer a.f.mu.Unlock()
	if app := a.f.menus["/app"][0]; app[".id"] != first || app["yaml"] != hiddenSecret || app["environment"] != "web:ONE=1" || app["auto-update"] != "yes" {
		t.Errorf("the router has %v", app)
	}
}

// The new app cannot come before the old one is gone: RouterOS would call it t055-2.
func TestAppCreatedBeforeDestroy(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	a := newTestApp(t)
	a.apply(a.config("One", "")).does("create " + appOfTest)
	a.set("name", "t055")
	first := a.id()
	a.applyFails(a.config("Two", "  lifecycle {\n    create_before_destroy = true\n  }\n")).errors().refuses(appOfTest, "the router has another app with the name \"t055\"", "nothing was added", "create_before_destroy does not work")
	a.has(first, "One", "")
}

// A new app without the names of the others, and one without a text.
func TestAppCreateRefused(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	a := newTestApp(t)
	a.planFails("resource \"routeros_app\" \"test\" {}\n").byTerraform() // The schema: yaml is missing.
	a.breaks("/app")
	a.applyFails(a.config("One", "")).refuses(appOfTest, "nothing was added, as reading the names of the apps failed")
	if len(a.f.menus["/app"]) != 0 {
		t.Errorf("the router has %v", a.f.menus["/app"])
	}
}

// Terraform asks for the plan of a destroy only with this capability, and it can read it from either answer.
func TestPlanDestroyCapability(t *testing.T) {
	s := NewProviderServer()
	metadata, err := s.GetMetadata(t.Context(), &tfprotov5.GetMetadataRequest{})
	if err != nil || metadata.ServerCapabilities == nil || !metadata.ServerCapabilities.PlanDestroy {
		t.Errorf("GetMetadata: %v, %v", metadata, err)
	}
	provider, err := s.GetProviderSchema(t.Context(), &tfprotov5.GetProviderSchemaRequest{})
	if err != nil || provider.ServerCapabilities == nil || !provider.ServerCapabilities.PlanDestroy {
		t.Errorf("GetProviderSchema: %v", err)
	}
}

// A text from which RouterOS makes an app without containers never replaces one, and the error does not quote it.
func TestValidateAppYAML(t *testing.T) {
	const service = "services:\n  web:\n    image: a\n    environment:\n      PASSWORD: "
	for name, tt := range map[string]struct{ text, want string }{
		"an app":            {"name: one\n" + service + "secret-1\n", ""},
		"in JSON":           {`{"name":"one","services":{"web":{"image":"a","ports":["80:80"]}}}`, ""},
		"with an anchor":    {"x: &x {image: a}\nservices:\n  web:\n    <<: *x\n", ""},
		"nothing":           {"", "yaml has no services"},
		"no services":       {"name: secret-1\n", "yaml has no services"},
		"empty services":    {"services: {}\n", "yaml has no services"},
		"no image":          {"services:\n  web:\n    command: secret-1\n", "yaml has no image for one of its services"},
		"an empty image":    {"services:\n  web:\n    image: \"\"\n", "yaml has no image for one of its services"},
		"one of two":        {"services:\n  a:\n    image: a\n  b:\n    command: b\n", "yaml has no image for one of its services"},
		"an open list":      {"name: [secret-1\nservices", "yaml is not the YAML text of an app, see line "},
		"an unknown anchor": {service + "*secret-1\n", "yaml is not the YAML text of an app"},
		"a word":            {"secret-1", "yaml is not the YAML text of an app, see line 1"},
		"services as words": {"services: secret-1\n", "yaml is not the YAML text of an app, see line 1"},
	} {
		t.Run(name, func(t *testing.T) {
			_, errs := validateAppYAML(tt.text, "yaml")
			got := fmt.Sprint(errors.Join(errs...))
			if tt.want == "" && len(errs) > 0 || !strings.Contains(got, tt.want) || strings.Contains(got, "secret-1") {
				t.Errorf("%s, want %q", got, tt.want)
			}
		})
	}
}

// The names that the router has are asked before the add, and a name that RouterOS makes is no question. RouterOS takes a
// name as it is written, also one that YAML would read as another value (7.25.3).
func TestAppNameFree(t *testing.T) {
	staticTestSetVersion(t)
	for name, tt := range map[string]struct {
		text  string
		fail  error
		taken bool
	}{
		"free":          {text: "name: two\n"},
		"another case":  {text: "name: One\n"}, // RouterOS has both.
		"taken":         {text: "name: one\n", taken: true},
		"no name":       {text: "services: {}\n"},
		"an empty name": {text: "name:\n"},
		"a list":        {text: "name: [one]\n"},
	} {
		t.Run(name, func(t *testing.T) {
			c := &staticTestClient{items: []MikrotikItem{{".id": "*1", "name": "one"}, {".id": "*2", "name": ""}}}
			if err := appNameFree(tt.text, "/app", c); (err != nil) != tt.taken || len(c.writes) != 0 {
				t.Errorf("error %v, writes %v", err, c.writes)
			}
		})
	}
}

func TestAppNameAsWritten(t *testing.T) {
	for _, name := range []string{"12", "1.10", "0123", "1e3", "0x10", "1_000", "True", "null", "~", "2026-12-26", "a b"} {
		for _, text := range []string{name, "'" + name + "'", name + " # a comment"} {
			if err := appNameTaken("name: "+text+"\n", "*1", []MikrotikItem{{".id": "*2", "name": name}}); err == nil {
				t.Errorf("name: %s is not the one of the app %s", text, name)
			}
		}
	}
}

// testAppWrites compares the environment and disabled of each write.
func testAppWrites(t *testing.T, c *staticTestClient, want []MikrotikItem) {
	t.Helper()
	var got []MikrotikItem
	for _, w := range c.writes {
		item := MikrotikItem{}
		for _, field := range []string{"environment", "disabled"} {
			if v, ok := w.item[field]; ok {
				item[field] = v
			}
		}
		got = append(got, item)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("sent %v, want %v", got, want)
	}
}
