package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeRouter is one item of a menu (/m, id *1) whose arguments behave as
// RouterOS arguments do towards the probe.
type fakeRouter struct {
	values   map[string]string
	behavior map[string]string // see the cases of run
	failSet  string            // an argument whose writes all fail (restore too)
	json     bool              // print takes .json (RouterOS 7.26+)
	// pairTaken: a value with a comma was stored (text-one-pair).
	pairTaken bool
}

// stored is what the fake keeps of a list written to an argument whose
// behavior starts with "array" or "text": as given, sorted, sorted the other
// way, without duplicates, or each value with /32 appended.
func stored(b, v string) (string, error) {
	vals := strings.Split(v, ",")
	switch {
	case strings.HasSuffix(b, "-sorted"):
		slices.Sort(vals)
	case strings.HasSuffix(b, "-desc"):
		slices.Sort(vals)
		slices.Reverse(vals)
	case strings.HasSuffix(b, "-dedup"):
		vals = slices.Compact(vals)
	case strings.HasSuffix(b, "-refuse-dup"):
		if len(slices.Compact(slices.Clone(vals))) != len(vals) {
			return "", errors.New("failure: duplicate value")
		}
	case strings.HasSuffix(b, "-suffix"):
		for i := range vals {
			vals[i] += "/32"
		}
	}
	return strings.Join(vals, ","), nil
}

