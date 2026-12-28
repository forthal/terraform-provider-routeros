package main

import (
	"slices"
	"strings"
	"testing"
)

const gmpPart = `
resource: routeros_test
menu: /routing/gmp
docs: https://example.com
replaced: {}
secrets: {}
example: |
  resource "routeros_test" "test" {
    exclude = true
  }
harmless: {exclude: x, interfaces: x, sources: x}
setup:
  set: {interfaces: ether1, groups: 239.192.0.1}
  other: {interfaces: ether2, groups: 239.192.0.2}
attributes:
  exclude: {description: x}
  groups: {description: x, order: nothing}
  interfaces: {description: x, order: nothing}
  sources: {description: x, order: nothing}
`

// presenceFacts are those of an argument that RouterOS shows as shown after yes. Every release that asks offers the unset, or only the last.
func presenceFacts(t *testing.T, shown map[string]string, since string) *facts {
	f := testFacts(t)
	const menu, arg = "/routing/gmp", "exclude"
	for v := range f.menus {
		m := f.menus[v][menu]
		m.Unset = slices.DeleteFunc(slices.Clone(m.Unset), func(a string) bool { return a == arg })
		if since == "" || v == since {
			m.Unset = append(m.Unset, arg)
		}
		f.menus[v][menu] = m
	}
	f.reads = map[string]map[string]readAnswers{}
	for v, s := range shown {
		f.reads[v] = map[string]readAnswers{menu + " " + arg: {shown: map[string]string{"yes": s}}}
	}
	return f
}

// A switch without a value is a yes or no that an unset turns off: RouterOS takes no as on, too.
func TestGeneratePresence(t *testing.T) {
	for name, tt := range map[string]struct {
		shown map[string]string // by release
		since string
		want  bool
	}{
		"shown without a value":      {map[string]string{"7.24.8": "", "7.25.3": ""}, "", true},
		"asked on one release":       {map[string]string{"7.25.3": ""}, "", true},
		"a value on another release": {map[string]string{"7.24.8": "", "7.25.3": "yes"}, "", false},
		"never shown":                {map[string]string{"7.25.3": readAbsent}, "", false},
		"nobody has asked":           {nil, "", false},
		"no unset on every release":  {map[string]string{"7.24.8": "", "7.25.3": ""}, "7.25.3", false},
		"no unset on any release":    {map[string]string{"7.24.8": "", "7.25.3": ""}, "none", false},
	} {
		if got := presenceFacts(t, tt.shown, tt.since).presence("/routing/gmp", "exclude"); got != tt.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
	// An argument with a syntax is what the syntax says.
	f := presenceFacts(t, nil, "")
	f.reads["7.25.3"] = map[string]readAnswers{"/routing/gmp groups": {shown: map[string]string{"yes": ""}}}
	if f.presence("/routing/gmp", "groups") {
		t.Error("the groups are a switch")
	}

	own, err := readOwnPart("routeros_test", []byte(gmpPart))
	if err != nil {
		t.Fatal(err)
	}
	f = presenceFacts(t, map[string]string{"7.24.8": "", "7.25.3": ""}, "")
	g, err := f.generate(own)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(g.attributes, func(a genAttribute) bool { return a.name == "exclude" })
	if a := g.attributes[i]; a.kind != "Bool" || !a.clear.unset {
		t.Errorf("exclude is a %s with the rule %+v", a.kind, a.clear)
	}
	if want := `MetaSetUnsetFields: PropSetUnsetFields("exclude"),`; !strings.Contains(g.body(), want) {
		t.Errorf("no %s in\n%s", want, g.body())
	}
}

// Nobody removes what the provider asks for, also where RouterOS can do without it. What clears it is no rule then, and an answer to that is an error.
func TestGenerateClearOfRequired(t *testing.T) {
	const menu, arg = "/routing/gmp", "sources"
	for _, removal := range []string{"", "removal: {unknown: [sources]}\n"} {
		f := presenceFacts(t, map[string]string{"7.25.3": ""}, "")
		for v := range f.menus {
			m := f.menus[v][menu]
			m.Unset = slices.DeleteFunc(slices.Clone(m.Unset), func(a string) bool { return a == arg })
			f.menus[v][menu] = m
		}
		for v := range f.cleared {
			f.cleared[v][menu+" "+arg] = clearBehavior{Obs: clearDone, Ways: []string{"empty"}, Value: "192.0.2.1"}
		}
		own, err := readOwnPart("routeros_test", []byte(removal+strings.Replace(strings.Replace(gmpPart, ", sources: x}", "}", 1), "sources: {description: x,",
			`sources: {own: [{kind: own, set: Required, to: "true", why: x}, {kind: own, set: Optional, to: "", why: x}], description: x,`, 1)))
		if err != nil {
			t.Fatal(err)
		}
		g, err := f.generate(own)
		if removal != "" {
			if err == nil || !strings.Contains(err.Error(), "removal: unknown: sources is never removed alone") {
				t.Errorf("an answer nobody needs: %v", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(g.attributes, func(a genAttribute) bool { return a.name == arg })
		if a := g.attributes[i]; a.clear != (clearRule{}) || !a.required() {
			t.Errorf("required: %v, and the rule is %+v", a.required(), a.clear)
		}
	}
}

// Of the attributes of ExactlyOneOf RouterOS wants one, and refuses the unset that would clear it alone. The probe cannot measure it then.
func TestGenerateClearOfOneOf(t *testing.T) {
	const menu, arg = "/routing/gmp", "sources"
	for _, offered := range []bool{true, false} {
		f := presenceFacts(t, map[string]string{"7.25.3": ""}, "")
		for v := range f.menus {
			m := f.menus[v][menu]
			m.Unset = slices.DeleteFunc(slices.Clone(m.Unset), func(a string) bool { return a == arg })
			if offered {
				m.Unset = append(m.Unset, arg)
			}
			f.menus[v][menu] = m
		}
		for v := range f.cleared {
			f.cleared[v][menu+" "+arg] = clearBehavior{Obs: clearUnknown, Why: "failure: invalid matcher"}
		}
		own, err := readOwnPart("routeros_test", []byte(strings.Replace(gmpPart, "sources: {description: x,",
			`sources: {own: [{kind: own, set: ExactlyOneOf, to: '[]string{"sources", "groups"}', why: x}], description: x,`, 1)))
		if err != nil {
			t.Fatal(err)
		}
		g, err := f.generate(own)
		if !offered {
			if err == nil || !strings.Contains(err.Error(), "sources: removal: what clears it") {
				t.Errorf("no unset, and nobody asked what clears it: %v", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(g.attributes, func(a genAttribute) bool { return a.name == arg })
		if a := g.attributes[i]; !a.clear.unset {
			t.Errorf("the rule is %+v", a.clear)
		}
	}
}
