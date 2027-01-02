package routeros

import (
	"os"
	"regexp"
	"strings"
	"testing"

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

// A state of release 2.24 has the value under the old name. The first read puts it under the new one.
func TestDigitNamesOfOldState(t *testing.T) {
	for resource, tt := range map[string]struct{ base, line, old, name, menu, field, value string }{
		"routeros_wifi_interworking": {"name = \"a\"", `three_gpp_info = ["260/01"]`, "3gpp_info", "three_gpp_info", "/interface/wifi/interworking", "3gpp-info", "260/01"},
		"routeros_ipv6_nd_prefix": {"prefix = \"2001:db8::/64\"\ninterface = \"ether1\"", `six_to_four_interface = "ether2"`, "6to4_interface", "six_to_four_interface",
			"/ipv6/nd/prefix", "6to4-interface", "ether2"},
	} {
		t.Run(resource, func(t *testing.T) {
			if !testInFakeProcess(t) {
				return
			}
			f := testFakeRouter(t, &lifecycleRun{})
			tf := newTerraformCLI(t)
			test := resource + ".test"
			config := func(line string) string {
				return "resource \"" + resource + "\" \"test\" {\n" + tt.base + "\n" + line + "\n}\n"
			}
			tf.apply(config(tt.line)).does("create " + test)
			f.mu.Lock()
			if got := f.menus[tt.menu][0][tt.field]; got != tt.value {
				t.Errorf("the router has %s = %q, want %q", tt.field, got, tt.value)
			}
			f.mu.Unlock()
			state, err := os.ReadFile(tf.stateFile())
			if err != nil {
				t.Fatal(err)
			}
			old := strings.ReplaceAll(string(state), `"`+tt.name+`"`, `"`+tt.old+`"`)
			if old == string(state) {
				t.Fatalf("the state has no %s", tt.name)
			}
			if err := os.WriteFile(tf.stateFile(), []byte(old), 0o600); err != nil {
				t.Fatal(err)
			}
			tf.plan(config(tt.line)).quiet().does()
			tf.refresh(config(tt.line))
			if got := asJSON(tf.resource(test).AttributeValues[tt.name]); !strings.Contains(got, tt.value) {
				t.Errorf("the state has %s = %s, want %s", tt.name, got, tt.value)
			}
			tf.plan(config(tt.line)).quiet().does()
		})
	}
}
