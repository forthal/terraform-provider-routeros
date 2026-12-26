package routeros

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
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
				warned := slices.ContainsFunc(diags, func(d diag.Diagnostic) bool {
					return d.Severity == diag.Warning && strings.Contains(d.Detail, "the directory apps/one ")
				})
				if removed := tt.fail == nil && len(tt.items) > 0; warned != removed {
					t.Errorf("the warning about the data: %v, removed: %v", diags, removed)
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
	added := []MikrotikItem{{".id": "*1", "name": "one", "disabled": "true", "environment": "web:ONE=1"}}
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

// A new YAML text clears the environment, so both come before what turns the app on.
func TestUpdateApp(t *testing.T) {
	staticTestSetVersion(t)
	const one, two = "name: one\n", "name: one\ndescr: One\n"
	const key, hand = "web:TWO=2", "web:THREE=3" // of the configuration, and only on the router
	set := cty.SetVal([]cty.Value{cty.StringVal(key)})
	type values = map[string]cty.Value
	for name, tt := range map[string]struct {
		on     bool // before the update
		state  string
		router string // the environment that the router has
		values values
		want   []MikrotikItem // of each write, what it has of these three
	}{
		"both": {true, "web:ONE=1", "web:ONE=1", values{"yaml": cty.StringVal(two), "environment": set},
			[]MikrotikItem{{"yaml": two}, {"environment": key}, {"yaml": two, "environment": key}}},
		"environment": {true, "web:ONE=1", "web:ONE=1", values{"yaml": cty.StringVal(one), "environment": set},
			[]MikrotikItem{{"yaml": one, "environment": key}}},
		"no environment": {true, "", "", values{"yaml": cty.StringVal(two)}, []MikrotikItem{{"yaml": two}}},
		"by hand": {true, "", hand, values{"yaml": cty.StringVal(two)},
			[]MikrotikItem{{"yaml": two}, {"environment": hand}, {"yaml": two}}},
		"removed with a new text": {true, "web:ONE=1", "web:ONE=1", values{"yaml": cty.StringVal(two)},
			[]MikrotikItem{{"yaml": two, "environment": ""}}},
		"turned on": {false, "web:ONE=1", "web:ONE=1", values{"yaml": cty.StringVal(two), "environment": set, "disabled": cty.False},
			[]MikrotikItem{{"yaml": two}, {"environment": key}, {"yaml": two, "environment": key, "disabled": "no"}}},
		"turned on, by hand": {false, "", hand, values{"yaml": cty.StringVal(two), "disabled": cty.False},
			[]MikrotikItem{{"yaml": two}, {"environment": hand}, {"yaml": two, "disabled": "no"}}},
		"turned off": {true, "web:ONE=1", "web:ONE=1", values{"yaml": cty.StringVal(two), "environment": set, "disabled": cty.True},
			[]MikrotikItem{{"yaml": two, "disabled": "yes"}, {"environment": key}, {"yaml": two, "environment": key, "disabled": "yes"}}},
	} {
		state := map[string]string{"yaml": one, "disabled": strconv.FormatBool(!tt.on)}
		if tt.state != "" {
			state["environment.#"] = "1"
			state[fmt.Sprintf("environment.%d", schema.HashSchema(SecretListElem())(tt.state))] = tt.state
		}
		router := func() []MikrotikItem {
			return []MikrotikItem{{".id": "*1", "name": "one", "yaml": one, "environment": tt.router, "disabled": strconv.FormatBool(!tt.on)}}
		}
		t.Run(name, func(t *testing.T) {
			c := &staticTestClient{items: router()}
			if _, diags := staticTestApply(t, ResourceApp(), maps.Clone(state), maps.Clone(tt.values), c); diags.HasError() {
				t.Fatal(diags)
			}
			testAppWrites(t, c, tt.want)
		})
		if len(tt.want) < 3 {
			continue
		}
		// The old text and environment go back, and the error says what the app is like then.
		off, on := "It was off, and stays off.", ""
		if tt.on {
			off, on = "", "It is on, as before."
		}
		if tt.values["disabled"] == cty.True {
			off, on = "It is off now, as the configuration says.", ""
		}
		back := []MikrotikItem{{"yaml": one}, {"environment": tt.router}}
		for _, refused := range []struct {
			name   string
			writes func(n int, item MikrotikItem) bool // the refused ones; n counts from 1
			want   []MikrotikItem
			says   string
		}{
			{"the environment is refused", func(n int, _ MikrotikItem) bool { return n == 2 }, back, "has its old YAML text and environment again. " + off + on},
			{"the old text, too", func(n int, _ MikrotikItem) bool { return n > 1 }, back[:1],
				"has none now, as the old one could not be put back. " + cmp.Or(off, "It is on, and runs without it.") + " Write the environment into the configuration"},
			{"the old environment, too", func(_ int, item MikrotikItem) bool { return item["yaml"] == "" }, back,
				"has none now, as the old one could not be put back. " + cmp.Or(off, "It is on, and runs without it.") + " Write the environment into the configuration"},
		} {
			t.Run(name+", and refused: "+refused.name, func(t *testing.T) {
				c := &refusingClient{staticTestClient: staticTestClient{items: router()}, refuses: refused.writes}
				_, diags := testApplyWith(t, ResourceApp(), maps.Clone(state), maps.Clone(tt.values), c)
				if !diags.HasError() || !strings.Contains(diags[0].Summary, refused.says) || strings.Contains(diags[0].Summary, "web:") {
					t.Errorf("the error is %v, want %q", diags, refused.says)
				}
				testAppWrites(t, &c.staticTestClient, slices.Concat(tt.want[:2], refused.want))
			})
		}
	}
}

// Asterisks do not go back to the router as the old environment.
func TestUpdateAppHiddenOldEnvironment(t *testing.T) {
	staticTestSetVersion(t)
	c := &refusingClient{staticTestClient: staticTestClient{items: []MikrotikItem{{".id": "*1", "name": "one", "yaml": "name: one\n",
		"environment": hiddenSecret, "disabled": "true"}}}, refuses: func(n int, _ MikrotikItem) bool { return n == 2 }}
	_, diags := testApplyWith(t, ResourceApp(), map[string]string{"yaml": "name: one\n"}, map[string]cty.Value{
		"yaml": cty.StringVal("name: one\ndescr: One\n"), "environment": cty.SetVal([]cty.Value{cty.StringVal("web:ONE=1")})}, c)
	if !diags.HasError() || !strings.Contains(diags[0].Summary, "may not see the old environment") || len(c.writes) != 2 {
		t.Errorf("%v after %v", diags, c.writes)
	}
}

// Nor as the old YAML text, although the environment is visible.
func TestUpdateAppHiddenOldText(t *testing.T) {
	staticTestSetVersion(t)
	c := &refusingClient{staticTestClient: staticTestClient{items: []MikrotikItem{{".id": "*1", "name": "one", "yaml": hiddenSecret,
		"environment": "web:THREE=3", "disabled": "true"}}}, refuses: func(n int, _ MikrotikItem) bool { return n == 2 }}
	_, diags := testApplyWith(t, ResourceApp(), map[string]string{"yaml": "name: one\n"}, map[string]cty.Value{"yaml": cty.StringVal("name: one\ndescr: One\n")}, c)
	if !diags.HasError() || !strings.Contains(diags[0].Summary, "may not see the old yaml") || len(c.writes) != 2 {
		t.Errorf("%v after %v", diags, c.writes)
	}
}

// The write of the new YAML text ends with an error. Where RouterOS took it, the old text and environment go back, and
// where it did not, nothing else is written.
func TestUpdateAppTextLost(t *testing.T) {
	staticTestSetVersion(t)
	const one, two, hand = "name: one\n", "name: one\ndescr: One\n", "web:THREE=3"
	first, back := MikrotikItem{"yaml": two}, []MikrotikItem{{"yaml": one}, {"environment": hand}}
	const taken = "RouterOS took the new YAML text of the app, which clears its environment, although the write ended with an error, "
	for name, tt := range map[string]struct {
		yaml, environment, disabled string // on the router
		off                         bool   // the configuration turns the app off
		after                       MikrotikItem
		gone                        bool
		failRead                    error
		want                        []MikrotikItem
		says                        string
	}{
		"taken, off": {one, hand, "true", false, MikrotikItem{"yaml": two, "environment": ""}, false, nil, slices.Concat([]MikrotikItem{first}, back),
			taken + "so the app has its old YAML text and environment again. It was off, and stays off. Nothing else was changed: "},
		"taken, on": {one, hand, "false", false, MikrotikItem{"yaml": two, "environment": ""}, false, nil, slices.Concat([]MikrotikItem{first}, back),
			"environment again. It is on, as before."},
		"taken, turned off": {one, hand, "false", true, MikrotikItem{"yaml": two, "environment": "", "disabled": "true"}, false, nil,
			slices.Concat([]MikrotikItem{{"yaml": two, "disabled": "yes"}}, back), "environment again. It is off now, as the configuration says."},
		"refused": {one, hand, "true", false, nil, false, nil, []MikrotikItem{first}, "interrupted"},
		"gone":    {one, hand, "true", false, nil, true, nil, []MikrotikItem{first}, "interrupted"},
		"not read": {one, hand, "true", false, nil, false, errors.New("no answer"), []MikrotikItem{first},
			"it is not known whether RouterOS took the new YAML text"},
		"hidden, and taken": {hiddenSecret, hand, "true", false, MikrotikItem{"environment": ""}, false, nil, []MikrotikItem{first},
			taken + "and the app has none now, as the old one could not be put back. It was off, and stays off. Write the environment into the configuration"},
		"hidden, and refused": {hiddenSecret, hand, "true", false, nil, false, nil, []MikrotikItem{first}, "interrupted"},
	} {
		t.Run(name, func(t *testing.T) {
			item := MikrotikItem{".id": "*1", "name": "one", "yaml": tt.yaml, "environment": tt.environment, "disabled": tt.disabled}
			c := &refusingClient{staticTestClient: staticTestClient{items: []MikrotikItem{item}, gone: tt.gone, failRead: tt.failRead}}
			c.refuses = func(n int, _ MikrotikItem) bool {
				if n == 1 {
					c.items = []MikrotikItem{maps.Clone(item)}
					maps.Copy(c.items[0], tt.after)
				}
				return n == 1
			}
			values := map[string]cty.Value{"yaml": cty.StringVal(two)}
			if tt.off {
				values["disabled"] = cty.True
			}
			c.refusal = errors.New("interrupted")
			_, diags := testApplyWith(t, ResourceApp(), map[string]string{"yaml": one, "disabled": tt.disabled}, values, c)
			if !diags.HasError() || !strings.Contains(diags[0].Summary, "interrupted") || !strings.Contains(diags[0].Summary, tt.says) ||
				strings.Contains(diags[0].Summary, "web:") || strings.Contains(diags[0].Summary, "YAML text") != (tt.says != "interrupted") {
				t.Errorf("the error is %v, want %q", diags, tt.says)
			}
			testAppWrites(t, &c.staticTestClient, tt.want)
		})
	}
}

// After RouterOS refused the environment that only it has, or took the new text and nobody got the answer, the next apply still shows the new text, and turns the app on
// with the environment.
func TestAppAfterRefusedEnvironment(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const hand = "web:THREE=by-hand"
	f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycleApp})
	refuse, lost := true, false
	var on []string // the environment with each write that leaves the app on
	f.broken = func(_, path string, sent MikrotikItem) bool {
		f.down = lost && strings.Contains(sent["yaml"], "Two")
		if f.down {
			f.menus["/app"][0].set(MikrotikItem{"yaml": sent["yaml"], "environment": ""})
		}
		// The new text has no container web.
		delete(f.refuses, "environment="+hand)
		for _, app := range f.menus["/app"] {
			if refuse && strings.Contains(app["yaml"], "Two") {
				f.refuses["environment="+hand] = "failure: no such container"
			}
			if sent["disabled"] == "no" {
				on = append(on, app["environment"])
			}
		}
		return false
	}
	tf := testTerraform{t, t.TempDir()}
	run := func(command, descr string, disabled bool, want ...string) {
		t.Helper()
		config := fmt.Sprintf("resource \"routeros_app\" \"test\" {\n  yaml = \"name: t055\\ndescr: %s\\n\"\n  disabled = %v\n}\n", descr, disabled)
		tf.contains(tf.run(NewProviderServer, config, command), append(want, "!by-hand")...)
	}
	onRouter := func(descr, disabled string) {
		t.Helper()
		f.mu.Lock()
		defer f.mu.Unlock()
		if app := f.menus["/app"][0]; app["environment"] != hand || app["disabled"] != disabled || !strings.Contains(app["yaml"], descr) {
			t.Errorf("the router has %v, want descr: %s, the environment and disabled=%s", app, descr, disabled)
		}
	}
	run("apply -auto-approve", "One", true, "1 added")
	f.mu.Lock()
	f.menus["/app"][0]["environment"] = hand
	f.mu.Unlock()
	for range 2 {
		run("!apply -auto-approve", "Two", false, "has its old YAML text and environment again", "It was off, and stays off")
		onRouter("One", "yes")
	}
	run("plan", "Two", false, "1 to change", "~ yaml")
	f.mu.Lock()
	refuse, lost = false, true
	f.mu.Unlock()
	run("!apply -auto-approve", "Two", false, "although the write ended with an error", "has its old YAML text and environment again")
	onRouter("One", "yes")
	f.mu.Lock()
	lost = false
	f.mu.Unlock()
	run("apply -auto-approve", "Two", false, "1 changed")
	onRouter("Two", "no")
	if !slices.Equal(on, []string{hand}) {
		t.Errorf("the app was turned on with the environment %q", on)
	}
}

