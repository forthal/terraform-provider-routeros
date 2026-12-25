package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

// oldRouter has one item that was there before the probe, or settings, and answers as
// RouterOS 7.25.3 does: most arguments that print does not show have no way back.
type oldRouter struct {
	values map[string]string
	unset  []string // what the command unset of the menu knows; nil without the command
	stays  bool     // and it changes nothing
	not    []string // what a set takes as !argument
	empty  []string // what an empty value clears
	refuse func(next map[string]string) error
	wrote  []string
}

func (r *oldRouter) run(_ context.Context, s ...string) ([]map[string]string, map[string]string, error) {
	args, _ := sentenceArgs(s)
	next := maps.Clone(r.values)
	switch s[0] {
	case "/m/print":
		row := maps.Clone(r.values)
		row[".id"] = "*1"
		return []map[string]string{row}, nil, nil
	case "/execute":
		return nil, map[string]string{"ret": ""}, nil
	case "/m/unset":
		if r.unset == nil {
			return nil, nil, refusal("no such command")
		}
		if !slices.Contains(r.unset, args["value-name"]) {
			return nil, nil, refusal("input does not match any value of value-name")
		}
		if !r.stays {
			delete(next, args["value-name"])
		}
	case "/m/set":
		for k, v := range args {
			name, not := strings.CutPrefix(k, "!")
			switch {
			case k == ".id":
			case not && slices.Contains(r.not, name), !not && v == "" && slices.Contains(r.empty, k):
				delete(next, name)
			case not, v == "", v == "none" && k != "certificate":
				return nil, nil, refusal("failure: invalid value for argument " + name)
			default:
				next[k] = v
			}
			if k != ".id" && !not && v != "" && v != r.values[k] {
				r.wrote = append(r.wrote, k)
			}
		}
	default:
		return nil, nil, fmt.Errorf("fake: %v", s)
	}
	if r.refuse != nil {
		if err := r.refuse(next); err != nil {
			return nil, nil, err
		}
	}
	r.values = next
	return nil, nil, nil
}

// The probe left these on a test router: speed of an Ethernet port and multicast-router
// of a bridge, which unset does not know, and vrf of a WireGuard interface, whose menu has
// no unset. Without a way back that is known, it does not write to an item of the router.
func TestNoWriteWithoutWayBack(t *testing.T) {
	for name, tt := range map[string]struct {
		unset, not, empty []string
		undo              bool
		created           bool
		wrote             bool
	}{
		"unset does not know it":       {unset: []string{"other"}},
		"no unset":                     {},
		"unset knows it":               {unset: []string{"a"}, undo: true, wrote: true},
		"measured with !argument":      {not: []string{"a"}, undo: true, wrote: true},
		"measured with an empty value": {empty: []string{"a"}, undo: true, wrote: true},
		"an item of the probe":         {created: true, wrote: true},
	} {
		t.Run(name, func(t *testing.T) {
			r := &oldRouter{values: map[string]string{"name": "x"}, unset: tt.unset, not: tt.not, empty: tt.empty}
			p := &prober{r: r, undo: map[string]bool{"/m a": tt.undo}}
			tg := &probeTarget{path: "/m", id: "*1", values: maps.Clone(r.values), created: tt.created}
			b := p.probeArg(context.Background(), tg, "a", []string{"s1", "s2"})
			if (len(r.wrote) > 0) != tt.wrote {
				t.Errorf("wrote %v", r.wrote)
			}
			if !tt.wrote && (b.Obs != obsUnknown || b.Why != whyNoUndo) {
				t.Errorf("%+v", b)
			}
			if _, left := r.values["a"]; left != tt.created || len(p.failedRestores) != 0 {
				t.Errorf("left %v, %v", r.values, p.failedRestores)
			}
		})
	}
}

// Nor does it write what another argument needs first.
func TestNoWriteNeededFirst(t *testing.T) {
	r := &oldRouter{values: map[string]string{"a": "old"}}
	p := &prober{r: r}
	tg := &probeTarget{path: "/m", id: "*1", values: maps.Clone(r.values)}
	b := p.probeWith(context.Background(), tg, "a", []string{"s1", "s2"}, [][2]string{{"b", "yes"}})
	if b.Obs != obsUnknown || b.Why != "b, needed first: "+whyNoUndo || len(r.wrote) > 0 {
		t.Errorf("%+v, wrote %v", b, r.wrote)
	}
}

// Settings are measured one after the other, with the others changed: one without a way
// back is changed neither for itself nor for another.
func TestClearSettingsNoWayBack(t *testing.T) {
	dump := syntaxDump{"/m mode": words("a | b"), "/m filter": words("a | b"), "/m policy": words("a | b"), "/m fixed": words("a | b")}
	f := &clearRouter{t: t, settings: map[string]string{"mode": "a", "fixed": "a", "speed": "2"},
		defaults: func(map[string]string) map[string]string {
			return map[string]string{"mode": "a", "speed": "1", "fixed": "a"}
		},
		set: map[string]func(map[string]string, string) (string, error){"filter": by("!"), "policy": by("a"),
			"fixed": func(map[string]string, string) (string, error) { return "", refusal("failure: abc is not possible") }}}
	before := maps.Clone(f.settings)
	p := f.probe()
	got, err := p.clearMenu(context.Background(), "/m", dump)
	if err != nil {
		t.Fatal(err)
	}
	for arg, want := range map[string]string{"policy": whyNoUndo, "fixed": whyNoRestore} {
		if b := got[arg]; b.Obs != clearUnknown || b.Why != want || slices.Contains(f.written[""], arg) {
			t.Errorf("%s: %+v, written %v", arg, b, f.written[""])
		}
	}
	for _, arg := range []string{"mode", "filter"} {
		if got[arg].Obs != clearDone {
			t.Errorf("%s: %+v", arg, got[arg])
		}
	}
	if !maps.Equal(f.settings, before) || len(p.failedRestores) != 0 {
		t.Errorf("not as before: %v %v", f.settings, p.failedRestores)
	}
}

