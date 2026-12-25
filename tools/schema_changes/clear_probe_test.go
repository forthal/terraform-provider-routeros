package main

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	api "github.com/go-routeros/routeros/v3"
	"github.com/go-routeros/routeros/v3/proto"
)

// clearRouter is a router with one menu, /m, whose arguments behave as those of
// RouterOS do towards an update that clears them.
type clearRouter struct {
	t        *testing.T
	settings map[string]string // of a menu without items; nil with items
	required string
	// defaults are what an item has of an argument nobody set, by what it has.
	defaults func(item map[string]string) map[string]string
	// set answers a write: what is kept ("" removes the value), or a refusal.
	// An unset comes as "!".
	set map[string]func(item map[string]string, v string) (string, error)
	// hidden arguments are not reported.
	hidden []string
	// noExport is what the router answers instead of an export.
	noExport string
	// emptyExports is how many exports come without a setting, by mistake.
	emptyExports int
	// lateExports is how many of them leave out the hidden arguments.
	lateExports int
	exports     int            // so far
	firstWrite  map[string]int // how many exports there were, by argument

	items   map[string]map[string]string
	addedBy map[string][]string // the arguments of the add, by item
	written map[string][]string // the arguments set later, by item
	last    int
}

func (f *clearRouter) read(item map[string]string) map[string]string {
	out := map[string]string{}
	if f.defaults != nil {
		maps.Copy(out, f.defaults(item))
	}
	maps.Copy(out, item)
	maps.DeleteFunc(out, func(k, _ string) bool { return slices.Contains(f.hidden, k) })
	for k, v := range out {
		out[k] = map[string]string{"yes": "true", "no": "false"}[v]
		if out[k] == "" {
			out[k] = v
		}
	}
	return out
}

func (f *clearRouter) write(item map[string]string, k, v string) error {
	if name, ok := strings.CutPrefix(k, "!"); ok {
		k, v = name, "!"
	}
	if yes, ok := map[string]string{"true": "yes", "false": "no"}[v]; ok {
		v = yes // both are taken
	}
	if set := f.set[k]; set != nil {
		var err error
		if v, err = set(item, v); err != nil {
			return err
		}
		if v == "" {
			delete(item, k)
			return nil
		}
	} else if v == "!" || v == "" || v == "none" || v == "auto" {
		return refusal("failure: invalid value for argument " + k)
	}
	item[k] = v
	return nil
}

func (f *clearRouter) run(_ context.Context, s ...string) ([]map[string]string, map[string]string, error) {
	args, query := sentenceArgs(s)
	id := args[".id"] + args["numbers"] + query[".id"]
	switch s[0] {
	case "/m/print":
		if f.settings != nil {
			return []map[string]string{f.read(f.settings)}, nil, nil
		}
		var rows []map[string]string
		for _, k := range slices.Sorted(maps.Keys(f.items)) {
			if id == "" || id == k {
				it := f.read(f.items[k])
				it[".id"] = k
				rows = append(rows, it)
			}
		}
		return rows, nil, nil
	case "/m/add":
		if f.required != "" && args[f.required] == "" {
			return nil, nil, refusal("failure: missing =" + f.required + "=")
		}
		f.last++
		id := fmt.Sprintf("*%X", f.last)
		item := map[string]string{}
		for k, v := range args {
			if err := f.write(item, k, v); err != nil {
				return nil, nil, err
			}
		}
		f.items[id], f.addedBy[id] = item, slices.Sorted(maps.Keys(args))
		return nil, map[string]string{"ret": id}, nil
	case "/m/remove":
		delete(f.items, id)
		return nil, nil, nil
	case "/m/unset":
		args = map[string]string{"!" + args["value-name"]: ""}
		fallthrough
	case "/m/set":
		item := f.settings
		if item == nil {
			item = f.items[id]
		}
		next := maps.Clone(item)
		for k, v := range args {
			if k == ".id" {
				continue
			}
			if err := f.write(next, k, v); err != nil {
				return nil, nil, err
			}
			arg := strings.TrimPrefix(k, "!")
			f.written[id] = append(f.written[id], arg)
			if _, ok := f.firstWrite[arg]; !ok {
				f.firstWrite[arg] = f.exports
			}
		}
		clear(item)
		maps.Copy(item, next)
		return nil, nil, nil
	case "/execute":
		if args["script"] != "/m/export show-sensitive" {
			return nil, nil, fmt.Errorf("fake: %v", s)
		}
		line := ""
		defaults := f.defaults(f.settings)
		f.exports++
		for _, k := range slices.Sorted(maps.Keys(f.settings)) {
			if f.settings[k] != defaults[k] && (f.exports > f.lateExports || !slices.Contains(f.hidden, k)) {
				line += fmt.Sprintf(" %s=%s", k, f.settings[k])
			}
		}
		if f.noExport != "" {
			return nil, map[string]string{"ret": f.noExport}, nil
		}
		// As RouterOS 7.25.3 writes it: with the defaults alone there is only the header.
		text := "# 2026-12-25 15:30:30 by RouterOS 7.25.3\r\n# software id = \r\n#\r\n"
		if f.emptyExports--; line != "" && f.emptyExports < 0 {
			text += "/m\r\nset" + line + "\r\n"
		}
		return nil, map[string]string{"ret": text}, nil
	}
	return nil, nil, fmt.Errorf("fake: %v", s)
}

