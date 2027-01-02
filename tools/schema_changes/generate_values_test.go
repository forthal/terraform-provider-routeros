package main

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
	"gopkg.in/yaml.v3"
)

// testOf is the test that the generator writes for a resource of testdata with
// other keys, or the error.
func testOf(t *testing.T, resource, keys string) (string, error) {
	t.Helper()
	f := testFacts(t)
	g, err := f.generate(partWith(t, resource, keys))
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.testData(g)
	return strings.Join(strings.Fields(string(b)), " "), err
}

func TestTestValues(t *testing.T) {
	const alert, radius, pool = "routeros_ip_dhcp_server_alert", "routeros_radius", "routeros_ip_pool"
	for _, tt := range []struct {
		name, resource, keys string
		want                 []string
		gap                  string
	}{
		{"an object", alert, "test: {values: {interface: {object: /ip/vrf}}}", []string{
			`"interface": {ref{"routeros_ip_vrf.a.name", "lifecycle-vrf-a"}, ref{"routeros_ip_vrf.b.name", "lifecycle-vrf-b"}}`,
			`ownConfig{why: "VRFs, which the values refer to."`, `resource "routeros_interface_bridge" "vrf_b"`}, ""},
		{"objects of a list", alert, "test: {values: {interface: {object: /interface/bridge}, valid_server: {object: /ip/vrf}}}", []string{
			`{ref{"[routeros_ip_vrf.a.name]", "lifecycle-vrf-a"}, ref{"[routeros_ip_vrf.a.name, routeros_ip_vrf.b.name]", "lifecycle-vrf-a,lifecycle-vrf-b"}}`}, ""},
		{"an object in a list", alert, "test: {values: {interface: {object: /interface/bridge}, valid_server: [[x], [x, {object: /ip/vrf, item: b}]]}}", []string{
			`{[]string{"x"}, ref{"[\"x\", routeros_ip_vrf.b.name]", "x,lifecycle-vrf-b"}}`}, ""},
		{"an unknown object", alert, "test: {values: {interface: {object: /x}}}", nil, "test.values: interface: objects.yaml has no item a of /x"},
		{"an unknown item", alert, "test: {values: {interface: [{object: /ip/vrf}, {object: /ip/vrf, item: c}]}}", nil, "no item c of /ip/vrf"},
		{"an item that only one router has", alert, "test: {values: null}", nil, "two values for interface ({object: menu}"},

		{"two objects with names of their own", alert, "test: {values: {interface: {object: /interface/bridge}, valid_server: {object: /interface/list}}}", []string{
			`ref{"routeros_interface_bridge.a.name", "lifecycle-a"}`, `ref{"[routeros_interface_list.a.name]", "lifecycle-list-a"}`}, ""},
		{"a name twice", alert, `test: {values: {interface: {object: /interface/bridge}}, config: {why: A test., hcl: "resource \"routeros_interface_list\" \"x\" {\n  name = \"lifecycle-a\"\n}"}}`, nil,
			"test.config: routeros_interface_list.x and routeros_interface_bridge.a are both lifecycle-a"},

		{"not shown", alert, "not_shown: {on_alert: A test.}", []string{`notReported: why{ "A test.": {"on_alert"}, }`}, ""},

		{"a release", radius, `test: {values: {disabled: [true, true], certificate: {object: /certificate}}, from: [{release: "7.26", why: A test., values: {realm: [a, b]}}]}`,
			[]string{`from: []ownFrom{ {release: "7.26", why: "A test.", values: map[string]pair{ "realm": {"a", "b"}, }}, }`}, ""},
		{"no release", radius, `test: {from: [{release: new, why: A test., values: {realm: [a, b]}}]}`, nil, "test.from: entry 1 needs release, why and values"},
		{"a release, without a reason", radius, `test: {from: [{release: "7.26", values: {realm: [a, b]}}]}`, nil, "test.from: entry 1 needs"},
		{"a release, another argument", radius, `test: {from: [{release: "7.26", why: A test., values: {x: [a, b]}}]}`, nil, "test.from: x has no values"},
		{"another spelling", radius, `test: {spelled: {timeout: {as: 00:00:10, why: A test.}}}`,
			[]string{`spelled: map[string]ownSpelling{ "timeout": {as: "00:00:10", why: "A test."}, }`}, ""},
		{"another spelling, without a reason", radius, `test: {spelled: {timeout: {as: 1s}}}`, nil, "test.spelled: no reason for timeout"},
		{"a default after a value", radius, `test: {defaults: {timeout: {as: 1s, why: A test.}}}`, nil, "test.defaults: timeout: a removal is no unset"},
		{"a default, without a reason", radius, `test: {defaults: {timeout: {as: 1s}}}`, nil, "test.defaults: no reason for timeout"},
		{"another spelling, of another type", radius, `test: {spelled: {accounting_port: {as: x, why: A test.}}}`, nil, "test.spelled: accounting_port"},

		{"two kinds of addresses", radius, `test: {values: {disabled: [true, true], certificate: {object: /certificate}, address: ["2001:db8::1", "2001:db8::2"]}}`,
			nil, `test: address is "2001:db8::1" and src_address is "192.0.2.1"`},
		{"two kinds of addresses, apart", radius, `test: {apart: [{why: A test., with: {address: 192.0.2.1}, values: {src_address: ["2001:db8::1", "2001:db8::2"]}}]}`,
			nil, "test.apart: entry 1: address is"},
		{"apart keeps what is fixed", radius, `test: {apart: [{why: A test., with: {protocol: radsec}, values: {radsec_timeout: [4s, 5s]}}]}`,
			[]string{`var lifecycleRadiusApart1 = lifecycle{ resource: "routeros_radius", path: "/radius", values: map[string]pair{ "address": {"192.0.2.1", "192.0.2.1"}, "disabled": {true, true}, "protocol": {"radsec", "radsec"}, "radsec_timeout": {"4s", "5s"}, }, }`,
				`func TestAccRadiusTest_apart1(`}, ""},
		{"apart keeps what replaces it", pool, `test: {values: {next_pool: [none, none]}, fixed: {next_pool: A test.}, apart: [{why: A test., values: {comment: [a, b]}}]}`,
			[]string{`"name": {"lifecycle", "lifecycle"}`, `replaced: why{`}, ""},

		{"what replaces the item", alert, "replaced: {interface: A test.}\ntest: {values: {interface: {object: /interface/bridge}}}",
			[]string{`replaced: why{ "A test.": {"interface"}, }`}, ""},
		{"no import", radius, `extra: [{kind: old, set: Importer, to: "", why: A test.}]`,
			[]string{`skip: map[lifecycleStep]string{ "import": "A test.", "import by name": "A test.", }`}, ""},
		{"an import by the ID alone", radius, `extra: [{kind: old, set: Importer, to: "&schema.ResourceImporter{StateContext: schema.ImportStatePassthroughContext}", why: A test.}]`,
			[]string{`skip: map[lifecycleStep]string{ "import by name": "A test.", }`}, ""},
		{"one that add refuses to go without, in an old resource, is untested", alert,
			"existing: true\nattributes: {interface: {description: A test., list: false, habits: [optional]}}\n" +
				"removal: {keep: [alert_timeout, disabled, interface]}\ntest: {values: null, untested: {interface: A test.}}",
			nil, "test.values: interface needs values: " + refusedWithout},
		{"a required one is untested", alert, "test: {values: null, untested: {interface: A test.}}", nil, "gap: test.values: a value of interface, which is required"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src, err := testOf(t, tt.resource, tt.keys)
			if tt.gap != "" {
				if err == nil || !strings.Contains(err.Error(), tt.gap) {
					t.Fatalf("want %q, got %v", tt.gap, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range tt.want {
				if !strings.Contains(src, w) {
					t.Errorf("no %s in\n%s", w, src)
				}
			}
		})
	}
}

// RouterOS adds no rule with action=jump that lacks its target.
func TestNeededBy(t *testing.T) {
	o := &ownPart{Resource: "x"}
	const why = "RouterOS refuses action = jump without it"
	for name, tt := range map[string]struct {
		values          stepValues
		fixed, required map[string]string
		want            map[string]string
		err             string
	}{
		"another action":      {values: stepValues{"action": {`"accept"`}}},
		"two targets":         {values: stepValues{"action": {`"jump"`}, "jump_target": {`"a"`, `"b"`}}, want: map[string]string{"jump_target": why}},
		"one target":          {values: stepValues{"action": {`"jump"`}, "jump_target": {`"a"`}}, fixed: map[string]string{"jump_target": "x"}},
		"required anyway":     {values: stepValues{"action": {`"jump"`}, "jump_target": {`"a"`, `"b"`}}, required: map[string]string{"jump_target": "x"}, want: map[string]string{"jump_target": "x"}},
		"required, one value": {values: stepValues{"tunnel_id": {"13"}}, fixed: map[string]string{"tunnel_id": "x"}, required: map[string]string{"tunnel_id": "y"}, want: map[string]string{}},
		"no target":           {values: stepValues{"action": {`"jump"`}}, err: "x: here: RouterOS refuses action = jump without jump_target"},
		"the second action":   {values: stepValues{"action": {`"accept"`, `"jump"`}}, err: "without jump_target"},
	} {
		got, err := o.neededBy("here", tt.values, tt.fixed, tt.required)
		if tt.err != "" && (err == nil || !strings.Contains(err.Error(), tt.err)) || tt.err == "" && err != nil || !maps.Equal(got, tt.want) {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
}

// What RouterOS takes and does not show is in the table of the provider and in the
// documentation, too.
func TestNotShown(t *testing.T) {
	f := testFacts(t)
	g, err := f.generate(partWith(t, "routeros_ip_pool", "not_shown: {comment: A test., next_pool: A test.}"))
	if err != nil {
		t.Fatal(err)
	}
	table, err := tables([]*generated{g}, nil)
	if err != nil {
		t.Fatal(err)
	}
	src, err := g.source()
	if err != nil {
		t.Fatal(err)
	}
	// goText breaks a long text into lines.
	all := strings.Join(strings.Fields(regexp.MustCompile(`" \+\s+"`).ReplaceAllString(string(table)+string(src), "")), " ")
	for _, want := range []string{
		`var generatedUnreportedValues = map[string]map[string][]string{ "/ip/pool": { "comment": nil, "next-pool": nil, }, }`,
		"KeyComment: PropCommentNotShownRw,",
		"will be acquired from next-pool. " + notShown,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("no %s in\n%s", want, all)
		}
	}
	for keys, want := range map[string]string{
		"not_shown: {x: A test.}": "not_shown: no argument x",
		"not_shown: {comment: }":  "not_shown: no reason for comment",
		"not_shown: {next_pool: A test.}\ntest: {not_reported: {next_pool: A test.}}":    "next_pool is in not_shown",
		"not_shown: {next_pool: A test.}\nattributes: {next_pool: {use: PropCommentRw}}": "next_pool has use",
	} {
		if _, err := f.generate(partWith(t, "routeros_ip_pool", keys)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", keys, err)
		}
	}
}

// A shared attribute that the resource only shows has no values.
func TestSharedReadOnly(t *testing.T) {
	src, err := testOf(t, "routeros_ip_dhcp_server_alert", "attributes: {alert_timeout: {use: PropL2MtuRo}}")
	if err != nil || strings.Contains(src, "alert_timeout") {
		t.Errorf("%v\n%s", err, src)
	}
}

// Whether a configuration has the attribute follows from its fields.
func TestWhetherSettable(t *testing.T) {
	fields := func(names ...string) (out []field) {
		for _, n := range names {
			name, value, _ := strings.Cut(n, "=")
			out = append(out, field{name, value})
		}
		return out
	}
	for _, tt := range []struct {
		name string
		in   genAttribute
		want string
	}{
		{"only shown by a habit", genAttribute{kind: "String", fields: fields("Type=schema.TypeString", "Computed=true")}, ""},
		{"RouterOS only shows it, and the resource takes it", genAttribute{fields: fields("Type=schema.TypeInt", "Optional=true", "Computed=true")}, "Int"},
		{"shared, and only shown", genAttribute{kind: "Int", helper: `"l2mtu": PropL2MtuRo`}, ""},
		{"shared, and RouterOS only shows it", genAttribute{helper: `KeyName: PropName("A test.")`}, "String"},
		{"shared", genAttribute{kind: "String", helper: "KeyComment: PropCommentRw"}, "String"},
		{"a whole schema", genAttribute{kind: "String"}, "String"},
	} {
		if tt.in.whetherSettable(testFacts(t).kindOf); tt.in.kind != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, tt.in.kind, tt.want)
		}
	}
	if got := valuePair("Set", []string{"x", "y"}); got[1] != `[]string{"x", "y"}` {
		t.Errorf("a list of secrets: %v", got)
	}
}

// Each argument of a block has values, or a reason.
func TestBlockValues(t *testing.T) {
	f := testFacts(t)
	sub := func(name string, values [2]string) genAttribute {
		return genAttribute{name: name, kind: "String", values: values, fields: []field{{"Optional", "true"}}}
	}
	for _, tt := range []struct{ name, test, gap string }{
		{"one without values", "{}", "two values for out.two,"},
		{"a reason", "{untested: {out.two: A test.}}", ""},
		{"own values", "{values: {out: [{one: a, two: a}, {one: b, two: b}]}}", ""},
		{"own values without one", "{values: {out: [{two: a}, {two: b}]}}", "two values for out.one,"},
	} {
		g := &generated{own: &ownPart{Resource: "routeros_x", Menu: "/x"}, attributes: []genAttribute{{name: "out", kind: "Block",
			values: [2]string{`map[string]any{"one": "a"}`, `map[string]any{"one": "b"}`},
			block:  []genAttribute{sub("one", [2]string{`"a"`, `"b"`}), sub("two", [2]string{})}}}}
		if err := yaml.Unmarshal([]byte(tt.test), &g.own.Test); err != nil {
			t.Fatal(err)
		}
		_, _, err := f.testPlan(g)
		if (err == nil) != (tt.gap == "") || err != nil && !strings.Contains(err.Error(), tt.gap) {
			t.Errorf("%s: %v", tt.name, err)
		}
	}
}

// What samples.txt says goes together does so in the tests, too.
func TestAloneValues(t *testing.T) {
	f := testFacts(t)
	const menu = "/ip/firewall/raw"
	attribute := func(name, kind, one, two string) genAttribute {
		return genAttribute{name: name, arg: strings.ReplaceAll(name, "_", "-"), kind: kind, values: [2]string{one, two}}
	}
	for _, tt := range []struct {
		name, protocol string
		own            string
		apart          string // the names, or an error
	}{
		{name: "another protocol", protocol: `"udp"`, apart: "These need protocol = tcp.: tcp_flags"},
		{name: "the protocol of one step", protocol: `"tcp"`, apart: "These need protocol = tcp.: tcp_flags"},
		{name: "of the own part, and another protocol", protocol: `"udp"`, own: "tcp_flags: [syn, ack]", apart: "tcp_flags only with protocol = tcp"},
		{name: "of the own part, and the protocol once", protocol: `"tcp"`, own: "tcp_flags: [syn, ack]"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := &generated{own: &ownPart{Resource: "routeros_x", Menu: menu}, attributes: []genAttribute{
				attribute("protocol", "String", tt.protocol, `"gre"`), attribute("tcp_flags", "String", `"syn"`, `"ack"`)}}
			if err := yaml.Unmarshal([]byte("{"+tt.own+"}"), &g.own.Test.Values); err != nil {
				t.Fatal(err)
			}
			plan := map[string]testPair{}
			for _, a := range g.attributes {
				plan[a.name] = testPair{values: a.values}
			}
			alone, err := f.aloneValues(g, plan)
			got := ""
			if err != nil {
				got = err.Error()
			}
			for _, a := range alone {
				got += a.why + ": " + strings.Join(slices.Sorted(maps.Keys(a.values)), " ")
				if a.with["protocol"] != `"tcp"` {
					t.Errorf("with %v", a.with)
				}
				if _, ok := plan["tcp_flags"]; ok {
					t.Error("it is still in the test of the whole item")
				}
			}
			if !strings.Contains(got, tt.apart) || tt.apart == "" && got != "" {
				t.Errorf("got %q, want %q", got, tt.apart)
			}
		})
	}
}

