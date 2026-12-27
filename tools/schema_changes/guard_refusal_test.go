package main

import (
	"context"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const notWritten = "the probe does not write /m "

// guarded puts the guard before a router, with the values of a that it lets through.
func guarded(r probeRouter, only ...string) *carefulRouter {
	return &carefulRouter{probeRouter: r, careful: map[string]map[string]ownCareful{"/m": {"a": {Only: only, Why: "a test"}}}}
}

// What the guard of the probe refuses never reached RouterOS: it makes no single value,
// no refused order and no refused duplicate.
func TestGuardIsNoVerdictOfAList(t *testing.T) {
	for name, tt := range map[string]struct {
		behavior   string
		samples    []string
		only       []string
		obs        listObservation
		order, dup string
		why        string
	}{
		"the pair":              {"text", []string{"s1", "s2"}, []string{"s1", "s2"}, obsUnknown, "", "", "a=s1,s2: a test"},
		"the second value":      {"text", []string{"s1", "s2"}, []string{"s1"}, obsUnknown, "", "", "a=s2: a test"},
		"the first value":       {"text", []string{"s1", "s2"}, []string{"s2"}, obsUnknown, "", "", "a=s1: a test"},
		"one value twice":       {"text", []string{"s1"}, []string{"s1"}, obsUnknown, "", "", "a=s1,s1: a test"},
		"both ways and twice":   {"text", []string{"s1", "s2"}, []string{"s1", "s2", "s1,s2"}, obsBoth, "", "", "a=s2,s1: a test"},
		"twice":                 {"text", []string{"s1", "s2"}, []string{"s1", "s2", "s1,s2", "s2,s1"}, obsBoth, "kept", "", "duplicates not measured"},
		"the other way":         {"text", []string{"s1", "s2"}, []string{"s1", "s2", "s1,s2", "s1,s1"}, obsBoth, "", "kept", "order not measured"},
		"of an array":           {"array", []string{"s1", "s2"}, []string{"s1", "s2"}, obsList, "", "", "order not measured"},
		"an array, one value":   {"array", []string{"s1", "s2"}, []string{"s1"}, obsList, "", "", "order not measured"},
		"nothing":               {"text", []string{"s1", "s2"}, []string{"s1", "s2", "s1,s2", "s2,s1", "s1,s1"}, obsBoth, "kept", "kept", ""},
		"RouterOS refuses, too": {"refuse-two", []string{"s1", "s2"}, []string{"s1", "s2", "s1,s2"}, obsSingle, "", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeRouter{values: map[string]string{"a": "old"}, behavior: map[string]string{"a": tt.behavior}}
			p := &prober{r: guarded(f, tt.only...)}
			b := p.probeArg(context.Background(), &probeTarget{path: "/m", id: "*1", values: maps.Clone(f.values)}, "a", tt.samples)
			if b.Obs != tt.obs || b.Order != tt.order || b.Dup != tt.dup || b.DupErr != "" || b.Fixed {
				t.Errorf("got %+v", b)
			}
			if tt.why == "" && b.Why != "" || !strings.Contains(b.Why, tt.why) || tt.why != "" && !strings.Contains(b.Why, notWritten) {
				t.Errorf("why %q, want %q", b.Why, tt.why)
			}
			// The file keeps the reason, also next to a verdict.
			if _, back, err := parseBehavior(b.line("/m a")); err != nil || back.Why != b.Why || back.Obs != b.Obs {
				t.Errorf("read back %+v %v", back, err)
			}
			if f.values["a"] != "old" || len(p.failedRestores) != 0 {
				t.Errorf("left %v, %v", f.values, p.failedRestores)
			}
		})
	}
	// An argument that add alone takes: the pair would be a new item.
	items := map[string]map[string]string{}
	c := guarded(fixedRouter("text", items))
	c.careful["/m"] = map[string]ownCareful{"fixed": {Only: []string{"a", "b"}, Why: "a test"}}
	p := &prober{r: c}
	add := map[string]string{"name": "t012-probe", "fixed": "a"}
	if _, _, err := c.run(context.Background(), "/m/add", "=name=t012-probe", "=fixed=a"); err != nil {
		t.Fatal(err)
	}
	b := p.probeArg(context.Background(), &probeTarget{path: "/m", id: "*1", created: true, addArgs: add, values: maps.Clone(add)}, "fixed", []string{"a", "b"})
	if b.Obs != obsUnknown || !strings.Contains(b.Why, notWritten+"fixed=a,b: a test") {
		t.Errorf("at the add: %+v", b)
	}
	// What it needs first.
	f := &fakeRouter{values: map[string]string{"a": "old", "b": "x"}, behavior: map[string]string{}}
	p = &prober{r: guarded(f, "s1")}
	b = p.probeWith(context.Background(), &probeTarget{path: "/m", id: "*1", values: maps.Clone(f.values)}, "b", []string{"s1", "s2"}, [][2]string{{"a", "s2"}})
	if b.Obs != obsUnknown || !strings.Contains(b.Why, notWritten+"a=s2") || strings.Contains(b.Why, "refused") {
		t.Errorf("needed first: %+v", b)
	}
}