func (f *clearRouter) probe() *prober {
	f.items, f.addedBy, f.written = map[string]map[string]string{}, map[string][]string{}, map[string][]string{}
	f.exports, f.firstWrite = 0, map[string]int{}
	return &prober{r: f}
}

// refusal is how RouterOS refuses a command; any other error is a lost connection.
func refusal(message string) error {
	return &api.DeviceError{Sentence: &proto.Sentence{Word: "!trap", Map: map[string]string{"message": message}}}
}

func words(list string) argSyntax {
	return argSyntax{Syntax: []syntaxNode{{Kind: "d", Symbol: "X", Text: list}}}
}

// by keeps a value, and clears it for one of ways: unset is "!", empty is "".
func by(ways ...string) func(map[string]string, string) (string, error) {
	return func(_ map[string]string, v string) (string, error) {
		switch {
		case slices.Contains(ways, v):
			return "", nil
		case v == "!" || v == "" || v == "none" || v == "auto" || v == "0":
			return "", refusal("failure: invalid value")
		}
		return v, nil
	}
}

func TestClearMenu(t *testing.T) {
	text := argSyntax{Syntax: []syntaxNode{{Kind: "e", Symbol: "X", Text: "string value"}}}
	prefix := argSyntax{Syntax: []syntaxNode{{Kind: "e", Symbol: "Address", Text: "A.B.C.D/M    (IP prefix)"}}}
	dump := syntaxDump{
		"/m address": prefix, "/m disabled": words("yes | no"), "/m advertise": words("yes | no"), "/m note": text,
		"/m pool": {Syntax: text.Syntax, Completion: map[string][]string{"none": {"dhcp"}}}, "/m limit": words("low | high"),
		"/m stuck": text, "/m silent": text, "/m mode": words("a | b"), "/m speed": words("slow | fast"), "/m comment": text,
	}
	f := &clearRouter{t: t, required: "address", hidden: []string{"silent"},
		defaults: func(it map[string]string) map[string]string {
			d := map[string]string{"disabled": "no", "advertise": "no", "speed": "slow"}
			if strings.HasSuffix(it["address"], "/24") { // as the prefix of an IPv6 address
				d["advertise"] = "yes"
			}
			if it["mode"] != "" { // only the item with the other arguments has it
				d["speed"] = "fast"
			}
			return d
		},
		set: map[string]func(map[string]string, string) (string, error){
			"note": by(""), "limit": by("!", "none"), "mode": by("!"),
			// An empty value is the start of the name of the only pool.
			"pool": func(_ map[string]string, v string) (string, error) {
				switch v {
				case "!":
					return "", refusal("failure: cannot unset")
				case "none":
					return "", nil
				case "":
					return "dhcp", nil
				}
				return v, nil
			},
			"stuck": func(it map[string]string, v string) (string, error) {
				if v == "" || v == "!" { // taken, and nothing changes
					return it["stuck"], nil
				}
				return v, nil
			},
		},
	}
	p := f.probe()
	got, err := p.clearMenu(context.Background(), "/m", dump)
	if err != nil {
		t.Fatal(err)
	}
	for arg, want := range map[string]string{
		"disabled":  "cleared ways=no value=yes items=needed,other,full new=false,false,false",
		"advertise": "differs value=no items=needed,other,full new=true,false,true # what clears it depends on the item: needed yes, other no, full yes",
		"note":      "cleared ways=empty value=t012a items=needed,other,full new=-,-,-",
		"pool":      "cleared ways=none value=dhcp items=needed,other,full new=-,-,-",
		"limit":     "cleared ways=unset,none value=high items=needed,other,full new=-,-,-",
		"stuck":     "never value=t012a items=needed,other,full new=-,-,-",
		"speed":     "differs value=fast items=needed,other,full new=slow,slow,fast # what clears it depends on the item: needed slow, other slow, full fast",
	} {
		if line := got[arg].line("/m " + arg); line != "/m "+arg+" "+want {
			t.Errorf("got  %s\nwant /m %s %s", line, arg, want)
		}
	}
	if b := got["silent"]; b.Obs != clearUnknown || !strings.Contains(b.Why, "nothing shows it") {
		t.Errorf("silent: %+v", b)
	}
	for _, arg := range []string{"address", "comment"} {
		if _, ok := got[arg]; ok {
			t.Errorf("%s: measured", arg)
		}
	}
	// No argument was measured on an item that was added with it.
	for id, written := range f.written {
		for _, arg := range written {
			if slices.Contains(f.addedBy[id], arg) {
				t.Errorf("%s was written to an item added with it (%v)", arg, f.addedBy[id])
			}
		}
	}
	if len(f.items) != 0 || len(p.failedRestores) != 0 {
		t.Errorf("left on the router: %v %v", f.items, p.failedRestores)
	}
}

