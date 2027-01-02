package main

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// What make generate may write over, and what it takes away.
func TestGenerateChanges(t *testing.T) {
	f, own := measuredAlert(t)
	g, err := f.generate(own)
	if err != nil {
		t.Fatal(err)
	}
	all := []*generated{g}
	const resource = "routeros/resource_ip_dhcp_server_alert.go"
	repository := func(t *testing.T, files map[string]string) string {
		root := t.TempDir()
		for path, src := range files {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, path), []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return root
	}
	t.Run("nothing is there", func(t *testing.T) {
		root := repository(t, map[string]string{"routeros/provider.go": "package routeros\n"})
		files, err := f.changes(root, all)
		if err != nil || len(files) != 7 {
			t.Fatalf("%v %v", slices.Collect(maps.Keys(files)), err)
		}
		// With them there, nothing changes; without the own part, they go.
		files["routeros/provider.go"] = "package routeros\n"
		root = repository(t, files)
		if again, err := f.changes(root, all); err != nil || len(again) != 0 {
			t.Errorf("again: %v %v", again, err)
		}
		gone, err := f.changes(root, nil)
		if err != nil {
			t.Fatal(err)
		}
		if src, ok := gone[resource]; !ok || src != "" {
			t.Errorf("the resource without an own part stays: %v", slices.Collect(maps.Keys(gone)))
		}
	})
	t.Run("a file by hand", func(t *testing.T) {
		root := repository(t, map[string]string{"routeros/provider.go": "package routeros\n", resource: "package routeros\n"})
		if _, err := f.changes(root, all); err == nil || !strings.Contains(err.Error(), "written by hand") {
			t.Errorf("%v", err)
		}
	})
	t.Run("a file by hand, and another name", func(t *testing.T) {
		own.File = "ip_dhcp_server_alerts"
		defer func() { own.File = "" }()
		root := repository(t, map[string]string{"routeros/provider.go": "package routeros\n", resource: "package routeros\n"})
		files, err := f.changes(root, all)
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"routeros/resource_ip_dhcp_server_alerts.go", "routeros/resource_ip_dhcp_server_alerts_lifecycle_test.go"} {
			if files[path] == "" {
				t.Errorf("no %s in %v", path, slices.Collect(maps.Keys(files)))
			}
		}
		if _, ok := files[resource]; ok {
			t.Errorf("%s changes", resource)
		}
		// The name of another generated one is taken, too.
		if _, err := f.outputs(root, []*generated{g, g}, false); err == nil || !strings.Contains(err.Error(), "two resources have this file") {
			t.Errorf("%v", err)
		}
	})
	t.Run("in provider.go", func(t *testing.T) {
		root := repository(t, map[string]string{"routeros/provider.go": "\t\"routeros_ip_dhcp_server_alert\":   ResourceIpDhcpServerAlert(),\n"})
		if _, err := f.changes(root, all); err == nil || !strings.Contains(err.Error(), "provider.go has it, too") {
			t.Errorf("%v", err)
		}
	})
	t.Run("a test by hand", func(t *testing.T) {
		for src, want := range map[string]string{
			"package routeros\n": "",
			"package routeros\n\nfunc TestAccIpDhcpServerAlertTest_basic(t *testing.T) {}\n": "has its test by hand",
		} {
			root := repository(t, map[string]string{"routeros/provider.go": "", "routeros/resource_ip_dhcp_server_alert_test.go": src})
			if _, err := f.changes(root, all); (err != nil) != (want != "") || err != nil && !strings.Contains(err.Error(), want) {
				t.Errorf("%q: %v", src, err)
			}
		}
	})
}

