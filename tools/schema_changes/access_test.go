package main

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// The menus of access to the router are probed only with -access, and the
// rest of probeSkipPaths never.
func TestSkipPathAccess(t *testing.T) {
	defer func(a bool) { *accessProbe = a }(*accessProbe)
	for _, access := range []bool{false, true} {
		*accessProbe = access
		for path, want := range map[string]bool{"/ip/service": !access, "/user/ssh-keys": !access,
			"/certificate": !access, "/system/reboot": true, "/system/routerboard/settings": false, "/ip/dns": false} {
			if got := skipPath(path); got != want {
				t.Errorf("access %v: skipPath(%s) = %v", access, path, got)
			}
		}
		// RouterBOARD settings only with their check at the end, and only
		// the three of onlyArgs.
		want := []string{"boot-protocol", "cpu-frequency", "preboot-etherboot-server"}
		if pathGuards["/system/routerboard/settings"] == nil ||
			!slices.Equal(slices.Sorted(maps.Keys(onlyArgs["/system/routerboard/settings"])), want) {
			t.Errorf("RouterBOARD settings probed without their check or with other arguments: %v",
				onlyArgs["/system/routerboard/settings"])
		}
		if got := skipArg("/system/clock", "date"); got != !access {
			t.Errorf("access %v: skipArg(/system/clock, date) = %v", access, got)
		}
		if skipArg("/system/clock", "time-zone-name") {
			t.Errorf("access %v: time-zone-name skipped", access)
		}
	}
}

// with= arguments are set in one set (type=dns only with a DNS name as
// host), !arg unset first, and all put back afterwards.
func TestProbeWithTogether(t *testing.T) {
	// A menu without unset (an LTE APN) gets an empty value instead.
	for _, noUnset := range []bool{false, true} {
		testProbeWithTogether(t, noUnset)
	}
}

func testProbeWithTogether(t *testing.T, noUnset bool) {
	state := map[string]string{"type": "https", "host": "192.0.2.1", "v6": "x", "dns": "192.0.2.9"}
	var sets [][]string
	r := routerFunc(func(sentence ...string) ([]map[string]string, map[string]string, error) {
		args := map[string]string{}
		for _, w := range sentence[1:] {
			if k, v, ok := strings.Cut(strings.TrimPrefix(w, "="), "="); ok {
				args[k] = v
			}
		}
		switch sentence[0] {
		case "/m/print":
			return []map[string]string{maps.Clone(state)}, nil, nil
		case "/m/set":
			sets = append(sets, sentence)
			next := maps.Clone(state)
			for k, v := range args {
				if k != ".id" {
					next[k] = v
				}
			}
			if next["type"] == "dns" && next["host"] != "example.com" {
				return nil, nil, errors.New("failure: must use dns name when type is dns")
			}
			if strings.Contains(args["dns"], ",") {
				return nil, nil, errors.New("failure: invalid value")
			}
			if next["v6"] != "" && next["dns"] != "192.0.2.9" {
				return nil, nil, errors.New("failure: dns can not be used with v6")
			}
			state = next
			return nil, nil, nil
		case "/m/unset":
			if noUnset {
				return nil, nil, errors.New("no such command")
			}
			delete(state, args["value-name"])
			return nil, nil, nil
		case "/execute":
			return nil, map[string]string{"ret": "str"}, nil
		}
		return nil, nil, errors.New("fake: " + sentence[0])
	})
	p := &prober{r: r}
	tg := &probeTarget{path: "/m", id: "*1", values: maps.Clone(state)}
	b := p.probeWith(context.Background(), tg, "dns", []string{"192.0.2.53", "192.0.2.54"},
		[][2]string{{"type", "dns"}, {"host", "example.com"}, {"!v6", ""}})
	if b.Obs != obsSingle {
		t.Errorf("unset %v: got %s (%s)", !noUnset, b.Obs, b.Why)
	}
	if !slices.ContainsFunc(sets, func(q []string) bool {
		return slices.Contains(q, "=type=dns") && slices.Contains(q, "=host=example.com")
	}) {
		t.Errorf("unset %v: type and host never set together: %v", !noUnset, sets)
	}
	want := map[string]string{"type": "https", "host": "192.0.2.1", "v6": "x", "dns": "192.0.2.9"}
	if !maps.Equal(state, want) {
		t.Errorf("not put back: %v", state)
	}
}