// refusingClient refuses some writes.
type refusingClient struct {
	staticTestClient
	refuses func(n int, item MikrotikItem) bool // the write with this number, from 1
	refusal error
}

func (c *refusingClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	if err := c.staticTestClient.SendRequest(method, url, item, result); err != nil || method == crudRead || !c.refuses(len(c.writes), item) {
		return err
	}
	return cmp.Or(c.refusal, errors.New("failure: refused"))
}

// testApplyWith applies a change with any client, also one of a router.
func testApplyWith(t *testing.T, r *schema.Resource, attributes map[string]string, values map[string]cty.Value, c Client) (*terraform.InstanceState, diag.Diagnostics) {
	t.Helper()
	state := &terraform.InstanceState{ID: "*1", Attributes: attributes}
	if id := attributes["id"]; id != "" {
		state.ID = id
	}
	diff, err := staticTestDiff(r, state, values)
	if err != nil || diff == nil {
		t.Fatalf("diff %v, error %v", diff, err)
	}
	diff.RawConfig = staticTestConfig(r, values)
	return r.Apply(t.Context(), state, diff, c)
}

// Without the policy sensitive the provider reads asterisks. It does not write them, and does not lose the environment either.
func TestUpdateAppHiddenEnvironment(t *testing.T) {
	staticTestSetVersion(t)
	c := &staticTestClient{items: []MikrotikItem{{".id": "*1", "name": "one", "yaml": "name: one\n", "environment": "*****"}}}
	_, diags := staticTestApply(t, ResourceApp(), map[string]string{"yaml": "name: one\n"},
		map[string]cty.Value{"yaml": cty.StringVal("name: one\ndescr: One\n")}, c)
	if !diags.HasError() || !strings.Contains(diags[0].Summary, "the policy sensitive") || len(c.writes) != 0 {
		t.Errorf("%v after %v", diags, c.writes)
	}
}

// testAppWrites compares the environment and disabled of each write, and the YAML text where want has one.
func testAppWrites(t *testing.T, c *staticTestClient, want []MikrotikItem) {
	t.Helper()
	fields := []string{"environment", "disabled"}
	if slices.ContainsFunc(want, func(item MikrotikItem) bool { _, ok := item["yaml"]; return ok }) {
		fields = append(fields, "yaml")
	}
	var got []MikrotikItem
	for _, w := range c.writes {
		item := MikrotikItem{}
		for _, field := range fields {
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
