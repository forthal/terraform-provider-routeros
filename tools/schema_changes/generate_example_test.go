package main

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestNamedResources(t *testing.T) {
	for _, tt := range []struct {
		description, attribute, example string
		want                            string
	}{
		{description: "Next to `routeros_ip_pool` and `routeros_test`."},
		{description: "See the data source `routeros_ip_services`, and `routeros_ip_firewall_*`."},
		{description: "See `routeros_ip_pol`.", want: "names routeros_ip_pol, which"},
		{attribute: "The name of a `routeros_nothing`.", want: "names routeros_nothing, which"},
		{description: "All of `routeros_nothing_*`.", want: "names routeros_nothing, which"},
		{example: `depends_on = [routeros_b.x, routeros_a.x, routeros_b.y]`, want: "names routeros_a, routeros_b, which"},
	} {
		own := &ownPart{Resource: "routeros_test", Description: tt.description, Example: tt.example,
			Attributes: map[string]ownAttribute{"a": {Description: tt.attribute}}}
		err := namedResources([]*generated{{own: own}})
		if (err != nil) != (tt.want != "") || err != nil && !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%+v: got %v", tt, err)
		}
	}
}

// The example of Kid Control had 10M, and the test and the probe only 2M/1M and 4M/3M.
func TestUntriedExample(t *testing.T) {
	for _, tt := range []struct {
		name, value, test string
		tried             []string // by the probe
		refused           bool
	}{
		{name: "another form", value: `"10M"`, test: "[2M/1M, 4M/3M]", tried: []string{"2M/1M", "4M/3M"}, refused: true},
		{name: "in the test", value: `"10M"`, test: "[20k, 2M/1M]"},
		{name: "in the probe", value: `"10M"`, test: "[2M/1M, 4M/3M]", tried: []string{"5M"}},
		{name: "nothing tried", value: `"10M"`, test: "[a, b]", refused: true},
		{name: "a name", value: `"bridge"`, test: "[a1, b1]"},
		{name: "of another resource", value: "routeros_test.other.limit", test: "[a, b]"},
	} {
		var values map[string]ownPair
		if err := yaml.Unmarshal([]byte("limit: "+tt.test), &values); err != nil {
			t.Fatal(err)
		}
		own := &ownPart{Resource: "routeros_test", Menu: "/m", Example: "resource \"routeros_test\" \"a\" {\n  limit = " + tt.value + "\n}\n"}
		own.Test.Values = values
		f := &facts{probes: map[string]probeDump{"7.25.3": {Args: map[string]argBehavior{"/m limit": {Values: tt.tried}}}}}
		if err := f.untriedExample(&generated{own: own}, "limit", "limit"); (err != nil) != tt.refused {
			t.Errorf("%s: got %v, refused is to be %t", tt.name, err, tt.refused)
		}
	}
}

// The syntax of rate-limit is any text, so nothing but this question looks at the value of the example.
func TestGenerateUntriedExample(t *testing.T) {
	f := testFacts(t)
	for value, asks := range map[string]bool{"1.5M": true, "10M": false, "2000000/1M": false} {
		own := partWith(t, "../../resources/routeros_ip_kid_control",
			"example: |\n  resource \"routeros_ip_kid_control\" \"a\" {\n    name       = \"a\"\n    rate_limit = \""+value+"\"\n  }\n")
		_, err := f.generate(own)
		if got := err != nil && strings.Contains(err.Error(), "example: rate_limit: the example has \""+value+"\""); got != asks || err != nil && !asks {
			t.Errorf("%s: got %v, the generator is to ask: %t", value, err, asks)
		}
	}
}

// A word next to free text: RouterOS keeps the start of a word as a value of its own.
func TestGenerateWordsNextToText(t *testing.T) {
	f := testFacts(t)
	const gap = "ValidateFunc: RouterOS takes any text next to"
	for _, tt := range []struct {
		menu, arg string
		own       []ownChange
		existing  bool
		gap       bool
	}{
		{menu: "/ip/proxy/access", arg: "method", gap: true},
		{menu: "/ip/proxy/access", arg: "method", own: []ownChange{{Kind: "own", Set: "ValidateFunc", To: "validateProxyMethod", Why: "A test."}}},
		{menu: "/ip/proxy/access", arg: "method", existing: true},
		{menu: "/interface/bridge/nat", arg: "chain"}, // the name of a chain: abbreviation= in known_types.txt
	} {
		list := false
		own := &ownPart{Resource: "routeros_test", Menu: tt.menu, Existing: tt.existing, Attributes: map[string]ownAttribute{
			tt.arg: {Description: "A test.", List: &list, Words: "open", Own: tt.own}}, Removal: map[string][]string{"unknown": {tt.arg}}}
		info, _ := f.info(tt.menu)
		_, err := f.argument(own, info, tt.arg, tt.arg, "", false)
		if got := err != nil && strings.Contains(err.Error(), gap); got != tt.gap {
			t.Errorf("%s %s, own %v, existing %t: got %v", tt.menu, tt.arg, tt.own, tt.existing, err)
		}
	}
}
