package main

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// What a new item has is only known where every measurement says the same, and where sending it brings it back.
func TestNewItemValue(t *testing.T) {
	cleared := func(ways, news []string) clearBehavior {
		return clearBehavior{Obs: clearDone, Ways: ways, Value: "v", Items: make([]string, len(news)), New: news}
	}
	unknown := clearBehavior{Obs: clearUnknown, Why: "no sample value"}
	words := func(w ...string) []string { return w }
	for name, tt := range map[string]struct {
		old, new clearBehavior // on 7.24.8 and 7.25.3
		want     string
		none     bool
	}{
		"the same":                  {old: cleared(words("5m"), words("5m", "5m")), new: cleared(words("5m"), words("5m", "5m")), want: "5m"},
		"a yes":                     {old: cleared(words("yes"), words("true", "true")), new: unknown, want: "true"},
		"a no":                      {old: unknown, new: cleared(words("no"), words("false", "false")), want: "false"},
		"empty":                     {old: cleared(words("empty"), words("", "")), new: unknown, want: ""},
		"not reported":              {old: cleared(words("unset"), words("-", "-")), new: unknown, want: "-"},
		"not reported, and no way":  {old: cleared(words("0"), words("-", "-")), new: unknown, none: true},
		"another on another item":   {old: cleared(words("5m", "6m"), words("5m", "6m")), new: unknown, none: true},
		"another on a newer one":    {old: cleared(words("5m"), words("5m", "5m")), new: cleared(words("6m"), words("6m", "6m")), none: true},
		"no way brings it back":     {old: cleared(words("0"), words("auto", "auto")), new: unknown, none: true},
		"nothing clears it on 7.25": {old: cleared(words("5m"), words("5m", "5m")), new: clearBehavior{Obs: clearNever}, none: true},
		"an item of the router":     {old: cleared(words("*1"), words("*1", "*1")), new: unknown, none: true},
		"not measured":              {old: unknown, new: unknown, none: true},
	} {
		f := &facts{cleared: map[string]map[string]clearBehavior{"7.24.8": {"/a b": tt.old}, "7.25.3": {"/a b": tt.new}}}
		if got, ok := f.newItemValue("/a", "b"); ok == tt.none || ok && got != tt.want {
			t.Errorf("%s: %q %t, want %q %t", name, got, ok, tt.want, !tt.none)
		}
	}
}

func TestShownSince(t *testing.T) {
	done, never := clearBehavior{Obs: clearDone}, clearBehavior{Obs: clearNever}
	unseen := clearBehavior{Obs: clearUnknown, Why: "needed: yes written, and nothing shows it"}
	unknown := clearBehavior{Obs: clearUnknown, Why: "no sample value"}
	for name, tt := range map[string]struct {
		old, mid, new clearBehavior // on 7.24.8, 7.25.3 and 7.26rc4
		want          string
	}{
		"always":           {old: done, mid: done, new: done},
		"since 7.26":       {old: unseen, mid: unseen, new: done, want: "7.26"},
		"since 7.25":       {old: unseen, mid: never, new: done, want: "7.25"},
		"no longer":        {old: done, mid: unseen, new: done},
		"never":            {old: unseen, mid: unseen, new: unseen},
		"no value to try":  {old: unknown, mid: unknown, new: done},
		"not in a release": {mid: unseen, new: done, want: "7.26"},
	} {
		f := &facts{cleared: map[string]map[string]clearBehavior{}}
		for v, b := range map[string]clearBehavior{"7.24.8": tt.old, "7.25.3": tt.mid, "7.26rc4": tt.new} {
			f.cleared[v] = map[string]clearBehavior{}
			if b.Obs != "" {
				f.cleared[v]["/a b"] = b
			}
		}
		if got := f.shownSince("/a", "b"); got != tt.want {
			t.Errorf("%s: %q, want %q", name, got, tt.want)
		}
	}
}