// Nor does it say that nothing clears an argument.
func TestGuardIsNoVerdictOfClearing(t *testing.T) {
	dump := syntaxDump{"/m a": words("1..10"), "/m note": words("yes | no"), "/m mode": words("x | y")}
	for name, tt := range map[string]struct {
		only []string
		ways []string // what clears a on the router
		want string   // the line starts with it
		why  string
	}{
		"the way that clears it":   {[]string{"1", "2"}, []string{""}, "/m a unknown", notWritten + "a="},
		"one that does not":        {[]string{"1", "2"}, nil, "/m a unknown", notWritten + "a="},
		"another way clears it":    {[]string{"1", "2"}, []string{"!"}, "/m a cleared ways=unset", ""},
		"every value of the probe": {[]string{"7"}, []string{"!"}, "/m a unknown", "1 not written: " + notWritten + "a=1: a test"},
		"no guard":                 {nil, nil, "/m a unknown # a new item does not report it", `needed: taken no (then "false")`},
	} {
		t.Run(name, func(t *testing.T) {
			f := &clearRouter{t: t, set: map[string]func(map[string]string, string) (string, error){"a": by(tt.ways...)}}
			p := f.probe()
			if tt.only != nil {
				p.r = guarded(f, tt.only...)
			}
			got := map[string]clearBehavior{}
			p.clearInto(context.Background(), "/m", dump, got)
			line := got["/m a"].line("/m a")
			if !strings.HasPrefix(line, tt.want) || !strings.Contains(line, tt.why) {
				t.Errorf("got %s, want %s ... %s", line, tt.want, tt.why)
			}
			if len(f.items) != 0 || len(p.failedRestores) != 0 {
				t.Errorf("left %v, %v", f.items, p.failedRestores)
			}
		})
	}
}

// Two items that differ in what clears them can still have a way in common that the probe
// does not write.
func TestGuardIsNoDifference(t *testing.T) {
	for untried, want := range map[bool]clearObservation{false: clearDiffers, true: clearUnknown} {
		b := clearVerdict([]string{"needed", "full"}, []clearResult{{ways: []string{"none"}, value: "1", fresh: "-"}, {ways: []string{"0"}, value: "1", fresh: "-", untried: untried}})
		// Not guarded: a way of the one did not clear the other, and that was RouterOS.
		if b.Obs != want || b.guarded || !strings.Contains(b.Why, "needed none, full 0") {
			t.Errorf("untried %v: %+v", untried, b)
		}
	}
	b := clearVerdict([]string{"needed", "full"}, []clearResult{{ways: []string{"none"}, fresh: "-", untried: true}, {ways: []string{"none"}, fresh: "-", untried: true}})
	if b.Obs != clearDone {
		t.Errorf("one way for both: %+v", b)
	}
	// And the measurement says that it left one out.
	f := &clearRouter{t: t, set: map[string]func(map[string]string, string) (string, error){"a": by("!")}}
	p := f.probe()
	p.r = guarded(f, "1", "2")
	if r := p.clearOnItem(context.Background(), "/m", syntaxDump{"/m a": words("1..10")}, clearItem{name: "needed"}, "a"); !r.untried || r.guarded || !slices.Equal(r.ways, []string{"unset"}) {
		t.Errorf("%+v", r)
	}
}