// The setup of a menu can say what the second item is, where the syntax tells
// no two kinds apart.
func TestClearMenuOther(t *testing.T) {
	dump := syntaxDump{"/m kind": {Syntax: []syntaxNode{{Kind: "e", Symbol: "X", Text: "string value"}}}, "/m on": words("yes | no")}
	f := &clearRouter{t: t, required: "kind", defaults: func(it map[string]string) map[string]string {
		return map[string]string{"on": map[bool]string{true: "yes", false: "no"}[it["kind"] == "special"]}
	}}
	p := f.probe()
	got, _ := p.clearMenu(context.Background(), "/m", dump)
	if b := got["on"]; b.Obs != clearDone || !slices.Equal(b.Items, []string{"needed", "other"}) {
		t.Errorf("without the setup: %+v", b)
	}
	p = f.probe()
	p.setups = map[string]ownSetup{"/m": {Other: map[string]string{"kind": "special"}}}
	got, _ = p.clearMenu(context.Background(), "/m", dump)
	if b := got["on"]; b.Obs != clearDiffers {
		t.Errorf("with the setup: %+v", b)
	}
}

// With nothing else to change, there is one kind of item, and no verdict.
func TestClearMenuOneItem(t *testing.T) {
	f := &clearRouter{t: t, set: map[string]func(map[string]string, string) (string, error){"note": by("")}}
	got, err := f.probe().clearMenu(context.Background(), "/m", syntaxDump{"/m note": words("a | b")})
	if b := got["note"]; err != nil || b.Obs != clearUnknown || !strings.Contains(b.Why, "measured on 1 item(s), and it takes two") {
		t.Errorf("%+v %v", b, err)
	}
}

