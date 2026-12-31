package routeros

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// A line that was in the configuration and is removed from it sets the attribute to what a
// new item has, and the plan shows it. What only the router has stays, and so does what
// nobody has measured.
func TestRemovedLines(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{})
	const none, bridges, ports = "No changes", "/interface/bridge", "/interface/bridge/port"
	config := func(bridge, port string) string {
		return fmt.Sprintf(`
resource "routeros_interface_bridge" "test" {
  name = "lan"
  %s
}
resource "routeros_interface_bridge_port" "test" {
  bridge    = routeros_interface_bridge.test.name
  interface = "ether2"
  %s
}
`, bridge, port)
	}
	tf := testTerraform{t, t.TempDir()}
	run := func(config, command string, want ...string) {
		t.Helper()
		tf.contains(tf.run(NewProviderServer, config, command), want...)
	}
	onRouter := func(path string, want MikrotikItem) {
		t.Helper()
		f.mu.Lock()
		defer f.mu.Unlock()
		for field, value := range want {
			if got := f.menus[path][0][field]; got != value {
				t.Errorf("%s of %s is %q, want %q", field, path, got, value)
			}
		}
	}
	byHand := func(path string, set MikrotikItem) {
		f.mu.Lock()
		defer f.mu.Unlock()
		for field, value := range set {
			f.menus[path][0][field] = value
		}
	}
	const plan, apply = "plan", "apply -auto-approve"
	full := config("arp = \"disabled\"\n  priority = \"0x1000\"\n  ageing_time = \"10m\"\n  mtu = \"1400\"\n  vlan_filtering = true\n  fast_forward = false\n  dhcpv6_snooping = true\n  ra_guard = false",
		"pvid = 20\n  path_cost = \"10\"\n  internal_path_cost = 12\n  learn = \"no\"\n  trusted_ra = true")
	run(full, apply, "2 added")
	run(full, plan, none)
	left := config("", "")
	run(left, plan, `arp = "disabled" -> "enabled"`, `priority = "0x1000" -> "0x8000"`, `ageing_time = "10m" -> "5m"`,
		"vlan_filtering = true -> false", "fast_forward = false -> true", "dhcpv6_snooping = true -> false",
		"pvid = 20 -> 1", `path_cost = "10" -> null`, "internal_path_cost = 12 -> null", `learn = "no" -> "auto"`, "trusted_ra = true -> false",
		"!mtu", "2 to change", "!Warning")
	run(left, apply, "2 changed")
	onRouter(bridges, MikrotikItem{"arp": "enabled", "priority": "0x8000", "ageing-time": "5m", "mtu": "1400",
		"vlan-filtering": "no", "fast-forward": "yes", "dhcpv6-snooping": "no"})
	onRouter(ports, MikrotikItem{"pvid": "1", "learn": "auto", "path-cost": "", "internal-path-cost": "", "trusted-ra": "no"})
	run(left, plan, none)

	// What somebody sets by hand after that, or never was in the configuration, stays.
	byHand(bridges, MikrotikItem{"arp": "proxy-arp", "vlan-filtering": "yes"})
	byHand(ports, MikrotikItem{"pvid": "30", "path-cost": "40"})
	run(left, plan, none)
	run(config("comment = \"a\"", "comment = \"a\""), apply, "2 changed", "!arp", "!pvid")
	onRouter(bridges, MikrotikItem{"arp": "proxy-arp", "vlan-filtering": "yes"})
	onRouter(ports, MikrotikItem{"pvid": "30", "path-cost": "40"})

	// A bool that somebody has switched since stays, and a text that somebody has changed goes.
	run(full, apply, "2 changed")
	byHand(bridges, MikrotikItem{"ra-guard": "yes", "arp": "reply-only"})
	run(config("ageing_time = \"10m\"", "path_cost = \"10\""), plan, `arp = "reply-only" -> "enabled"`, "!ra_guard")

	// The same value in another form is no change.
	run(full, apply)
	byHand(bridges, MikrotikItem{"ageing-time": "300s", "priority": "0x8000", "arp": "enabled"})
	run(left, plan, "!ageing_time", "!priority", "!arp ")

	// The router refuses it: the next plan has it again.
	run(full, apply)
	f.mu.Lock()
	f.refuses["pvid=1"] = "not now"
	f.mu.Unlock()
	run(left, "!"+apply, "not now")
	f.mu.Lock()
	delete(f.refuses, "pvid=1")
	f.mu.Unlock()
	run(left, plan, "pvid = 20 -> 1", `path_cost = "10" -> null`)
	run(left, apply, "1 changed")
	onRouter(ports, MikrotikItem{"pvid": "1", "path-cost": ""})

	// ignore_changes leaves it.
	run(full, apply)
	run(config("lifecycle { ignore_changes = all }", "lifecycle { ignore_changes = all }"), plan, none)

	// Nobody knows whether an import, or a state of an older release, had the line.
	run(left, "state rm routeros_interface_bridge.test")
	f.mu.Lock()
	id := f.menus[bridges][0][".id"]
	f.mu.Unlock()
	run(left, "import routeros_interface_bridge.test "+id)
	run(left, plan, "!arp", "!vlan_filtering")
}