// Nor that add requires an argument: the message of the guard names some, too.
func TestGuardIsNoVerdictOfRequired(t *testing.T) {
	ctx := context.Background()
	dump := syntaxDump{"/m a": words("1..10"), "/m test": words("yes | no"), "/m mode": words("x | y")}
	f := &clearRouter{t: t, required: "a", set: map[string]func(map[string]string, string) (string, error){}}
	p := f.probe()
	p.r = guarded(f, "7")
	if m, ok := p.fresh(ctx, "/m", dump); !ok || m.Added || len(m.Required)+len(m.Filled) != 0 || !strings.Contains(m.Why, notWritten+"a=1: a test") {
		t.Errorf("fresh: %+v", m)
	}
	if _, err := p.target(ctx, "/m", dump); err == nil || !ofGuard(err) {
		t.Errorf("target: %v", err)
	}
	if names, sure := missingArgs(&guardRefusal{"/m", "a", "1", "a test of the mode"}, "/m", dump, map[string]string{}); len(names) != 0 || sure {
		t.Errorf("it asks for %v", names)
	}
	// Each argument has the reason, and the run is not a failure for it.
	got := map[string]clearBehavior{}
	whys, tried := p.clearInto(ctx, "/m", dump, got)
	if tried || len(whys) != 3 || len(got) != 3 || !strings.Contains(got["/m mode"].Why, notWritten+"a=1") {
		t.Errorf("tried %v, %v, %+v", tried, whys, got)
	}
	if len(f.addedBy) != 0 {
		t.Errorf("added %v", f.addedBy)
	}
	// Nor where the items would only differ in what the probe does not write.
	f = &clearRouter{t: t, set: map[string]func(map[string]string, string) (string, error){"mode": by("!")}}
	p, got = f.probe(), map[string]clearBehavior{}
	p.r = guarded(f, "7")
	delete(dump, "/m test")
	if _, tried := p.clearInto(ctx, "/m", dump, got); tried || !strings.Contains(got["/m mode"].Why, "no other argument took a value: "+notWritten+"a=") {
		t.Errorf("tried %v, %+v", tried, got)
	}
}

// A run fails only where a measurement should have worked: not when disabled is all that
// is left, which the probe does not switch, but when RouterOS refused what it wrote.
func TestTriedMenus(t *testing.T) {
	for name, tt := range map[string]struct {
		dump    syntaxDump
		samples []string
		refuse  string
		tried   bool
	}{
		"disabled alone":       {syntaxDump{"/m disabled": words("yes | no"), "/m address": words("string value")}, []string{"x", "y"}, "", false},
		"another argument":     {syntaxDump{"/m disabled": words("yes | no"), "/m address": words("string value"), "/m mode": words("x | y")}, []string{"x", "y"}, "", true},
		"RouterOS refuses add": {syntaxDump{"/m disabled": words("yes | no"), "/m address": words("string value")}, []string{"x", "y"}, "failure: bad address", true},
		"by device-mode":       {syntaxDump{"/m disabled": words("yes | no"), "/m address": words("string value")}, []string{"x", "y"}, "failure: not allowed by device-mode", false},
		"by the one of an app": {syntaxDump{"/m disabled": words("yes | no"), "/m address": words("string value")}, []string{"x", "y"}, "failure: container device-mode needs to be enabled", false},
	} {
		t.Run(name, func(t *testing.T) {
			f := &clearRouter{t: t, required: "address", set: map[string]func(map[string]string, string) (string, error){
				"mode": by("!"),
				"address": func(_ map[string]string, v string) (string, error) {
					if tt.refuse != "" {
						return "", refusal(tt.refuse)
					}
					return v, nil
				}}}
			p := f.probe()
			p.samples = []sampleLine{{path: "/m", arg: "address", values: tt.samples}}
			var err error
			if p.r, err = newCarefulRouter(f, nil, tt.dump); err != nil {
				t.Fatal(err)
			}
			got := map[string]clearBehavior{}
			whys, tried := p.clearInto(context.Background(), "/m", tt.dump, got)
			if tried != tt.tried || len(got) == 0 {
				t.Errorf("tried %v, whys %v, %+v", tried, whys, got)
			}
			if b := got["/m disabled"]; b.Obs != clearUnknown || b.Why == "" || measured(got) != (name == "another argument") {
				t.Errorf("disabled: %+v, measured %v", b, measured(got))
			}
		})
	}
}