// A CAP that is locked to its CAPsMAN does not go without a certificate, so the lock has
// to go first, whatever the order is; what stays is in the report, once.
func TestRestoreAllOrder(t *testing.T) {
	locked := func(next map[string]string) error {
		if next["lock"] == "yes" && next["certificate"] == "none" {
			return refusal("failure: can not lock to CAPsMAN without certificate")
		}
		return nil
	}
	for _, keys := range [][]string{{"certificate", "lock"}, {"lock", "certificate"}} {
		for _, not := range [][]string{{"lock"}, nil} {
			r := &oldRouter{values: map[string]string{"certificate": "auto", "lock": "yes"}, not: not, refuse: locked}
			p := &prober{r: r}
			p.restoreAll(context.Background(), &probeTarget{path: "/m", values: map[string]string{"certificate": "none"}}, keys)
			if not != nil {
				if !maps.Equal(r.values, map[string]string{"certificate": "none"}) || len(p.failedRestores) != 0 {
					t.Errorf("%v: %v, %v", keys, r.values, p.failedRestores)
				}
				continue
			}
			report := strings.Join(p.failedRestores, "\n")
			if len(p.failedRestores) != 2 || !strings.Contains(report, `by hand: /m set certificate="none"`) ||
				!strings.Contains(report, "by hand: /m set !lock") {
				t.Errorf("%v: %s", keys, report)
			}
		}
	}
}

// An unset that RouterOS takes and ignores is none: the next way, or the report.
func TestRestoreIgnoredUnset(t *testing.T) {
	for _, empty := range [][]string{{"a"}, nil} {
		r := &oldRouter{values: map[string]string{"a": "s1"}, unset: []string{"a"}, stays: true, empty: empty}
		p := &prober{r: r}
		p.restore(context.Background(), &probeTarget{path: "/m", values: map[string]string{}}, "a")
		if _, left := r.values["a"]; left != (empty == nil) || (len(p.failedRestores) == 1) != left {
			t.Errorf("%v: left %v, %v", empty, r.values, p.failedRestores)
		}
	}
}

func TestUndoes(t *testing.T) {
	two := []string{"needed", "full"}
	done := func(fresh string, ways ...string) clearBehavior {
		return clearBehavior{Obs: clearDone, Ways: ways, Value: "v", Items: two, New: []string{fresh, fresh}}
	}
	got := undoes(map[string]menuInfo{"/m": {Unset: []string{"listed", "ignored"}}}, map[string]map[string]clearBehavior{
		"7.24.8": {"/m not": done("-", "unset"), "/m empty": done("", "empty"), "/m default": done("5", "5"), "/m number": done("-", "0"),
			"/m later": done("-", "0"), "/m ignored": {Obs: clearNever, Value: "v", Items: two, New: []string{"-", "-"}}},
		"7.25.3": {"/m later": done("-", "unset"), "/m asked": {Obs: clearUnknown, Why: "x"}},
	})
	if want := map[string]bool{"/m listed": true, "/m not": true, "/m empty": true}; !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// The date and the time of the add are no default.
func TestIsNow(t *testing.T) {
	clock := map[string]string{"date": "2026-12-25", "time": "00:10:00"}
	p := &prober{r: routerFunc(func(s ...string) ([]map[string]string, map[string]string, error) {
		if s[0] != "/system/clock/print" {
			return nil, nil, errors.New("asked for something else")
		}
		return []map[string]string{clock}, nil, nil
	})}
	for v, want := range map[string]bool{
		"2026-12-25": true, "1970-01-01": false, "00:09:58": true, "23:59:59": true, "00:10:01": false, "12:00:00": false, "5m": false, "": false,
	} {
		if got := p.isNow(context.Background(), v); got != want {
			t.Errorf("%q: %v", v, got)
		}
	}
}

// A sample that needs a value of the argument itself first (the certificate of an IPsec
// identity) does not start from an item without one.
func TestClearNeedsItself(t *testing.T) {
	f := &clearRouter{t: t, set: map[string]func(map[string]string, string) (string, error){"a": by("!")}}
	p := f.probe()
	p.samples = []sampleLine{{path: "/m", arg: "a", values: []string{"x", "y"}, with: [][2]string{{"a", "z"}}}}
	got, err := p.clearMenu(context.Background(), "/m", syntaxDump{"/m a": words("x | y"), "/m b": words("x | y")})
	if b := got["a"]; err != nil || b.Obs != clearUnknown || !strings.Contains(b.Why, "a value of its own first") {
		t.Errorf("%+v %v", b, err)
	}
}