// The provider sets only what its schema hides and nobody has decided to keep.
func TestResets(t *testing.T) {
	f := testFacts(t)
	hidden := field{"DiffSuppressFunc", "AlwaysPresentNotUserProvided"}
	computed := field{"Computed", "true"}
	attribute := func(name, arg string, fields ...field) genAttribute {
		return genAttribute{name: name, arg: arg, kind: "String", fields: append(fields, field{"Optional", "true"})}
	}
	const menu = "/interface/bridge/port"
	for name, tt := range map[string]struct {
		a       genAttribute
		keep    []string
		isNew   bool
		want    string
		unsets  bool
		without string // a release without the measurement
		stops   string
	}{
		"hidden":                   {a: attribute("pvid", "pvid", hidden), want: "1"},
		"through a comparison":     {a: attribute("priority", "priority", field{"DiffSuppressFunc", "HexEqual"}), want: "0x80"},
		"Computed":                 {a: attribute("trusted_ra", "trusted-ra", computed), want: "false"},
		"not reported":             {a: attribute("path_cost", "path-cost", hidden), want: "-", unsets: true},
		"not reported, Computed":   {a: attribute("path_cost", "path-cost", hidden, computed)},
		"the plan shows it":        {a: attribute("pvid", "pvid")},
		"kept":                     {a: attribute("pvid", "pvid", hidden), keep: []string{"pvid"}},
		"with a default":           {a: attribute("pvid", "pvid", hidden, field{"Default", "1"})},
		"replaced":                 {a: attribute("pvid", "pvid", hidden, field{"ForceNew", "true"})},
		"required":                 {a: attribute("pvid", "pvid", hidden, field{"Required", "true"})},
		"not measured":             {a: attribute("horizon", "horizon", hidden)},
		"a new resource":           {a: attribute("pvid", "pvid", hidden), isNew: true, want: "1"},
		"a step of its own":        {a: attribute("log", "pvid", hidden)},
		"a text called enabled":    {a: attribute("enabled", "pvid", hidden, field{"Type", "schema.TypeString"}), want: "1"},
		"an attribute of a helper": {a: genAttribute{name: "arp_timeout", arg: "pvid", kind: "String", helper: "KeyArpTimeout: PropArpTimeoutRw"}, want: "1"},
		"a Computed helper":        {a: genAttribute{name: "mtu", arg: "pvid", kind: "String", helper: "KeyMtu: PropMtuRw()"}, want: "1"},
		"a Computed variable":      {a: genAttribute{name: "arp_accept", arg: "trusted-ra", kind: "Bool", helper: "KeyArpAccept: PropArpAcceptRw"}, want: "false"},
		"a helper that shows it":   {a: genAttribute{name: "comment", arg: "pvid", kind: "String", helper: "KeyComment: PropCommentRw"}},
		"a helper that replaces":   {a: genAttribute{name: "place_before", arg: "pvid", kind: "String", helper: "KeyPlaceBefore: PropPlaceBefore"}},
		"an unknown helper":        {a: genAttribute{name: "mtu", arg: "pvid", kind: "String", helper: "KeyMtu: PropNobodyHas"}, stops: "nobody can read what PropNobodyHas is"},
		"a helper with a variable": {a: genAttribute{name: "mtu", arg: "pvid", kind: "String", helper: "KeyMtu: PropMtuRw()", fields: []field{{"ForceNew", "replaces"}}}, stops: "nobody can read whether PropMtuRw() is ForceNew"},
		"protects, one is missing": {a: attribute("pvid", "pvid", hidden), without: "7.25.3", stops: "pvid protects, and nobody has measured on RouterOS 7.25.3"},
		"off protects, missing":    {a: attribute("hw", "hw", hidden), without: "7.26rc4", stops: "hw protects, and nobody has measured on RouterOS 7.26rc4"},
		"protects, and is kept":    {a: attribute("pvid", "pvid", hidden), without: "7.25.3", keep: []string{"pvid"}},
		"protects, and is shown":   {a: attribute("pvid", "pvid"), without: "7.25.3"},
		"protects nothing":         {a: attribute("edge", "edge", hidden), without: "7.25.3", want: "auto"},
	} {
		own := &ownPart{Resource: "routeros_it", Menu: menu, Existing: !tt.isNew, Removal: map[string][]string{"keep": tt.keep}}
		attributes, facts := []genAttribute{tt.a}, *f
		if tt.without != "" {
			facts.cleared = maps.Clone(f.cleared)
			facts.cleared[tt.without] = maps.Clone(f.cleared[tt.without])
			delete(facts.cleared[tt.without], menu+" "+tt.a.arg)
		}
		if err := facts.resets(own, attributes); err != nil || tt.stops != "" {
			if tt.stops == "" || err == nil || !strings.Contains(err.Error(), tt.stops) {
				t.Errorf("%s: %v, want %q", name, err, tt.stops)
			}
			continue
		}
		got := attributes[0].clear
		switch {
		case got.newValue == nil && tt.want != "":
			t.Errorf("%s: nothing, want %q", name, tt.want)
		case got.newValue != nil && *got.newValue != tt.want:
			t.Errorf("%s: %q, want %q", name, *got.newValue, tt.want)
		case got.unset != tt.unsets:
			t.Errorf("%s: unset %t, want %t", name, got.unset, tt.unsets)
		}
	}
	if !slices.Contains(ownSteps, "disabled") {
		t.Error("a removed disabled = true turns an item on: it has a step of its own")
	}
}
