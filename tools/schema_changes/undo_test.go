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
		return nil, map[string]string{"ret": "nil"}, nil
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

// An item that was there before the probe is compared as a whole: that RouterOS has taken
// the old value says neither that it is back nor that nothing else has changed.
func TestProbeMenuAsBefore(t *testing.T) {
	const report = "/m *1 "
	for name, tt := range map[string]struct {
		set    func(values map[string]string, arg, v string) // after a write
		hidden string                                        // print does not show it
		noGet  bool                                          // nor does get
		report string                                        // "" without a difference
		left   map[string]string
		wrote  bool
	}{
		"nothing": {set: func(map[string]string, string, string) {}, wrote: true},
		"the old value is taken and ignored": {set: func(values map[string]string, arg, v string) {
			if v == "old" {
				values[arg] = "s2"
			}
		}, wrote: true, report: report + "a: not restored", left: map[string]string{"a": "s2"}},
		"another argument changes, and can be put back": {set: func(values map[string]string, arg, _ string) {
			if arg == "a" {
				values["c"] = "moved"
			}
		}, wrote: true},
		"another argument changes": {set: func(values map[string]string, _, _ string) { values["c"] = "moved" },
			wrote: true, report: report + "c: not restored", left: map[string]string{"c": "moved"}},
		"another one that print does not show": {set: func(values map[string]string, _, _ string) { values["c"] = "moved" },
			hidden: "c", wrote: true, report: report + "c: not restored", left: map[string]string{"c": "moved"}},
		"not shown, and put back":    {set: func(map[string]string, string, string) {}, hidden: "a", wrote: true},
		"not shown, and get fails":   {set: func(map[string]string, string, string) {}, hidden: "a", noGet: true},
		"a secret is not in the log": {set: func(values map[string]string, _, _ string) { values["the-secret"] = "moved" }, wrote: true, report: "a secret", left: map[string]string{"the-secret": "moved"}},
	} {
		t.Run(name, func(t *testing.T) {
			before := map[string]string{"a": "old", "c": "x", "the-secret": "hunter"}
			values, wrote := maps.Clone(before), false
			p := &prober{menus: map[string]menuInfo{"/m": {Commands: []string{"set"}}}, r: routerFunc(func(s ...string) ([]map[string]string, map[string]string, error) {
				args, _ := sentenceArgs(s)
				switch s[0] {
				case "/m/print":
					row := maps.Clone(values)
					delete(row, tt.hidden)
					row[".id"] = "*1"
					return []map[string]string{row}, nil, nil
				case "/m/set":
					for k, v := range args {
						if k != ".id" {
							values[k] = v
							tt.set(values, k, v)
							wrote = wrote || k == "a" && v != "old"
						}
					}
					return nil, nil, nil
				case "/execute":
					if strings.Contains(args["script"], ":typeof") {
						return nil, map[string]string{"ret": "str"}, nil
					}
					if tt.noGet {
						return nil, nil, refusal("unknown parameter")
					}
					return nil, map[string]string{"ret": values[strings.Trim(args["script"][strings.LastIndex(args["script"], " "):], " ]")]}, nil
				}
				return nil, nil, fmt.Errorf("fake: %v", s)
			})}
			p.samples = []sampleLine{{path: "/m", arg: "a", values: []string{"s1", "s2"}}}
			seen := map[string]argBehavior{}
			var unprobed []string
			dump := syntaxDump{"/m a": words("x | y"), "/m c": words("x | y"), "/m the-secret": words("x | y")}
			p.probeMenu(context.Background(), "/m", dump, []probeCandidate{{arg: "a"}}, seen, &unprobed)
			got := strings.Join(p.failedRestores, "\n")
			if (got == "") != (tt.report == "") || !strings.Contains(got, tt.report) || len(p.failedRestores) > 1 || strings.Contains(got, "hunter") {
				t.Errorf("reported %q", got)
			}
			want := maps.Clone(before)
			maps.Copy(want, tt.left)
			if !maps.Equal(values, want) || wrote != tt.wrote {
				t.Errorf("left %v, wrote %v", values, wrote)
			}
			if b := seen["/m a"]; !tt.wrote && (b.Obs != obsUnknown || b.Why != whyNotRead) {
				t.Errorf("%+v", b)
			}
		})
	}
}