func TestClearRuleOf(t *testing.T) {
	const menu = "/ip/dhcp-server/alert"
	done := func(ways ...string) clearBehavior {
		return clearBehavior{Obs: clearDone, Ways: ways, Value: "v", Items: []string{"needed", "full"}, New: []string{"-", "-"}}
	}
	shown := func(value string, ways ...string) clearBehavior {
		b := done(ways...)
		b.New = []string{value, value}
		return b
	}
	for name, tt := range map[string]struct {
		old, new clearBehavior // on 7.24.8 and 7.25.3
		unset    string        // the releases that offer an unset
		ways     []string
		compare  string
		want     clearRule
		err      string
	}{
		"measured":                       {old: done("empty", "none"), new: done("none", "empty"), want: clearRule{way: "empty", measured: true, value: "v"}},
		"0, which RouterOS shows as 0s":  {old: shown("0s", "0", "0s"), new: shown("0s", "0", "0s"), want: clearRule{way: "0s", measured: true, value: "v"}},
		"empty, shown as the default":    {old: shown("8080", "empty", "8080"), new: shown("8080", "empty", "8080"), want: clearRule{way: "8080", measured: true, value: "v", refill: "8080"}},
		"0, and no word shown for it":    {old: done("0", "none"), want: clearRule{way: "0", measured: true, value: "v"}},
		"another way on another release": {old: done("empty"), new: done("none"), err: "gap: removal: what clears it"},
		"cleared on one release only":    {old: done("empty"), new: clearBehavior{Obs: clearNever}, err: "cleared on one release, never on 7.25.3"},
		"depends on another field":       {old: clearBehavior{Obs: clearDiffers, Why: "the prefix"}, err: "the prefix"},
		"the person decides then":        {old: clearBehavior{Obs: clearDiffers, Why: "the prefix"}, ways: []string{"unknown"}, want: clearRule{unmeasured: true}},
		"nothing clears it":              {old: clearBehavior{Obs: clearNever, Value: "v"}, want: clearRule{never: true, measured: true, value: "v"}},
		"an answer to what was measured": {old: done("empty"), ways: []string{"none"}, err: "the probe has measured it (empty): leave it out"},
		"an answer to never":             {old: clearBehavior{Obs: clearNever}, ways: []string{"none"}, err: "nothing clears it: leave it out"},
		"not measured":                   {old: clearBehavior{Obs: clearUnknown, Why: "no sample value"}, err: "no sample value"},
		"a number of RouterOS":           {old: done("*0"), err: "removal: *0 is a number that RouterOS gives"},
		"a number in the own part":       {ways: []string{"*1F"}, err: "removal: *1F is a number that RouterOS gives"},
		"assumed":                        {ways: []string{"no"}, want: clearRule{way: "no"}},
		"depends":                        {ways: []string{"depends"}},
		"depends, and an unset":          {unset: "7.24.8 7.25.3", ways: []string{"depends"}, err: "RouterOS can unset it"},
		"two answers":                    {ways: []string{"empty", "no"}, err: "gap: removal: one of empty, no"},
		"unset":                          {unset: "7.24.8 7.25.3", old: done("unset"), want: clearRule{unset: true, value: "v"}},
		"unset, not measured":            {unset: "7.24.8 7.25.3", err: "gap: removal: unset, if you know that it clears it: RouterOS offers an unset, and the probe says nothing about it"},
		"unset, not measured, why":       {unset: "7.24.8 7.25.3", old: clearBehavior{Obs: clearUnknown, Why: "no sample value"}, err: "no sample value"},
		"unset, a person knows":          {unset: "7.24.8 7.25.3", ways: []string{"unset"}, want: clearRule{unset: true}},
		"unset, measured and an answer":  {unset: "7.24.8 7.25.3", old: done("unset"), ways: []string{"unset"}, err: "the probe has measured it (unset): leave it out"},
		"unset and an answer":            {unset: "7.24.8 7.25.3", ways: []string{"empty"}, err: "RouterOS can unset it"},
		"unset that does nothing":        {unset: "7.24.8 7.25.3", old: done("empty"), err: "an unset that did not clear it"},
		"unset since 7.25": {unset: "7.25.3", old: done("empty"), new: done("unset", "empty"),
			want: clearRule{unset: true, unsetSince: "7.25", way: "empty", measured: true, value: "v"}},
		"unset since 7.25, not measured before": {unset: "7.25.3", err: "gap: removal: what clears it"},
		"a comparison hides it":                 {old: done("empty"), compare: "TimeEqual", err: "gap: removal: keep, as TimeEqual hides"},
		"kept":                                  {compare: "TimeEqual", ways: []string{"keep"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := testFacts(t)
			f.cleared = map[string]map[string]clearBehavior{"7.24.8": {}, "7.25.3": {}}
			for v, b := range map[string]clearBehavior{"7.24.8": tt.old, "7.25.3": tt.new} {
				if b.Obs != "" {
					f.cleared[v][menu+" on-alert"] = b
				}
				m := f.menus[v][menu]
				m.Unset = nil
				if strings.Contains(tt.unset, v) {
					m.Unset = []string{"on-alert"}
				}
				f.menus[v][menu] = m
			}
			got, err := f.clearRuleOf(menu, "on-alert", tt.ways, tt.compare)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Errorf("want %q, got %v", tt.err, err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("got %+v, want %+v (%v)", got, tt.want, err)
			}
		})
	}
}

