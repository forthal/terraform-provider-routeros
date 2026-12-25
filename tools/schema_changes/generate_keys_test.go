package main

import (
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
		{"left out", "/ip/dhcp-server/alert", "left_out: {alert_timeout: A test.}", []string{`MetaSkipFields: PropSkipFields("alert_timeout"),`}, ""},
		{"left out, and required", "/ip/dhcp-server/alert", "left_out: {interface: A test.}", nil, "interface"},
		{"a shared attribute", "/ip/dhcp-server/alert", "attributes: {disabled: {use: PropDisabledRw}}", []string{"KeyDisabled: PropDisabledRw,"}, ""},
		{"absent", "/ip/dhcp-server/alert", "attributes: {color: {description: A test., absent: A test., type: String}}", []string{`"color": {`}, ""},
		{"absent, without a type", "/ip/dhcp-server/alert", "attributes: {color: {description: A test., absent: A test.}}", nil, "color"},
		{"since", "/ip/dhcp-server/alert", "attributes: {alert_timeout: {description: A test., since: \"7.25\"}}", []string{"A test. RouterOS 7.25+."}, ""},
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
	return own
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
removal: {unknown: [queue]}
example: |
  resource "routeros_queue_interface" "test" {
    interface = "ether1"
  }
attributes:
  active_queue: {read_only: String, description: A test.}
  default_queue: {read_only: String, description: A test.}
  interface:
    read_only: String
    description: A test.
    own:
      - {kind: own, set: Required, to: "true", why: A test.}
      - {kind: own, set: Computed, why: A test.}
  queue: {list: false, description: A test.}
`
	own, err := readOwnPart("test", []byte(part))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.generate(own); err == nil || !strings.Contains(err.Error(), "a CreateContext in extra that finds the item by interface") {
		t.Errorf("%v", err)
	}
	own, err = readOwnPart("test", []byte(part+"extra: [{kind: own, set: CreateContext, to: createQueueInterface(resSchema), why: A test.}]\n"))
	if err != nil {
		t.Fatal(err)
	}
	g, err := f.generate(own)
	if err != nil {
		t.Fatal(err)
	}
	src, err := g.source()
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"CreateContext: createQueueInterface(resSchema),", "UpdateContext: DefaultCreateUpdate(resSchema),", "DeleteContext: DefaultSystemDelete(resSchema),"} {
		if !strings.Contains(string(src), w) {
			t.Errorf("no %s in\n%s", w, src)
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
		{"/ipv6/firewall/raw", "dst-address", "String", "ImplicitSingleHostCIDR6"},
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
