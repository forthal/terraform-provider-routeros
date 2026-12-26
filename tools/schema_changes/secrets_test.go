package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestSecretArg(t *testing.T) {
	for key, want := range map[string]bool{
		"/interface/wireguard private-key":                          true,
		"/interface/wireguard mtu":                                  false,
		"/interface/wireguard/peers public-key":                     false,
		"/interface/wifi security.passphrase":                       true,
		"/interface/wifi mtu":                                       false,
		"/interface/wireless/security-profiles wpa2-pre-shared-key": true,
		"/interface/lte pin":                                        true,
		"/tool/romon secrets":                                       true,
		"/a/menu/that/no/resource/has auth-key":                     true,
		"/a/menu/that/no/resource/has authentication-password":      true,
		"/a/menu/that/no/resource/has comment":                      false,
	} {
		path, arg, _ := strings.Cut(key, " ")
		if got := secretArg(path, arg); got != want {
			t.Errorf("%s: %v", key, got)
		}
	}
}

// The probe of 7.24.8, 7.25.3 and 7.26rc4 wrote mtu of a WireGuard interface of the
// router, and its key read differently afterwards: in another form (sameAsBefore). It adds
// an item of its own now.
func TestTargetWithSecret(t *testing.T) {
	const path = "/m"
	for name, tt := range map[string]struct {
		item     map[string]string
		commands []string
		own      bool
	}{
		"a key":                {map[string]string{"private-key": "k"}, []string{"add", "set"}, true},
		"a mask":               {map[string]string{"note": "*****"}, []string{"add", "set"}, true},
		"no key":               {map[string]string{"private-key": ""}, []string{"add", "set"}, false},
		"no way to add":        {map[string]string{"private-key": "k"}, []string{"set"}, false},
		"no file has the menu": {map[string]string{"private-key": "k"}, nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			items := map[string]map[string]string{"*7": tt.item}
			menus := map[string]menuInfo{path: {Commands: tt.commands}}
			if tt.commands == nil {
				menus = nil
			}
			p := &prober{menus: menus, r: routerFunc(func(s ...string) ([]map[string]string, map[string]string, error) {
				args, query := sentenceArgs(s)
				switch s[0] {
				case path + "/print":
					var rows []map[string]string
					for id, it := range items {
						if query[".id"] == "" || query[".id"] == id {
							row := maps.Clone(it)
							row[".id"] = id
							rows = append(rows, row)
						}
					}
					return rows, nil, nil
				case path + "/add":
					items["*8"] = args
					return nil, map[string]string{"ret": "*8"}, nil
				}
				return nil, nil, fmt.Errorf("fake: %v", s)
			})}
			got, err := p.target(context.Background(), path, syntaxDump{path + " disabled": words("yes | no")})
			if err != nil {
				t.Fatal(err)
			}
			if got.created != tt.own || tt.own && got.id != "*8" || !tt.own && got.id != "*7" {
				t.Errorf("%+v", got)
			}
		})
	}
}

// Neither a secret nor a mask is written to an item of the router, not even as it was.
func TestNoWriteOfSecrets(t *testing.T) {
	for name, tt := range map[string]struct{ arg, old, why string }{
		"a secret":            {"password", "hunter", whySecret},
		"a secret, not there": {"password", "", whySecret},
		"a mask":              {"note", "*****", whyMasked},
	} {
		r := &oldRouter{values: map[string]string{tt.arg: tt.old}, unset: []string{tt.arg}}
		writes := 0
		p := &prober{undo: map[string]bool{"/m " + tt.arg: true}, r: routerFunc(func(s ...string) ([]map[string]string, map[string]string, error) {
			if s[0] != "/m/print" && s[0] != "/execute" {
				writes++
			}
			return r.run(context.Background(), s...)
		})}
		old := &probeTarget{path: "/m", id: "*1", values: map[string]string{tt.arg: tt.old}}
		for _, why := range []func() (string, error){
			func() (string, error) { return p.noWayBack(context.Background(), old, tt.arg) },
			func() (string, error) { return p.noWayBackUnseen(context.Background(), old, tt.arg) },
		} {
			if got, _ := why(); got != tt.why {
				t.Errorf("%s: %q", name, got)
			}
		}
		p.restoreAll(context.Background(), old, []string{tt.arg})
		if writes > 0 || len(p.failedRestores) != 1 || strings.Contains(p.failedRestores[0], "hunter") {
			t.Errorf("%s: %d write(s), %q", name, writes, p.failedRestores)
		}
		if why, _ := p.noWayBack(context.Background(), &probeTarget{path: "/m", id: "*1", created: true}, tt.arg); why != "" {
			t.Errorf("%s: not on an item of its own: %s", name, why)
		}
	}
}

// testKeys are a private key as RouterOS makes it, the form in which it shows the same one
// after a change of the interface, and another key.
func testKeys() (made, shown, other string) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i*7 + 3)
	}
	key[31] |= 128
	text := base64.StdEncoding.EncodeToString
	made = text(key)
	key[0] &= 248
	key[31] = key[31]&127 | 64
	shown = text(key)
	key[5]++
	return made, shown, text(key)
}

// The report says what became of a secret, and has neither the old nor the new one.
func TestChangedSecret(t *testing.T) {
	key, _, other := testKeys()
	for now, want := range map[string]string{"": "has none any more", "*****": "only a mask", other: "another one now"} {
		got := changedSecret(key, now).Error()
		if !strings.Contains(got, want) || strings.Contains(got, key) || now == other && strings.Contains(got, now) {
			t.Errorf("%q: %s", now, got)
		}
	}
}

