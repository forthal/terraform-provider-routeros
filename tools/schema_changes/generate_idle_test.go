package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An answer that changes nothing is an error that says what decides instead.
func TestIdleAnswers(t *testing.T) {
	f := testFacts(t)
	read := func(dir, name string) string {
		b, err := os.ReadFile(filepath.Join(dir, name+".yaml"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	alert, pool, upnp := read(examplesOfParts, "routeros_ip_dhcp_server_alert"), read(examplesOfParts, "routeros_ip_pool"), read(examplesOfParts, "routeros_ip_upnp")
	nat, nd := read("resources", "routeros_interface_bridge_nat"), read("resources", "routeros_ipv6_nd_settings")
	for _, tt := range []struct{ name, own, old, new, want string }{
		{name: "each answer is needed", own: alert},
		{name: "each answer is needed for a list", own: pool},
		{name: "each answer is needed for settings", own: upnp},
		{name: "each answer is needed for a rule", own: nat},
		// The own part said so of a server, and a removal left it running.
		{"a removal that PropEnabled hides", upnp, "secrets: {}\n", "secrets: {}\nremoval: {\"no\": [enabled]}\n",
			"removal: no: enabled changes nothing in the generated files: PropEnabled keeps the value of the router"},
		{"a removal that PropDisabledRw hides", alert, "keep: [alert_timeout]", "keep: [alert_timeout, disabled]", "removal: keep: disabled changes nothing in the generated files: PropDisabledRw"},
		{"a secret that the name tells", alert, "secrets: {}\n", "secrets: {alert_timeout: A test.}\nnot_secrets: {interface: A test.}\n", "not_secrets: interface changes nothing"},
		{"words next to a check of its own", nat, "  packet_type:\n", "  packet_type:\n    words: open\n", "attributes: packet_type: words changes nothing"},
		{"an order that the router does not keep", nd, "    order: nothing\n", "    order: matters\n", "router_advertisement_ignored_options: order: matters, and RouterOS showed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.old != "" && strings.Count(tt.own, tt.old) != 1 {
				t.Fatalf("%q is not once in the own part", tt.old)
			}
			err := f.idleAnswers("test", []byte(strings.Replace(tt.own, tt.old, tt.new, 1)))
			if (err != nil) != (tt.want != "") || err != nil && !strings.Contains(err.Error(), tt.want) {
				t.Errorf("want %q, got %v", tt.want, err)
			}
		})
	}
}

// make generate and the static checks read the parts of a folder.
func TestIdleAnswersOfAFolder(t *testing.T) {
	f, dir := testFacts(t), t.TempDir()
	b, err := os.ReadFile(filepath.Join(examplesOfParts, "routeros_ip_upnp.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for src, want := range map[string]string{
		string(b): "",
		strings.Replace(string(b), "secrets: {}\n", "secrets: {}\nremoval: {\"no\": [enabled]}\n", 1): "changes nothing",
	} {
		if err := os.WriteFile(filepath.Join(dir, "routeros_ip_upnp.yaml"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := f.fromDir(dir); (err != nil) != (want != "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}

// What the probe has measured of a list wins over the own part, which then says something else.
func TestUntrueAnswers(t *testing.T) {
	yes, no := true, false
	for name, tt := range map[string]struct {
		kind string
		own  ownAttribute
		want string
	}{
		"one value":              {"String", ownAttribute{List: &no}, ""},
		"one value, said a list": {"String", ownAttribute{List: &yes}, "list: true"},
		"a list, said one":       {"List", ownAttribute{List: &no}, "list: false"},
		"a list":                 {"List", ownAttribute{List: &yes, Order: "matters"}, ""},
		"a set, said in order":   {"Set", ownAttribute{Order: "matters"}, "order: matters"},
		"a list, said in none":   {"List", ownAttribute{Order: "nothing"}, "order: nothing"},
	} {
		g := &generated{own: &ownPart{Attributes: map[string]ownAttribute{"a": tt.own}}, attributes: []genAttribute{{name: "a", kind: tt.kind}}}
		var got string
		for _, err := range g.untrue() {
			got += err.Error()
		}
		if (got != "") != (tt.want != "") || !strings.Contains(got, tt.want) {
			t.Errorf("%s: want %q, got %q", name, tt.want, got)
		}
	}
}

// A menu of settings runs a service: in a new resource, a removal of enabled turns it off,
// and the plan shows it, as there is nothing that hides it.
func TestServiceSwitch(t *testing.T) {
	f := testFacts(t)
	keeps := []ownChange{{Kind: "own", Set: "DiffSuppressFunc", To: "AlwaysPresentNotUserProvided", Why: "A test."}}
	for _, tt := range []struct {
		name, menu, arg string
		own             ownPart
		way, err        string
		kept            bool
	}{
		{name: "not measured", menu: "/ip/socks", arg: "enabled", way: "no"},
		{name: "on in a new router", menu: "/tool/bandwidth-server", arg: "enabled", way: "no"},
		{name: "measured", menu: "/system/ntp/server", arg: "enabled", way: "no"},
		{name: "disabled", menu: "/iot/modbus", arg: "disabled", way: "yes"},
		{name: "kept without a reason", menu: "/ip/socks", arg: "enabled", own: ownPart{Removal: map[string][]string{"keep": {"enabled"}}},
			err: "gap: enabled: removal: keep: the service would run on after enabled = true"},
		{name: "disabled, kept without a reason", menu: "/iot/modbus", arg: "disabled", own: ownPart{Removal: map[string][]string{"keep": {"disabled"}}},
			err: "the service would run on after disabled = false"},
		{name: "kept with a reason", menu: "/ip/socks", arg: "enabled", own: ownPart{Attributes: map[string]ownAttribute{"enabled": {Own: keeps}}}, kept: true},
		{name: "a shared attribute that keeps, with a reason", menu: "/ip/socks", arg: "enabled", own: ownPart{Attributes: map[string]ownAttribute{"enabled": {
			Own: []ownChange{{Kind: "own", Set: "Schema", To: `PropEnabled("A test.")`, Why: "A test."}}}}}, kept: true},
		{name: "a shared attribute", menu: "/ip/socks", arg: "enabled", own: ownPart{Attributes: map[string]ownAttribute{"enabled": {Use: `PropEnabled("A test.")`}}},
			err: "use: nothing would say what a removal does to the service"},
		{name: "what a new router has", menu: "/tool/bandwidth-server", arg: "enabled", own: ownPart{Removal: map[string][]string{"yes": {"enabled"}}},
			err: "removal: yes: enabled: a removal turns the service off"},
		{name: "a resource from before", menu: "/ip/socks", arg: "enabled", own: ownPart{Existing: true}, kept: true},
		{name: "an item", menu: "/ip/dhcp-server/alert", arg: "disabled", kept: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			own := tt.own
			own.Resource, own.Menu = "routeros_test", tt.menu
			if own.Attributes == nil {
				own.Attributes = map[string]ownAttribute{tt.arg: {}}
			}
			a := own.Attributes[tt.arg]
			if a.Use == "" {
				a.Description = "Run the service."
			}
			own.Attributes[tt.arg] = a
			info, ok := f.info(tt.menu)
			if !ok {
				t.Fatalf("no menu %s", tt.menu)
			}
			f.reads = restRead(t, f, nil, tt.menu)
			got, err := f.argument(&own, info, tt.arg, tt.arg, "", false)
			if (err != nil) != (tt.err != "") || err != nil && !strings.Contains(err.Error(), tt.err) {
				t.Fatalf("want %q, got %v", tt.err, err)
			}
			if err != nil {
				return
			}
			if tt.arg == "enabled" && tt.way != "" && !strings.HasPrefix(got.helper, "KeyEnabled: PropEnabledRemovable(") {
				t.Errorf("not the helper that make lint asks for: %q %v", got.helper, got.fields)
			}
			kept := got.helper != "" && !strings.Contains(got.helper, "PropEnabledRemovable(") || strings.Contains(fieldsText(got.fields), "AlwaysPresentNotUserProvided")
			if kept != tt.kept || got.clear.way != tt.way {
				t.Errorf("kept %v, want %v; cleared with %q, want %q: %s %v", kept, tt.kept, got.clear.way, tt.way, got.helper, got.fields)
			}
		})
	}
}

// The generator stops at a Default that the first plan would not show.
func TestHiddenDefaults(t *testing.T) {
	f := testFacts(t)
	const gap = "a Default next to a DiffSuppressFunc that hides a line left out"
	for to, stops := range map[string]bool{
		"":                                  false,
		"TimeEqual":                         false,
		`timeOrWordEqual("none")`:           false,
		"defaultThenKept(TimeValueEqual)":   false,
		"NotUserProvidedOr(TimeValueEqual)": true,
		"AlwaysPresentNotUserProvided":      true,
		`leftOutOrUnset("none")`:            true,
	} {
		for _, value := range []string{"", `""`, `"5m"`} {
			attribute := genAttribute{name: "a", fields: []field{{"Type", "schema.TypeString"}}}
			attribute.fields = changed(attribute.fields, []ownChange{{Set: "Default", To: value}, {Set: "DiffSuppressFunc", To: to}})
			if got := len(hiddenDefaults([]genAttribute{attribute})) > 0; got != (stops && value == `"5m"`) {
				t.Errorf("Default %s with %q: stops %v", value, to, got)
			}
		}
	}
	for to, want := range map[string]bool{"NotUserProvidedOr(TimeValueEqual)": true, "defaultThenKept(TimeValueEqual)": false} {
		b, err := os.ReadFile(filepath.Join("resources", "routeros_ip_socks.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		own, err := readOwnPart("routeros_ip_socks.yaml", b)
		if err != nil {
			t.Fatal(err)
		}
		a := own.Attributes["connection_idle_timeout"]
		a.Own = []ownChange{{Kind: "own", Set: "Default", To: `"5m"`, Why: "A test."}, {Kind: "own", Set: "DiffSuppressFunc", To: to, Why: "A test."}}
		own.Attributes["connection_idle_timeout"] = a
		if _, err = f.generate(own); (err != nil && strings.Contains(err.Error(), "connection_idle_timeout: "+gap)) != want {
			t.Errorf("%s: want a stop %v, got %v", to, want, err)
		}
	}
}

// The skeleton asks for a text about such a disabled, which has no standard one.
func TestServiceSkeleton(t *testing.T) {
	f := testFacts(t)
	for menu, want := range map[string]bool{"/iot/modbus": true, "/ip/dhcp-server/alert": false} {
		b, err := f.skeleton(menu)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(b), "\n  disabled: "); got != want {
			t.Errorf("%s: disabled in the skeleton: %v, want %v", menu, got, want)
		}
	}
}

func fieldsText(fields []field) string {
	var out strings.Builder
	for _, f := range fields {
		out.WriteString(f.name + ": " + f.value + "\n")
	}
	return out.String()
}
