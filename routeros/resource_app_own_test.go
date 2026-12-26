package routeros

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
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

func TestUpdateApp(t *testing.T) {
	staticTestSetVersion(t)
	key := fmt.Sprintf("environment.%d", schema.HashSchema(SecretListElem())("web:ONE=1"))
	before := map[string]string{"yaml": "name: one\n", "environment.#": "1", key: "web:ONE=1"}
	for name, tt := range map[string]struct {
		yaml, environment string
		want              []MikrotikItem
	}{
		"both":           {"name: one\ndescr: One\n", "web:TWO=2", []MikrotikItem{{"environment": "web:TWO=2"}, {"environment": "web:TWO=2"}}},
		"environment":    {"name: one\n", "web:TWO=2", []MikrotikItem{{"environment": "web:TWO=2"}}},
		"no environment": {"name: one\ndescr: One\n", "", []MikrotikItem{{}}},
		"by hand":        {"name: one\ndescr: One\n", "by hand", []MikrotikItem{{}, {"environment": "web:THREE=3"}}},
	} {
		t.Run(name, func(t *testing.T) {
			c := &staticTestClient{items: []MikrotikItem{{".id": "*1", "name": "one", "yaml": tt.yaml, "environment": tt.environment}}}
			values, state := map[string]cty.Value{"yaml": cty.StringVal(tt.yaml)}, maps.Clone(before)
			switch tt.environment {
			case "by hand": // since the last read, so that the state does not have it
				c.items[0]["environment"] = "web:THREE=3"
				state = map[string]string{"yaml": before["yaml"]}
			case "":
				state = map[string]string{"yaml": before["yaml"]}
			default:
				values["environment"] = cty.SetVal([]cty.Value{cty.StringVal(tt.environment)})
			}
			if _, diags := staticTestApply(t, ResourceApp(), state, values, c); diags.HasError() {
				t.Fatal(diags)
			}
			testAppWrites(t, c, tt.want)
		})
	}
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