// The values from the syntax: words of every release, and no item or text that
// only the probe has.
func TestMadeUp(t *testing.T) {
	word := func(words ...string) argSyntax {
		return argSyntax{Syntax: []syntaxNode{{Symbol: "Kind", Text: strings.Join(words, " | ")}}}
	}
	f := &facts{syntax: map[string]syntaxDump{"7.24.8": {"/m kind": word("b", "c")}, "7.25.3": {"/m kind": word("a", "b", "c")}}}
	if got := f.madeUp("/m", "kind", word("a", "b", "c")); !slices.Equal(got, []string{"b", "c"}) {
		t.Errorf("%v: a is not in 7.24.8", got)
	}
	if got := f.madeUp("/m", "other", word("a", "b", "c")); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("%v", got)
	}
	for _, tt := range []struct{ in, want []string }{
		{[]string{"t012a", "t012b"}, []string{"lifecycle", "lifecycle-changed"}},
		{[]string{"t012-extra1", "t012-extra2"}, nil},
		{[]string{"a", "b"}, []string{"a", "b"}},
	} {
		if got := notOfTheProbe(tt.in); !slices.Equal(got, tt.want) {
			t.Errorf("%v: %v", tt.in, got)
		}
	}
}

// The ready objects are resources of the provider, with arguments that it has.
func TestObjects(t *testing.T) {
	objects, err := loadObjects(".")
	if err != nil {
		t.Fatal(err)
	}
	provider := routeros.Provider()
	names := map[string]string{}
	for _, menu := range slices.Sorted(maps.Keys(objects)) {
		o := objects[menu]
		for _, item := range []string{"a", "b"} {
			file, diags := hclsyntax.ParseConfig([]byte(objectItem(o.HCL, item)), menu, hcl.InitialPos)
			if diags.HasErrors() {
				t.Errorf("%s: %v", menu, diags)
				continue
			}
			for _, b := range file.Body.(*hclsyntax.Body).Blocks {
				address := strings.Join(b.Labels, ".")
				if other, ok := names[address]; ok {
					t.Errorf("%s: %s is in %s, too", menu, address, other)
				}
				names[address] = menu
				r := provider.ResourcesMap[b.Labels[0]]
				if r == nil {
					t.Errorf("%s: the provider has no %s", menu, b.Labels[0])
					continue
				}
				for name := range b.Body.Attributes {
					if s := r.Schema[name]; s == nil || !s.Required && !s.Optional {
						t.Errorf("%s: %s has no argument %s", menu, b.Labels[0], name)
					}
				}
				for name, s := range r.Schema {
					if s.Required && b.Body.Attributes[name] == nil {
						t.Errorf("%s: %s requires %s", menu, b.Labels[0], name)
					}
				}
			}
			ref := objectItem(o.Ref, item)
			if address := ref[:strings.LastIndex(ref, ".")]; names[address] != menu {
				t.Errorf("%s: no %s in hcl", menu, address)
			}
		}
	}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "objects.yaml"), []byte("/m: {what: x}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadObjects(dir); err == nil {
		t.Error("an object without hcl passes")
	}
}

