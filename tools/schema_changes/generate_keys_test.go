package main

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The keys of an own part beyond the ones that the resources in testdata use.
func TestGenerateKeys(t *testing.T) {
	f := testFacts(t)
	const alert = "routeros_ip_dhcp_server_alert"
	for _, tt := range []struct {
		name, menu, own string
		want            []string // in the Go file, without the spaces that align it
		gap             string   // or an error
	}{
		{"rename", "/ip/dhcp-server/alert", "rename: {timeout: alert-timeout}\nattributes: {timeout: {description: A test.}}",
			[]string{`MetaTransformSet: PropTransformSet("timeout: alert-timeout")`, `"timeout": {`}, ""},
		{"left out", "/ip/dhcp-server/alert", "left_out: {alert_timeout: A test.}", []string{`MetaSkipFields: PropSkipFields("alert_timeout", "invalid"),`}, ""},
		{"invalid", "/ip/dhcp-server/alert", "docs: https://example.com/", []string{`MetaSkipFields: PropSkipFields("invalid"),`}, ""},
		{"invalid all the same", "/ip/dhcp-server/alert", "attributes: {invalid: {use: PropInvalidRo}}", []string{"\"invalid\": PropInvalidRo,"}, ""},
		{"harmless for nothing", "/ip/dhcp-server/alert", "harmless: {alert_timeout: A test.}", nil, "harmless: alert_timeout"},
		{"required, and always optional", "/ip/dhcp-server/alert", "existing: true\nattributes: {interface: {description: A test., list: false, habits: [optional]}}\nremoval: {keep: [alert_timeout, disabled, interface]}",
			[]string{`"A test. ` + refusedWithout + `"`}, ""},
		{"left out, and required", "/ip/dhcp-server/alert", "left_out: {interface: A test.}", nil, "interface"},
		{"a shared attribute", "/ip/dhcp-server/alert", "attributes: {disabled: {use: PropDisabledRw}}", []string{"KeyDisabled: PropDisabledRw,"}, ""},
		{"absent", "/ip/dhcp-server/alert", "attributes: {color: {description: A test., absent: A test., type: String}}", []string{`"color": {`}, ""},
		{"absent, without a type", "/ip/dhcp-server/alert", "attributes: {color: {description: A test., absent: A test.}}", nil, "color"},
		{"since", "/ip/dhcp-server/alert", "attributes: {alert_timeout: {description: A test., since: \"7.25\"}}", []string{"A test. Removing the line changes nothing on the router. RouterOS 7.25+."}, ""},
		{"wrap", "/ip/dhcp-server/alert", "wrap: {to: 'upgradeStringsToLists(_, \"a\")', why: A test.}",
			[]string{"// A test.", "return upgradeStringsToLists(&schema.Resource{", `}, "a")`}, ""},
		{"meta", "/ip/dhcp-server/alert", "meta: [{kind: own, set: MetaSkipFields, to: 'PropSkipFields(\"a\")', why: A test.}]",
			[]string{`resSchema[MetaSkipFields] = PropSkipFields("a")`, "// MetaSkipFields (own): A test."}, ""},
		{"a habit", "/ip/dhcp-server/alert", "existing: true\nattributes: {alert_timeout: {description: A test., habits: [unchecked, uncompared]}}",
			[]string{"// Old: unchecked, uncompared (tools/schema_changes/habits.go)."}, ""},
		{"a habit of a new resource", "/ip/dhcp-server/alert", "attributes: {alert_timeout: {description: A test., habits: [unchecked]}}", nil, "existing: true"},
		{"a default of a new resource", "/ip/dhcp-server/alert", "attributes: {alert_timeout: {description: A test., default: none}}", nil, "existing: true"},
		{"an old entry of a new resource", "/ip/dhcp-server/alert", "extra: [{kind: old, set: SchemaVersion, to: \"1\", why: A test.}]", nil, "existing: true"},
		{"an unknown habit", "/ip/dhcp-server/alert", "existing: true\nattributes: {alert_timeout: {description: A test., habits: [odd]}}", nil, "habits: no odd"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			own := partWith(t, alert, tt.own)
			g, err := f.generate(own)
			if tt.gap != "" {
				if err == nil || !strings.Contains(err.Error(), tt.gap) {
					t.Fatalf("want %q, got %v", tt.gap, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			src, err := g.source()
			if err != nil {
				t.Fatal(err)
			}
			plain := regexp.MustCompile(`(\w":|\w:) +`).ReplaceAllString(string(src), "$1 ")
			for _, w := range tt.want {
				if !strings.Contains(plain, w) {
					t.Errorf("no %s in\n%s", w, src)
				}
			}
		})
	}
}

// A name of older releases that the provider translates: what the dumps say about the argument of
// now holds for the attribute, and the schema does not translate it once more.
func TestGenerateTranslatedName(t *testing.T) {
	f := testFacts(t)
	b, err := os.ReadFile(filepath.Join("resources", "routeros_container_envs.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	own, err := readOwnPart("routeros_container_envs", b)
	if err != nil {
		t.Fatal(err)
	}
	g, err := f.generate(own)
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(g.attributes, func(a genAttribute) bool { return a.name == "name" }); i < 0 || g.attributes[i].arg != "list" {
		t.Errorf("name is not the argument list: %+v", g.attributes)
	}
	if len(g.refused) > 0 || !strings.Contains(g.body(), "KeyName: PropName(") {
		t.Errorf("add refuses to go without list, so name is required: %q\n%s", g.refused, g.body())
	}
	if body := g.body(); strings.Contains(body, "MetaTransformSet") {
		t.Errorf("the schema translates what the provider does:\n%s", body)
	}

	// 7.24.8 has the name of before, so one of now would be wrong there.
	own = partWith(t, "routeros_ip_dhcp_server_alert", "menu: /interface/bridge\nrename: {last_member_interval: last-member-query-interval}")
	if _, err := f.generate(own); err == nil || !strings.Contains(err.Error(), "rename: last_member_interval: older releases") {
		t.Errorf("a name that not every release has: %v", err)
	}
}

// An attribute that protects in another menu needs a decision for a new one.
func TestGenerateProtection(t *testing.T) {
	f := testFacts(t)
	for _, tt := range []struct{ harmless, gap string }{
		{"", "expires protects in /interface/wifi/security/multi-passphrase: add it to protectiveAttributes for /ip/dhcp-server/alert"},
		{"\nharmless: {expires: A test.}", ""},
	} {
		own := partWith(t, "routeros_ip_dhcp_server_alert", "rename: {expires: alert-timeout}\nattributes: {expires: {description: A test., own: [{kind: own, set: DiffSuppressFunc, to: x, why: A test.}]}}"+tt.harmless)
		own.Removal["keep"] = []string{"disabled"}
		own.Removal["none"] = []string{"expires"}
		if _, err := f.generate(own); (err == nil) != (tt.gap == "") || err != nil && !strings.Contains(err.Error(), tt.gap) {
			t.Errorf("want %q, got %v", tt.gap, err)
		}
	}
}

// An attribute that a removed line sets back needs a decision, whatever other menus have.
func TestGenerateResetProtection(t *testing.T) {
	f := testFacts(t)
	b, err := os.ReadFile(filepath.Join("resources", "routeros_interface_gre.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	own, err := readOwnPart("routeros_interface_gre", b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.generate(own); err != nil {
		t.Fatal(err)
	}
	for name, why := range own.Harmless {
		delete(own.Harmless, name)
		if _, err := f.generate(own); err == nil || !strings.Contains(err.Error(), "gap: "+name+": a removed line sets it back") {
			t.Errorf("%s without a decision: %v", name, err)
		}
		own.Harmless[name] = why
	}
	own.Harmless["ipsec_secret"] = "A test."
	if _, err := f.generate(own); err == nil || !strings.Contains(err.Error(), "harmless: ipsec_secret is protective here") {
		t.Errorf("harmless for a secret: %v", err)
	}
}

// Without an answer from RouterOS about an address the generator stops, for IPv4 and where the
// standard has a comparison, too, unless the own part has both the comparison and the check.
func TestGenerateAddressWithoutAnswer(t *testing.T) {
	const stops = "src_address: DiffSuppressFunc and ValidateFunc: what RouterOS makes of an address: "
	const compare, check = "{kind: own, set: DiffSuppressFunc, to: x, why: A test.}", `{kind: own, set: ValidateFunc, to: "", why: A test.}`
	for _, tt := range []struct{ resource, menu, why, own, gap string }{
		{"routeros_interface_bridge_nat", "/interface/bridge/nat", "", "", "the probe says nothing about it (-list-probe -menu /interface/bridge/nat)"},
		{"routeros_interface_bridge_nat", "/interface/bridge/nat", "RouterOS took none", "", "RouterOS took none"},
		{"routeros_interface_bridge_nat", "/interface/bridge/nat", "", compare, "the probe says nothing about it"},
		{"routeros_interface_bridge_nat", "/interface/bridge/nat", "", check, "the probe says nothing about it"},
		{"routeros_interface_bridge_nat", "/interface/bridge/nat", "", compare + ", " + check, ""},
		{"routeros_ipv6_firewall_raw", "/ipv6/firewall/raw", "", "", "the probe says nothing about it"}, // The matchers of a firewall have a comparison.
	} {
		f := testFacts(t)
		for _, answers := range f.addresses {
			delete(answers, tt.menu+" src-address")
			if tt.why != "" {
				answers[tt.menu+" src-address"] = addressAnswers{why: tt.why}
			}
		}
		_, err := f.generate(partWith(t, "../../resources/"+tt.resource, "attributes: {src_address: {list: false, description: A test., own: ["+tt.own+"]}}"))
		if tt.gap == "" && err != nil || tt.gap != "" && (err == nil || !strings.Contains(err.Error(), stops+tt.gap)) {
			t.Errorf("%s, %q, own %q: want %q, got %v", tt.menu, tt.why, tt.own, tt.gap, err)
		}
	}
}

// So does a menu with an action, also one without a chain: without src_address a rule that
// allows is for everybody. A menu that is no rule says so.
func TestGenerateRuleWithMatchers(t *testing.T) {
	f := testFacts(t)
	const rule = "it has an action, so it is a rule with matchers: add %s to noMatchers"
	for _, tt := range []struct {
		menu, more string
		want       bool
	}{
		{"/ip/proxy/access", "", false}, // in noMatchers
		{"/ip/socks/access", "", false},
		{"/ip/firewall/calea", "", true},
		{"/system/logging", "", true},
		{"/system/logging", "harmless: {action: A test.}\n", false},
		{"/ipv6/firewall/raw", "", false},
		{"/ip/dhcp-server/alert", "", false},
	} {
		own, err := readOwnPart("test", []byte("resource: routeros_test\nmenu: "+tt.menu+"\ndocs: https://example.com\n"+tt.more))
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.generate(own) // It has other gaps, too.
		if got := err != nil && strings.Contains(err.Error(), fmt.Sprintf(rule, tt.menu)); got != tt.want {
			t.Errorf("%s %s: stops for a rule with matchers: %v, want %v: %v", tt.menu, tt.more, got, tt.want, err)
		}
	}
}

// A reference that is late has the resource wait for it, around any other call.
func TestGenerateLate(t *testing.T) {
	f := testFacts(t)
	own := partWith(t, "routeros_ip_dhcp_server_alert", "wrap: {to: other, why: A test.}")
	own.Required = nil
	own.isQuiet("valid_server", nil)
	f.probes[syntaxOrder[0]].Menus[own.Menu] = menuFresh{Added: true, Required: []string{"interface"}, Late: map[string]string{"interface": "/interface/bridge"}}
	g, err := f.generate(own)
	if err != nil {
		t.Fatal(err)
	}
	src, err := g.source()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"return waitForReference(other(&schema.Resource{", `}), "interface", "/interface/bridge")`} {
		if !strings.Contains(string(src), want) {
			t.Errorf("no %s in\n%s", want, src)
		}
	}
}

// One release is enough for a late reference, also the last one that the generator looks at. Two releases that name
// different menus are an error.
func TestGenerateLateOfEveryRelease(t *testing.T) {
	last := syntaxOrder[len(syntaxOrder)-1]
	for _, tt := range []struct{ first, last, want string }{
		{"", "/interface/bridge", ""},
		{"/interface/bridge", "", ""},
		{"/interface/bridge", "/interface/bridge", ""},
		{"/interface/bridge", "/interface/list", "late: interface is an item of /interface/bridge on one release and of /interface/list on RouterOS " + last},
	} {
		f := testFacts(t)
		own := partWith(t, "routeros_ip_dhcp_server_alert", "")
		own.Required = nil
		own.isQuiet("valid_server", nil)
		for release, menu := range map[string]string{syntaxOrder[0]: tt.first, last: tt.last} {
			m := menuFresh{Added: true, Required: []string{"interface"}}
			if menu != "" {
				m.Late = map[string]string{"interface": menu}
			}
			f.probes[release].Menus[own.Menu] = m
		}
		g, err := f.generate(own)
		if tt.want != "" {
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("want %q, got %v", tt.want, err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if src, err := g.source(); err != nil || !strings.Contains(string(src), `"interface", "/interface/bridge")`) {
			t.Errorf("%q on the first release and %q on the last: no wait: %v", tt.first, tt.last, err)
		}
	}
}

// isQuiet changes what the own part says about an empty list.
func (o *ownPart) isQuiet(name string, quiet *bool) {
	if a, ok := o.Attributes[name]; ok {
		a.Quiet = quiet
		o.Attributes[name] = a
	}
}

// An empty list is left out of an add only where a new item had no value on any release, and without a new item the own
// part has to say it.
func TestGenerateQuietList(t *testing.T) {
	const menu, arg = "/ip/dhcp-server/alert", "valid-server"
	last := syntaxOrder[len(syntaxOrder)-1]
	fresh := func(value string) menuFresh {
		return menuFresh{Added: true, Required: []string{"interface"}, Values: map[string]freshValue{arg: {Value: value}}}
	}
	for name, tt := range map[string]struct {
		first, last menuFresh
		said        string // of the own part
		quiet       bool
		want        string
	}{
		"no value":                     {fresh(""), fresh(""), "", true, ""},
		"a value on the last release":  {fresh(""), fresh("02:00:00:00:01:01"), "", false, ""},
		"a value on the first release": {fresh("02:00:00:00:01:01"), fresh(""), "", false, ""},
		"measured, and said":           {fresh(""), fresh(""), "true", false, "quiet: valid_server is no list, or the probe has measured it"},
		"not measured":                 {menuFresh{}, menuFresh{}, "", false, "valid_server: quiet: true where a new item has no values of its own there"},
		"not measured, and quiet":      {menuFresh{}, menuFresh{}, "true", true, ""},
		"not measured, and not quiet":  {menuFresh{}, menuFresh{}, "false", false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := testFacts(t)
			own := partWith(t, "routeros_ip_dhcp_server_alert", "")
			if own.Required = nil; !tt.first.Added {
				own.Required = []string{"interface"}
			}
			for _, p := range f.probes {
				delete(p.Menus, menu)
			}
			f.probes[syntaxOrder[0]].Menus[menu], f.probes[last].Menus[menu] = tt.first, tt.last
			own.isQuiet("valid_server", nil)
			if said := tt.said == "true"; tt.said != "" {
				own.isQuiet("valid_server", &said)
			}
			g, err := f.generate(own)
			if tt.want != "" {
				if err == nil || !strings.Contains(err.Error(), tt.want) {
					t.Errorf("want %q, got %v", tt.want, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := slices.Contains(g.quiet, arg); got != tt.quiet {
				t.Errorf("left out of an add: %v, want %v", got, tt.quiet)
			}
		})
	}
}

// A comparison or a check by hand next to an answer of RouterOS is an error, unless its entry knows what the answer gives.
func TestGenerateAddressByHand(t *testing.T) {
	const compare, check = "set: DiffSuppressFunc, to: x", `set: ValidateFunc, to: ""`
	const v4, v6, server = "routeros_interface_bridge_nat", "routeros_ipv6_firewall_raw", "routeros_system_ntp_client_servers"
	for _, tt := range []struct{ resource, attribute, entry, gap string }{
		{v6, "src_address", compare, "src_address: DiffSuppressFunc: the answers of RouterOS about addresses give singleHostEqual: leave"},
		{v6, "src_address", compare + ", despite: singleHostEqual", ""},
		{v6, "src_address", compare + ", despite: ipTextEqual", "give singleHostEqual: leave"},
		{v4, "src_address", check, "src_address: ValidateFunc: the answers of RouterOS about addresses give ipv4Network{first: true}.Validate: leave"},
		{v4, "src_address", check + `, despite: "ipv4Network{first: true}.Validate"`, ""},
		{v6, "src_address", check, "src_address: ValidateFunc: the answers of RouterOS about addresses give"},
		{server, "address", check, ""}, // It takes names, so the answers say nothing about a check.
		{server, "address", check + ", despite: none", "address: ValidateFunc: despite: no answer"},
		{v6, "content", check + ", despite: none", "content: ValidateFunc: despite: no answer"},
	} {
		f := testFacts(t)
		own := partWith(t, "../../resources/"+tt.resource, "attributes: {"+tt.attribute+": {list: false, description: A test., own: [{kind: own, "+tt.entry+", why: A test.}]}}")
		for name, a := range own.Attributes { // testFacts has no reads that these are for.
			a.Reads = nil
			own.Attributes[name] = a
		}
		_, err := f.generate(own)
		if tt.gap == "" && err != nil || tt.gap != "" && (err == nil || !strings.Contains(err.Error(), tt.gap)) {
			t.Errorf("%s %s, %s: want %q, got %v", tt.resource, tt.attribute, tt.entry, tt.gap, err)
		}
	}
}

// The raw form of a value is as sensitive as the value can be, in a new resource.
func TestGenerateRawForm(t *testing.T) {
	const menu = "/ip/dhcp-server/alert"
	f := testFacts(t)
	for _, menus := range f.menus {
		if info, ok := menus[menu]; ok {
			info.Read = append(slices.Clone(info.Read), "raw-on-alert", "raw-other")
			menus[menu] = info
		}
	}
	const attributes = "attributes: {raw_on_alert: {read_only: String, description: Raw one.}, raw_other: {read_only: String, description: Raw two.}}\n"
	for keys, want := range map[string]bool{"": true, "not_secrets: {raw_on_alert: A test.}": false, "existing: true": false} {
		g, err := f.generate(partWith(t, "routeros_ip_dhcp_server_alert", attributes+keys))
		if err != nil {
			t.Errorf("%q: %v", keys, err)
			continue
		}
		for _, a := range g.attributes {
			sensitive := slices.ContainsFunc(a.fields, func(f field) bool { return f.name == "Sensitive" })
			if a.name == "raw_on_alert" && sensitive != want || a.name == "raw_other" && sensitive {
				t.Errorf("%q: %s is sensitive: %v", keys, a.name, sensitive)
			}
		}
	}
}

// A list of addresses is compared by its values, and stops the generator where nobody asked RouterOS.
func TestGenerateAddressList(t *testing.T) {
	f := testFacts(t)
	const menu, arg = "/ip/dhcp-server/alert", "dns-server"
	f.withArgument(menu, arg, func(syntaxDump) argSyntax { return words("see documentation") })
	f.reads = restRead(t, f, map[string]map[string]readAnswers{"1": {menu + " " + arg: {shown: map[string]string{"2001:db8::1": "2001:db8::1"}}}})
	same := map[string]string{"2001:db8::1": "2001:db8::1", "2001:DB8:0:0::1": "2001:db8::1", "2001:db8::1/128": addressRefused}
	for name, tt := range map[string]struct {
		shown     map[string]string
		want, gap string
	}{
		"in the short form": {same, "DiffSuppressFunc: addressListEqual,", ""},
		"as a network":      {map[string]string{"2001:db8::1": "2001:db8::1/128", "2001:db8::1/128": "2001:db8::1/128"}, "", "the list needs singleHostEqual for each value"},
		"not asked":         {nil, "", "the probe says nothing about it"},
	} {
		own := partWith(t, "routeros_ip_dhcp_server_alert", "attributes: {dns_server: {description: A test., list: true, order: nothing, quiet: true}}")
		own.Removal["empty"] = append(own.Removal["empty"], "dns_server")
		f.addresses = map[string]map[string]addressAnswers{"1": {}}
		if tt.shown != nil {
			f.addresses["1"][menu+" "+arg] = addressAnswers{shown: tt.shown}
		}
		g, err := f.generate(own)
		if tt.gap != "" {
			if err == nil || !strings.Contains(err.Error(), tt.gap) {
				t.Errorf("%s: want %q, got %v", name, tt.gap, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		src, err := g.source()
		if err != nil || !strings.Contains(string(src), tt.want) {
			t.Errorf("%s: %v, no %s in\n%s", name, err, tt.want, src)
		}
	}
}

// A private key in a new resource is compared as a number, and one that is no private key as a text.
func TestGeneratePrivateKey(t *testing.T) {
	const menu = "/ip/dhcp-server/alert"
	for _, tt := range []struct {
		arg  string
		want bool
	}{{"private-key", true}, {"secret-key", false}} {
		own := partWith(t, "routeros_ip_dhcp_server_alert", "attributes: {"+snake(tt.arg)+": {description: A test., list: false}}\nsecrets: {"+snake(tt.arg)+": A test.}")
		if tt.want {
			own.Harmless = map[string]string{"private_key": "A test."}
		}
		own.Removal["empty"] = append(own.Removal["empty"], snake(tt.arg))
		f := testFacts(t)
		f.withArgument(menu, tt.arg, func(dump syntaxDump) argSyntax { return dump[menu+" on-alert"] })
		f.reads = restRead(t, f, nil)
		g, err := f.generate(own)
		if err != nil {
			t.Fatal(err)
		}
		src, err := g.source()
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(src), "DiffSuppressFunc: sameTrimmedKey,"); got != tt.want {
			t.Errorf("%s: compared as a key: %v, want %v\n%s", tt.arg, got, tt.want, src)
		}
	}
}

// partWith is an own part of testdata with other keys. An attribute replaces the
// one of its name; what is renamed or left out goes.
func partWith(t *testing.T, resource, keys string) *ownPart {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(examplesOfParts, resource+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	own, err := readOwnPart(resource, b)
	if err != nil {
		t.Fatal(err)
	}
	attributes := own.Attributes
	own.Attributes = nil
	if err := yaml.Unmarshal([]byte(keys), own); err != nil {
		t.Fatal(err)
	}
	gone := slices.Collect(maps.Values(own.Rename))
	for name := range own.LeftOut {
		gone = append(gone, name)
	}
	for _, name := range gone {
		delete(attributes, snake(name))
		for way, names := range own.Removal {
			own.Removal[way] = slices.DeleteFunc(names, func(n string) bool { return n == snake(name) })
		}
	}
	for name := range own.Rename {
		own.Removal["keep"] = append(own.Removal["keep"], name)
	}
	maps.Copy(attributes, own.Attributes)
	own.Attributes = attributes
	if own.Existing { // Such a resource sends every list, as before.
		own.isQuiet("valid_server", nil)
	}
	return own
}

// in_use is for what a destroy leaves, and a resource from before needs none.
func TestGenerateInUse(t *testing.T) {
	for _, tt := range []struct{ resource, keys, want string }{
		{"routeros_ipv6_dhcp_relay", "{}", ""}, // The destroy removes the item, and the reference with it.
		{"routeros_ipv6_dhcp_relay", "in_use: {dhcp_options: A test.}", "in_use: a destroy removes the item of /ipv6/dhcp-relay first"},
		{"routeros_ipv6_nd_settings", "{}", ""}, // no reference
		{"routeros_ipv6_nd_settings", "in_use: {queue: A test.}", "in_use: /ipv6/nd/settings has no argument for queue"},
		{"routeros_ipv6_nd_settings", `in_use: {router_advertisement_route_distance: ""}`, "in_use: no reason for router_advertisement_route_distance"},
	} {
		_, err := testFacts(t).generate(partWith(t, "../../resources/"+tt.resource, tt.keys))
		if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s, %s: want %q, got %v", tt.resource, tt.keys, tt.want, err)
		}
	}
}

// The documentation of a new resource says that a destroy leaves the values, where there is nothing to remove.
func TestGenerateDestroyLeaves(t *testing.T) {
	f := testFacts(t)
	const extra = "extra: [{kind: own, set: %s, to: other(resSchema), why: A test.}]"
	for _, tt := range []struct {
		name, keys string
		want       bool
	}{
		{"routeros_ipv6_nd_settings", "{}", true},                                 // TestGenerateAdopted has an item that RouterOS makes.
		{"routeros_ipv6_nd_settings", fmt.Sprintf(extra, "DeleteContext"), false}, // It does something else.
		{"routeros_ipv6_nd_settings", fmt.Sprintf(extra, "UpdateContext"), true},
		{"routeros_ipv6_dhcp_relay", "{}", false}, // The destroy removes it.
		{"routeros_ip_upnp", "{}", false},         // A resource from before says it in its own words, or not.
	} {
		g, err := f.generate(partWith(t, "../../resources/"+tt.name, tt.keys))
		if err != nil {
			t.Fatal(err)
		}
		got := slices.ContainsFunc(g.resourceFields(), func(f field) bool {
			text := regexp.MustCompile(`" \+\s+"`).ReplaceAllString(f.value, "") // It is written in several lines.
			return f.name == "Description" && strings.Contains(text, destroyLeaves)
		})
		if got != tt.want {
			t.Errorf("%s, %s: %v, want %v", tt.name, tt.keys, got, tt.want)
		}
	}
}

// Words that are numbers are asked about as any others, and a name keeps the length that the syntax gives.
func TestGenerateNumbersAndLengths(t *testing.T) {
	f := testFacts(t)
	const asked = "words: closed, if %s are all it takes, or open"
	for _, tt := range []struct {
		menu, arg, words string
		existing         bool
		want             string // in the attribute
		gap              string
	}{
		{menu: "/ip/socks", arg: "version", gap: fmt.Sprintf(asked, "4, 5")},
		{menu: "/ip/socks", arg: "version", words: "closed", want: `validation.StringInSlice([]string{"4", "5"}, false)`},
		{menu: "/ip/socks", arg: "version", words: "open"},
		{menu: "/ip/socks", arg: "version", existing: true},
		{menu: "/ip/traffic-flow/target", arg: "version", words: "closed", want: `{"1", "5", "9", "ipfix"}`},
		{menu: "/ip/socks/users", arg: "name", want: "validation.StringLenBetween(1, 255)"},
		{menu: "/ip/socks/users", arg: "name", existing: true, want: `KeyName: PropName("A test.")`},
		{menu: "/ip/pool", arg: "name", want: `KeyName: PropName("A test.")`},
	} {
		list := false
		own := &ownPart{Resource: "routeros_test", Menu: tt.menu, Existing: tt.existing, Attributes: map[string]ownAttribute{
			tt.arg: {Description: "A test.", List: &list, Words: tt.words}},
			Removal: map[string][]string{"unknown": {tt.arg}}}
		info, _ := f.info(tt.menu)
		a, err := f.argument(own, info, tt.arg, tt.arg, "", false)
		if got := err != nil && strings.Contains(err.Error(), asked[:len("words: closed")]); got != (tt.gap != "") || got && !strings.Contains(err.Error(), tt.gap) {
			t.Errorf("%s %s, words %q: want %q, got %v", tt.menu, tt.arg, tt.words, tt.gap, err)
		}
		if a == nil {
			t.Errorf("%s %s: no attribute: %v", tt.menu, tt.arg, err)
			continue
		}
		text := a.helper
		for _, field := range a.fields {
			text += "\n" + field.name + ": " + field.value
		}
		if !strings.Contains(text, tt.want) || tt.want == "" && strings.Contains(text, "ValidateFunc") {
			t.Errorf("%s %s, words %q, existing %t: want %q in\n%s", tt.menu, tt.arg, tt.words, tt.existing, tt.want, text)
		}
	}
}

// The router makes the items, and the resource takes the one of the interface.
func TestGenerateAdopted(t *testing.T) {
	f := testFacts(t)
	const part = `
resource: routeros_queue_interface
menu: /queue/interface
docs: https://example.com
secrets: {}
adopted: {by: interface, why: A test.}
careful: {interface: {only: [ether2], why: A test.}}
in_use: {queue: A test.}
removal: {unknown: [queue]}
example: |
  resource "routeros_queue_interface" "test" {
    interface = "ether1"
  }
attributes:
  active_queue: {read_only: String, description: A test.}
  default_queue: {read_only: String, description: A test.}
  interface: {description: A test.}
  queue: {list: false, description: A test.}
test:
  values:
    interface: [ether2, ether2]
    queue: [lifecycle-a, lifecycle-b]
`
	generate := func(part string) (*generated, error) {
		own, err := readOwnPart("test", []byte(part))
		if err != nil {
			t.Fatal(err)
		}
		return f.generate(own)
	}
	if _, err := generate(part); err == nil || !strings.Contains(err.Error(), "queue was not measured: probe the menu first (make schema-probe NAME=probe MENU=/queue/interface") {
		t.Errorf("nobody has measured it: %v", err)
	}
	// What the probe finds on a router without an interface that it may change, and on one with it.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.yaml"), []byte(part), 0o600); err != nil {
		t.Fatal(err)
	}
	parts, err := loadProbeParts(dir)
	if err != nil {
		t.Fatal(err)
	}
	dumps, err := loadSyntaxDumps("syntax")
	if err != nil {
		t.Fatal(err)
	}
	for _, interfaces := range [][]string{{"ether1", "ether2"}, {"ether1", "wifi1"}} {
		r := &adoptedRouter{menu: "/queue/interface", defaults: map[string]string{"queue": "only-hardware-queue"},
			refuse: func(_, v string) bool { return v == "none" || v == "no" || v == "auto" || v == "0" }}
		for i, name := range interfaces {
			r.rows = append(r.rows, map[string]string{".id": fmt.Sprintf("*%d", i+1), "interface": name, "queue": "only-hardware-queue"})
		}
		measured := map[string]clearBehavior{}
		p := &prober{r: r, items: parts.items}
		whys, tried := p.clearInto(context.Background(), "/queue/interface", dumps["7.25.3"], measured)
		if len(whys) != 1 || tried != slices.Contains(interfaces, "ether2") || slices.Contains(r.wrote, "ether1 queue") || r.rows[1]["queue"] != "only-hardware-queue" {
			t.Errorf("%v: tried %v, %v, wrote %v, left %v", interfaces, tried, whys, r.wrote, r.rows)
		}
		if want := map[bool]string{true: "no second one that careful for interface allows", false: "no item with interface=ether2"}[tried]; !strings.Contains(strings.Join(whys, ""), want) {
			t.Errorf("%v: want %q in %v", interfaces, want, whys)
		}
		f.cleared = map[string]map[string]clearBehavior{"7.25.3": measured}
		if _, err := generate(part); err != nil {
			t.Errorf("%v: after the probe: %v", interfaces, err)
		}
	}
	// A destroy leaves the name of a queue type there.
	left := strings.Replace(part, "in_use: {queue: A test.}\n", "", 1)
	if _, err := generate(left); err == nil || !strings.Contains(err.Error(), "gap: in_use: queue seems to name an item") {
		t.Errorf("a reference that a destroy leaves: %v", err)
	}
	if _, err := generate(left + "existing: true\n"); err != nil && strings.Contains(err.Error(), "in_use") {
		t.Errorf("a resource from before: %v", err)
	}
	if _, err := generate(strings.Replace(part, "by: interface", "by: port", 1)); err == nil || !strings.Contains(err.Error(), "/queue/interface shows no port") {
		t.Errorf("by a field that is not there: %v", err)
	}
	g, err := generate(part)
	if err != nil {
		t.Fatal(err)
	}
	source := func(src []byte, err error) string {
		if err != nil {
			t.Fatal(err)
		}
		return regexp.MustCompile(`[ \t]+`).ReplaceAllString(string(src), " ")
	}
	resource, test := source(g.source()), source(f.testData(g))
	for _, w := range []string{`CreateContext: DefaultCreateUpdateBy(resSchema, "interface"),`, `UpdateContext: DefaultCreateUpdateBy(resSchema, "interface"),`,
		"DeleteContext: DefaultSystemDelete(resSchema),", destroyLeaves, "Required: true,\n ForceNew: true,"} {
		if !strings.Contains(resource, w) {
			t.Errorf("no %s in\n%s", w, resource)
		}
	}
	for _, w := range []string{"settings: true,", `by: "interface",`, `"it says which item it is": {"interface"}`} {
		if !strings.Contains(test, w) {
			t.Errorf("no %s in\n%s", w, test)
		}
	}
	if strings.Contains(resource, "PropSkipFields") {
		t.Errorf("an import does not read what is skipped:\n%s", resource)
	}
	if e, err := g.importExample(); err != nil || !strings.Contains(e.command(), `"interface=ether1"`) {
		t.Error(e, err)
	}
	if text := source(f.testTables([]*generated{g})); !strings.Contains(text, `"/queue/interface": "queue",`) {
		t.Errorf("not in generatedUnmeasured:\n%s", text)
	}
	if other, err := generate(strings.Replace(part, "[ether2, ether2]", "[ether2, ether3]", 1)); err != nil {
		t.Error(err)
	} else if _, err = f.testData(other); err == nil || !strings.Contains(err.Error(), "the same value twice, as the test puts back only that item") {
		t.Errorf("two items: %v", err)
	}

	// A function of its own finds it.
	g, err = generate(part + "extra: [{kind: own, set: CreateContext, to: createQueueInterface(resSchema), why: A test.}]\n")
	if err != nil {
		t.Fatal(err)
	}
	if src := source(g.source()); !strings.Contains(src, "CreateContext: createQueueInterface(resSchema),") {
		t.Error(src)
	}
	if test := source(f.testData(g)); !strings.Contains(test, "settings: true,") {
		t.Errorf("the router still makes the item:\n%s", test)
	}
	// With one that removes it, the resource makes the item: two values, and a test as for others.
	g, err = generate(strings.NewReplacer("only: [ether2]", "only: [ether2, ether3]", "[ether2, ether2]", "[ether2, ether3]").Replace(part) + "extra:\n  - {kind: own, set: CreateContext, to: make(resSchema), why: A test.}\n" +
		"  - {kind: own, set: DeleteContext, to: remove(resSchema), why: A test.}\n")
	if err != nil {
		t.Fatal(err)
	}
	if test := source(f.testData(g)); strings.Contains(test, "settings: true,") || strings.Contains(test, "by: ") || strings.Contains(test, "says which item") {
		t.Errorf("a test of an item that the router makes:\n%s", test)
	}
	// Its name says no longer which item it is, so one value twice needs a reason, as with any other attribute.
	made := part + "extra:\n  - {kind: own, set: CreateContext, to: make(resSchema), why: A test.}\n  - {kind: own, set: DeleteContext, to: remove(resSchema), why: A test.}\n"
	if g, err = generate(made); err != nil {
		t.Error(err)
	} else if _, err = f.testData(g); err == nil || !strings.Contains(err.Error(), "interface has the same value twice: another one, or a reason in test.fixed") {
		t.Errorf("one name for an item that the resource makes: %v", err)
	}
	// Measured, it still has no rule: each item shows its own default.
	before := f.cleared
	f.cleared = map[string]map[string]clearBehavior{"7.25.3": {"/queue/interface queue": {Obs: clearDone, Ways: []string{"only-hardware-queue"}, Value: "default-small", Items: []string{"as found"}, New: []string{"only-hardware-queue"}}}}
	known := strings.Replace(part, "removal: {unknown: [queue]}\n", "", 1)
	if _, err := generate(known); err == nil || !strings.Contains(err.Error(), "queue: Required (own), as no one value clears it: each item has its own default, in default-queue") {
		t.Errorf("optional, and the default is another one on each item: %v", err)
	}
	required := strings.Replace(known, "queue: {list: false, description: A test.}",
		"queue: {list: false, description: A test., own: [{kind: own, set: Required, to: \"true\", why: A test.}, {kind: own, set: Optional, to: \"\", why: A test.}]}", 1)
	if g, err := generate(required); err != nil {
		t.Error(err)
	} else {
		if text := source(f.testTables([]*generated{g})); !strings.Contains(text, `pick: MikrotikItem{"interface": "ether2"},`) || !strings.Contains(text, "queue=default-small | as default-queue`") {
			t.Errorf("not on the item of ether2, or not back to its default:\n%s", text)
		}
		if text := source(tables([]*generated{g}, nil)); strings.Contains(text, "only-hardware-queue") {
			t.Errorf("a rule from the default of one item:\n%s", text)
		}
	}
	f.cleared = before
	if testing.Short() {
		t.Skip("runs the test of the resource against the fake router")
	}
	g, err = generate(part)
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	all := slices.DeleteFunc(repositoryParts(t), // They stay in the tables, or the tests miss them.
		func(o *generated) bool { return o.own.Resource == g.own.Resource })
	changes, err := f.changes(root, append(all, g))
	if err != nil {
		t.Fatal(err)
	}
	overlay := map[string]string{}
	for path, src := range changes {
		overlay[filepath.Join(root, path)] = src
	}
	tests := []string{"TestAccQueueInterfaceTest_basic", "TestEveryRemovalHasARule"}
	out, err := overlayCommand(root, t.TempDir(), overlay, nil, "test", "-v", "-run", "^("+strings.Join(tests, "|")+")$", "./routeros")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, name := range tests {
		if !strings.Contains(string(out), "--- PASS: "+name+" ") {
			t.Errorf("%s has not passed:\n%s", name, out)
		}
	}
}

// The numbers of a list are numbers (ADR-0005), with the limits of RouterOS.
func TestListOfNumbers(t *testing.T) {
	f := testFacts(t)
	for _, tt := range []struct{ menu, arg, order, kind, elem string }{
		{"/interface/wifi/configuration", "chains", "nothing", "Set", "&schema.Schema{Type: schema.TypeInt, ValidateFunc: validation.IntBetween(0, 7)}"},
		{"/interface/wifi/interworking", "operational-classes", "matters", "List", "&schema.Schema{Type: schema.TypeInt, ValidateFunc: ValidationInt(0, 4294967295)}"},
		{"/interface/wifi/interworking", "domain-names", "matters", "List", "ListElem()"},
	} {
		name := snake(tt.arg)
		own := &ownPart{Resource: "routeros_test", Menu: tt.menu, Attributes: map[string]ownAttribute{name: {Description: "A test.", List: new(true), Order: tt.order}}}
		info, _ := f.info(tt.menu)
		a, _ := f.argument(own, info, name, tt.arg, "", false) // what else it asks for does not matter here
		got := map[string]string{}
		for _, x := range a.fields {
			got[x.name] = x.value
		}
		if a.kind != tt.kind || got["Elem"] != tt.elem || got["ValidateFunc"] != "" {
			t.Errorf("%s %s: %s of %s, ValidateFunc %q, want %s of %s", tt.menu, tt.arg, a.kind, got["Elem"], got["ValidateFunc"], tt.kind, tt.elem)
		}
	}
}

func TestMatchers(t *testing.T) {
	f := testFacts(t)
	for _, tt := range []struct{ menu, arg, kind, want string }{
		{"/ip/firewall/raw", "src-mac-address", "String", "MacAddressEqual"},
		{"/ip/firewall/raw", "dst-port", "Set", "PortListElem(0)"},
		{"/ip/firewall/raw", "time", "Set", "TimeMatcherElem()"},
		{"/ip/firewall/raw", "dst-limit", "String", ""},
		{"/ip/firewall/raw", "src-address-type", "Set", `NegatableListElem("unicast", "local"`},
		{"/ip/firewall/raw", "packet-size", "String", "numberRange{negated: true}.Validate"},
		{"/ipv6/firewall/filter", "dst-address", "String", "ImplicitSingleHostCIDR6"},
		{"/ipv6/firewall/raw", "dst-address", "String", "DiffSuppressFunc: singleHostEqual"}, // measured
		{"/interface/bridge/nat", "src-mac-address", "String", "ValidationMacAddressWithMask"},
		{"/interface/bridge/nat", "vlan-id", "String", "bridgeFilterNumber(4095).Validate"},
		{"/interface/bridge/nat", "mac-protocol", "String", "macProtocols.Validate"},
		{"/interface/bridge/nat", "packet-type", "String", `"!broadcast"`},
	} {
		list := false
		own := &ownPart{Resource: "routeros_test", Menu: tt.menu, Attributes: map[string]ownAttribute{
			snake(tt.arg): {Description: "A test.", List: &list, Words: "closed", Order: "nothing"}},
			Removal: map[string][]string{"unknown": {snake(tt.arg)}}}
		if tt.kind == "Set" {
			list = true
		}
		info, _ := f.info(tt.menu)
		info.Unset = []string{tt.arg}
		a, err := f.argument(own, info, snake(tt.arg), tt.arg, "", false)
		if a == nil {
			t.Errorf("%s %s: %v", tt.menu, tt.arg, err)
			continue
		}
		var text strings.Builder
		for _, field := range a.fields {
			text.WriteString(field.name + ": " + field.value + "\n")
		}
		if a.kind != tt.kind || !strings.Contains(text.String(), tt.want) {
			t.Errorf("%s %s: %s\n%s(%v)", tt.menu, tt.arg, a.kind, &text, err)
		}
	}
	// A length in the syntax, and none in another text.
	one := func(text string) argSyntax { return argSyntax{Syntax: []syntaxNode{{Text: text}}} }
	if lo, hi, ok := lengthOf(one("string value, min length 8, max length 64")); lo != 8 || hi != 64 || !ok {
		t.Errorf("%d %d %t", lo, hi, ok)
	}
	if _, _, ok := lengthOf(one("string value")); ok {
		t.Error("a length out of nothing")
	}
}
