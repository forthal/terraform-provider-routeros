package main

import (
	"cmp"
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var stringValue = argSyntax{Syntax: []syntaxNode{{Kind: "e", Symbol: "X", Text: "string value"}}}

func fastReferences(t *testing.T) {
	wait, pause := referenceWait, referencePause
	referenceWait, referencePause = 20*time.Millisecond, time.Millisecond
	t.Cleanup(func() { referenceWait, referencePause = wait, pause })
}

// The probe reads each sample back, also those that the measurement does not need, those of
// an argument that add requires, and those that only an add takes.
func TestReads(t *testing.T) {
	dump := syntaxDump{"/m rate": stringValue, "/m address": words("a | b"), "/m fixed": words("a | b"), "/m password": stringValue,
		"/m plain": words("a | b"), "/m refused": words("a | b")}
	refuse := func(map[string]string, string) (string, error) { return "", refusal("invalid value") }
	f := &clearRouter{t: t, required: "address", set: map[string]func(map[string]string, string) (string, error){
		"rate": func(_ map[string]string, v string) (string, error) {
			switch v {
			case "0", "":
				return "", nil
			case "64000", "128000":
				return map[string]string{"64000": "64k/64k", "128000": "128k/128k"}[v], nil
			}
			return "", refusal("invalid value")
		},
		"address": func(_ map[string]string, v string) (string, error) { return "/" + v, nil },
		"fixed": func(it map[string]string, v string) (string, error) {
			if len(it) > 0 && it["address"] != "" {
				return "", refusal("can't change")
			}
			return "=" + v, nil
		},
		"password": func(_ map[string]string, v string) (string, error) { return "hash-" + v, nil },
		"refused":  refuse,
	}}
	p := f.probe()
	p.samples = []sampleLine{{path: "/m", arg: "rate", values: []string{"64000", "128000"}}}
	got := map[string]clearBehavior{}
	p.clearInto(context.Background(), "/m", dump, got)
	reads := p.takeReads()
	for arg, want := range map[string]map[string]string{
		"rate":     {"64000": "64k/64k", "128000": "128k/128k", "0": readAbsent},
		"address":  {"a": "/a", "b": "/b"},
		"plain":    {"a": "a", "b": "b"},
		"password": {"t012a": readSecret, "t012b": readSecret},
	} {
		if !maps.Equal(reads["/m "+arg].shown, want) {
			t.Errorf("%s: %v, want %v", arg, reads["/m "+arg].shown, want)
		}
	}
	if a := reads["/m refused"]; len(a.shown) != 0 || !strings.Contains(a.why, "invalid value") {
		t.Errorf("refused: %+v", a)
	}
	if len(f.items) != 0 || len(p.failedRestores) != 0 || p.reads != nil {
		t.Errorf("left: %v, %v, %v", f.items, p.failedRestores, p.reads)
	}

	reads["/m odd"] = readAnswers{shown: map[string]string{"a=b c,%3D#": "x=y (z)", "w": ""}, gone: map[string]string{"/things": goneNumber},
		fresh: map[string]string{"a=b c": "a=b c:1"}, by: map[string]string{"port": readAbsent}, why: "one # two"}
	reads["/m settings"] = readAnswers{by: map[string]string{byAny: goneName}}
	file := filepath.Join(t.TempDir(), "x.txt")
	if err := writeReads(file, "1", reads); err != nil {
		t.Fatal(err)
	}
	back, err := loadReads(file)
	if err != nil || len(back) != len(reads) {
		t.Fatalf("%v, read back %v", err, back)
	}
	for k, a := range reads {
		if b := back[k]; !maps.Equal(a.shown, b.shown) || !maps.Equal(a.gone, b.gone) || !maps.Equal(a.fresh, b.fresh) || !maps.Equal(a.by, b.by) || a.why != b.why {
			t.Errorf("%s: %+v, read back %+v", k, a, b)
		}
	}
	if text, _ := os.ReadFile(file); strings.Contains(string(text), "hash-") {
		t.Errorf("a secret in the file:\n%s", text)
	}
	for _, line := range []string{"/m a", "/m a b", "/m a =b"} {
		if err := os.WriteFile(file, []byte(line+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := loadReads(file); err == nil {
			t.Errorf("a bad line was taken: %s", line)
		}
	}
}

// Of an argument that only an add takes, the probe reads new items.
func TestReadsFixed(t *testing.T) {
	added := func(it map[string]string, v string) (string, error) { return "/" + v, nil }
	f := &clearRouter{t: t, required: "dir", set: map[string]func(map[string]string, string) (string, error){"dir": added}}
	p := f.probe()
	p.r = routerFunc(func(s ...string) ([]map[string]string, map[string]string, error) {
		if s[0] == "/m/set" {
			return nil, nil, refusal("can't change it")
		}
		return f.run(context.Background(), s...)
	})
	p.readOthers(context.Background(), "/m", syntaxDump{"/m dir": words("a | b")}, map[string]string{"dir": "a"})
	if got := p.takeReads()["/m dir"].shown; !maps.Equal(got, map[string]string{"a": "/a", "b": "/b"}) || len(f.items) != 0 {
		t.Errorf("%v, left %v", got, f.items)
	}
}

// A rule keeps the code that it has had, and a new one has none: what a value alone means, only a new item tells.
func TestReadsNewItem(t *testing.T) {
	added := 0
	f := &clearRouter{t: t, required: "chain", set: map[string]func(map[string]string, string) (string, error){
		"options": func(it map[string]string, v string) (string, error) {
			if _, code, ok := strings.Cut(it["options"], ":"); ok && v != "!" && !strings.Contains(v, ":") {
				return v + ":" + code, nil
			}
			return map[bool]string{false: v}[v == "!" || v == ""], nil
		},
		"address": func(_ map[string]string, v string) (string, error) { return v + "/32", nil },
		"once": func(it map[string]string, v string) (string, error) {
			if len(it["chain"]) == 0 {
				return "", refusal("not on an add")
			}
			return v + ":1", nil
		},
	}}
	p := f.probe()
	p.r = routerFunc(func(s ...string) ([]map[string]string, map[string]string, error) {
		if s[0] == "/m/add" {
			if added++; slices.ContainsFunc(s, func(w string) bool { return strings.HasPrefix(w, "=once=") }) {
				return nil, nil, refusal("not on an add")
			}
		}
		return f.run(context.Background(), s...)
	})
	p.samples = []sampleLine{{path: "/m", arg: "options", values: []string{"128:0", "129:0"}}}
	p.clearInto(context.Background(), "/m", syntaxDump{"/m chain": words("a | b"), "/m options": stringValue, "/m address": words("x | y"),
		"/m once": words("a | b"), "/m plain": words("a | b")}, map[string]clearBehavior{})
	reads := p.takeReads()
	if a := reads["/m options"]; a.shown["0"] != "0:0" || a.fresh["0"] != "0" || a.fresh["128:0"] != "" {
		t.Errorf("options: %+v", a)
	}
	if a := reads["/m address"]; !maps.Equal(a.fresh, map[string]string{"x": "x/32", "y": "y/32"}) {
		t.Errorf("address: %+v", a)
	}
	if a := reads["/m plain"]; len(a.fresh) != 0 {
		t.Errorf("plain: %+v", a)
	}
	if a := reads["/m once"]; a.shown["a"] != "a:1" || len(a.fresh) != 0 || !strings.Contains(a.why, "a on a new item: ") {
		t.Errorf("once: %+v", a)
	}
	if len(f.items) != 0 || len(p.failedRestores) != 0 || added == 0 {
		t.Errorf("left: %v, %v", f.items, p.failedRestores)
	}
}

// A setting that every write without it takes away, as allowed-number of /tool/sms, and one that only another one changes.
func TestReadsOthersAfter(t *testing.T) {
	defer func(h string) { *hardware = h }(*hardware)
	for _, *hardware = range []string{"", "hapax3"} {
		before := map[string]string{"mode": "a", "rate": "9", "size": "5"}
		f := &clearRouter{t: t, settings: maps.Clone(before), defaults: func(map[string]string) map[string]string { return before },
			set: map[string]func(map[string]string, string) (string, error){"servers": by("!", "")}}
		p := f.probe()
		p.r = routerFunc(func(s ...string) ([]map[string]string, map[string]string, error) {
			has := func(arg string) bool {
				return slices.ContainsFunc(s, func(w string) bool { return strings.HasPrefix(w, "="+arg+"=") })
			}
			rows, done, err := f.run(context.Background(), s...)
			if s[0] == "/m/set" && err == nil && !has("servers") {
				delete(f.settings, "servers")
			}
			if s[0] == "/m/set" && err == nil && has("mode") && !has("rate") {
				f.settings["rate"] = "1"
			}
			return rows, done, err
		})
		p.samples = []sampleLine{{path: "/m", arg: "servers", values: []string{"x"}}, {path: "/m", arg: "rate", values: []string{"20", "30"}}}
		p.clearInto(context.Background(), "/m", syntaxDump{"/m mode": words("a | b | c"), "/m rate": number(1, 100), "/m size": number(1, 100), "/m servers": stringValue},
			map[string]clearBehavior{})
		reads := p.takeReads()
		for arg, want := range map[string]map[string]string{
			"servers": {"mode": readAbsent, "rate": readAbsent, "size": readAbsent},
			"rate":    {"mode": "1"},
			"mode":    {byAny: goneName},
			"size":    {byAny: goneName},
		} {
			if *hardware != "" { // On a router that somebody uses, no more writes than needed.
				want = nil
			}
			if got := reads["/m "+arg].by; !maps.Equal(got, want) {
				t.Errorf("on %q: %s: %v, want %v", *hardware, arg, got, want)
			}
		}
		if !maps.Equal(f.settings, before) || len(p.failedRestores) != 0 {
			t.Errorf("on %q: not as before: %v, %v", *hardware, f.settings, p.failedRestores)
		}
	}
}

// The settings of a menu are read with every sample, and are as before in the end.
func TestReadsSettings(t *testing.T) {
	defer func(h string) { *hardware = h }(*hardware)
	for _, *hardware = range []string{"", "hapax3"} {
		t.Run("on "+*hardware, testReadsSettings)
	}
}

func testReadsSettings(t *testing.T) {
	f := &clearRouter{t: t, settings: map[string]string{"mode": "a", "rate": "9"}, defaults: func(map[string]string) map[string]string {
		return map[string]string{"mode": "a", "rate": "9"}
	}}
	p := f.probe()
	p.samples = []sampleLine{{path: "/m", arg: "rate", values: []string{"1", "2", "3"}}}
	got := map[string]clearBehavior{}
	p.clearInto(context.Background(), "/m", syntaxDump{"/m mode": words("a | b | c"), "/m rate": number(1, 100)}, got)
	reads := p.takeReads()
	// The measurement needs one sample. On a router that somebody uses the probe writes no more.
	if a := reads["/m rate"].shown; a["1"] != "1" || (a["2"] == "2" && a["3"] == "3") != (*hardware == "") {
		t.Errorf("rate: %v", a)
	}
	if !maps.Equal(f.settings, map[string]string{"mode": "a", "rate": "9"}) || len(p.failedRestores) != 0 {
		t.Errorf("not as before: %v, %v", f.settings, p.failedRestores)
	}
}

// usedRouter has things next to /m, whose argument thing names one of them.
type usedRouter struct {
	clearRouter
	menu   string // what /m is called
	things map[string]string
	last   int
	gone   func(f *usedRouter, item map[string]string, id string) error // when a thing in use is removed
}

func (f *usedRouter) run(ctx context.Context, s ...string) ([]map[string]string, map[string]string, error) {
	args, _ := sentenceArgs(s)
	switch s[0] {
	case "/things/add":
		f.last++
		id := "*A" + string(rune('0'+f.last))
		f.things[id] = args["name"]
		return nil, map[string]string{"ret": id}, nil
	case "/things/remove":
		items := maps.Clone(f.items)
		if f.settings != nil {
			items[""] = f.settings
		}
		for id, it := range items {
			if it["thing"] == f.things[args[".id"]] {
				if err := f.gone(f, it, id); err != nil {
					return nil, nil, err
				}
			}
		}
		delete(f.things, args[".id"])
		return nil, nil, nil
	}
	s = slices.Clone(s)
	s[0] = strings.Replace(s[0], cmp.Or(f.menu, "/m")+"/", "/m/", 1)
	if s[0] == "/execute" {
		s[1] = strings.ReplaceAll(s[1], cmp.Or(f.menu, "/m")+" ", "/m ")
	}
	if set := args["thing"]; set != "" && !slices.Contains(slices.Collect(maps.Values(f.things)), set) && set != "own" {
		return nil, nil, refusal("input does not match any value of thing")
	}
	return f.clearRouter.run(ctx, s...)
}

// The probe removes an item while another one uses it, and reads what is left.
func TestInUse(t *testing.T) {
	fastReferences(t)
	number := func(_ *usedRouter, it map[string]string, id string) error { it["thing"] = "*8"; return nil }
	for name, tt := range map[string]struct {
		gone     func(f *usedRouter, item map[string]string, id string) error
		kind     string // settings, adopted, or items
		menu     string
		hardware string
		arg      string // another one than thing
		other    bool   // a later item of the setup needs it, too
		want     string
		why      string
	}{
		"number":  {gone: number, want: goneNumber},
		"refused": {gone: func(*usedRouter, map[string]string, string) error { return refusal("in use") }, want: goneNo},
		"kept":    {gone: func(*usedRouter, map[string]string, string) error { return nil }, want: goneName},
		"absent":  {gone: func(_ *usedRouter, it map[string]string, _ string) error { delete(it, "thing"); return nil }, want: readAbsent},
		"value":   {gone: func(_ *usedRouter, it map[string]string, _ string) error { it["thing"] = "own"; return nil }, want: "own"},
		"removed": {gone: func(f *usedRouter, _ map[string]string, id string) error { delete(f.items, id); return nil }, want: goneItem},

		"settings":               {gone: number, kind: "settings", want: goneNumber},
		"settings, refuse":       {gone: func(*usedRouter, map[string]string, string) error { return refusal("in use") }, kind: "settings", want: goneNo},
		"adopted":                {gone: number, kind: "adopted", want: goneNumber},
		"adopted, not one":       {gone: number, kind: "adopted, not one", why: "no item of /m that the probe may change"},
		"adopted, a real router": {gone: number, kind: "adopted", hardware: "hapax3", why: "only on a virtual router"},
		"no value before":        {gone: number, kind: "empty", why: "could not put one back"},
		"risky":                  {gone: number, menu: "/ip/cloud", why: "the probe does not write it"},
		"a secret of the router": {gone: number, kind: "settings", arg: "password", why: whySecret},
		"needed twice":           {gone: number, other: true, why: "another item of the setup needs t012-extra1"},
	} {
		t.Run(name, func(t *testing.T) {
			defer func(h string) { *hardware = h }(*hardware)
			*hardware = tt.hardware
			arg := "thing"
			menu := cmp.Or(tt.menu, "/m")
			f := &usedRouter{gone: tt.gone, things: map[string]string{}, menu: menu}
			f.t = t
			p := f.probe()
			p.r = f
			var before map[string]string
			switch tt.kind {
			case "settings", "empty":
				f.settings = map[string]string{"thing": "own", "other": "x"}
				if tt.kind == "empty" {
					delete(f.settings, "thing")
				}
				before = maps.Clone(f.settings)
			case "adopted", "adopted, not one":
				f.items["*1"] = map[string]string{"port": "ether2", "thing": "own"}
				f.items["*2"] = map[string]string{"port": "ether1", "thing": "own"}
				p.items = map[string]ownItems{menu: {"port", []string{"ether2"}}}
				if tt.kind != "adopted" {
					p.items[menu] = ownItems{"port", []string{"ether1", "ether7"}}
				}
			}
			dump := syntaxDump{menu + " " + arg: stringValue, menu + " port": stringValue}
			setup := ownSetup{Other: map[string]string{arg: "t012-extra1"}, Needs: []setupItem{
				{Menu: "/things", Set: map[string]string{"name": "t012-extra1"}}, {Menu: "/things", Set: map[string]string{"name": "t012-extra2"}}}}
			if tt.other {
				setup.Needs[1].Set["of"] = "t012-extra1"
			}
			if tt.arg != "" {
				arg = tt.arg
				dump[menu+" "+arg], setup.Other = stringValue, map[string]string{arg: "t012-extra1"}
				f.settings[arg] = "own"
				before = maps.Clone(f.settings)
			}
			if tt.menu != "" { // A field of risky.go that takes the name of an item.
				arg = "back-to-home-vpn"
				dump[menu+" "+arg] = stringValue
				setup.Other[arg] = "t012-extra1"
			}
			p.setups = map[string]ownSetup{menu: setup}
			p.inUse(context.Background(), menu, dump)
			a := p.answersOf(menu, arg)
			if a.gone["/things"] != tt.want || !strings.Contains(a.why, tt.why) || (tt.why == "") != (a.why == "") {
				t.Errorf("%+v, want %q %q", a, tt.want, tt.why)
			}
			if tt.menu != "" && slices.ContainsFunc(slices.Collect(maps.Values(f.written)), func(w []string) bool { return slices.Contains(w, arg) }) {
				t.Error("it wrote a risky field")
			}
			if before != nil && !maps.Equal(before, f.settings) {
				t.Errorf("not as before: %v, %v", f.settings, before)
			}
			if strings.HasPrefix(tt.kind, "adopted") {
				if len(f.items) != 2 || f.items["*1"]["thing"] != "own" || f.items["*2"]["thing"] != "own" {
					t.Errorf("not as before: %v", f.items)
				}
			} else if len(f.items) != 0 {
				t.Errorf("left on the router: %v", f.items)
			}
			if len(f.things) != 0 || len(p.failedRestores) != 0 {
				t.Errorf("left on the router: %v, %v", f.things, p.failedRestores)
			}
		})
	}
}
