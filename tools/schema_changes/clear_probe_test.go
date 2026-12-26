package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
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
	// noRemove is what the router says to the remove of an item.
	noRemove func(item map[string]string) error
	// hidden arguments are not reported.
	hidden []string
	// noGet arguments get says nothing of. It has the others, also the hidden ones.
	noGet []string
	// noExport is what the router answers instead of an export.
	noExport string
	// goodExports is how many come all the same before that.
	goodExports int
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

var reFakeGet = regexp.MustCompile(`^:put \[(:typeof \[)?/m get (?:(\*\S+) )?([^\s\]]+)\]`)

// get is what the console says of an argument, or of its type.
func (f *clearRouter) get(typeOf bool, id, arg string) string {
	item := f.settings
	if item == nil {
		item = f.items[id]
	}
	v, ok := item[arg]
	if !ok && f.defaults != nil {
		v, ok = f.defaults(item)[arg]
	}
	switch {
	case slices.Contains(f.noGet, arg):
		return ""
	case !ok:
		return "nil"
	case typeOf:
		return "str"
	}
	return v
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
		if f.noRemove != nil {
			if err := f.noRemove(f.read(f.items[id])); err != nil {
				return nil, nil, err
			}
		}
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
		if get := reFakeGet.FindStringSubmatch(args["script"]); get != nil {
			return nil, map[string]string{"ret": f.get(get[1] != "", get[2], get[3])}, nil
		}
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
		if f.noExport != "" && f.exports > f.goodExports {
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
	return &prober{r: f, undo: map[string]bool{"/m filter": true, "/m servers": true}}
}

// refusal is how RouterOS refuses a command; any other error is a lost connection.
func refusal(message string) error {
	return &api.DeviceError{Sentence: &proto.Sentence{Word: "!trap", Map: map[string]string{"message": message}}}
}

func number(lo, hi int) argSyntax {
	return words(fmt.Sprintf("%d..%d    (integer number)", lo, hi))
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
		"/m stuck": text, "/m silent": text, "/m solid": words("a"), "/m priority": number(1, 8), "/m secret": text, "/m mode": words("a | b"), "/m speed": words("slow | fast"), "/m comment": text,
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
			"solid": func(_ map[string]string, v string) (string, error) {
				if v != "a" {
					return "", refusal("failure: invalid value")
				}
				return v, nil
			},
			"priority": by("8"),
			// It takes a word for the secret, and shows none that is too short.
			"secret": by("", "none", "no"),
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
		// Every value that it takes can be the default, which a new item does not report.
		"stuck": "unknown # a new item does not report it, and with each value that RouterOS took it does, so nothing tells which one " +
			`is the default: needed: taken none (then "none"), no (then "false"), 0 (then "0"), auto (then "auto"), and 9 more`,
		"solid": "never value=a items=needed,other,full new=-,-,- # refused unset, empty, none, no, 0, auto, yes, 0.0.0.0, ::, 0.0.0.0/0, ::/0, 00:00:00:00:00:00, 0s, all, any",
		// What a priority has that nobody gave: not reported, as every other total of a queue.
		"priority": "cleared ways=8 value=1 items=needed,other,full new=-,-,-",
		"secret":   "cleared ways=empty value=t012a items=needed,other,full new=-,-,-",
		"speed":    "differs value=fast items=needed,other,full new=slow,slow,fast # what clears it depends on the item: needed slow, other slow, full fast",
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
	// No argument was measured on an item that was added with it. What add requires is only read.
	for id, written := range f.written {
		for _, arg := range written {
			if arg != f.required && slices.Contains(f.addedBy[id], arg) {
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
		good      int
		want      map[string]string
		untouched string
		failed    bool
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
		"an error": {noExport: "bad command name export (line 1 column 4)", untouched: "enabled", failed: true, want: map[string]string{
			"enabled": "unknown # the router gives no export of the menu: bad command name export (line 1 column 4)",
		}},
		"an error as a comment": {noExport: "# software id = \r\n#error exporting \"/m\" (timeout)\r\n", untouched: "enabled", failed: true, want: map[string]string{
			"enabled": `unknown # the router gives no export of the menu: #error exporting "/m" (timeout)`,
		}},
		"an error with a value": {noExport: "failure: secret=abc", untouched: "enabled", failed: true, want: map[string]string{
			"enabled": "unknown # the router gives no export of the menu: it does not begin with the menu",
		}},
		"an error after the first one": {noExport: "bad command name export (line 1 column 4)", good: 1, untouched: "filter", failed: true, want: map[string]string{
			"enabled": "unknown # measured on 0 item(s), and it takes two: as found: bad command name export (line 1 column 4)",
		}},
		"an error after a write": {noExport: "bad command name export (line 1 column 4)", good: 2, untouched: "filter", failed: true, want: map[string]string{
			"enabled": "unknown # measured on 0 item(s), and it takes two: as found: bad command name export (line 1 column 4)",
		}},
	} {
		t.Run(name, func(t *testing.T) {
			f := &clearRouter{t: t, settings: maps.Clone(defaults), noExport: tt.noExport, goodExports: tt.good,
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
				if got[arg].Obs == clearUnknown && got[arg].failed != tt.failed {
					t.Errorf("%s: failed %v", arg, got[arg].failed)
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
// adoptedRouter has an item for each interface, and no add. Print leaves out hidden, and
// an export has a line for each item that is not as RouterOS made it.
type adoptedRouter struct {
	menu     string
	rows     []map[string]string
	defaults map[string]string
	hidden   string
	line     string // of an export, with the interface for %s; "set %s"
	refuse   func(k, v string) bool
	wrote    []string // "interface argument"
	mixed    []string // those of ether3 while another argument of it was not as before
}

func (r *adoptedRouter) run(_ context.Context, s ...string) ([]map[string]string, map[string]string, error) {
	args, query := sentenceArgs(s)
	switch s[0] {
	case r.menu + "/print":
		var rows []map[string]string
		for _, it := range r.rows {
			if id := query[".id"]; id == "" || id == it[".id"] {
				row := maps.Clone(it)
				delete(row, r.hidden)
				rows = append(rows, row)
			}
		}
		return rows, nil, nil
	case r.menu + "/set", r.menu + "/unset":
		if arg := args["value-name"]; arg != "" {
			args = map[string]string{".id": args[".id"] + args["numbers"], "!" + arg: ""}
		}
		for _, it := range r.rows {
			if it[".id"] != args[".id"] {
				continue
			}
			for k, v := range args {
				if k == ".id" {
					continue
				}
				k, unset := strings.CutPrefix(k, "!")
				if _, ok := r.defaults[k]; unset && ok || !unset && (v == "" || r.refuse != nil && r.refuse(k, v)) {
					return nil, nil, refusal("input does not match any value of " + k)
				}
				r.wrote = append(r.wrote, it["interface"]+" "+k)
				for other, v := range r.defaults {
					if it["interface"] == "ether3" && other != k && it[other] != v {
						r.mixed = append(r.mixed, k)
					}
				}
				if it[k] = v; unset {
					delete(it, k)
				}
			}
			return nil, nil, nil
		}
		return nil, nil, refusal("no such item")
	case "/execute":
		text := "# software id = \r\n"
		var lines []string
		for _, it := range r.rows {
			line := ""
			for _, k := range slices.Sorted(maps.Keys(it)) {
				if k != ".id" && k != "interface" && it[k] != r.defaults[k] {
					line += " \\\r\n    " + k + "=" + it[k]
				}
			}
			if line != "" {
				lines = append(lines, fmt.Sprintf(cmp.Or(r.line, "set %s"), it["interface"])+line)
			}
		}
		if len(lines) > 0 {
			text += r.menu + "\r\n" + strings.Join(lines, "\r\n") + "\r\n"
		}
		return nil, map[string]string{"ret": text}, nil
	}
	return nil, nil, refusal("no such command")
}

// In a menu without add the probe measures on the items that the own part allows, and
// changes nothing else.
func TestClearAdopted(t *testing.T) {
	dump := syntaxDump{"/m interface": words("ether1 | ether2 | ether3 | ether4"), "/m mode": words("a | b"),
		"/m filter": words("a | b"), "/m on": words("yes | no")}
	const alone = "the probe may change"
	for name, tt := range map[string]struct {
		line   string
		only   []string
		change func(rows []map[string]string)
		want   map[string]string
	}{
		"two items": {only: []string{"ether2", "ether3"}, want: map[string]string{
			"mode":   "cleared ways=a value=b items=as%20found,others%20changed,another%20item new=a,a,a",
			"filter": "cleared ways=unset value=a items=as%20found,others%20changed,another%20item new=-,-,-"}},
		"one item": {only: []string{"ether3"}, want: map[string]string{
			"mode": "cleared ways=a value=b items=as%20found,others%20changed new=a,a"}},
		"by find": {line: "set [ find interface=%s ]", only: []string{"ether2", "ether3"}, want: map[string]string{
			"mode":   "cleared ways=a value=b items=as%20found,others%20changed,another%20item new=a,a,a",
			"filter": "cleared ways=unset value=a items=as%20found,others%20changed,another%20item new=-,-,-"}},
		// ether4 has a filter, and nobody knows whose line it is.
		"by number": {line: "set 0%.0s", only: []string{"ether2"}, want: map[string]string{"filter": "unknown # " + whyHidden}},
		"a hidden value": {only: []string{"ether2"}, change: func(rows []map[string]string) { rows[1]["filter"] = "b" },
			want: map[string]string{"filter": "unknown # " + whyHidden}},
		"no such item":  {only: []string{"ether7"}, want: map[string]string{"mode": alone, "filter": alone}},
		"the port only": {only: []string{"ether1"}, want: map[string]string{"mode": alone}},
		"no own part":   {want: map[string]string{"mode": alone}},
	} {
		t.Run(name, func(t *testing.T) {
			r := &adoptedRouter{menu: "/m", line: tt.line, hidden: "filter", defaults: map[string]string{"mode": "a", "on": "no"},
				refuse: func(k, v string) bool {
					takes := map[string]string{"mode": "a b", "filter": "a b", "on": "yes no", "interface": "ether3 ether4"}
					return !slices.Contains(strings.Fields(takes[k]), v)
				}}
			for i := range 4 {
				r.rows = append(r.rows, map[string]string{".id": fmt.Sprintf("*%d", i+1), "interface": fmt.Sprintf("ether%d", i+1), "mode": "a", "on": "no"})
			}
			r.rows[3]["filter"] = "b"
			if tt.change != nil {
				tt.change(r.rows)
			}
			var before []map[string]string
			for _, it := range r.rows {
				before = append(before, maps.Clone(it))
			}
			p := &prober{r: r, undo: map[string]bool{"/m filter": true}, samples: []sampleLine{{path: "/m", arg: "interface", values: []string{"ether3", "ether4"}}}}
			if tt.only != nil {
				p.items = map[string]ownItems{"/m": {"interface", tt.only}}
			}
			got := map[string]clearBehavior{}
			whys, tried := p.clearInto(context.Background(), "/m", dump, got)
			for arg, want := range tt.want {
				line := got["/m "+arg].line("/m " + arg)
				if want == alone && (tried || !strings.HasPrefix(line, "/m "+arg+" unknown # the menu has no add, and ") || !strings.Contains(line, alone)) ||
					want != alone && (!tried || line != "/m "+arg+" "+want) {
					t.Errorf("tried %v, %s\nwant /m %s %s", tried, line, arg, want)
				}
			}
			if _, ok := got["/m interface"]; ok && len(tt.only) > 0 {
				t.Error("the interface says which item it is, and was measured")
			}
			if !tried && (len(r.wrote) > 0 || len(whys) != len(got)) {
				t.Errorf("wrote %v, whys %v", r.wrote, whys)
			}
			for _, w := range r.wrote {
				if name, arg, _ := strings.Cut(w, " "); !slices.Contains(tt.only, name) || arg == "interface" {
					t.Errorf("it wrote %s", w)
				}
			}
			if len(tt.only) == 2 && len(r.mixed) > 0 {
				t.Errorf("the other item was not as found for %v", r.mixed)
			}
			if fmt.Sprint(r.rows) != fmt.Sprint(before) || len(p.failedRestores) != 0 {
				t.Errorf("not as before: %v, %v", r.rows, p.failedRestores)
			}
		})
	}
}

// What an argument needs first is a write like any other: a value of it that only an
// export shows stays, and one that the probe gave it does not. An export with nothing but
// the menu and a set shows no setting.
func TestClearSettingsNeededFirst(t *testing.T) {
	dump := syntaxDump{"/m mode": words("a | b"), "/m filter": words("a | b")}
	for name, tt := range map[string]struct {
		filter, noExport string
		written          bool
	}{
		"no value":        {written: true},
		"a hidden value":  {filter: "b"},
		"an empty export": {noExport: "/m\r\nset\r\n"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &clearRouter{t: t, settings: map[string]string{"mode": "a", "speed": "2"}, hidden: []string{"filter"}, noExport: tt.noExport,
				defaults: func(map[string]string) map[string]string { return map[string]string{"mode": "a", "speed": "1"} },
				set:      map[string]func(map[string]string, string) (string, error){"filter": by("!")}}
			if tt.filter != "" {
				f.settings["filter"] = tt.filter
			}
			before := maps.Clone(f.settings)
			p := f.probe()
			p.samples = []sampleLine{{path: "/m", arg: "mode", values: []string{"a", "b"}, with: [][2]string{{"filter", "a"}}}}
			got, err := p.clearMenu(context.Background(), "/m", dump)
			if err != nil {
				t.Fatal(err)
			}
			if slices.Contains(f.written[""], "filter") != tt.written || (got["mode"].Obs == clearUnknown) == tt.written {
				t.Errorf("written %v, %+v", f.written[""], got["mode"])
			}
			if !maps.Equal(f.settings, before) || len(p.failedRestores) != 0 {
				t.Errorf("not as before: %v, %v", f.settings, p.failedRestores)
			}
		})
	}
}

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
	} {
		err := nothingMeasured(menus, tt.without, tt.existing)
		if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s: want %q, got %v", name, tt.want, err)
		}
	}
	// The probe does not try what clears an LED.
	if _, tried := (&prober{}).clearInto(context.Background(), "/system/leds", syntaxDump{}, nil); tried {
		t.Error("a menu behind a guard counts as tried")
	}
	// Settings with the port of the connection are left alone, and the file says why.
	f, got := &clearRouter{t: t, settings: map[string]string{"interface": "ether1", "mode": "a"}}, map[string]clearBehavior{}
	whys, tried := f.probe().clearInto(context.Background(), "/m", syntaxDump{"/m mode": words("a | b")}, got)
	if tried || len(whys) != 1 || got["/m mode"].Obs != clearUnknown || got["/m mode"].Why == "" || len(f.written[""]) > 0 {
		t.Errorf("tried %v, %v, %+v, wrote %v", tried, whys, got, f.written)
	}
	unknown := map[string]clearBehavior{"/a x": {Obs: clearUnknown, Why: "."}}
	if measured(unknown) || measured(nil) || !measured(map[string]clearBehavior{"/a x": unknown["/a x"], "/a y": {Obs: clearNever}}) {
		t.Error("measured")
	}
}

// Such a menu fails the run only where another run could tell more.
func TestAnswersEnough(t *testing.T) {
	two := map[string]clearBehavior{"/a x": {Obs: clearUnknown}, "/a y": {Obs: clearUnknown}}
	one := map[string]clearBehavior{"/a x": {Obs: clearUnknown}}
	shown := map[string]string{"1": "1", "2": "2"}
	for name, tt := range map[string]struct {
		cleared map[string]clearBehavior
		reads   readAnswers
		want    bool
	}{
		"nothing at all":                         {two, readAnswers{why: "no sample value"}, false},
		"values read, and no more":               {two, readAnswers{shown: shown}, false},
		"only why it was not asked":              {two, readAnswers{shown: shown, by: map[string]string{byNot: "no other value"}}, false},
		"kept":                                   {two, readAnswers{by: map[string]string{byAny: goneName}}, true},
		"changed by another one":                 {two, readAnswers{by: map[string]string{"y": ""}}, true},
		"one argument, written and read":         {one, readAnswers{shown: shown}, true},
		"one argument, and nothing read":         {one, readAnswers{why: "no sample value"}, false},
		"a new item was asked, and nothing more": {two, readAnswers{fresh: shown}, false},
	} {
		if got := answersEnough(probeResults{cleared: tt.cleared, reads: map[string]readAnswers{"/a x": tt.reads}}); got != tt.want {
			t.Errorf("%s: %v, want %v", name, got, tt.want)
		}
	}
	if answersEnough(probeResults{cleared: one}) {
		t.Error("no answer is enough")
	}
	// A menu of items, such as /ip/reverse-proxy: what add requires was read, and is not among
	// those that something clears.
	read, refused := readAnswers{shown: shown}, readAnswers{why: "input does not match any value of vrf"}
	for name, tt := range map[string]struct {
		reads   map[string]readAnswers
		guarded bool
		want    bool
	}{
		"no value of those that are left":        {map[string]readAnswers{"/a port": read, "/a x": refused}, false, true},
		"one of them took a value":               {map[string]readAnswers{"/a port": read, "/a x": read}, false, false},
		"one took a value, and the guard is why": {map[string]readAnswers{"/a port": read, "/a x": read}, true, true},
		"nothing read":                           {map[string]readAnswers{"/a port": refused, "/a x": refused}, false, false},
	} {
		cleared := map[string]clearBehavior{"/a x": {Obs: clearUnknown, guarded: tt.guarded}, "/a y": {Obs: clearUnknown}}
		if got := answersEnough(probeResults{cleared: cleared, reads: tt.reads}); got != tt.want {
			t.Errorf("%s: %v, want %v", name, got, tt.want)
		}
	}
	// One argument, next to one that add requires: two items can differ in that one.
	if answersEnough(probeResults{cleared: one, reads: map[string]readAnswers{"/a port": read, "/a x": read}}) {
		t.Error("the only argument that something clears took a value, and was not measured")
	}
	// What the settings do to each other says nothing about a measurement that went wrong.
	kept := readAnswers{shown: shown, by: map[string]string{byAny: goneName}}
	for _, reads := range []map[string]readAnswers{{"/a x": kept, "/a y": kept}, {"/a port": read, "/a x": refused}, {"/a x": read}} {
		failed := map[string]clearBehavior{"/a x": {Obs: clearUnknown, failed: true}}
		if answersEnough(probeResults{cleared: failed, reads: reads}) {
			t.Errorf("the measurement went wrong, and %v is enough", reads)
		}
	}
}

// The probe tells a measurement that went wrong from an answer of RouterOS.
func TestClearVerdictFailed(t *testing.T) {
	broken := notMeasured("", fmt.Errorf("x, written a second time: %w", notTold{errors.New("timeout")}))
	refused := notMeasured("no item without it: ", errors.New("input does not match any value of x"))
	for name, tt := range map[string]struct {
		results []clearResult
		want    bool
	}{
		"both":           {[]clearResult{broken, broken}, true},
		"one of them":    {[]clearResult{refused, broken}, true},
		"refused":        {[]clearResult{refused, refused}, false},
		"measured twice": {[]clearResult{{ways: []string{"unset"}}, {ways: []string{"unset"}}, broken}, false},
	} {
		if b := clearVerdict([]string{"needed", "other", "full"}, tt.results); b.failed != tt.want {
			t.Errorf("%s: %+v, want %v", name, b, tt.want)
		}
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

// /ipv6/nd/proxy takes an add without an interface, and removes no such item. It takes
// no second one either, so one that stays is in the way of all others.
func TestRemoveWithoutInterface(t *testing.T) {
	dumps, err := loadSyntaxDumps("syntax")
	if err != nil {
		t.Fatal(err)
	}
	for name, tt := range map[string]struct {
		refused string // a value that the router does not take
		left    int
	}{"the first interface": {"", 0}, "the second": {"bridge", 0}, "none": {"any", 1}} {
		f := &clearRouter{t: t, defaults: func(map[string]string) map[string]string { return map[string]string{"interface": "*0"} }}
		f.set = map[string]func(map[string]string, string) (string, error){"interface": func(_ map[string]string, v string) (string, error) {
			if tt.refused == "any" || v == tt.refused {
				return "", refusal("failure: address/device combination must be unique")
			}
			return v, nil
		}}
		f.noRemove = func(item map[string]string) error {
			if item["interface"] == "*0" {
				return refusal("failure: could not get interface index for device")
			}
			return nil
		}
		p := f.probe()
		p.dump = syntaxDump{"/m interface": dumps["7.25.3"]["/ipv6/nd/proxy interface"], "/m disabled": words("yes | no")}
		m, ok := p.fresh(context.Background(), "/m", p.dump)
		if !ok || !m.Added || len(m.Required) != 0 {
			t.Errorf("%s: %+v", name, m)
		}
		if tt.left == 0 && (len(f.items) != 0 || len(p.failedRestores) != 0) {
			t.Errorf("%s: left %v, %q", name, f.items, p.failedRestores)
		}
		if tt.left > 0 && (len(f.items) == 0 || len(p.failedRestores) == 0 || !strings.Contains(p.failedRestores[0], "could not get interface index")) {
			t.Errorf("%s: %v, %q", name, f.items, p.failedRestores)
		}
	}
}

// An item that names another one is as the probe made it: nothing is written to it when
// RouterOS refuses the remove for another reason.
func TestRemoveRefused(t *testing.T) {
	f := &clearRouter{t: t, noRemove: func(map[string]string) error { return refusal("failure: in use") }}
	p := f.probe()
	p.dump = syntaxDump{"/m interface": words("bridge | ether2")}
	f.items["*1"] = map[string]string{"interface": "ether3"}
	p.remove(context.Background(), "/m", "*1")
	if len(f.written) != 0 || len(p.failedRestores) != 1 || !strings.Contains(p.failedRestores[0], "in use") {
		t.Errorf("wrote %v, %q", f.written, p.failedRestores)
	}
}

// Nothing clears an argument where RouterOS has no set (/ip/ssh/known-hosts), and nobody
// has to run the probe again for that.
func TestClearWithoutSet(t *testing.T) {
	for name, tt := range map[string]struct {
		menus map[string]menuInfo
		left  bool
	}{
		"no set":     {map[string]menuInfo{"/m": {Commands: []string{"add", "remove", "find"}}}, true},
		"a set":      {map[string]menuInfo{"/m": {Commands: []string{"add", "set", "remove", "find"}}}, false},
		"not dumped": {nil, false},
	} {
		f := &clearRouter{t: t, set: map[string]func(map[string]string, string) (string, error){"host": by("!")}}
		p := f.probe()
		p.menus = tt.menus
		got := map[string]clearBehavior{}
		_, tried := p.clearInto(context.Background(), "/m", syntaxDump{"/m host": words("string value"), "/m mode": words("x | y")}, got)
		if b := got["/m host"]; tried == tt.left || (b.Why == whyNoSet) != tt.left || tt.left && (b.Obs != clearUnknown || f.last != 0) {
			t.Errorf("%s: tried %v, added %d, %+v", name, tried, f.last, b)
		}
	}
}

// A menu whose items the router makes has no new item to compare with, as settings.
func TestFreshWithoutAdd(t *testing.T) {
	r := &adoptedRouter{menu: "/m", defaults: map[string]string{"queue": "x"}, rows: []map[string]string{{".id": "*1", "interface": "ether2"}}}
	if m, ok := (&prober{r: r}).fresh(context.Background(), "/m", syntaxDump{"/m queue": words("x | y")}); ok {
		t.Errorf("%+v", m)
	}
}