func TestClearSettings(t *testing.T) {
	number := argSyntax{Syntax: []syntaxNode{{Kind: "d", Symbol: "Port", Text: "1..65535    (integer number)"}}}
	dump := syntaxDump{
		"/m enabled": words("yes | no"), "/m dummy": words("yes | no"), "/m port": number, "/m timeout": number,
		"/m servers": {Syntax: []syntaxNode{{Kind: "e", Symbol: "X", Text: "string value"}}},
	}
	before := map[string]string{"enabled": "no", "dummy": "yes", "port": "1813", "timeout": "77", "servers": "x"}
	f := &clearRouter{t: t, settings: maps.Clone(before),
		defaults: func(map[string]string) map[string]string {
			return map[string]string{"enabled": "no", "dummy": "yes", "port": "1813", "timeout": "30"}
		},
		set: map[string]func(map[string]string, string) (string, error){"servers": by("")},
	}
	p := f.probe()
	got, err := p.clearMenu(context.Background(), "/m", dump)
	if err != nil {
		t.Fatal(err)
	}
	for arg, want := range map[string]string{
		"enabled": "cleared ways=no value=yes items=as%20found,others%20changed new=false,false",
		"dummy":   "cleared ways=yes value=no items=as%20found,others%20changed new=true,true",
		"port":    "cleared ways=1813 value=1 items=as%20found,others%20changed new=1813,1813",
		// Somebody had changed it: the value found is not the default.
		"timeout": "unknown # measured on 0 item(s), and it takes two: as found: it was changed before the probe, so its default is not known, and nothing else cleared it",
		"servers": "cleared ways=empty value=t012a items=as%20found,others%20changed new=-,-",
	} {
		if line := got[arg].line("/m " + arg); line != "/m "+arg+" "+want {
			t.Errorf("got  %s\nwant /m %s %s", line, arg, want)
		}
	}
	if !maps.Equal(f.settings, before) || len(p.failedRestores) != 0 {
		t.Errorf("not as before: %v %v", f.settings, p.failedRestores)
	}
}

// A menu where nobody has changed anything has an export without a setting.
func TestClearSettingsDefaults(t *testing.T) {
	dump := syntaxDump{"/m enabled": words("yes | no"), "/m auth": words("none | password"), "/m filter": words("a | b")}
	defaults := map[string]string{"enabled": "no", "auth": "none"}
	for name, tt := range map[string]struct {
		noExport  string
		want      map[string]string
		untouched string
	}{
		"defaults": {want: map[string]string{
			"enabled": "cleared ways=no value=yes items=as%20found,others%20changed new=false,false",
			"auth":    "cleared ways=none value=password items=as%20found,others%20changed new=none,none",
			"filter":  "cleared ways=unset value=a items=as%20found,others%20changed new=-,-",
		}},
		"an export that never shows a setting": {noExport: "# software id = \r\n", untouched: "filter", want: map[string]string{
			"enabled": "unknown # measured on 0 item(s), and it takes two: as found: yes written, and nothing shows it, no is what a new item has",
			"filter":  "unknown # print does not show it, and no export has shown a setting, so it may have a value that could not be put back",
		}},
		"an error": {noExport: "bad command name export (line 1 column 4)", untouched: "enabled", want: map[string]string{
			"enabled": "unknown # the router gives no export of the menu: bad command name export (line 1 column 4)",
		}},
		"an error as a comment": {noExport: "# software id = \r\n#error exporting \"/m\" (timeout)\r\n", untouched: "enabled", want: map[string]string{
			"enabled": `unknown # the router gives no export of the menu: #error exporting "/m" (timeout)`,
		}},
		"an error with a value": {noExport: "failure: secret=abc", untouched: "enabled", want: map[string]string{
			"enabled": "unknown # the router gives no export of the menu: it does not begin with the menu",
		}},
	} {
		t.Run(name, func(t *testing.T) {
			f := &clearRouter{t: t, settings: maps.Clone(defaults), noExport: tt.noExport,
				defaults: func(map[string]string) map[string]string { return defaults },
				set: map[string]func(map[string]string, string) (string, error){"filter": by("!"),
					"auth": func(_ map[string]string, v string) (string, error) {
						if v != "none" && v != "password" {
							return "", refusal("failure: invalid value")
						}
						return v, nil
					}},
			}
			p := f.probe()
			got, err := p.clearMenu(context.Background(), "/m", dump)
			if err != nil {
				t.Fatal(err)
			}
			for arg, want := range tt.want {
				if line := got[arg].line("/m " + arg); line != "/m "+arg+" "+want {
					t.Errorf("got  %s\nwant /m %s %s", line, arg, want)
				}
			}
			if slices.Contains(f.written[""], tt.untouched) {
				t.Errorf("%s was written", tt.untouched)
			}
			if !maps.Equal(f.settings, defaults) || len(p.failedRestores) != 0 {
				t.Errorf("not as before: %v %v", f.settings, p.failedRestores)
			}
		})
	}
}

