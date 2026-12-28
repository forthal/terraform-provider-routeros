package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Whatever the probe tries, no value reaches the router that the own part calls
// careful: here limit, where anything but 1 and 2 would restart it, and chain,
// where in is safe only while the item is disabled.
func TestCarefulRouter(t *testing.T) {
	newRouter := func() (*clearRouter, *carefulRouter) {
		f := &clearRouter{t: t, set: map[string]func(map[string]string, string) (string, error){}}
		f.probe()
		return f, &carefulRouter{probeRouter: f, careful: map[string]map[string]ownCareful{"/m": {
			"limit": {Only: []string{"1", "2"}, Why: "it restarts"},
			"chain": {Only: []string{"own"}, Disabled: []string{"in"}, Why: "it cuts the connection"},
		}}}
	}
	for name, tt := range map[string]struct {
		item  map[string]string // *1, there before the probe
		words []string
		err   string
	}{
		"a safe value":              {words: []string{"/m/add", "=limit=2"}},
		"another one":               {words: []string{"/m/add", "=limit=3"}, err: "limit=3: it restarts"},
		"another one later":         {item: map[string]string{"limit": "1"}, words: []string{"/m/set", "=.id=*1", "=limit=3"}, err: "limit=3"},
		"an empty one":              {item: map[string]string{"limit": "1"}, words: []string{"/m/set", "=.id=*1", "=limit="}, err: "limit="},
		"next to a safe one":        {words: []string{"/m/add", "=chain=own", "=limit=3"}, err: "limit=3"},
		"another argument":          {words: []string{"/m/add", "=note=3"}},
		"what the router had":       {item: map[string]string{"limit": "9"}, words: []string{"/m/set", "=.id=*1", "=limit=9"}},
		"while it is disabled":      {words: []string{"/m/add", "=chain=in", "=disabled=yes"}},
		"while it is not":           {words: []string{"/m/add", "=chain=in"}, err: "chain=in"},
		"a set on a disabled item":  {item: map[string]string{"disabled": "yes"}, words: []string{"/m/set", "=.id=*1", "=chain=in"}},
		"a set on one that is on":   {item: map[string]string{"disabled": "no"}, words: []string{"/m/set", "=.id=*1", "=chain=in"}, err: "chain=in"},
		"enabling it afterwards":    {item: map[string]string{"disabled": "yes", "chain": "in"}, words: []string{"/m/set", "=.id=*1", "=disabled=no"}, err: "chain=in"},
		"enabling it by an unset":   {item: map[string]string{"disabled": "yes", "chain": "in"}, words: []string{"/m/set", "=.id=*1", "=!disabled="}, err: "chain=in"},
		"enabling it with another":  {item: map[string]string{"disabled": "yes", "chain": "in"}, words: []string{"/m/set", "=.id=*1", "=disabled=no", "=chain=own"}},
		"enabling one that is safe": {item: map[string]string{"disabled": "yes", "chain": "own"}, words: []string{"/m/set", "=.id=*1", "=disabled=no"}},
	} {
		t.Run(name, func(t *testing.T) {
			f, c := newRouter()
			if tt.item != nil {
				f.items["*1"], f.last = tt.item, 1
			}
			f.set["limit"] = func(_ map[string]string, v string) (string, error) { return v, nil }
			_, _, err := c.run(context.Background(), tt.words...)
			if tt.err == "" && err != nil || tt.err != "" && (err == nil || !strings.Contains(err.Error(), tt.err) || lostConnection(err)) {
				t.Errorf("want %q, got %v", tt.err, err)
			}
		})
	}
	t.Run("disabled itself", func(t *testing.T) {
		_, c := newRouter()
		c.careful["/m"] = map[string]ownCareful{"disabled": {Only: []string{"true"}, Why: "it opens a port"}}
		for _, words := range [][]string{{"/m/add", "=note=a"}, {"/m/add", "=disabled=no"}} {
			if _, _, err := c.run(context.Background(), words...); err == nil {
				t.Errorf("%v: taken", words)
			}
		}
		if _, _, err := c.run(context.Background(), "/m/add", "=disabled=yes"); err != nil {
			t.Error(err)
		}
	})
	// The whole measurement on it: a limit of the samples is never tried.
	t.Run("the probe", func(t *testing.T) {
		f, c := newRouter()
		f.settings = map[string]string{"limit": "7"}
		f.defaults = func(map[string]string) map[string]string { return map[string]string{"limit": "1", "note": ""} }
		var wrote []string
		f.set["limit"] = func(_ map[string]string, v string) (string, error) { wrote = append(wrote, v); return v, nil }
		f.set["note"] = func(_ map[string]string, v string) (string, error) { return strings.TrimPrefix(v, "!"), nil }
		p := &prober{r: c}
		dump := syntaxDump{"/m limit": words("0..10 (integer number)"), "/m note": words("string value")}
		if _, err := p.clearMenu(context.Background(), "/m", dump); err != nil {
			t.Fatal(err)
		}
		for _, v := range wrote {
			if !slices.Contains([]string{"1", "2", "7", "!"}, v) {
				t.Errorf("limit=%s was written", v)
			}
		}
		if len(wrote) == 0 || f.settings["limit"] != "7" {
			t.Errorf("wrote %v, left %v", wrote, f.settings)
		}
	})
}