// A line that has another name now is not removed.
func TestResetOfRenamed(t *testing.T) {
	texts := func(conflict string) *schema.Schema {
		return &schema.Schema{Type: schema.TypeString, Optional: true, Computed: true, ConflictsWith: []string{conflict, "output.0.other"}}
	}
	r := leftOutResource{schema: map[string]*schema.Schema{"old": texts("new"), "new": texts("old")},
		stateType: cty.Object(map[string]cty.Type{"old": cty.String, "new": cty.String}),
		resets:    map[string]cty.Value{"old": cty.StringVal("default"), "new": cty.StringVal("default")}}
	object := func(before, now cty.Value) cty.Value {
		return cty.ObjectVal(map[string]cty.Value{"old": before, "new": now})
	}
	private, a, null := []byte(`{"configured_hidden":{"old":null}}`), cty.StringVal("a"), cty.NullVal(cty.String)
	if got := r.reset(private, object(a, a), object(null, a)); len(got) != 0 {
		t.Errorf("renamed: %v", got)
	}
	if got := r.reset(private, object(a, a), object(null, null)); len(got) != 1 || got["old"].IsNull() {
		t.Errorf("removed: %v", got)
	}
}

// Each value of the table is one that the attribute takes and the state can have.
func TestNewValues(t *testing.T) {
	paths := map[string]map[string]*schema.Schema{}
	for _, r := range Provider().ResourcesMap {
		if path, ok := r.Schema[MetaResourcePath]; ok {
			paths[path.Default.(string)] = r.Schema
		}
	}
	seen := 0
	for path, values := range generatedNewValues {
		s := paths[path]
		fields := attributeFields(s)
		for value, of := range values {
			for _, field := range of {
				names := []string{}
				for name, f := range fields {
					if f == field && slices.Contains(hiddenWhenLeftOut(s), name) {
						names = append(names, name)
					}
				}
				if len(names) != 1 {
					t.Errorf("%s: %s is that of %v, want one attribute whose removal a plan hides", path, field, names)
					continue
				}
				seen++
				attr := s[names[0]]
				v, ok := resetsOf(s)[names[0]]
				if !ok {
					t.Errorf("%s: a removed %s is not set to %q: it is no value of the type, or a default, or replaces the item", path, names[0], value)
					continue
				}
				if v.IsNull() {
					if c := clearingOf(s, names[0], cty.NullVal(cty.DynamicPseudoType)); c.key == "" || c.refused != "" {
						t.Errorf("%s: nothing clears %s: %+v", path, names[0], c)
					}
					continue
				}
				if v.Type() == cty.String && attr.ValidateFunc != nil {
					if _, errs := attr.ValidateFunc(v.AsString(), names[0]); len(errs) > 0 {
						t.Errorf("%s: %s: a user cannot write %q: %v", path, names[0], value, errs)
					}
				}
			}
		}
	}
	if seen < 40 {
		t.Errorf("only %d values", seen)
	}
}

func TestNewValueOf(t *testing.T) {
	texts := &schema.Schema{Type: schema.TypeString}
	for value, tt := range map[string]struct {
		attr *schema.Schema
		want cty.Value
	}{
		"10s,10": {&schema.Schema{Type: schema.TypeString, Optional: true}, cty.StringVal("10s,10")},
		"true":   {&schema.Schema{Type: schema.TypeBool, Optional: true}, cty.True},
		"7":      {&schema.Schema{Type: schema.TypeInt, Optional: true}, cty.NumberIntVal(7)},
		"a,b":    {&schema.Schema{Type: schema.TypeList, Optional: true, Elem: texts}, cty.ListVal([]cty.Value{cty.StringVal("a"), cty.StringVal("b")})},
		"b":      {&schema.Schema{Type: schema.TypeSet, Optional: true, Elem: texts}, cty.SetVal([]cty.Value{cty.StringVal("b")})},
		"":       {&schema.Schema{Type: schema.TypeSet, Optional: true, Elem: texts}, cty.SetValEmpty(cty.String)},
		"-":      {&schema.Schema{Type: schema.TypeInt, Optional: true}, cty.NullVal(cty.Number)},
		"auto":   {&schema.Schema{Type: schema.TypeInt, Optional: true}, cty.NilVal},
	} {
		got, err := newValueOf(tt.attr, value)
		if tt.want == cty.NilVal {
			if err == nil {
				t.Errorf("%q: %#v, want an error", value, got)
			}
		} else if err != nil || !got.RawEquals(tt.want) {
			t.Errorf("%q: %#v %v, want %#v", value, got, err, tt.want)
		}
	}
}

// Each attribute whose removal a plan hides says what a removed line does.
func TestDescribeRemovals(t *testing.T) {
	p := Provider()
	describeRemovals(p.ResourcesMap)
	describeRemovals(p.ResourcesMap) // Twice is as once.
	s := p.ResourcesMap["routeros_interface_bridge"].Schema
	for name, want := range map[string]string{
		"priority":       "Removing the line sets it back to `0x8000`.",
		"fast_forward":   "Removing the line sets it back to `true`.",
		"mtu":            removalChangesNothing,
		KeyDisabled:      removalChangesNothing,
		"vlan_filtering": "",
	} {
		if d := s[name].Description; !strings.HasSuffix(d, want) || strings.Count(d, "Removing the line") > 1 ||
			want == "" && strings.Contains(d, "Removing the line") {
			t.Errorf("%s: %q, want at the end %q", name, d, want)
		}
	}
	if a := p.ResourcesMap["routeros_interface_l2tp_server"].Schema["keepalive_timeout"]; a.Default == nil || !strings.HasSuffix(a.Description, removalChangesNothing) {
		t.Errorf("a default that a removed line does not bring back: %q", a.Description)
	}
	if d := PropDisabledRw.Description; strings.Contains(d, "Removing") {
		t.Errorf("the attribute that the resources share is changed: %q", d)
	}
}