// An argument counts as guarded only when nothing else was in the way: one refusal of
// RouterOS among them, and the run should have measured it.
func TestGuardedAlone(t *testing.T) {
	byGuard, byRouter := clearResult{why: "x", guarded: true}, clearResult{why: "y"}
	for name, tt := range map[string]struct {
		results []clearResult
		want    bool
	}{
		"the guard on both":            {[]clearResult{byGuard, byGuard}, true},
		"RouterOS on both":             {[]clearResult{byRouter, byRouter}, false},
		"one of each":                  {[]clearResult{byGuard, byRouter}, false},
		"the guard, and no other item": {[]clearResult{byGuard, {why: "z", alone: true}}, true},
		"measured on one item":         {[]clearResult{{ways: []string{"!"}, fresh: "-"}, byGuard}, true},
	} {
		if b := clearVerdict([]string{"needed", "full"}, tt.results); b.Obs != clearUnknown || b.guarded != tt.want {
			t.Errorf("%s: %+v", name, b)
		}
	}
	// On one item: the values to begin with, and then the ways to clear one.
	for name, tt := range map[string]struct {
		only []string
		set  func(item map[string]string, v string) (string, error)
		want bool
	}{
		"no value, by the guard": {[]string{"7"}, by(), true},
		"no value, by both": {[]string{"1"}, func(_ map[string]string, v string) (string, error) {
			return "", refusal("failure: bad value " + v)
		}, false},
		"no way, by both": {[]string{"1", "2"}, by(), false},
	} {
		f := &clearRouter{t: t, set: map[string]func(map[string]string, string) (string, error){"a": tt.set}}
		p := f.probe()
		p.r = guarded(f, tt.only...)
		r := p.clearOnItem(context.Background(), "/m", syntaxDump{"/m a": words("1..10")}, clearItem{name: "needed"}, "a")
		if r.why == "" || !strings.Contains(r.why, notWritten) || r.guarded != tt.want {
			t.Errorf("%s: %+v", name, r)
		}
	}
	// The other arguments of an item.
	for name, tt := range map[string]struct {
		only []string
		want bool
	}{"others, by the guard": {[]string{"7"}, true}, "others, by both": {[]string{"2"}, false}} { // the guard first, then RouterOS
		f := &clearRouter{t: t, set: map[string]func(map[string]string, string) (string, error){
			"a": func(map[string]string, string) (string, error) { return "", refusal("failure: no") }}}
		p := f.probe()
		p.r = guarded(f, tt.only...)
		dump := syntaxDump{"/m a": words("1..10"), "/m mode": words("x | y")}
		if r := p.clearOnItem(context.Background(), "/m", dump, clearItem{name: "full", full: true}, "mode"); r.why == "" || r.guarded != tt.want {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

// A person has written the setup: when the guard refuses it, the run has failed, and is
// not a menu that nobody may measure.
func TestGuardedSetup(t *testing.T) {
	for name, setup := range map[string]ownSetup{
		"an item it needs": {Needs: []setupItem{{Menu: "/m", Set: map[string]string{"a": "9"}}}},
		"its own argument": {Set: map[string]string{"a": "9"}},
	} {
		f := &clearRouter{t: t, required: "a", set: map[string]func(map[string]string, string) (string, error){}}
		p := f.probe()
		p.r, p.setups = guarded(f, "1", "2"), map[string]ownSetup{"/m": setup}
		got := map[string]clearBehavior{}
		_, tried := p.clearInto(context.Background(), "/m", syntaxDump{"/m a": words("1..10"), "/m mode": words("x | y")}, got)
		if b := got["/m mode"]; !tried || b.Obs != clearUnknown || !strings.Contains(b.Why, "setup") || !strings.Contains(b.Why, notWritten+"a=9") {
			t.Errorf("%s: tried %v, %+v", name, tried, got)
		}
		if len(f.items) != 0 {
			t.Errorf("%s: left %v", name, f.items)
		}
	}
}

// Without an item nothing of a menu is measured. That is a measurement that went wrong where RouterOS
// refused the item or the setup is wrong, and not where the probe itself does not write what it takes.
func TestClearFailedWithoutItem(t *testing.T) {
	dump := syntaxDump{"/m a": words("1..10"), "/m mode": words("x | y")}
	for name, tt := range map[string]struct {
		allowed []string
		refuse  string
		setup   map[string]ownSetup
		failed  bool
	}{
		"RouterOS refuses it":   {[]string{"1", "2"}, "failure: no", nil, true},
		"the guard refuses it":  {[]string{"none"}, "", nil, false},
		"the setup is wrong":    {[]string{"1", "2"}, "", map[string]ownSetup{"/m": {Set: map[string]string{"a": "9"}}}, true},
		"device-mode forbids":   {[]string{"1", "2"}, "failure: not allowed by device-mode", nil, false},
		"there is one, and all": {[]string{"1", "2"}, "", nil, false},
	} {
		f := &clearRouter{t: t, required: "a", set: map[string]func(map[string]string, string) (string, error){"mode": by("!"),
			"a": func(_ map[string]string, v string) (string, error) {
				if tt.refuse != "" {
					return "", refusal(tt.refuse)
				}
				return v, nil
			}}}
		p := f.probe()
		p.r, p.setups = guarded(f, tt.allowed...), tt.setup
		got := map[string]clearBehavior{}
		p.clearInto(context.Background(), "/m", dump, got)
		b := got["/m mode"]
		if b.failed != tt.failed || tt.failed && b.guarded || (b.Obs == clearUnknown) != (name != "there is one, and all") {
			t.Errorf("%s: %+v", name, b)
		}
		// Another answer of the menu does not make up for it.
		reads := map[string]readAnswers{"/m mode": {by: map[string]string{"a": "x"}}}
		if answersEnough(probeResults{cleared: got, reads: reads}) == tt.failed {
			t.Errorf("%s: enough %v", name, !tt.failed)
		}
	}
}

// The reason of the guard can sound like RouterOS that never changes an argument.
func TestGuardIsNotFixed(t *testing.T) {
	const why = "nobody can change it back: it is read only then"
	if err := (&guardRefusal{"/m", "a", "s2", why}); !reFixed.MatchString(err.Error()) || routerSays(reFixed, err) {
		t.Fatalf("this test needs a reason that matches reFixed, and routerSays not to take it: %v", err)
	}
	f := &fakeRouter{values: map[string]string{"a": "old"}, behavior: map[string]string{"a": "text"}}
	p := &prober{r: &carefulRouter{probeRouter: f, careful: map[string]map[string]ownCareful{"/m": {"a": {Only: []string{"s1"}, Why: why}}}}}
	b := p.probeArg(context.Background(), &probeTarget{path: "/m", id: "*1", values: maps.Clone(f.values)}, "a", []string{"s1", "s2"})
	if b.Fixed || b.Obs != obsUnknown || !strings.Contains(b.Why, why) {
		t.Errorf("got %+v", b)
	}
}

// A menu that the probe leaves alone, or that the release lacks, does not stop the run:
// the result says why, and an earlier measurement of it stays.
func TestAskedMenus(t *testing.T) {
	dumps := map[string]syntaxDump{
		"7.24.8": {"/ip/socks port": {}, "/system/watchdog watch-address": {}, "/ip/ssh host-key-size": {}},
		"7.25.3": {"/ip/socks port": {}, "/ip/ssh/known-hosts host": {}},
	}
	menus, skipped, err := askedMenus([]string{"/ip/socks", "/system/watchdog", "/ip/ssh/known-hosts", "/ip/ssh"}, dumps, "7.24.8")
	if err != nil || !slices.Equal(menus, []string{"/ip/socks"}) || len(skipped) != 3 ||
		!strings.Contains(skipped["/system/watchdog"], "leaves this menu alone") || !strings.Contains(skipped["/ip/ssh"], "-access") ||
		skipped["/ip/ssh/known-hosts"] != "the syntax dump of RouterOS 7.24.8 has no such menu" {
		t.Errorf("%v %v %v", menus, skipped, err)
	}
	if _, _, err := askedMenus([]string{"/ip/socks", "/ip/sokcs"}, dumps, "7.24.8"); err == nil || !strings.Contains(err.Error(), "/ip/sokcs") {
		t.Errorf("a typo: %v", err)
	}

	res := newProbeResults()
	res.cleared["/ip/ssh host-key-size"] = clearBehavior{Obs: clearNever, Value: "1", Items: []string{"as found", "others changed"}, New: []string{"-", "-"}}
	res.menus["/ip/ssh"] = menuFresh{Added: true}
	for menu, why := range skipped {
		res.skip(menu, dumps["7.24.8"], why)
	}
	if b := res.cleared["/system/watchdog watch-address"]; b.Obs != clearUnknown || b.Why != skipped["/system/watchdog"] {
		t.Errorf("watchdog: %+v", b)
	}
	if m := res.menus["/ip/ssh/known-hosts"]; m.Added || m.Why != skipped["/ip/ssh/known-hosts"] {
		t.Errorf("known-hosts: %+v", m)
	}
	if !res.menus["/ip/ssh"].Added || res.cleared["/ip/ssh host-key-size"].Obs != clearNever {
		t.Errorf("an earlier measurement is gone: %+v", res)
	}
	// Written, and read again.
	dir := t.TempDir()
	files := probeFiles{filepath.Join(dir, "l", "x.txt"), filepath.Join(dir, "a", "x.txt"), filepath.Join(dir, "c", "x.txt"), filepath.Join(dir, "d", "x.txt"), filepath.Join(dir, "r", "x.txt")}
	if err := files.write("7.24.8", res); err != nil {
		t.Fatal(err)
	}
	back, err := files.kept(func(string) bool { return false }, false)
	if err != nil || back.menus["/system/watchdog"].Why != skipped["/system/watchdog"] || back.cleared["/system/watchdog watch-address"].Why != skipped["/system/watchdog"] {
		t.Errorf("read back %+v %v", back, err)
	}
}

// The apps of the catalog are never changed: the probe takes an app of its own, or none.
func TestProbeOwnApp(t *testing.T) {
	ctx := context.Background()
	dump := syntaxDump{"/app disabled": words("yes | no"), "/app yaml": words("string value"), "/app auto-update": words("yes | no")}
	for name, addError := range map[string]error{"added": nil, "refused": refusal("failure: something"), "no add": refusal("no such command"),
		"device-mode": refusal("failure: not allowed by device-mode"),
		"container":   refusal("failure: container device-mode needs to be enabled")} {
		t.Run(name, func(t *testing.T) {
			apps := map[string]map[string]string{"*1": {"name": "catalog-1", "auto-update": "false", "disabled": "true"}, "*2": {"name": "catalog-2", "auto-update": "false", "disabled": "true"}}
			last := 0
			r := routerFunc(func(s ...string) ([]map[string]string, map[string]string, error) {
				args, query := sentenceArgs(s)
				id := args[".id"] + args["numbers"]
				switch s[0] {
				case "/app/print":
					var rows []map[string]string
					for _, k := range slices.Sorted(maps.Keys(apps)) {
						if q := query[".id"]; q == "" || q == k {
							row := maps.Clone(apps[k])
							row[".id"] = k
							rows = append(rows, row)
						}
					}
					return rows, nil, nil
				case "/app/add":
					if addError != nil {
						return nil, nil, addError
					}
					if args["disabled"] != "yes" {
						t.Errorf("an app that is on: %v", s)
					}
					last++
					id := "*A" + string(rune('0'+last%10)) + strings.Repeat("0", last/10)
					apps[id] = maps.Clone(args)
					return nil, map[string]string{"ret": id}, nil
				case "/app/set", "/app/unset", "/app/remove":
					if id == "*1" || id == "*2" || id == "" {
						t.Errorf("the catalog was changed: %v", s)
					}
					switch s[0] {
					case "/app/remove":
						delete(apps, id)
					case "/app/set":
						maps.Copy(apps[id], args)
					}
					return nil, nil, nil
				}
				if strings.Contains(args["script"], "/export") {
					return nil, map[string]string{"ret": "/app\r\nset catalog-3 auto-update=yes\r\n"}, nil
				}
				return nil, map[string]string{"ret": "str"}, nil
			})
			c, err := newCarefulRouter(r, nil, dump)
			if err != nil {
				t.Fatal(err)
			}
			// Also when an own part would let it take one of them.
			p := &prober{r: c, items: map[string]ownItems{"/app": {"name", []string{"catalog-1", "catalog-2"}}}}
			if addError == nil {
				p.items = nil
			}
			got, err := p.target(ctx, "/app", dump)
			if (err == nil) != (addError == nil) || err == nil && !got.created {
				t.Fatalf("target %+v %v", got, err)
			}
			if err == nil {
				p.cleanup(ctx, got)
			}
			if m, ok := p.fresh(ctx, "/app", dump); ok == (name == "no add") || ok && (m.Added != (addError == nil) || !m.Added && m.Why == "") {
				t.Errorf("fresh %+v", m)
			}
			cleared := map[string]clearBehavior{}
			p.clearInto(ctx, "/app", dump, cleared)
			for _, arg := range []string{"yaml", "auto-update"} {
				if b := cleared["/app "+arg]; b.Obs == "" || addError != nil && (b.Obs != clearUnknown || b.Why == "") {
					t.Errorf("%s: %+v", arg, b)
				}
			}
			if len(apps) != 2 {
				t.Errorf("left %v", apps)
			}
		})
	}
}