// A value that only an export shows stays, however many exports come empty by mistake;
// and what the probe writes where print shows nothing does not stay.
func TestClearSettingsNotShown(t *testing.T) {
	dump := syntaxDump{"/m auth": words("a | b"), "/m enabled": words("yes | no"), "/m filter": words("a | b"), "/m port": words("1 | 2")}
	defaults := map[string]string{"enabled": "no", "port": "1", "auth": "a"}
	run := func(filter string, empty int, set func(map[string]string, string) (string, error)) (*clearRouter, *prober, map[string]clearBehavior) {
		f := &clearRouter{t: t, settings: maps.Clone(defaults), hidden: []string{"filter"}, emptyExports: empty,
			defaults: func(map[string]string) map[string]string { return defaults },
			set:      map[string]func(map[string]string, string) (string, error){"filter": set}}
		if filter != "" {
			f.settings["filter"] = filter
		}
		p := f.probe()
		got, err := p.clearMenu(context.Background(), "/m", dump)
		if err != nil {
			t.Fatal(err)
		}
		return f, p, got
	}
	for empty := range 40 {
		f, p, got := run("b", empty, by("!"))
		if f.settings["filter"] != "b" || slices.Contains(f.written[""], "filter") || len(p.failedRestores) != 0 {
			t.Errorf("%d empty exports: filter is %q, written %v, %v", empty, f.settings["filter"], f.written[""], p.failedRestores)
		}
		if got["filter"].Obs != clearUnknown || !strings.Contains(got["filter"].Why, "could not be put back") {
			t.Errorf("%d empty exports: %+v", empty, got["filter"])
		}
	}
	if f, p, got := run("", 0, by("!")); !maps.Equal(f.settings, defaults) || len(p.failedRestores) != 0 || got["filter"].Obs != clearDone {
		t.Errorf("not as before: %v %v %+v", f.settings, p.failedRestores, got["filter"])
	}
	// It cannot be cleared, and the report says so.
	_, p, _ := run("", 0, func(_ map[string]string, v string) (string, error) {
		if v != "a" && v != "b" {
			return "", refusal("failure: invalid value")
		}
		return v, nil
	})
	if !slices.ContainsFunc(p.failedRestores, func(s string) bool { return strings.Contains(s, "filter") }) {
		t.Errorf("filter stays, and the report has %v", p.failedRestores)
	}
}

// The last export before the first write is enough to see a value.
func TestClearSettingsLateExport(t *testing.T) {
	dump := syntaxDump{"/m mode": words("a | b"), "/m filter": words("a | b")}
	run := func(late int) (*clearRouter, *prober, clearBehavior) {
		// Somebody has changed the mode, so its measurement ends before the others change.
		f := &clearRouter{t: t, settings: map[string]string{"mode": "b", "filter": "b"}, hidden: []string{"filter"}, lateExports: late,
			defaults: func(map[string]string) map[string]string { return map[string]string{"mode": "c"} },
			set:      map[string]func(map[string]string, string) (string, error){"filter": by("!")}}
		p := f.probe()
		got, err := p.clearMenu(context.Background(), "/m", dump)
		if err != nil {
			t.Fatal(err)
		}
		return f, p, got["filter"]
	}
	f, _, _ := run(1000)
	last, ok := f.firstWrite["filter"]
	if !ok {
		t.Fatal("filter was not written")
	}
	f, p, got := run(last - 1)
	if f.settings["filter"] != "b" || slices.Contains(f.written[""], "filter") || len(p.failedRestores) != 0 || !strings.Contains(got.Why, whyHidden) {
		t.Errorf("filter is %q, written %v, %v, %+v", f.settings["filter"], f.written[""], p.failedRestores, got)
	}
}

func TestWithoutSettings(t *testing.T) {
	got := withoutSettings("# by RouterOS 7.25.3\r\n# software id = AB12\r\n/m\r\nset secret=abc \\\r\n    def\r\n")
	if want := `["# by RouterOS 7.25.3" "# software id ="], 3 other line(s)`; !strings.HasSuffix(got, want) || strings.Contains(got, "abc") {
		t.Errorf("got %s, want %s", got, want)
	}
}