// An item that is gone after the probe is in the report.
func TestAsBeforeItemGone(t *testing.T) {
	rows := []map[string]string{{".id": "*1", "a": "old"}}
	p := &prober{r: routerFunc(func(...string) ([]map[string]string, map[string]string, error) { return rows, nil, nil })}
	compare, err := p.asBefore(context.Background(), &probeTarget{path: "/m", id: "*1"}, syntaxDump{"/m a": words("x | y")})
	if err != nil {
		t.Fatal(err)
	}
	rows = nil
	compare(context.Background())
	if len(p.failedRestores) != 1 || !strings.Contains(p.failedRestores[0], "nobody has compared it") {
		t.Errorf("%v", p.failedRestores)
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
		"7.24.8": {"/m not": done("-", "unset"), "/m empty": done("", "empty"), "/m default": done("5", "5"),
			"/m from":   done("5", "empty"), // It gives the default of a new item: an item without a value is not known.
			"/m number": done("-", "0"),
			"/m later":  done("-", "0"), "/m ignored": {Obs: clearNever, Value: "v", Items: two, New: []string{"-", "-"}}},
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

// What a new item has from the router at hand clears nothing on another one: the time of
// the add, the name of the router, and a number that RouterOS gives. The added/ line of
// such a time has picked, and no default.
func TestClearOfRouter(t *testing.T) {
	clock := map[string]string{"date": "2026-12-25", "time": "00:10:00"}
	for name, tt := range map[string]struct {
		fresh, why string
		way        string // what else clears it
		picked     bool
	}{
		"a date":                      {fresh: "2026-12-25", why: "date or the time", picked: true},
		"a time":                      {fresh: "00:09:58", why: "date or the time", picked: true},
		"the name of the router":      {fresh: "lab-router", why: "the name of the router"},
		"a number":                    {fresh: "*0", why: "a new item has *0"},
		"a number, and none gives it": {fresh: "*0", way: "none"},
		"a word":                      {fresh: "static", way: "static"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &clearRouter{t: t, defaults: func(map[string]string) map[string]string { return map[string]string{"a": tt.fresh} },
				set: map[string]func(map[string]string, string) (string, error){"a": func(_ map[string]string, v string) (string, error) {
					switch {
					case v == "x", v == "y", v == tt.fresh:
						return v, nil
					case v == "none" && tt.way == "none":
						return tt.fresh, nil
					}
					return "", refusal("failure: no")
				}}}
			p := f.probe()
			inner := p.r
			p.r = routerFunc(func(s ...string) ([]map[string]string, map[string]string, error) {
				switch s[0] {
				case "/system/clock/print":
					return []map[string]string{clock}, nil, nil
				case "/system/identity/print":
					return []map[string]string{{"name": "lab-router"}}, nil, nil
				}
				return inner.run(context.Background(), s...)
			})
			dump := syntaxDump{"/m a": words("x | y"), "/m b": words("x | y")}
			got, err := p.clearMenu(context.Background(), "/m", dump)
			b := got["a"]
			if err != nil || tt.why != "" && (b.Obs != clearUnknown || !strings.Contains(b.Why, tt.why)) || tt.why == "" && !slices.Equal(b.Ways, []string{tt.way}) {
				t.Errorf("%+v %v", b, err)
			}
			if m, ok := p.fresh(context.Background(), "/m", dump); !ok || m.Values["a"].Picked != tt.picked {
				t.Errorf("%v %+v", ok, m)
			}
		})
	}
	p := &prober{r: routerFunc(func(...string) ([]map[string]string, map[string]string, error) { return nil, nil, errors.New("none") })}
	for _, tt := range [][3]string{{"/ip/traffic-flow", "cache-entries", "256k"}, {"/ip/settings", "max-neighbor-entries", "16384"},
		{"/ip/settings", "ipv4-high-fragment-thresh", "4194304"}, {"/ipv6/settings", "max-neighbor-entries", "16384"}} {
		if why := p.ofRouter(context.Background(), tt[0], tt[1], tt[2]); !strings.Contains(why, "memory") {
			t.Errorf("%s %s: %q", tt[0], tt[1], why)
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

// The list of what was not put back keeps what other menus have in it: the comparison
// takes away lines of its own item alone, and the report has each line once.
func TestClearSettingsKeepsReport(t *testing.T) {
	stays := func(item map[string]string, _ string) (string, error) { return item["comment"], nil }
	f := &clearRouter{t: t, settings: map[string]string{"mode": "a", "comment": "mine"},
		defaults: func(map[string]string) map[string]string { return map[string]string{"mode": "a"} },
		set: map[string]func(map[string]string, string) (string, error){"comment": stays,
			"mode": func(item map[string]string, v string) (string, error) {
				if v == "b" {
					item["comment"] = "moved"
				}
				return v, nil
			}}}
	p := f.probe()
	earlier := []string{"/z b: not restored", "/z b: not restored", "/z b: not restored", "/a a: not restored"}
	p.failedRestores = slices.Clone(earlier)
	if _, err := p.clearMenu(context.Background(), "/m", syntaxDump{"/m mode": words("a | b"), "/m comment": words("x")}); err != nil {
		t.Fatal(err)
	}
	if n := len(earlier); len(p.failedRestores) != n+1 || !slices.Equal(p.failedRestores[:n], earlier) || !strings.HasPrefix(p.failedRestores[n], "/m comment: ") {
		t.Errorf("%q", p.failedRestores)
	}
	report := restoreReport(p.failedRestores)
	if !strings.HasPrefix(report, "3 change(s)") || strings.Count(report, "/z b") != 1 || p.failedRestores[0] != earlier[0] {
		t.Error(report)
	}
}

// What neither print nor get shows the clear half does not write either, also where an
// unset is known to take it back, for itself or next to another.
func TestClearSettingsNotRead(t *testing.T) {
	for name, noGet := range map[string][]string{"read": nil, "not read": {"filter"}} {
		f := &clearRouter{t: t, settings: map[string]string{"mode": "a", "speed": "2"}, hidden: []string{"filter"}, noGet: noGet,
			defaults: func(map[string]string) map[string]string { return map[string]string{"mode": "a", "speed": "1"} },
			set:      map[string]func(map[string]string, string) (string, error){"filter": by("!")}}
		p := f.probe()
		got, err := p.clearMenu(context.Background(), "/m", syntaxDump{"/m mode": words("a | b"), "/m filter": words("a | b"), "/m speed": words("1 | 2")})
		if err != nil {
			t.Fatal(err)
		}
		b, wrote := got["filter"], slices.Contains(f.written[""], "filter")
		if noGet == nil && (!wrote || len(p.notCompared) != 0) || noGet != nil && (wrote || b.Obs != clearUnknown || b.Why != whyNotRead || !slices.Equal(p.notCompared, []string{"/m filter"})) {
			t.Errorf("%s: %+v, written %v, not compared %v", name, b, f.written[""], p.notCompared)
		}
	}
}