func TestLoadSamplesUnset(t *testing.T) {
	f := filepath.Join(t.TempDir(), "samples.txt")
	os.WriteFile(f, []byte("/m a x y with=!b,c=1 # manual\n"), 0o644)
	s, err := loadSamples(f)
	if err != nil {
		t.Fatal(err)
	}
	if want := [][2]string{{"!b", ""}, {"c", "1"}}; !slices.Equal(s[0].with, want) {
		t.Errorf("with %v", s[0].with)
	}
	os.WriteFile(f, []byte("/m a x y with=!b=1 # manual\n"), 0o644)
	if _, err := loadSamples(f); err == nil {
		t.Error("!b=1 taken")
	}
}

// fixedRouter adds items to /m, refuses any change of "fixed" after the
// add, and takes "a,b" at the add as given (list), as one value with a
// slash in front of the whole (path), or not at all (refuse). With ignore
// it takes a change after the add and keeps the old value, as /container
// root-dir does, and takes the value at the add as path does; with
// ignore-all it keeps "x" at the add too.
func fixedRouter(mode string, items map[string]map[string]string) routerFunc {
	n := 0
	return func(sentence ...string) ([]map[string]string, map[string]string, error) {
		args := map[string]string{}
		for _, w := range sentence[1:] {
			if k, v, ok := strings.Cut(strings.TrimPrefix(w, "="), "="); ok {
				args[k] = v
			}
		}
		switch sentence[0] {
		case "/m/add":
			v := args["fixed"]
			switch {
			case strings.Contains(v, ",") && mode == "refuse":
				return nil, nil, errors.New("input does not match any value of fixed")
			case mode == "path" || mode == "ignore":
				args["fixed"] = "/" + v
			case mode == "ignore-all":
				args["fixed"] = "x"
			}
			n++
			id := "*" + string(rune('0'+n))
			items[id] = args
			return nil, map[string]string{"ret": id}, nil
		case "/m/set":
			if strings.HasPrefix(mode, "ignore") {
				return nil, nil, nil
			}
			return nil, nil, errors.New("failure: Can't change fixed, please create new config")
		case "/m/remove":
			delete(items, args[".id"])
			return nil, nil, nil
		case "/m/print":
			id := strings.TrimPrefix(sentence[len(sentence)-1], "?.id=")
			if it, ok := items[id]; ok {
				return []map[string]string{maps.Clone(it)}, nil, nil
			}
			return nil, nil, nil
		case "/execute":
			if mode == "list" && strings.Contains(args["script"], ":typeof") {
				return nil, map[string]string{"ret": "array"}, nil
			}
			return nil, map[string]string{"ret": "str"}, nil
		}
		return nil, nil, errors.New("fake: " + sentence[0])
	}
}

