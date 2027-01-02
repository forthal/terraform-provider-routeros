package routeros

import (
	"encoding/base64"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// HCL takes no name that begins with a digit, so nobody could write such an attribute but in .tf.json.
func TestAttributeNamesBeginWithLetter(t *testing.T) {
	name := regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	var walk func(string, map[string]*schema.Schema)
	walk = func(path string, s map[string]*schema.Schema) {
		for attr, a := range s {
			if strings.HasPrefix(attr, "___") {
				continue // The data of the resource for the provider, which is not in its schema.
			}
			if !name.MatchString(attr) {
				t.Errorf("%s.%s: write the digit as a word, and give the name of RouterOS in rename or MetaTransformSet", path, attr)
			}
			if block, ok := a.Elem.(*schema.Resource); ok {
				walk(path+"."+attr, block.Schema)
			}
		}
	}
	p := Provider()
	walk("provider", p.Schema)
	for name, r := range p.ResourcesMap {
		walk(name, r.Schema)
	}
	for name, r := range p.DataSourcesMap {
		walk("data."+name, r.Schema)
	}
}

// A state of release 2.24 has the old names, also in its private data (recordKey and hiddenKey). Nothing changes for who
// writes the new one, and a line that is removed is a removal as with any other attribute.
func TestDigitNamesOfOldState(t *testing.T) {
	for resource, tt := range map[string]struct {
		base, lines, menu string
		names             map[string]string // old by new
		router            map[string]string
		removal           planned // nil for one that stays on the router
	}{
		"routeros_wifi_interworking": {
			base: `name = "a"`, lines: "three_gpp_info = [\"260/01\"]\nthree_gpp_info_raw = \"0102030400\"", menu: "/interface/wifi/interworking",
			names:   map[string]string{"three_gpp_info": "3gpp_info", "three_gpp_info_raw": "3gpp_info_raw"},
			router:  map[string]string{"3gpp-info": "260/01", "3gpp-info-raw": "0102030400"},
			removal: planned{"three_gpp_info": {[]any{"260/01"}, nil}, "three_gpp_info_raw": {"0102030400", nil}},
		},
		"routeros_ipv6_nd_prefix": {
			base: "prefix = \"0:0:0:1::/64\"\ninterface = \"ether1\"", lines: `six_to_four_interface = "ether2"`, menu: "/ipv6/nd/prefix",
			names:  map[string]string{"six_to_four_interface": "6to4_interface"},
			router: map[string]string{"6to4-interface": "ether2"},
		},
	} {
		for _, removed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/removed=%v", resource, removed), func(t *testing.T) {
				if !testInFakeProcess(t) {
					return
				}
				f := testFakeRouter(t, &lifecycleRun{})
				tf := newTerraformCLI(t)
				test := resource + ".test"
				config := func(lines string) string {
					return "resource \"" + resource + "\" \"test\" {\n" + tt.base + "\n" + lines + "\n}\n"
				}
				onRouter := func(want map[string]string) {
					t.Helper()
					f.mu.Lock()
					defer f.mu.Unlock()
					for field := range tt.router {
						if got := f.menus[tt.menu][0][field]; got != want[field] {
							t.Errorf("the router has %s = %q, want %q", field, got, want[field])
						}
					}
				}
				tf.apply(config(tt.lines)).does("create " + test)
				onRouter(tt.router)
				withOldNames(t, tf.stateFile(), tt.names)

				switch {
				case !removed:
					tf.plan(config(tt.lines)).quiet().does()
					tf.refresh(config(tt.lines))
					state := tf.resource(test).AttributeValues
					for name := range tt.names {
						if state[name] == nil {
							t.Errorf("the state has no %s: %v", name, state)
						}
					}
					tf.plan(config(tt.lines)).quiet().does()
				case tt.removal == nil:
					tf.plan(config("")).quiet().does()
				default:
					tf.plan(config("")).does("update "+test).changes(test, tt.removal)
					tf.apply(config(""))
					onRouter(nil)
					tf.plan(config("")).quiet().does()
				}
			})
		}
	}
}

// withOldNames writes the old names into the state, and into the private data of its resources, which is in base64.
func withOldNames(t *testing.T, file string, names map[string]string) {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	rename := func(text string) string {
		for now, old := range names {
			renamed := strings.ReplaceAll(text, `"`+now+`"`, `"`+old+`"`)
			if renamed == text {
				t.Fatalf("no %s in %s", now, text)
			}
			text = renamed
		}
		return text
	}
	state := regexp.MustCompile(`"private": ?"([^"]+)"`).ReplaceAllStringFunc(string(b), func(line string) string {
		private, err := base64.StdEncoding.DecodeString(strings.Split(line, `"`)[3])
		if err != nil {
			t.Fatal(err)
		}
		return `"private": "` + base64.StdEncoding.EncodeToString([]byte(rename(string(private)))) + `"`
	})
	if state == string(b) {
		t.Fatal("the state has no private data")
	}
	if err := os.WriteFile(file, []byte(rename(state)), 0o600); err != nil {
		t.Fatal(err)
	}
}

// An apply of release 2.24 that failed can have an old name in unreadKey, too.
func TestDigitNamesOfOldPrivateData(t *testing.T) {
	old := []byte(`{"configured":["3gpp_info","name"],"configured_hidden":{"6to4_interface":null},"schema_version":"1"}`)
	if names, ok := configured(old); !ok || !slices.Equal(names, []string{"three_gpp_info", "name"}) {
		t.Errorf("configured: %v", names)
	}
	if hidden := recordedHidden(old); len(hidden) != 1 || !slices.Contains(slices.Collect(maps.Keys(hidden)), "six_to_four_interface") {
		t.Errorf("hidden: %v", hidden)
	}

	r := ResourceIpv6NdPrefix()
	typ := r.CoreConfigSchema().ImpliedType()
	left := leftOutResource{stateType: typ, hidden: []string{"six_to_four_interface"}, schema: r.Schema}
	now := map[string]cty.Value{}
	for name, ty := range typ.AttributeTypes() {
		now[name] = cty.NullVal(ty)
	}
	now["six_to_four_interface"] = cty.StringVal("ether2")
	hidden := map[string]*bool{}
	left.settled([]byte(`{"unread":{"6to4_interface":"ether2"}}`), hidden, cty.ObjectVal(now))
	if _, ok := hidden["six_to_four_interface"]; !ok {
		t.Error("an apply that failed: the line is not recorded")
	}

	for name, r := range Provider().ResourcesMap {
		for old := range renamedAttributes {
			if _, ok := r.Schema[old]; ok {
				t.Errorf("%s has the attribute %s, which renamedAttributes takes for another one", name, old)
			}
		}
	}
}