// A shared attribute whose comparison hides a removal: no update clears it, and a read still has
// to see that somebody took it away on the router.
func TestUnsetOfSharedAttribute(t *testing.T) {
	const menu, arg = "/ip/dhcp-server/alert", "alert-timeout"
	for _, offered := range []bool{true, false} {
		f := testFacts(t)
		for v := range f.menus {
			m := f.menus[v][menu]
			if m.Unset = nil; offered {
				m.Unset = []string{arg}
			}
			f.menus[v][menu] = m
		}
		g, err := f.generate(partWith(t, "routeros_ip_dhcp_server_alert", "attributes: {alert_timeout: {use: PropKeepaliveRw}}"))
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(g.attributes, func(a genAttribute) bool { return a.arg == arg })
		if got := g.attributes[i].clear; got.onRouter != offered || got.unset {
			t.Errorf("RouterOS offers an unset: %v, and the rule is %+v", offered, got)
		}
	}
}

// Go leaves out a file with such a name on every other system, without a word.
func TestFileForEverySystem(t *testing.T) {
	for file, want := range map[string]string{
		"a_linux": "system", "a_arm64": "system", "a_linux_arm64": "system", "linux": "system", "a_windows": "system",
		"a_test": "between", "A": "between",
		"a_linux_settings": "", "alinux": "", "tool_graphing_settings": "",
	} {
		_, err := readOwnPart("x", []byte("resource: routeros_x\nmenu: /x\nfile: "+file+"\n"))
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: want %q, got %v", file, want, err)
		}
	}
	for part, ok := range map[string]bool{"": false, "file: x_linux_settings\n": true} {
		if _, err := readOwnPart("x", []byte("resource: routeros_x_linux\nmenu: /x\n"+part)); (err == nil) != ok {
			t.Errorf("routeros_x_linux, %q: %v", part, err)
		}
	}
}

