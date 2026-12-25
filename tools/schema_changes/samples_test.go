package main

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLoadSamples(t *testing.T) {
	f := filepath.Join(t.TempDir(), "samples.txt")
	os.WriteFile(f, []byte(`# comment
/ip*/firewall/* limit 10,5:packet 20,5:packet # manual
/ip/firewall/* tcp-flags syn ack with=protocol=tcp,dst-port=80 # manual
/ip/firewall/nat tcp-flags fin # the menu wins over the pattern
/m expires 2030-01-01%2000:00:00 # manual
/m rate 10%2C5 with=limit=1%2C2,note=100%25 # escaped as in the probe files
`), 0o644)
	lines, err := loadSamples(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		menu, arg string
		values    []string
		with      [][2]string
	}{
		{"/ipv6/firewall/raw", "limit", []string{"10,5:packet", "20,5:packet"}, nil},
		{"/ip/firewall/filter", "tcp-flags", []string{"syn", "ack"}, [][2]string{{"protocol", "tcp"}, {"dst-port", "80"}}},
		{"/ip/firewall/nat", "tcp-flags", []string{"fin"}, nil},
		{"/m", "expires", []string{"2030-01-01 00:00:00"}, nil},
		{"/m", "rate", []string{"10,5"}, [][2]string{{"limit", "1,2"}, {"note", "100%"}}},
	} {
		s, ok := samplesFor(lines, c.menu, c.arg)
		if !ok || !slices.Equal(s.values, c.values) || !slices.Equal(s.with, c.with) {
			t.Errorf("%s %s: got %v %v %v", c.menu, c.arg, ok, s.values, s.with)
		}
	}
	if _, ok := samplesFor(lines, "/ip/firewall/filter/x", "limit"); ok {
		t.Error("a pattern matched a deeper menu")
	}
	for _, bad := range []string{
		"/m a v1 # no", "/m a v1 v2 v3 # three", "/m a v1", "m a v1 # path", "/m a with=b=c # no value",
		"/m a v1 with=b # with", "/m a v1 with=b=c v2 # order", "/m a v1 # one\n/m a v2 # twice",
	} {
		os.WriteFile(f, []byte(strings.ReplaceAll(bad, "/m a v1 # no", "/m a")+"\n"), 0o644)
		if _, err := loadSamples(f); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

// The repository's samples file loads.
func TestSamplesFile(t *testing.T) {
	if _, err := loadSamples(filepath.Join("..", "..", samplesFile)); err != nil {
		t.Fatal(err)
	}
}

// with= sets an argument a value needs first and puts it back after.
func TestProbeWith(t *testing.T) {
	f := &fakeRouter{values: map[string]string{"a": "old"},
		behavior: map[string]string{"a": "needs-b"}}
	p := &prober{r: f, undo: map[string]bool{"/m b": true}}
	tg := &probeTarget{path: "/m", id: "*1", values: map[string]string{"a": "old"}}
	b := p.probeWith(context.Background(), tg, "a", []string{"s1", "s2"}, [][2]string{{"b", "yes"}})
	if b.Obs == obsUnknown {
		t.Errorf("with b=yes: no verdict (%s)", b.Why)
	}
	if _, ok := f.values["b"]; ok || f.values["a"] != "old" {
		t.Errorf("not put back: %v", f.values)
	}
	f.failSet = "b"
	b = p.probeWith(context.Background(), tg, "a", []string{"s1", "s2"}, [][2]string{{"b", "yes"}})
	if b.Obs != obsUnknown || !strings.Contains(b.Why, "b=yes, needed first, refused") {
		t.Errorf("b refused: got %q (%s)", b.Obs, b.Why)
	}
}

// A missing argument of an add takes its value from samples.txt.
func TestTargetSamples(t *testing.T) {
	p := &prober{samples: []sampleLine{{path: "/m", arg: "rd", values: []string{"65000:1"}}}}
	if s := p.sampleValues("/m", "rd", argSyntax{}); !slices.Equal(s, []string{"65000:1"}) {
		t.Errorf("got %v", s)
	}
	if s := p.sampleValues("/other", "rd", argSyntax{}); len(s) != 0 {
		t.Errorf("other menu: got %v", s)
	}
}

// Every value of samples.txt is one that the guard lets through, and so is what it needs
// first: riskyFields as if the item were on, and the guard of the command as the probe
// adds an item, disabled where the menu has that. A line of a single menu names an
// argument that a release has. Not here: what an own part has in careful, and the values
// that the probe makes of two samples; the guard refuses those when it runs.
func TestSamplesAreSafe(t *testing.T) {
	lines, err := loadSamples(filepath.Join("..", "..", samplesFile))
	if err != nil {
		t.Fatal(err)
	}
	dumps, err := loadSyntaxDumps("syntax")
	if err != nil {
		t.Fatal(err)
	}
	menus := map[string]map[string]bool{}
	for _, dump := range dumps {
		for key := range dump {
			menu, arg, _ := strings.Cut(key, " ")
			if menus[menu] == nil {
				menus[menu] = map[string]bool{}
			}
			menus[menu][arg] = true
		}
	}
	guards := map[string]*carefulRouter{}
	taken := routerFunc(func(...string) ([]map[string]string, map[string]string, error) { return nil, nil, nil })
	for version, dump := range dumps {
		if guards[version], err = newCarefulRouter(taken, nil, dump); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range lines {
		if !strings.Contains(s.path, "*") && !menus[s.path][s.arg] {
			t.Errorf("%s: no release has %s", s.path, s.arg)
		}
		writes := [][2]string{}
		for _, v := range s.values {
			writes = append(writes, [2]string{s.arg, v})
		}
		for menu, args := range menus {
			if ok, _ := path.Match(s.path, menu); !ok || !args[s.arg] {
				continue
			}
			risky := riskyOf(menu)
			for _, w := range slices.Concat(writes, s.with) {
				name, unset := strings.CutPrefix(w[0], "!")
				if rule, ok := risky[snake(name)]; ok && !unset && !rule.allows(w[1], false) {
					t.Errorf("%s %s: risky.go does not allow %s=%s: %s", menu, s.arg, name, w[1], rule.Why)
				}
				if !unset && takesEveryInterface(name, w[1]) {
					t.Errorf("%s %s: %s=%s: %s", menu, s.arg, name, w[1], whyNotEvery)
				}
			}
			for version, dump := range dumps {
				if _, ok := dump.get(menu, s.arg); !ok {
					continue
				}
				for _, v := range s.values {
					words := []string{menu + "/add"}
					if _, ok := dump.get(menu, "disabled"); ok && s.arg != "disabled" {
						words = append(words, "=disabled=yes")
					}
					for _, w := range s.with {
						words = append(words, "="+w[0]+"="+w[1])
					}
					if _, _, err := guards[version].run(t.Context(), append(words, "="+s.arg+"="+v)...); err != nil {
						t.Errorf("%s %s, RouterOS %s: %v", menu, s.arg, version, err)
					}
				}
			}
		}
	}
}
