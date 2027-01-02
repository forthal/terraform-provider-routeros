package routeros

import "testing"

// The entry that RouterOS has from the start says so in builtin. An import reads it, and a removed disabled = true turns on
// only an entry that somebody added.
func TestMplsInterfaceBuiltin(t *testing.T) {
	for builtin, does := range map[string][]string{"true": nil, "false": {"update routeros_mpls_interface.test"}} {
		t.Run(builtin, func(t *testing.T) {
			if !testInFakeProcess(t) {
				return
			}
			f := testFakeRouter(t, &lifecycleRun{})
			f.menus["/mpls/interface"] = []MikrotikItem{{".id": "*1", "builtin": builtin, "disabled": "true", "interface": "all"}}
			config := func(line string) string {
				return "import {\n  to = routeros_mpls_interface.test\n  id = \"*1\"\n}\n" +
					"resource \"routeros_mpls_interface\" \"test\" {\n  interface = \"all\"\n  comment = \"a\"\n" + line + "}\n"
			}
			tf := newTerraformCLI(t)
			tf.apply(config("  disabled = true\n")).does("update routeros_mpls_interface.test") // The comment: an apply records the line.
			if got := tf.resource("routeros_mpls_interface.test").AttributeValues["builtin"]; got != (builtin == "true") {
				t.Errorf("builtin of the imported entry is %v, want %s", got, builtin)
			}
			tf.plan(config("")).does(does...)
		})
	}
}