// A run that has measured nothing in a menu is not a good one.
func TestNothingMeasured(t *testing.T) {
	menus := []string{"/a", "/b"}
	for name, tt := range map[string]struct {
		without  []string
		existing bool
		want     string
	}{
		"all measured":             {nil, false, ""},
		"one not":                  {[]string{"/b"}, false, "arguments of /b;"},
		"existing, one not":        {[]string{"/b"}, true, ""},
		"existing, nothing at all": {menus, true, "arguments of /a, /b;"},
		// The probe does not try what clears an LED.
		"existing, and one behind a guard": {menus, true, "arguments of /a, /b;"},
	} {
		menus := menus
		if strings.HasSuffix(name, "guard") {
			menus = append(slices.Clone(menus), "/system/leds")
		}
		err := nothingMeasured(menus, tt.without, tt.existing)
		if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s: want %q, got %v", name, tt.want, err)
		}
	}
	unknown := map[string]clearBehavior{"/a x": {Obs: clearUnknown, Why: "."}}
	if measured(unknown) || measured(nil) || !measured(map[string]clearBehavior{"/a x": unknown["/a x"], "/a y": {Obs: clearNever}}) {
		t.Error("measured")
	}
}

func TestClearedFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "7.25.3.txt")
	want := map[string]clearBehavior{
		"/m a": {Obs: clearDone, Ways: []string{"empty", "a b,c"}, Value: "x#1", Items: []string{"needed", "full"}, New: []string{"-", "%"}},
		"/m b": {Obs: clearUnknown, Why: "no sample value"},
		"/m c": {Obs: clearDiffers, Value: "1", Items: []string{"needed", "full"}, New: []string{"1", "2"}, Why: "depends"},
	}
	if err := writeCleared(file, "7.25.3", want); err != nil {
		t.Fatal(err)
	}
	got, err := loadCleared(file)
	if err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v (%v)", got, want, err)
	}
	for _, line := range []string{
		"/m a cleared value=x items=needed,full new=-,-",       // by what?
		"/m a cleared ways=no value=x items=needed new=-",      // one item proves nothing
		"/m a never value=x items=needed,full new=-",           // what had the other one?
		"/m a never ways=no value=x items=needed,full new=-,-", // which of the two?
		"/m a maybe",
	} {
		if _, _, err := parseCleared(line); err == nil {
			t.Errorf("taken: %s", line)
		}
	}
	if got, err := loadCleared(filepath.Join(t.TempDir(), "none")); err != nil || len(got) != 0 {
		t.Errorf("no file: %v %v", got, err)
	}
}

// The probe takes a menu that the provider lacks: every argument the generator
// asks one value or several of, and the setup of an own part with gaps.
func TestProbeNewMenu(t *testing.T) {
	dumps, err := loadSyntaxDumps("syntax")
	if err != nil {
		t.Fatal(err)
	}
	var args []string
	for _, c := range menuCandidates(dumps["7.25.3"], "/ip/dhcp-server/alert", nil) {
		args = append(args, c.arg)
	}
	if want := []string{"interface", "on-alert", "valid-server"}; !slices.Equal(args, want) {
		t.Errorf("candidates %v, want %v", args, want)
	}
	// Of the RouterBOARD settings only those of onlyArgs, also where the provider lacks them.
	const board = "/system/routerboard/settings"
	list := syntaxOf(t, synTrustStore)
	dump := syntaxDump{board + " boot-device": list, board + " boot-protocol": list}
	if c := menuCandidates(dump, board, nil); len(c) != 1 || c[0].arg != "boot-protocol" {
		t.Errorf("candidates of %s: %v", board, c)
	}

	dir := t.TempDir()
	part := "menu: /ip/dhcp-server/alert\nrequired: TODO\nsetup:\n  needs: [{menu: /interface/bridge, set: {name: t012-probe}}]\n  set: {interface: t012-probe}\n"
	if err := os.WriteFile(filepath.Join(dir, "a.yaml"), []byte(part), 0o644); err != nil {
		t.Fatal(err)
	}
	parts, err := loadProbeParts(dir)
	if err != nil || !slices.Equal(parts.menus, []string{"/ip/dhcp-server/alert"}) {
		t.Fatalf("%v %v", parts, err)
	}
	p := &prober{setups: parts.setups}
	if s := p.setupOf(parts.menus[0], true); s.Set["interface"] != "t012-probe" || s.Needs[0].Menu != "/interface/bridge" {
		t.Errorf("setup %+v", s)
	}
	if s := p.setupOf("/ip/pool", true); len(s.Needs) != 2 {
		t.Errorf("the setup of the probe: %+v", s)
	}
}
