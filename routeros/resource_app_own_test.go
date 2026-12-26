package routeros

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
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
	testTerraform
	f *fakeRouter
}

func (a testApp) config(descr, more string) string {
	return fmt.Sprintf("resource \"routeros_app\" \"test\" {\n  yaml = \""+testAppText+"\"\n%s}\n", descr, more)
}

func (a testApp) want(config, command string, want ...string) {
	a.t.Helper()
	a.contains(a.run(NewProviderServer, config, command), append(want, "!by-hand")...)
}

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

func (a testApp) id() string {
	a.f.mu.Lock()
	defer a.f.mu.Unlock()
	return a.f.menus["/app"][0][".id"]
}

func newTestApp(t *testing.T) testApp {
	return testApp{testTerraform{t, t.TempDir()}, testFakeRouter(t, &lifecycleRun{lifecycle: lifecycleApp})}
}

const appReplaced, appDestroyed = "Replacing this routeros_app deletes its data", "Destroying this routeros_app deletes its data"

// A new YAML text replaces the app, and the plan says what that and a destroy delete.
func TestAppReplaced(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	a := newTestApp(t)
	environment := "  environment = [\"web:ONE=%d\"]\n"
	one := fmt.Sprintf(environment, 1)
	a.want(a.config("One", one), "apply -auto-approve", "1 added", "!Warning")
	a.set("name", "t055")
	first := a.id()
	a.want(a.config("One", one), "plan", "No changes", "!Warning")
	a.want(a.config("One", fmt.Sprintf(environment, 2)), "apply -auto-approve", "1 changed", "!Warning")
	a.has(first, "One", "web:ONE=2")
	a.want(a.config("Two", one+"  lifecycle {\n    prevent_destroy = true\n  }\n"), "!plan", "Instance cannot be destroyed")
	a.want(a.config("Two", one), "plan", "must be replaced", "# forces replacement", appReplaced, "the directory apps/t055 on", "prevent_destroy", "!"+appDestroyed)
	a.want(a.config("Two", one), "apply -auto-approve", "1 added, 0 changed, 1 destroyed", appReplaced)
	a.has("", "Two", "web:ONE=1")
	if a.id() == first {
		t.Error("the app was changed in place")
	}
	second := a.id()
	a.want(strings.Replace(a.config("Three", one), "image:", "picture:", 1), "!apply -auto-approve", "yaml has no image for one of its services", "!1 added")
	a.has(second, "Two", "web:ONE=1")
	a.set("name", "t055")
	a.want(a.config("Two", one), "plan -destroy", "1 to destroy", appDestroyed, "the directory apps/t055 on", "!"+appReplaced)
	a.want("", "plan", "1 to destroy", appDestroyed)
	a.want(a.config("Two", one), "destroy -auto-approve -refresh=false", "1 destroyed", appDestroyed)
}

// The capability that the warning needs changes no plan of another resource.
func TestDestroyPlanOfOthers(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	a := newTestApp(t)
	const pool = "resource \"routeros_ip_pool\" \"test\" {\n  name = \"%s\"\n  ranges = [\"192.0.2.1-192.0.2.9\"]\n}\n"
	a.want(fmt.Sprintf(pool, "one"), "apply -auto-approve", "1 added")
	a.want(fmt.Sprintf(pool, "two"), "apply -auto-approve", "1 added, 0 changed, 1 destroyed", "!Warning")
	a.want(fmt.Sprintf(pool, "two"), "plan -destroy", "1 to destroy", "!Warning")
	a.want("", "apply -auto-approve", "1 destroyed", "!Warning")
}

// An environment that only the router has would go with the old app: the plan is refused.
func TestAppReplacedEnvironment(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	a := newTestApp(t)
	const refused = "the new one would not have the environment that this one has on the router"
	unknown := "resource \"terraform_data\" \"new\" {\n  input = \"Two\"\n}\n" + a.config("${terraform_data.new.output}", "%s")
	a.want(a.config("One", ""), "apply -auto-approve", "1 added")
	first := a.id()
	for _, hand := range []string{"web:ONE=by-hand", hiddenSecret} {
		a.set("environment", hand)
		a.want(a.config("One", ""), "plan", "No changes")
		a.want(a.config("Two", ""), "!plan", refused, "Write it into environment")
		a.want(a.config("Two", ""), "!apply -auto-approve", refused)
		a.want(fmt.Sprintf(unknown, ""), "!plan", refused)
		a.want(fmt.Sprintf(unknown, "  environment = [\"web:ONE=1\"]\n"), "plan", "must be replaced")
		a.want(a.config("Two", "  environment = []\n"), "plan", "must be replaced")
		a.has(first, "One", hand)
	}
	a.set("environment", "")
	a.want(fmt.Sprintf(unknown, ""), "plan", "must be replaced")
	a.set("environment", "web:ONE=by-hand")
	a.want(a.config("Two", "  environment = [\"web:ONE=1\"]\n"), "apply -auto-approve", "1 added, 0 changed, 1 destroyed")
	a.has("", "Two", "web:ONE=1")
	a.want(a.config("Three", ""), "apply -auto-approve", "1 added, 0 changed, 1 destroyed", "- environment") // It was in the configuration.
	a.has("", "Three", "")
	a.want(a.config("Four", "  environment = []\n"), "apply -auto-approve", "1 added, 0 changed, 1 destroyed")
	a.want(a.config("Four", "  environment = []\n"), "plan", "No changes")
}

// The new app cannot come before the old one is gone: RouterOS would call it t055-2.
func TestAppCreatedBeforeDestroy(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	a := newTestApp(t)
	a.want(a.config("One", ""), "apply -auto-approve", "1 added")
	a.set("name", "t055")
	first := a.id()
	a.want(a.config("Two", "  lifecycle {\n    create_before_destroy = true\n  }\n"), "!apply -auto-approve",
		"the router has an app with the name \"t055\" already", "nothing was added", "create_before_destroy does not work")
	a.has(first, "One", "")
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

// The names that the router has are asked before the add, and a name that RouterOS makes is no question.
func TestAppNameFree(t *testing.T) {
	staticTestSetVersion(t)
	for name, tt := range map[string]struct {
		text  string
		fail  error
		taken bool
	}{
		"free":         {text: "name: two\n"},
		"another case": {text: "name: One\n"}, // RouterOS has both.
		"taken":        {text: "name: one\n", taken: true},
		"no name":      {text: "services: {}\n"},
		"a number":     {text: "name: 12\n", taken: true},
	} {
		t.Run(name, func(t *testing.T) {
			c := &staticTestClient{items: []MikrotikItem{{".id": "*1", "name": "one"}, {".id": "*2", "name": "12"}}}
			if err := appNameFree(tt.text, "/app", c); (err != nil) != tt.taken || len(c.writes) != 0 {
				t.Errorf("error %v, writes %v", err, c.writes)
			}
		})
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