// ownRouter takes every command, and gives each new item an ID.
func ownRouter() probeRouter {
	last := 0
	return routerFunc(func(sentence ...string) ([]map[string]string, map[string]string, error) {
		if !strings.HasSuffix(sentence[0], "/add") {
			return nil, nil, nil
		}
		last++
		return nil, map[string]string{"ret": fmt.Sprintf("*%X", last)}, nil
	})
}

// No own part keeps the probe from the items that it needs in another menu: neither those of
// its tables nor those of an own part. Without this only a router finds a new rule that does,
// when it measures nothing of the other menu.
func TestSetupItemsAreAllowed(t *testing.T) {
	parts, err := loadProbeParts("resources")
	if err != nil {
		t.Fatal(err)
	}
	dumps, err := loadSyntaxDumps("syntax")
	if err != nil {
		t.Fatal(err)
	}
	tables, tried := &prober{}, 0
	for version, dump := range dumps {
		guard, err := newCarefulRouter(nil, parts.careful, dump)
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range uniqueSorted(slices.Concat(slices.Collect(maps.Keys(probeExtras)), slices.Collect(maps.Keys(probeSetup)),
			slices.Collect(maps.Keys(parts.setups)))) {
			// The tables, too, where an own part has a setup in their place.
			for from, needs := range map[string][]setupItem{"the tables": tables.setupOf(path, true).Needs, "the own part": parts.setups[path].Needs} {
				p := &prober{r: &carefulRouter{probeRouter: ownRouter(), careful: guard.careful, switched: guard.switched}}
				for _, it := range needs {
					tried++
					if _, err := p.addItem(withSetup(t.Context()), probeItem{it.Menu, it.Set}); err != nil {
						t.Errorf("RouterOS %s, %s, by %s: %v", version, path, from, err)
					}
				}
			}
		}
	}
	if tried == 0 {
		t.Error("no item was tried")
	}
}

// What the probe made itself it may use for an item that another one needs, whatever an own
// part calls careful there, and for nothing else.
func TestCarefulOwnItems(t *testing.T) {
	const bridge, vrf = "/interface/bridge/add", "/ip/vrf/add"
	setup := withSetup(t.Context())
	made := []string{bridge, "=name=t012-a"}
	for name, tt := range map[string]struct {
		first []string // in the setup, before
		then  []string // the same, after
		ctx   context.Context
		words []string
		err   string
	}{
		"its own":                    {first: made, words: []string{vrf, "=interfaces=t012-a"}},
		"two of its own":             {first: made, then: []string{bridge, "=name=lifecycle-b"}, words: []string{vrf, "=interfaces=t012-a,lifecycle-b"}},
		"another name":               {first: made, words: []string{vrf, "=interfaces=ether2"}, err: "interfaces=ether2: it leaves"},
		"one that nobody made":       {first: made, words: []string{vrf, "=interfaces=t012-b"}, err: "interfaces=t012-b"},
		"next to one of the router":  {first: made, words: []string{vrf, "=interfaces=t012-a,ether2"}, err: "interfaces=t012-a,ether2"},
		"nothing":                    {first: made, words: []string{vrf, "=interfaces="}, err: "interfaces="},
		"nothing next to its own":    {first: made, words: []string{vrf, "=interfaces=t012-a,"}, err: "interfaces=t012-a,"},
		"a name that a router has":   {first: []string{bridge, "=name=ether2"}, words: []string{vrf, "=interfaces=ether2"}, err: "interfaces=ether2"},
		"one that is gone":           {first: made, then: []string{"/interface/bridge/remove", "=.id=*1"}, words: []string{vrf, "=interfaces=t012-a"}, err: "interfaces=t012-a"},
		"no setup":                   {first: made, ctx: t.Context(), words: []string{vrf, "=interfaces=t012-a", "=disabled=yes"}, err: "interfaces=t012-a"},
		"a set":                      {first: made, words: []string{"/ip/vrf/set", "=.id=*9", "=interfaces=t012-a"}, err: "interfaces=t012-a"},
		"a menu with settings":       {first: made, words: []string{"/settings/set", "=interfaces=t012-a"}, err: "interfaces=t012-a"},
		"another careful value":      {first: made, words: []string{vrf, "=interfaces=t012-a", "=mode=open"}, err: "mode=open"},
		"enabled by saying nothing":  {first: made, words: []string{"/rule/add", "=interfaces=t012-a"}, err: "disabled=no"},
		"enabled, where that is not": {first: made, words: []string{"/rule/add", "=interfaces=t012-a", "=disabled=no"}, err: "disabled=no"},
	} {
		t.Run(name, func(t *testing.T) {
			leaves := ownCareful{Only: []string{"none"}, Why: "it leaves the main table"}
			c := &carefulRouter{probeRouter: ownRouter(), switched: map[string]bool{"/ip/vrf": true}, careful: map[string]map[string]ownCareful{
				"/ip/vrf":   {"interfaces": leaves, "mode": {Only: []string{"closed"}, Why: "it opens a port"}},
				"/settings": {"interfaces": leaves},
				"/rule":     {"disabled": {Only: []string{"yes"}, Why: "it drops the connection"}},
			}}
			for _, words := range [][]string{tt.first, tt.then} {
				if words == nil {
					continue
				}
				if _, _, err := c.run(setup, words...); err != nil {
					t.Fatal(err)
				}
			}
			ctx := tt.ctx
			if ctx == nil {
				ctx = setup
			}
			_, _, err := c.run(ctx, tt.words...)
			if tt.err == "" && err != nil || tt.err != "" && (!ofGuard(err) || !strings.Contains(err.Error(), tt.err)) {
				t.Errorf("want %q, got %v", tt.err, err)
			}
		})
	}
	// An item that is measured is no part of a setup: another one may not name it.
	c := &carefulRouter{probeRouter: ownRouter(), careful: map[string]map[string]ownCareful{"/ip/vrf": {"interfaces": {Only: []string{"none"}, Why: "a test"}}}}
	if _, _, err := c.run(t.Context(), made...); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.run(setup, vrf, "=interfaces=t012-a"); !ofGuard(err) {
		t.Errorf("an item outside a setup: %v", err)
	}
}