// The two forms of a private key are one key in every menu, and any other secret has one form.
func TestAsBeforeWireguardKey(t *testing.T) {
	made, shown, other := testKeys()
	for name, tt := range map[string]struct {
		path, arg, now string
		failure        bool
	}{
		"as it was":                {"/interface/wireguard", "private-key", made, false},
		"the other form":           {"/interface/wireguard", "private-key", shown, false},
		"the other form, a peer":   {"/interface/wireguard/peers", "private-key", shown, false},
		"another key":              {"/interface/wireguard", "private-key", other, true},
		"no key":                   {"/interface/wireguard", "private-key", "", true},
		"another secret of a peer": {"/interface/wireguard/peers", "preshared-key", shown, true},
		"another menu":             {"/m", "private-key", shown, false},
	} {
		value := made
		p := &prober{r: routerFunc(func(s ...string) ([]map[string]string, map[string]string, error) {
			if s[0] != tt.path+"/print" {
				t.Errorf("%s: sent %v", name, s[0])
				return nil, nil, refusal("no such command")
			}
			return []map[string]string{{".id": "*7", tt.arg: value}}, nil, nil
		})}
		compare, err := p.asBefore(context.Background(), &probeTarget{path: tt.path, id: "*7"}, syntaxDump{tt.path + " " + tt.arg: words("x")})
		if err != nil {
			t.Fatal(err)
		}
		value = tt.now
		compare(context.Background())
		if tt.failure != (len(p.failedRestores) == 1) || strings.Contains(strings.Join(p.failedRestores, ""), made) {
			t.Errorf("%s: %d failure(s)", name, len(p.failedRestores))
		}
	}
}

// The clear half measures the settings of the router. It has them compared as a whole,
// too: with the comment, which it does not measure, and with what an export leaves out.
func TestClearSettingsAsBefore(t *testing.T) {
	for name, tt := range map[string]struct {
		moves  string // what a write to mode changes, too
		stays  bool   // and nothing takes that back
		report string
	}{
		"nothing":                             {},
		"the comment, and it can be put back": {moves: "comment"},
		"the comment":                         {moves: "comment", stays: true, report: "/m comment: not restored"},
		"a secret, which the probe does not write": {moves: "password", report: "/m password: not restored (a secret, and it is another one now"},
	} {
		t.Run(name, func(t *testing.T) {
			before := map[string]string{"mode": "a", "comment": "mine", "password": "hunter"}
			keep := func(_ map[string]string, v string) (string, error) { return v, nil }
			f := &clearRouter{t: t, settings: maps.Clone(before), defaults: func(map[string]string) map[string]string { return map[string]string{"mode": "a"} },
				set: map[string]func(map[string]string, string) (string, error){"password": keep}}
			f.set["mode"] = func(item map[string]string, v string) (string, error) {
				if v != "a" && v != "b" {
					return "", refusal("failure: invalid value")
				}
				if tt.moves != "" && v == "b" {
					item[tt.moves] = "moved"
				}
				return v, nil
			}
			f.set["comment"] = func(item map[string]string, v string) (string, error) {
				if tt.stays {
					return item["comment"], nil
				}
				return v, nil
			}
			p := f.probe()
			dump := syntaxDump{"/m mode": words("a | b"), "/m comment": words("x"), "/m password": words("x | y")}
			got, err := p.clearMenu(context.Background(), "/m", dump)
			if err != nil {
				t.Fatal(err)
			}
			if b := got["password"]; b.Obs != clearUnknown || b.Why != whySecret {
				t.Errorf("password: %+v", b)
			}
			report := strings.Join(p.failedRestores, "\n")
			if (report == "") != (tt.report == "") || !strings.Contains(report, tt.report) || len(p.failedRestores) > 1 || strings.Contains(report, "hunter") {
				t.Errorf("reported %q", report)
			}
			if tt.report == "" && !maps.Equal(f.settings, before) {
				t.Errorf("left %v", f.settings)
			}
		})
	}
}

// What nobody can read is listed. What could be read before and not after is a failure,
// and an empty answer without a type is none.
func TestAsBeforeNotRead(t *testing.T) {
	for name, tt := range map[string]struct {
		before, after     string // the type that RouterOS says of b, "" for no answer
		compared, failure bool
	}{
		"read both times":  {"nil", "nil", true, false},
		"never read":       {"", "", false, false},
		"read only before": {"nil", "", true, true},
		"read only after":  {"", "nil", false, false},
	} {
		typ := tt.before
		p := &prober{r: routerFunc(func(s ...string) ([]map[string]string, map[string]string, error) {
			args, _ := sentenceArgs(s)
			switch {
			case s[0] == "/m/print":
				return []map[string]string{{".id": "*1", "a": "old"}}, nil, nil
			case s[0] == "/execute" && strings.Contains(args["script"], ":typeof"):
				return nil, map[string]string{"ret": typ}, nil
			case s[0] == "/execute":
				return nil, map[string]string{"ret": ""}, nil
			}
			return nil, nil, refusal("no such command")
		})}
		compare, err := p.asBefore(context.Background(), &probeTarget{path: "/m", id: "*1"}, syntaxDump{"/m a": words("x"), "/m b": words("x")})
		if err != nil {
			t.Fatal(err)
		}
		typ = tt.after
		compare(context.Background())
		if want := []string{"/m *1 b"}; tt.compared != (len(p.notCompared) == 0) || !tt.compared && !slices.Equal(p.notCompared, want) {
			t.Errorf("%s: not compared %v", name, p.notCompared)
		}
		if tt.failure != (len(p.failedRestores) == 1 && strings.Contains(p.failedRestores[0], "/m *1 b: ") && strings.Contains(p.failedRestores[0], errNotReadAfter.Error())) ||
			!tt.failure && len(p.failedRestores) > 0 {
			t.Errorf("%s: %q", name, p.failedRestores)
		}
	}
}