// The command takes the test values that are written already.
func TestPreparedTests(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, preparedTests), 0o755); err != nil {
		t.Fatal(err)
	}
	const name = "routeros_system_routerboard_settings"
	write := func(text string) {
		if err := os.WriteFile(filepath.Join(dir, preparedTests, name+".yaml"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	own := func() *ownPart { return &ownPart{Resource: name, Menu: "/system/routerboard/settings"} }
	o := own()
	if err := o.takePrepared(dir); err != nil || o.Test.Values != nil {
		t.Errorf("without a file: %v", err)
	}
	const head = "resource: " + name + "\nmenu: /system/routerboard/settings\n"
	write(head + "careful: {boot_os: {only: [router-os], why: A test.}}\n")
	if err := own().takePrepared(dir); err == nil || !strings.Contains(err.Error(), "boot_os: not router-os") {
		t.Errorf("a careful that allows more than riskyFields: %v", err)
	}
	write(head + "careful:\n  cpu_frequency: {only: [auto], why: A test.}\ntest: {values: {boot_delay: [2s, 3s]}}\n")
	if err := o.takePrepared(dir); err != nil {
		t.Fatal(err)
	}
	if len(o.Test.Values) != 1 || len(o.Careful) != 1 || o.Careful["cpu_frequency"].Why == "" {
		t.Errorf("%+v", o)
	}
	write(head + "tests: {}\n")
	if err := own().takePrepared(dir); err == nil {
		t.Error("an unknown key passes")
	}
	write("resource: " + name + "\nmenu: /x\n")
	if err := own().takePrepared(dir); err == nil {
		t.Error("another menu passes")
	}
}