func TestCarefulParts(t *testing.T) {
	dumps := map[string]syntaxDump{"7.25.3": {"/m watch-address": words("string value")}}
	for name, tt := range map[string]struct{ part, err string }{
		"good":           {part: "careful: {watch_address: {only: [none, 127.0.0.1], why: It restarts.}}\nrequired: TODO\n"},
		"a typo":         {part: "carefull: {watch_address: {only: [none], why: It restarts.}}\n", err: "no key carefull"},
		"another name":   {part: "careful: {watch: {only: [none], why: It restarts.}}\n", err: "no argument for watch"},
		"no safe value":  {part: "careful: {watch_address: {onyl: [none], why: It restarts.}}\n", err: "it takes only"},
		"without reason": {part: "careful: {watch_address: {only: [none]}}\n", err: "and why"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "a.yaml"), []byte("menu: /m\n"+tt.part), 0o644); err != nil {
				t.Fatal(err)
			}
			parts, err := loadProbeParts(dir)
			if err == nil {
				err = checkCareful(parts.careful, dumps)
			}
			if tt.err == "" && err != nil || tt.err != "" && (err == nil || !strings.Contains(err.Error(), tt.err)) {
				t.Errorf("want %q, got %v", tt.err, err)
			}
		})
	}
}

// In a menu without add the probe takes an item that the own part allows, and none
// if there is no such item.
func TestProbeItems(t *testing.T) {
	dir := t.TempDir()
	const part = "menu: /queue/interface\nadopted: {by: interface, why: A test.}\ncareful: {interface: {only: [ether3, ether4], why: A test.}}\n"
	if err := os.WriteFile(filepath.Join(dir, "x.yaml"), []byte(part), 0o600); err != nil {
		t.Fatal(err)
	}
	parts, err := loadProbeParts(dir)
	if err != nil {
		t.Fatal(err)
	}
	for want, interfaces := range map[string][]string{"*3": {"ether1", "ether2", "ether3"}, "": {"ether1", "ether2"}} {
		p := &prober{r: itemsRouter(interfaces), items: parts.items}
		got, err := p.target(context.Background(), "/queue/interface", syntaxDump{})
		if want == "" && err == nil || want != "" && (err != nil || got.id != want) {
			t.Errorf("%v: got %+v %v, want %q", interfaces, got, err, want)
		}
	}
}

// itemsRouter has a queue for each interface, and no add.
type itemsRouter []string

func (r itemsRouter) run(_ context.Context, sentence ...string) ([]map[string]string, map[string]string, error) {
	if !strings.HasSuffix(sentence[0], "/print") {
		return nil, nil, errors.New("no such command")
	}
	var rows []map[string]string
	for i, name := range r {
		rows = append(rows, map[string]string{".id": fmt.Sprintf("*%d", i+1), "interface": name, "queue": "default"})
	}
	return rows, nil, nil
}