// sameValues tells whether two lists hold the same values in any order.
func sameValues(a, b string) bool {
	x, y := strings.Split(a, ","), strings.Split(b, ",")
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

func (f *fakeRouter) run(_ context.Context, sentence ...string) ([]map[string]string, map[string]string, error) {
	args := map[string]string{}
	for _, w := range sentence[1:] {
		if k, v, ok := strings.Cut(strings.TrimPrefix(w, "="), "="); ok && strings.HasPrefix(w, "=") {
			args[k] = v
		}
	}
	switch sentence[0] {
	case "/m/print":
		it := map[string]string{".id": "*1"}
		obj := map[string]any{".id": "*1"}
		for k, v := range f.values {
			if !strings.HasPrefix(f.behavior[k], "hidden") {
				it[k] = v
				obj[k] = v
				if strings.HasPrefix(f.behavior[k], "array") {
					obj[k] = strings.Split(v, ",")
				}
			}
		}
		if slices.Contains(sentence, "=.json=") {
			if !f.json {
				return nil, nil, errors.New("unknown parameter .json")
			}
			b, _ := json.Marshal([]any{obj})
			return []map[string]string{{".json": string(b)}}, nil, nil
		}
		return []map[string]string{it}, nil, nil
	case "/m/set":
		for k, v := range args {
			if k == ".id" {
				continue
			}
			if k == f.failSet {
				return nil, nil, errors.New("failure: cannot set")
			}
			two := strings.Contains(v, ",")
			switch b := f.behavior[k]; {
			case b == "ignore":
			case b == "needs-b" && f.values["b"] != "yes" && v != "old": // the old value was set with b

				return nil, nil, errors.New("failure: b must be set first")
			case b == "rewrite" && v != "old":
				f.values[k] = "other"
			case two && b == "pair-other":
				f.values[k] = "other"
			case b == "bad-second" && strings.Contains(v, "s2"):
				return nil, nil, errors.New("failure: s2 already have")
			case two && (b == "refuse-two" || b == "hidden-refuse-two"):
				return nil, nil, errors.New("failure: invalid value")
			case v == "old": // the restore
				f.values[k] = v
			case strings.HasSuffix(b, "-reorder-ignored") && v != f.values[k] && sameValues(v, f.values[k]):
				// The same values in another order: taken, nothing changes.
			case b == "text-one-pair" && two && f.pairTaken:
				// Takes the first pair; any later one is taken and ignored.
			case strings.HasPrefix(b, "array") || strings.HasPrefix(b, "text"):
				st, err := stored(b, v)
				if err != nil {
					return nil, nil, err
				}
				f.values[k] = st
				f.pairTaken = f.pairTaken || two
			case b == "upper":
				f.values[k] = strings.ToUpper(v)
			case two && b == "ignore-two":
			case two && b == "first-of-two":
				f.values[k], _, _ = strings.Cut(v, ",")
			default:
				f.values[k] = v
			}
		}
		return nil, nil, nil
	case "/m/unset":
		delete(f.values, args["value-name"])
		return nil, nil, nil
	case "/x/set", "/x/unset":
		return nil, nil, errors.New("no such command")
	case "/execute":
		if strings.HasPrefix(args["script"], ":put [/m get") {
			arg := strings.TrimSuffix(strings.Fields(args["script"])[len(strings.Fields(args["script"]))-1], "]")
			v, ok := f.values[arg]
			if !ok {
				v = "nil"
			}
			return nil, map[string]string{"ret": strings.ReplaceAll(v, ",", ";")}, nil
		}
		arg := strings.TrimSuffix(strings.Fields(args["script"])[len(strings.Fields(args["script"]))-1], "]]")
		ty := "str"
		if strings.HasPrefix(f.behavior[arg], "array") {
			ty = "array"
		}
		return nil, map[string]string{"ret": ty}, nil
	}
	return nil, nil, fmt.Errorf("fake: %v", sentence)
}

func TestProbeArg(t *testing.T) {
	tests := []struct {
		behavior string
		want     listObservation
	}{
		{"array", obsList},          // :typeof array even with one value
		{"refuse-two", obsSingle},   // v1,v2 refused after each alone was taken
		{"ignore-two", obsSingle},   // v1,v2 taken but not kept
		{"first-of-two", obsSingle}, // v1,v2 taken, v1 kept
		{"text", obsBoth},           // v1,v2 kept as text
		{"bad-second", obsUnknown},  // v2 alone refused: no verdict, not single
		{"ignore", obsUnknown},      // nothing written: no verdict
		// The reasons of not-probed in known_types.txt, one by one.
		{"needs-b", obsUnknown},          // refused until another argument is set
		{"hidden", obsUnknown},           // taken, but print does not show it
		{"hidden-refuse-two", obsSingle}, // hidden, but each alone taken and the pair refused
		{"rewrite", obsUnknown},          // taken, something else read back
		{"pair-other", obsUnknown},       // the pair taken, something else read back
	}
	for _, tt := range tests {
		f := &fakeRouter{values: map[string]string{"a": "old"}, behavior: map[string]string{"a": tt.behavior}}
		p := &prober{r: f}
		target := &probeTarget{path: "/m", id: "*1", values: map[string]string{"a": "old"}}
		b := p.probeArg(context.Background(), target, "a", []string{"s1", "s2"})
		got, why := b.Obs, b.Why
		if got != tt.want || (got == obsUnknown) != (why != "") {
			t.Errorf("%s: got %q (%s), want %q", tt.behavior, got, why, tt.want)
		}
		if f.values["a"] != "old" || len(p.failedRestores) != 0 {
			t.Errorf("%s: not restored: %q %v", tt.behavior, f.values["a"], p.failedRestores)
		}
	}
	// Refused because another argument must be set first: so the reason says.
	f := &fakeRouter{values: map[string]string{"a": "old"}, behavior: map[string]string{"a": "needs-b"}}
	if b := (&prober{r: f}).probeArg(context.Background(), &probeTarget{path: "/m", id: "*1",
		values: map[string]string{"a": "old"}}, "a", []string{"s1", "s2"}); !strings.Contains(b.Why, "refused") {
		t.Errorf("needs-b: reason %q", b.Why)
	}
}

// One sample value: a list when scripting reads an array; otherwise v,v
// tells one value (refused) from a list kept as text (kept twice), and no
// verdict when it reads back as v alone (a list that drops duplicates, or
// one value).
func TestProbeArgOneSample(t *testing.T) {
	for behavior, want := range map[string]struct {
		obs listObservation
		why string
	}{
		"array":      {obsList, ""},
		"text":       {obsBoth, ""},
		"refuse-two": {obsSingle, ""},
		"text-dedup": {obsUnknown, `one sample value only; s1,s1 written, "s1" read back`},
		// A list that refuses duplicates says so: not one value.
		"text-refuse-dup":   {obsUnknown, "one sample value only; s1,s1 refused as a duplicate: failure: duplicate value"},
		"hidden-refuse-two": {obsUnknown, "one sample value only, not shown when read back"},
	} {
		f := &fakeRouter{values: map[string]string{"a": "old"}, behavior: map[string]string{"a": behavior}}
		b := (&prober{r: f}).probeArg(context.Background(), &probeTarget{path: "/m", id: "*1",
			values: map[string]string{"a": "old"}}, "a", []string{"s1"})
		if b.Obs != want.obs || b.Why != want.why {
			t.Errorf("%s: got %q (%s), want %q (%s)", behavior, b.Obs, b.Why, want.obs, want.why)
		}
		if f.values["a"] != "old" {
			t.Errorf("%s: not restored: %q", behavior, f.values["a"])
		}
	}
}

// No sample value: a compound value the probe has no example of.
func TestSampleValuesNone(t *testing.T) {
	a := argSyntax{Syntax: []syntaxNode{{Kind: "d", Symbol: "Foo", Text: "Foo[/Bar]"}}}
	if s := sampleValues("x", a); len(s) != 0 {
		t.Errorf("got samples %v for a compound value", s)
	}
	a = argSyntax{Syntax: []syntaxNode{{Kind: "d", Symbol: "X", Text: "a | b | c"}}}
	if s := sampleValues("x", a); !slices.Equal(s, []string{"a", "b"}) {
		t.Errorf("got samples %v, want the first two keywords", s)
	}
}

// routerFunc is a probeRouter of a test.
type routerFunc func(sentence ...string) ([]map[string]string, map[string]string, error)

func (f routerFunc) run(_ context.Context, sentence ...string) ([]map[string]string, map[string]string, error) {
	return f(sentence...)
}

func TestTarget(t *testing.T) {
	ctx := context.Background()
	dump := syntaxDump{
		"/m disabled": {Syntax: []syntaxNode{{Kind: "d", Symbol: "Disabled", Text: "yes | no"}}},
		"/m kind":     {Syntax: []syntaxNode{{Kind: "d", Symbol: "Kind", Text: "a | b"}}},
	}

	// An argument the router asks for is filled with a sample, and the add
	// tried again.
	var adds [][]string
	r := routerFunc(func(s ...string) ([]map[string]string, map[string]string, error) {
		switch s[0] {
		case "/m/print":
			if len(adds) < 2 {
				return nil, nil, nil
			}
			return []map[string]string{{".id": "*7", "kind": "a"}}, nil, nil
		case "/m/add":
			adds = append(adds, s)
			if !slices.Contains(s, "=kind=a") {
				return nil, nil, errors.New("failure: missing value(s) of argument(s) kind")
			}
			return nil, map[string]string{"ret": "*7"}, nil
		}
		return nil, nil, fmt.Errorf("unexpected %v", s)
	})
	tg, err := (&prober{r: r}).target(ctx, "/m", dump)
	if err != nil || tg.id != "*7" || !tg.created || !slices.Contains(adds[1], "=disabled=yes") {
		t.Errorf("add with a missing argument: %+v, %v, adds %v", tg, err, adds)
	}

	// No item: the add fails for another reason, and what was added for it
	// (a BGP instance for a connection) is removed again.
	var removed []string
	r = routerFunc(func(s ...string) ([]map[string]string, map[string]string, error) {
		switch s[0] {
		case "/routing/bgp/connection/print":
			return nil, nil, nil
		case "/routing/bgp/instance/add":
			return nil, map[string]string{"ret": "*9"}, nil
		case "/routing/bgp/connection/add":
			return nil, nil, errors.New("failure: remote.address required")
		case "/routing/bgp/instance/remove":
			removed = append(removed, s[1])
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("unexpected %v", s)
	})
	p := &prober{r: r}
	if _, err := p.target(ctx, "/routing/bgp/connection", dump); err == nil ||
		!slices.Equal(removed, []string{"=.id=*9"}) || len(p.failedRestores) != 0 {
		t.Errorf("no item: err %v, removed %v, failed %v", err, removed, p.failedRestores)
	}

	// A menu without items that names ether1 is left alone.
	r = routerFunc(func(s ...string) ([]map[string]string, map[string]string, error) {
		return []map[string]string{{"interface": "ether1"}}, nil, nil
	})
	if _, err := (&prober{r: r}).target(ctx, "/s", dump); err == nil {
		t.Error("a menu on ether1 was taken")
	}
}

func TestProbeRestoreFailure(t *testing.T) {
	f := &fakeRouter{values: map[string]string{"a": "old"}, behavior: map[string]string{}, failSet: "a"}
	p := &prober{r: f}
	target := &probeTarget{path: "/m", id: "*1", values: map[string]string{"a": "old"}}
	// A value that RouterOS does not take once more: nothing else is written.
	if b := p.probeArg(context.Background(), target, "a", []string{"s1", "s2"}); b.Obs != obsUnknown || b.Why != whyNoRestore {
		t.Errorf("a verdict without a write: %+v", b)
	}
	if len(p.failedRestores) != 0 {
		t.Errorf("nothing was changed: %v", p.failedRestores)
	}
	p.restore(context.Background(), target, "a")
	// The old value cannot be written back: an unset would leave the
	// default, not "old", so it is reported.
	if len(p.failedRestores) != 1 || !strings.Contains(p.failedRestores[0], `not restored`) ||
		!strings.Contains(p.failedRestores[0], `by hand: /m set *1 a="old"`) {
		t.Errorf("failed restores: %v", p.failedRestores)
	}
	// Without a value before the probe an unset puts it back.
	p.failedRestores = nil
	f.values = map[string]string{"a": "s1"}
	p.restore(context.Background(), &probeTarget{path: "/m", id: "*1", values: map[string]string{"a": ""}}, "a")
	if _, ok := f.values["a"]; ok || len(p.failedRestores) != 0 {
		t.Errorf("empty value not unset: %v %v", f.values, p.failedRestores)
	}
	f.values["a"] = "changed"
	p.restore(context.Background(), &probeTarget{path: "/x", values: map[string]string{"a": "old"}}, "a")
	if len(p.failedRestores) != 1 || !strings.Contains(restoreReport(p.failedRestores), "not put back") {
		t.Errorf("a failed restore is not reported: %v", p.failedRestores)
	}
}

func TestSafeToChange(t *testing.T) {
	for _, tt := range []struct {
		item map[string]string
		want bool
	}{
		{map[string]string{"interface": "ether2"}, true},
		{map[string]string{"interface": "ether1"}, false},
		{map[string]string{"dynamic": "true"}, false},
		{map[string]string{"builtin": "true"}, false},
		{map[string]string{"default": "false"}, true},
		{map[string]string{"ports": "ether1,ether2"}, false},
		{map[string]string{"ports": "ether2,ether3"}, true},
		{map[string]string{"name": "switch1-cpu"}, false},
		{map[string]string{"name": "switch-cpu"}, false},
		{map[string]string{"name": "ether10"}, true},
	} {
		if got := safeToChange(tt.item); got != tt.want {
			t.Errorf("%v: got %v", tt.item, got)
		}
	}
}

func TestProbeKept(t *testing.T) {
	dir := t.TempDir()
	files := probeFiles{filepath.Join(dir, "lists.txt"), filepath.Join(dir, "added.txt"), filepath.Join(dir, "cleared.txt"), filepath.Join(dir, "addresses.txt"), filepath.Join(dir, "reads.txt")}
	dns := func(path string) bool { return strings.HasPrefix(path, "/ip/dns") }
	if got, err := files.kept(dns, false); err != nil || len(got.args)+len(got.menus)+len(got.cleared) != 0 {
		t.Errorf("no file: %v %v", got, err)
	}
	write := func(file, lines string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(lines), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lists := "# c\n/ip/dns servers list json=array order=kept dup=kept values=192.0.2.1,192.0.2.2\n" +
		"/ip/pool ranges unknown # one sample value only\n"
	added := "/ip/dns/static * required=\n/ip/dns/static ttl default=1d json=string\n/ip/pool * required=name\n"
	cleared := "/ip/dns servers unknown # no\n/ip/pool next-pool cleared ways=none value=b items=needed,full new=-,-\n"
	write(files.lists, lists)
	write(files.added, added)
	write(files.cleared, cleared)
	got, err := files.kept(dns, false)
	if err != nil || len(got.args) != 1 || got.args["/ip/pool ranges"].Why != "one sample value only" || len(got.menus) != 1 ||
		!slices.Equal(got.menus["/ip/pool"].Required, []string{"name"}) || len(got.cleared) != 1 ||
		!slices.Equal(got.cleared["/ip/pool next-pool"].Ways, []string{"none"}) {
		t.Errorf("kept %v %v", got, err)
	}
	if got, _ := files.kept(dns, true); len(got.args)+len(got.menus)+len(got.cleared) != 0 {
		t.Errorf("for every menu the files are written anew, kept %v", got)
	}
	// A bad line stops the probe: written again, the file would lose the
	// other menus.
	for file, lines := range map[string][2]string{
		files.lists:   {lists, "/ip/route gateway lsit\n"},
		files.added:   {added, "/ip/x y wrong=1\n"},
		files.cleared: {cleared, "/ip/x y cleared\n"},
	} {
		write(file, lines[0]+lines[1])
		if _, err := files.kept(dns, false); err == nil {
			t.Errorf("a bad line was taken: %s", lines[1])
		}
		write(file, lines[0])
	}
}

// A reason of a new run in the place of a measurement of an earlier one is reported, for each kind of question.
func TestProbeLost(t *testing.T) {
	measured := func() probeResults {
		return probeResults{
			args: map[string]argBehavior{"/m a": {Obs: obsList, Values: []string{"1", "2"}, Order: "kept", Dup: "dropped", JSON: "array"},
				"/m b": {Obs: obsUnknown, JSON: "string"}, "/other a": {Obs: obsList}},
			menus:     map[string]menuFresh{"/m": {Added: true, Compared: true, Values: map[string]freshValue{"a": {Value: "0"}, "b": {Value: "x"}}}},
			cleared:   map[string]clearBehavior{"/m a": {Obs: clearDone, Items: []string{"needed", "full"}}},
			addresses: map[string]addressAnswers{"/m a": {shown: map[string]string{"192.0.2.1": "192.0.2.1", "::1": "::1"}}},
			reads: map[string]readAnswers{"/m a": {shown: map[string]string{"1": "1", "2": "2"}, fresh: map[string]string{"0": "0", "1": "1"},
				gone: map[string]string{"/n": goneName}, by: map[string]string{"b": "x", byNot: "no"}}},
		}
	}
	args := func(change func(a *argBehavior)) func(r probeResults) {
		return func(r probeResults) {
			a := r.args["/m a"]
			change(&a)
			r.args["/m a"] = a
		}
	}
	reads := func(change func(a *readAnswers)) func(r probeResults) {
		return func(r probeResults) {
			a := r.reads["/m a"]
			change(&a)
			r.reads["/m a"] = a
		}
	}
	for name, tt := range map[string]struct {
		was, now func(r probeResults)
		want     string
	}{
		"the same":        {},
		"nothing before":  {was: func(r probeResults) { r.drop("/m") }},
		"a reason before": {was: func(r probeResults) { r.cleared["/m a"] = clearBehavior{Obs: clearUnknown} }, now: func(r probeResults) { delete(r.cleared, "/m a") }},
		"another answer": {now: func(r probeResults) {
			r.cleared["/m a"] = clearBehavior{Obs: clearNever, Items: []string{"full", "needed"}}
		}},
		"no verdict":             {now: func(r probeResults) { r.args["/m a"] = argBehavior{Obs: obsUnknown, Why: "."} }, want: "/m a: whether it is a list (lists/)"},
		"no line in lists":       {now: func(r probeResults) { delete(r.args, "/m a") }, want: "/m a: whether it is a list (lists/)"},
		"no new item":            {now: func(r probeResults) { r.menus["/m"] = menuFresh{Why: "."} }, want: "/m: what add requires"},
		"not what clears it":     {now: func(r probeResults) { r.cleared["/m a"] = clearBehavior{Obs: clearUnknown, Why: "."} }, want: "/m a: what clears it (cleared/)"},
		"no line in cleared":     {now: func(r probeResults) { delete(r.cleared, "/m a") }, want: "/m a: what clears it (cleared/)"},
		"no address":             {now: func(r probeResults) { r.addresses["/m a"] = addressAnswers{why: "."} }, want: "/m a: the forms of an address"},
		"not read":               {now: reads(func(a *readAnswers) { a.shown, a.why = nil, "." }), want: "/m a: what it shows after a write"},
		"not on a new item":      {now: reads(func(a *readAnswers) { a.fresh = nil }), want: "/m a: what a new item shows"},
		"not without its item":   {now: reads(func(a *readAnswers) { a.gone = nil }), want: "/m a: what is left when its item of /n is removed"},
		"not the other setting":  {now: reads(func(a *readAnswers) { a.by = map[string]string{"c": "x"} }), want: "/m a: what a write of another setting does to it, by@b"},
		"only why nobody knows":  {now: reads(func(a *readAnswers) { a.by = map[string]string{byNot: "."} }), want: "by@b"},
		"kept after every write": {now: reads(func(a *readAnswers) { a.by = map[string]string{byAny: goneName} })},
		"kept, and now changed": {was: reads(func(a *readAnswers) { a.by = map[string]string{byAny: goneName} }),
			now: reads(func(a *readAnswers) { a.by = map[string]string{"b": "x"} })},
		"kept, and now not asked": {was: reads(func(a *readAnswers) { a.by = map[string]string{byAny: goneName} }),
			now: reads(func(a *readAnswers) { a.by = map[string]string{byNot: "."} }), want: "by@*"},

		// A part of an answer.
		"not the order":          {now: args(func(a *argBehavior) { a.Order = "" }), want: "/m a: the order of a list"},
		"not a value twice":      {now: args(func(a *argBehavior) { a.Dup = "" }), want: "/m a: a value twice in a list"},
		"not the type":           {now: args(func(a *argBehavior) { a.JSON = "" }), want: "/m a: its type in print .json"},
		"only the type":          {now: func(r probeResults) { delete(r.args, "/m b") }, want: "/m b: its type in print .json"},
		"one value of a list":    {now: args(func(a *argBehavior) { a.Values = a.Values[:1] }), want: `/m a: whether it takes "2"`},
		"only one new item":      {now: func(r probeResults) { m := r.menus["/m"]; m.Compared = false; r.menus["/m"] = m }, want: "/m: which values of a new item RouterOS picks"},
		"one value of a new one": {now: func(r probeResults) { delete(r.menus["/m"].Values, "b") }, want: "/m b: what a new item has of it"},
		"one item less":          {now: func(r probeResults) { r.cleared["/m a"] = clearBehavior{Obs: clearDone, Items: []string{"needed"}} }, want: `/m a: what clears it on the item "full"`},
		"one form of an address": {now: func(r probeResults) { delete(r.addresses["/m a"].shown, "::1") }, want: `/m a: the forms of an address (addresses/), for "::1"`},
		"one value read":         {now: func(r probeResults) { delete(r.reads["/m a"].shown, "2") }, want: `/m a: what it shows after a write (reads/), for "2"`},
		"one value on a new one": {now: func(r probeResults) { delete(r.reads["/m a"].fresh, "1") }, want: `/m a: what a new item shows (new@ in reads/), for "1"`},
		"more than before":       {was: func(r probeResults) { delete(r.reads["/m a"].shown, "2"); delete(r.addresses["/m a"].shown, "::1") }},
	} {
		t.Run(name, func(t *testing.T) {
			old, now, res := measured(), measured(), newProbeResults()
			now.drop("/other")
			for r, change := range map[*probeResults]func(probeResults){&old: tt.was, &now: tt.now} {
				if change != nil {
					change(*r)
				}
			}
			lost := strings.Join(res.take(now, old, "/m"), "\n")
			if tt.want == "" && lost != "" || !strings.Contains(lost, tt.want) || strings.Contains(lost, "\n") {
				t.Errorf("lost %q, want %q", lost, tt.want)
			}
			// The new answers are taken all the same, and the other menus stay.
			if len(res.menus) != len(now.menus) || len(old.menus) != 0 || old.args["/other a"].Obs != obsList {
				t.Errorf("taken %v, left %v", res, old)
			}
		})
	}
}

// A run says at its end what it has lost, writes its own answers, and leaves the other menus.
func TestProbeRunReportsLost(t *testing.T) {
	dir := t.TempDir()
	files := probeFiles{filepath.Join(dir, "lists.txt"), filepath.Join(dir, "added.txt"), filepath.Join(dir, "cleared.txt"),
		filepath.Join(dir, "addresses.txt"), filepath.Join(dir, "reads.txt")}
	old := newProbeResults()
	old.cleared["/m mode"] = clearBehavior{Obs: clearDone, Ways: []string{"a"}, Value: "b", Items: []string{"as found", "others changed"}, New: []string{"a", "a"}}
	old.cleared["/m gone"] = old.cleared["/m mode"]
	old.cleared["/other gone"] = old.cleared["/m mode"]
	if err := files.write("7.25.3", old); err != nil {
		t.Fatal(err)
	}
	run := func(lostConnection error) (string, error) {
		f := &clearRouter{t: t, settings: map[string]string{"mode": "a", "speed": "1"},
			defaults: func(map[string]string) map[string]string { return map[string]string{"mode": "a", "speed": "1"} }}
		old, err := files.kept(func(string) bool { return false }, false)
		if err != nil {
			t.Fatal(err)
		}
		res, err := files.kept(func(path string) bool { return path == "/m" }, false)
		if err != nil {
			t.Fatal(err)
		}
		var logged strings.Builder
		log.SetOutput(&logged)
		defer log.SetOutput(os.Stderr)
		started := false // the connection is lost in the middle of the menu
		err = f.probe().probeMenus(t.Context(), probeRun{version: "7.25.3", files: files, res: res, old: old, asked: true,
			dump:  syntaxDump{"/m mode": words("a | b"), "/m speed": number(1, 9)},
			paths: []string{"/m"}, whole: map[string]bool{"/m": true}, gone: func() error {
				if !started {
					started = true
					return nil
				}
				return lostConnection
			}})
		return logged.String(), err
	}
	const said = "answer(s) of an earlier run that this one has not"
	// Without a connection the menu is not done, and its lines stay.
	if out, err := run(errors.New("closed")); err == nil || strings.Contains(out, said) {
		t.Errorf("%v\n%s", err, out)
	}
	if now, err := loadCleared(files.cleared); err != nil || len(now) != 3 || now["/m gone"].Obs != clearDone {
		t.Errorf("in the file without a connection: %v, %v", now, err)
	}
	out, err := run(nil)
	if err != nil {
		t.Error(err)
	}
	if !strings.Contains(out, "1 "+said) || !strings.Contains(out, "\n  /m gone: what clears it (cleared/)\n") {
		t.Errorf("no report in\n%s", out)
	}
	now, err := loadCleared(files.cleared)
	if err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(maps.Keys(now)); !slices.Equal(got, []string{"/m mode", "/m speed", "/other gone"}) || now["/m mode"].Obs != clearDone {
		t.Errorf("in the file: %v", now)
	}
	if out, err = run(nil); err != nil || strings.Contains(out, said) {
		t.Errorf("the same answers again: %v\n%s", err, out)
	}
}

func TestCallOrClose(t *testing.T) {
	if v, err := callOrClose(time.Second, func() (int, error) { return 1, nil }, func() {}); v != 1 || err != nil {
		t.Errorf("got %v %v", v, err)
	}
	// A call that does not return until the connection is closed.
	closed := make(chan struct{})
	_, err := callOrClose(10*time.Millisecond, func() (int, error) {
		<-closed
		return 0, errors.New("use of closed network connection")
	}, func() { close(closed) })
	if !errors.Is(err, errNoAnswer) {
		t.Errorf("got %v, want errNoAnswer", err)
	}
}

// The refusals of a value given twice that the routers gave (the duperr= of
// the lists files) count as one; "does not exist" does not.
func TestReDuplicate(t *testing.T) {
	for msg, want := range map[string]bool{
		"failure: port ether2 multiple times":                true,
		"failure: each interface can appear only once":       true,
		"failure: pool has overlapping ranges":               true,
		"failure: duplicate interface":                       true,
		"failure: cannot have duplicate flows":               true,
		"failure: item already exists":                       true,
		"failure: interface does not exist":                  false,
		"input does not match any value of interface":        false,
		"failure: all cannot be set together with other ...": false,
	} {
		if got := reDuplicate.MatchString(msg); got != want {
			t.Errorf("%q: %v, want %v", msg, got, want)
		}
	}
}

// With -hardware the probe leaves PoE and power-cycle alone.
func TestHardwareSkip(t *testing.T) {
	defer func(h string) { *hardware = h }(*hardware)
	*hardware = ""
	if hardwareSkip("/interface/ethernet", "poe-out") {
		t.Error("poe-out skipped on a CHR")
	}
	*hardware = "hapax3"
	for _, c := range []struct {
		path, arg string
		want      bool
	}{
		{"/interface/ethernet", "poe-out", true},
		{"/interface/ethernet", "poe-voltage", true},
		{"/interface/ethernet", "power-cycle-ping-address", true},
		{"/interface/ethernet/poe", "", true},
		{"/interface/ethernet", "mtu", false},
		{"/interface/bridge", "poe-out", false},
	} {
		if got := hardwareSkip(c.path, c.arg); got != c.want {
			t.Errorf("%s %s: %v, want %v", c.path, c.arg, got, c.want)
		}
	}
	defer func(s string) { *poePort = s }(*poePort)
	*poePort = "ether1"
	if hardwareSkip("/interface/ethernet", "power-cycle-ping-address") || !hardwareSkip("/interface/ethernet", "power-cycle-interval") {
		t.Error("-poe-port: only power-cycle-ping-address is probed")
	}
}

// sentenceArgs splits the words of a sentence into =arg=value and ?arg=value.
func sentenceArgs(sentence []string) (args, query map[string]string) {
	args, query = map[string]string{}, map[string]string{}
	for _, w := range sentence[1:] {
		m := args
		if strings.HasPrefix(w, "?") {
			m = query
		}
		if k, v, ok := strings.Cut(w[1:], "="); ok {
			m[k] = v
		}
	}
	return args, query
}

// A file renamed gets another id, as RouterOS makes it from the name: the
// probe follows it by the new name, marks the name fixed (the provider,
// which changes an item by its id, loses it) and puts the old name back.
func TestProbeRename(t *testing.T) {
	for _, mode := range []string{"new-id", "same-id", "lost"} {
		testProbeRename(t, mode)
	}
}

// testProbeRename: new-id as RouterOS does; same-id keeps the id; lost writes
// the name in another form (with a slash in front), so print ?name= finds
// nothing.
func testProbeRename(t *testing.T, mode string) {
	files := map[string]string{"*t012-probe.txt": "t012-probe.txt"} // id: name
	r := routerFunc(func(sentence ...string) ([]map[string]string, map[string]string, error) {
		args, query := sentenceArgs(sentence)
		switch sentence[0] {
		case "/file/print":
			var out []map[string]string
			for id, name := range files {
				if (query[".id"] == "" || query[".id"] == id) && (query["name"] == "" || query["name"] == name) {
					out = append(out, map[string]string{".id": id, "name": name})
				}
			}
			return out, nil, nil
		case "/file/set":
			if _, ok := files[args[".id"]]; !ok {
				return nil, nil, errors.New("no such item")
			}
			switch mode {
			case "same-id":
				files[args[".id"]] = args["name"]
			case "lost":
				delete(files, args[".id"])
				files["*/"+args["name"]] = "/" + args["name"]
			default:
				delete(files, args[".id"])
				files["*"+args["name"]] = args["name"]
			}
			return nil, nil, nil
		case "/execute":
			return nil, map[string]string{"ret": "str"}, nil
		}
		return nil, nil, errors.New("fake: " + sentence[0])
	})
	p := &prober{r: r}
	tg := &probeTarget{path: "/file", id: "*t012-probe.txt", values: map[string]string{"name": "t012-probe.txt"},
		created: true}
	b := p.probeArg(context.Background(), tg, "name", []string{"t012-probe-a.txt", "t012-probe-b.txt"})
	switch mode {
	case "same-id":
		if b.Fixed || b.Obs == obsUnknown {
			t.Errorf("%s: got %+v, want a verdict, not fixed", mode, b)
		}
	case "lost":
		// No refusal and no verdict, and the item it cannot follow is
		// reported where it is removed.
		if !b.Fixed || b.Obs != obsUnknown || strings.Contains(b.Why, "refused") || !strings.Contains(b.Why, "remove it by hand") {
			t.Errorf("%s: got %+v", mode, b)
		}
		p.cleanup(context.Background(), tg)
		if len(p.failedRestores) == 0 {
			t.Errorf("%s: the file left behind is not reported", mode)
		}
		return
	default:
		if !b.Fixed || b.Obs == obsUnknown {
			t.Errorf("%s: got %+v, want fixed with a verdict", mode, b)
		}
	}
	if want := map[string]string{"*t012-probe.txt": "t012-probe.txt"}; !maps.Equal(files, want) || tg.id != "*t012-probe.txt" {
		t.Errorf("%s: not put back: %v, target %s", mode, files, tg.id)
	}
	if len(p.failedRestores) != 0 {
		t.Errorf("%s: failed restores: %v", mode, p.failedRestores)
	}
}

// A container takes another file and reads it back, but keeps the image
// (tag) it was added with: ignored, decided on new items, and fixed as the
// new items read back different files.
func TestProbeEffect(t *testing.T) {
	defer func(w time.Duration) { effectWait = w }(effectWait)
	effectWait = 0
	// imported: the images import; failed: none does (no tag); same: the
	// new items show one tag whatever the file.
	for _, mode := range []string{"imported", "failed", "same"} {
		testProbeEffect(t, mode)
	}
}

func testProbeEffect(t *testing.T, mode string) {
	tag := func(file string) string {
		switch mode {
		case "failed":
			return ""
		case "same":
			return "t012a"
		}
		return strings.TrimSuffix(file, ".tar")
	}
	item := func(file string) map[string]string {
		it := map[string]string{"file": file, "tag": tag(file), "stopped": "true"}
		if mode == "failed" {
			delete(it, "stopped")
			it[".about"] = "download/extract error: layer digest mismatch" // as 7.26 says it
		}
		return it
	}
	items := map[string]map[string]string{"*1": item("t012a.tar")}
	n := 1
	r := routerFunc(func(sentence ...string) ([]map[string]string, map[string]string, error) {
		args, query := sentenceArgs(sentence)
		switch sentence[0] {
		case "/container/print":
			if it, ok := items[query[".id"]]; ok {
				return []map[string]string{maps.Clone(it)}, nil, nil
			}
			return nil, nil, nil
		case "/container/set":
			items[args[".id"]]["file"] = args["file"] // the image stays
			return nil, nil, nil
		case "/container/add":
			if strings.Contains(args["file"], ",") {
				return nil, nil, errors.New("input does not match any value of file")
			}
			n++
			id := fmt.Sprintf("*%d", n)
			items[id] = item(args["file"])
			return nil, map[string]string{"ret": id}, nil
		case "/container/remove":
			delete(items, args[".id"])
			return nil, nil, nil
		case "/file/print":
			return nil, nil, nil
		case "/execute":
			return nil, map[string]string{"ret": "str"}, nil
		}
		return nil, nil, errors.New("fake: " + sentence[0])
	})
	p := &prober{r: r}
	tg := &probeTarget{path: "/container", id: "*1", values: maps.Clone(items["*1"]), created: true,
		addArgs: map[string]string{"file": "t012a.tar", "interface": "t012-probe-ct"}}
	b := p.probeArg(context.Background(), tg, "file", []string{"t012b.tar", "t012a.tar"})
	switch mode {
	case "imported":
		if !b.Ignored || !b.Fixed || b.Obs != obsSingle {
			t.Errorf("%s: got %+v, want single, ignored and fixed", mode, b)
		}
	case "failed":
		if b.Ignored || b.Fixed || b.Obs != obsUnknown || !strings.Contains(b.Why, "did not import") {
			t.Errorf("%s: got %+v, want no verdict", mode, b)
		}
		return
	case "same":
		// Ignored after the add, but the new items prove nothing.
		if !b.Ignored || b.Fixed {
			t.Errorf("%s: got %+v, want ignored, not fixed", mode, b)
		}
	}
	if len(items) != 1 || items["*1"]["file"] != "t012a.tar" {
		t.Errorf("not put back: %v", items)
	}
	// The same file written again changes nothing: not ignored.
	items["*1"]["file"] = "t012a.tar"
	if b := p.probeArg(context.Background(), &probeTarget{path: "/container", id: "*1",
		values: maps.Clone(items["*1"])}, "file", []string{"t012a.tar"}); b.Ignored {
		t.Errorf("the file it has: %+v", b)
	}
}