// A read has to see the unset of an attribute that is always replaced, but where the resource reads
// the field itself.
func TestGenerateReadByResource(t *testing.T) {
	f := testFacts(t)
	part, err := os.ReadFile("resources/routeros_routing_table.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const old = "removal:\n  old: [fib]"
	if !strings.Contains(string(part), old) {
		t.Fatalf("the own part of the routing table has no %q", old)
	}
	for name, tt := range map[string]struct {
		removal, replaced string
		listed            bool
		err               string
	}{
		"nothing":                   {listed: true},
		"old":                       {removal: old},
		"old, and no unset there":   {removal: strings.Replace(old, "fib", "name", 1), replaced: "\n  name: A test.", err: "name is never removed alone"},
		"another one than old":      {removal: strings.Replace(old, "old", "unset", 1), err: "fib is never removed alone"},
		"old, and the same for two": {removal: strings.Replace(old, "fib", "fib, name", 1), replaced: "\n  name: A test.", err: "name is never removed alone"},
	} {
		t.Run(name, func(t *testing.T) {
			own, err := readOwnPart("routeros_routing_table", []byte(strings.NewReplacer(old, tt.removal, "\nreplaced:", "\nreplaced:"+tt.replaced).Replace(string(part))))
			if err != nil {
				t.Fatal(err)
			}
			g, err := f.generate(own)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Errorf("want %q, got %v", tt.err, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			table, err := tables([]*generated{g}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(string(table), `"/routing/table": {"fib"}`); got != tt.listed {
				t.Errorf("a read clears fib: %v, want %v\n%s", got, tt.listed, table)
			}
		})
	}
}

// No test changes the comment of an item that RouterOS cannot change: /user/ssh-keys has no set.
func TestGenerateNoItemWithoutSet(t *testing.T) {
	part, err := os.ReadFile("resources/routeros_system_user_sshkeys.yaml")
	if err != nil {
		t.Fatal(err)
	}
	own, err := readOwnPart("routeros_system_user_sshkeys", part)
	if err != nil {
		t.Fatal(err)
	}
	f := testFacts(t)
	g, err := f.generate(own)
	if err != nil {
		t.Fatal(err)
	}
	tests, err := f.testTables([]*generated{g})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(tests), "/user/ssh-keys") {
		t.Errorf("a test changes the key:\n%s", tests)
	}
}

// RouterOS offers to unset the arguments of a block, and a name that the resource
// requires. A read has to see both: the table has them, a block by its own name.
func TestGenerateUnsetInBlock(t *testing.T) {
	own, err := readOwnPart("routeros_test", []byte(`
resource: routeros_test
menu: /routing/bgp/vpn
docs: https://example.com
existing: true
replaced: {}
secrets: {}
example: |
  resource "routeros_test" "test" {
    name = "x"
  }
blocks:
  export: {type: list, description: x}
  import: {type: map, description: x}
setup:
  set: {instance: a, label-allocation-policy: per-vrf, route-distinguisher: "192.0.2.1:1", vrf: main}
  other: {instance: b, label-allocation-policy: per-prefix, route-distinguisher: "192.0.2.1:2", vrf: main}
attributes:
  export.filter_chain: {description: x}
  export.filter_select: {description: x}
  export.redistribute: {description: x}
  export.route_targets: {description: x, order: nothing, habits: [unchecked]}
  import.filter_chain: {description: x}
  import.route_targets: {description: x, order: nothing, habits: [unchecked]}
  instance: {description: x, list: false}
  label_allocation_policy: {description: x, words: closed}
  name: {description: x}
  route_distinguisher: {description: x}
  vrf: {description: x}
`))
	if err != nil {
		t.Fatal(err)
	}
	f := testFacts(t)
	g, err := f.generate(own)
	if err != nil {
		t.Fatal(err)
	}
	table, err := tables([]*generated{g}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := `"/routing/bgp/vpn": {"export", "import", "name"},`; !strings.Contains(string(table), want) {
		t.Errorf("no %s in\n%s", want, table)
	}
	tests, err := f.testTables([]*generated{g})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"\texport.filter-chain=", "\texport.route-targets=", "\timport.route-targets=", "\tname="} {
		if !strings.Contains(string(tests), want) {
			t.Errorf("no value of %s in\n%s", want, tests)
		}
	}

	// Offered since 7.25 only.
	since := func(arg string) (string, error) {
		f := testFacts(t)
		m := f.menus["7.24.8"][own.Menu]
		m.Unset = slices.DeleteFunc(slices.Clone(m.Unset), func(a string) bool { return a == arg })
		f.menus["7.24.8"][own.Menu] = m
		g, err := f.generate(own)
		if err != nil {
			t.Fatal(err)
		}
		table, err := tables([]*generated{g}, nil)
		return string(table), err
	}
	if table, err := since("name"); err != nil || !strings.Contains(table, "\t\t\"name\": \"7.25\",\n") {
		t.Errorf("no release for the name: %v\n%s", err, table)
	}
	for _, arg := range []string{"export.filter-chain", "import.route-targets"} {
		want := "routeros_test: " + strings.ReplaceAll(arg, "-", "_") + ": RouterOS can unset it since 7.25"
		if _, err := since(arg); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}

// A comparison hides a removal when it calls AlwaysPresentNotUserProvided, whatever its name is.
func TestHidesRemoval(t *testing.T) {
	f := testFacts(t)
	for comparison, want := range map[string]bool{
		"":                                  false,
		"AlwaysPresentNotUserProvided":      true,
		"BlockAttributeNotUserProvided":     true,
		"TimeEqual":                         true, // timeEqual calls it
		"TimeEqualU(time.Minute)":           true,
		"HexEqual":                          true,
		"BitsEqual":                         true,
		"BytesEqual":                        true,
		"NotUserProvidedOr(TimeValueEqual)": true,
		"defaultThenKept(TimeValueEqual)":   true,
		`leftOutOrUnset("none")`:            true,
		"queueTimesEqual":                   true,
		"TimeValueEqual":                    false,
		"MacAddressEqual":                   false,
		"hoursEqual":                        false,
		`zeroReadAs("auto")`:                false,
		"ListEqual(normalizeAddress)":       false,
	} {
		if got, err := f.hidesRemoval(comparison); err != nil || got != want {
			t.Errorf("%q: %t, %v, want %t", comparison, got, err, want)
		}
	}
	if _, err := f.hidesRemoval("HexEqual("); err == nil {
		t.Error("a comparison that is no Go passes")
	}
}

// The documentation says which value a removal brings back, measured or from the own part, but not where the comparison of
// the attribute hides the removal. A list that is never empty on the router takes no empty one (MinItems): port = [] would
// be in every plan, as RouterOS shows 8080 then.
func TestGenerateBackTo(t *testing.T) {
	f := testFacts(t)
	order := ownAttribute{Description: "A test.", Order: "nothing"}
	compared := func(by string) ownAttribute {
		return ownAttribute{Own: []ownChange{{Kind: "own", Set: "DiffSuppressFunc", To: by, Why: "A test."}}}
	}
	for _, tt := range []struct {
		menu, arg string
		a         ownAttribute
		existing  bool
		kept      bool   // the removal does nothing
		removal   string // of the own part
		says      string
		atLeast   string // MinItems
	}{
		{menu: "/ip/proxy", arg: "port", a: ownAttribute{Order: "nothing", List: new(true)}, says: "`[8080]`", atLeast: "1"},
		{menu: "/ip/proxy", arg: "src-address", a: ownAttribute{Order: "nothing", List: new(true)}, atLeast: "1"},
		{menu: "/ip/proxy", arg: "port", a: ownAttribute{Order: "nothing", List: new(true)}, existing: true},
		{menu: "/ip/kid-control", arg: "mon", a: order, says: "`[\"7h-21h\"]`"}, // [] stays empty: no hour at all
		{menu: "/ip/kid-control", arg: "tur-mon", a: order},
		{menu: "/ip/proxy", arg: "max-cache-object-size", says: "`2048`"},
		{menu: "/ip/proxy", arg: "always-from-cache"},
		{menu: "/ip/proxy", arg: "cache-hit-dscp", removal: "4", says: "`4`"},
		{menu: "/ip/proxy", arg: "cache-hit-dscp", removal: "unknown"},
		{menu: "/ip/proxy", arg: "cache-hit-dscp", removal: "never"},
		{menu: "/ip/proxy", arg: "cache-path", removal: "keep", kept: true},
		{menu: "/ip/proxy", arg: "cache-path", removal: "keep", existing: true},
		{menu: "/ip/service/webserver", arg: "webfig-plain", says: "`true`"},
		{menu: "/ip/proxy/access", arg: "action", a: ownAttribute{Own: []ownChange{{Kind: "own", Set: "Required", To: "true", Why: "A test."}}}},
		{menu: "/ip/proxy", arg: "max-cache-object-size", a: compared("AlwaysPresentNotUserProvided")},
		{menu: "/ip/proxy", arg: "max-cache-object-size", a: compared("NotUserProvidedOr(TimeValueEqual)")},
		{menu: "/ip/proxy", arg: "max-cache-object-size", a: compared("HexEqual")}, // calls the first
		{menu: "/ip/proxy", arg: "max-cache-object-size", a: compared("TimeValueEqual"), says: "`2048`"},
	} {
		tt.a.Description = "A test."
		name := snake(tt.arg)
		own := &ownPart{Resource: "routeros_test", Menu: tt.menu, Existing: tt.existing, Attributes: map[string]ownAttribute{name: tt.a}}
		if tt.removal != "" {
			own.Removal = map[string][]string{tt.removal: {name}}
		}
		info, _ := f.info(tt.menu)
		a, _ := f.argument(own, info, name, tt.arg, "", false) // what else it asks for does not matter here
		got := map[string]string{}
		for _, x := range a.fields {
			got[x.name] = x.value
		}
		want := "A test."
		if tt.says != "" {
			want += " Removing the line sets it back to " + tt.says + "."
		}
		if tt.kept {
			want += " Removing the line changes nothing on the router."
		}
		if got["Description"] != goText(want) || got["MinItems"] != tt.atLeast {
			t.Errorf("%s %s, existing %t: got %s and MinItems %q, want %s and %q", tt.menu, tt.arg, tt.existing, got["Description"], got["MinItems"], goText(want), tt.atLeast)
		}
	}
}

// The value that a removal brings back is written as in a configuration.
func TestBackTo(t *testing.T) {
	for _, tt := range [][3]string{
		{"String", "a,b", "a,b"},
		{"Bool", "yes", "true"},
		{"Int", "2048", "2048"},
		{"List", "main,interface", `["main", "interface"]`},
		{"Set", "10,20", "[10, 20]"},
		{"Set", "auto", `["auto"]`},
	} {
		want := " Removing the line sets it back to `" + tt[2] + "`."
		if got := (clearRule{way: tt[1]}).backTo(tt[0]); got != want {
			t.Errorf("%s %s: %s, want %s", tt[0], tt[1], got, want)
		}
	}
}
