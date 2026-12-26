package routeros

import (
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
			return []MikrotikItem{{".id": "*1", "name": "one", "yaml": one, "environment": tt.router}}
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
		t.Run(name+", and the environment is refused", func(t *testing.T) {
			c := &refusingClient{staticTestClient{items: router()}, func(item MikrotikItem) bool { return item["yaml"] == "" }}
			_, diags := testApplyWith(t, ResourceApp(), maps.Clone(state), maps.Clone(tt.values), c)
			if !diags.HasError() || !strings.Contains(diags[0].Summary, "was not turned on") || strings.Contains(diags[0].Summary, "THREE") {
				t.Errorf("the error is %v", diags)
			}
			testAppWrites(t, &c.staticTestClient, tt.want[:2])
		})
	}
}

// refusingClient refuses some writes.
type refusingClient struct {
	staticTestClient
	refuses func(item MikrotikItem) bool
}

func (c *refusingClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	if err := c.staticTestClient.SendRequest(method, url, item, result); err != nil || method == crudRead || !c.refuses(item) {
		return err
	}
	return errors.New("failure: refused")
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