// An argument RouterOS does not change after the add is decided on items
// added next to the target, which go again; the target stays.
func TestAtAdd(t *testing.T) {
	for mode, want := range map[string]listObservation{"refuse": obsSingle, "path": obsSingle, "list": obsList} {
		items := map[string]map[string]string{}
		p := &prober{r: fixedRouter(mode, items)}
		add := map[string]string{"name": "t012-probe", "fixed": "a"}
		p.r.run(context.Background(), "/m/add", "=name=t012-probe", "=fixed=a")
		tg := &probeTarget{path: "/m", id: "*1", created: true, addArgs: add, values: maps.Clone(items["*1"])}
		b := p.probeArg(context.Background(), tg, "fixed", []string{"a", "b"})
		if b.Obs != want || !b.Fixed {
			t.Errorf("%s: got %s, fixed %v (%s)", mode, b.Obs, b.Fixed, b.Why)
		}
		if len(items) != 1 || items["*1"] == nil {
			t.Errorf("%s: items left %v", mode, items)
		}
	}
	// Taken and ignored after the add, taken at the add: fixed as well.
	// Ignored at the add too: not fixed.
	for mode, want := range map[string]bool{"ignore": true, "ignore-all": false} {
		items := map[string]map[string]string{}
		p := &prober{r: fixedRouter(mode, items)}
		p.r.run(context.Background(), "/m/add", "=name=t012-probe", "=fixed=a")
		tg := &probeTarget{path: "/m", id: "*1", created: true, addArgs: map[string]string{"name": "t012-probe", "fixed": "a"},
			values: maps.Clone(items["*1"])}
		b := p.probeArg(context.Background(), tg, "fixed", []string{"a", "b"})
		if b.Fixed != want || !b.Ignored || len(items) != 1 {
			t.Errorf("%s: got %s, fixed %v, ignored %v, items %v (%s)", mode, b.Obs, b.Fixed, b.Ignored, items, b.Why)
		}
		attr := &schema.Schema{Type: schema.TypeString, Optional: true}
		res := &schema.Resource{Schema: map[string]*schema.Schema{"fixed": attr}}
		got := false
		for _, pr := range behaviorProblems(res, "fixed", attr, b) {
			got = got || pr.Kind == "fixed"
		}
		if got != want {
			t.Errorf("%s: a fixed problem %v, want %v", mode, got, want)
		}
	}
	// Not added by the probe: no new items, no verdict.
	items := map[string]map[string]string{"*1": {"fixed": "a"}}
	p := &prober{r: fixedRouter("refuse", items)}
	b := p.probeArg(context.Background(), &probeTarget{path: "/m", id: "*1", values: items["*1"]}, "fixed", []string{"a", "b"})
	if b.Obs != obsUnknown || !b.Fixed || len(items) != 1 {
		t.Errorf("existing item: got %s, fixed %v, items %v", b.Obs, b.Fixed, items)
	}
}

func TestFixedLineAndProblem(t *testing.T) {
	b := argBehavior{Obs: obsSingle, Values: []string{"a", "b"}, Fixed: true}
	_, got, err := parseBehavior(b.line("/m x"))
	if err != nil || !got.Fixed {
		t.Fatalf("%q: %v, %+v", b.line("/m x"), err, got)
	}
	res := &schema.Resource{Schema: map[string]*schema.Schema{"x": {Type: schema.TypeString, Optional: true}}}
	kinds := func(attr *schema.Schema) []string {
		var out []string
		for _, pr := range behaviorProblems(res, "x", attr, b) {
			out = append(out, pr.Kind)
		}
		return out
	}
	if k := kinds(res.Schema["x"]); !slices.Contains(k, "fixed") {
		t.Errorf("no ForceNew: %v", k)
	}
	if k := kinds(&schema.Schema{Type: schema.TypeString, Optional: true, ForceNew: true}); slices.Contains(k, "fixed") {
		t.Errorf("ForceNew: %v", k)
	}
}

// The probe's candidates of the RouterBOARD settings are those three only,
// on a real router's dump, which has boot-device, protected-routerboot and
// the rest too.
func TestRouterboardCandidates(t *testing.T) {
	dumps, err := loadSyntaxDumps("syntax")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"7.25.3-hapax3", "7.25.3-hapac3"} {
		var got []string
		for _, c := range probeCandidates(dumps[v], v)["/system/routerboard/settings"] {
			got = append(got, c.arg)
		}
		slices.Sort(got)
		if want := []string{"boot-protocol", "cpu-frequency", "preboot-etherboot-server"}; !slices.Equal(got, want) {
			t.Errorf("%s: candidates %v, want %v", v, got, want)
		}
		if _, ok := dumps[v].get("/system/routerboard/settings", "boot-device"); !ok {
			t.Errorf("%s: the dump has no boot-device, the test proves nothing", v)
		}
	}
}
