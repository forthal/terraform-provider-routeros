package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

func probeFake(f *fakeRouter, samples ...string) (argBehavior, *prober) {
	p := &prober{r: f, json: f.json}
	target := &probeTarget{path: "/m", id: "*1", values: maps.Clone(f.values)}
	target.json = p.jsonItem(context.Background(), target)
	return p.probeArg(context.Background(), target, "a", samples), p
}

// What the probe records of a list besides its verdict: order, duplicates
// and the form RouterOS reads a value back in.
func TestProbeArgOrder(t *testing.T) {
	tests := []struct {
		behavior   string
		obs        listObservation
		order, dup string
		read       []string
	}{
		{"array", obsList, "kept", "kept", nil},
		{"array-sorted", obsList, "sorted", "kept", nil},
		// Sorted the other way: b,a reads back as written, a,b does not.
		{"array-desc", obsList, "sorted", "kept", nil},
		{"array-dedup", obsList, "kept", "dropped", nil},
		{"array-refuse-dup", obsList, "kept", "refused", nil},
		// Each value read back with /32: the order is still told.
		{"array-suffix", obsList, "kept", "kept", []string{"s1/32", "s2/32"}},
		// A list kept as text (both): the same fields.
		{"text", obsBoth, "kept", "kept", nil},
		{"text-sorted", obsBoth, "sorted", "kept", nil},
		{"text-dedup", obsBoth, "kept", "dropped", nil},
		// Not a list: no order.
		{"refuse-two", obsSingle, "", "", nil},
		// Read back in capitals (MAC addresses): case does not count.
		{"upper", obsBoth, "kept", "kept", []string{"S1", "S2"}},
		// Takes s1,s2, then ignores s2,s1 and s1,s1: not sorted, as each is
		// written after one value alone.
		{"text-one-pair", obsBoth, "other", "other", nil},
		// Keeps the order written, but ignores a write that only reorders.
		{"array-reorder-ignored", obsList, "ignored", "kept", nil},
	}
	for _, tt := range tests {
		f := &fakeRouter{values: map[string]string{"a": "old"}, behavior: map[string]string{"a": tt.behavior}}
		b, p := probeFake(f, "s1", "s2")
		if b.Obs != tt.obs || b.Order != tt.order || b.Dup != tt.dup || !slices.Equal(b.Read, tt.read) {
			t.Errorf("%s: got %s order=%q dup=%q read=%q (%s), want %s order=%q dup=%q read=%q", tt.behavior,
				b.Obs, b.Order, b.Dup, b.Read, b.Why, tt.obs, tt.order, tt.dup, tt.read)
		}
		if !slices.Equal(b.Values, []string{"s1", "s2"}) {
			t.Errorf("%s: values %q", tt.behavior, b.Values)
		}
		if f.values["a"] != "old" || len(p.failedRestores) != 0 {
			t.Errorf("%s: not restored: %q %v", tt.behavior, f.values["a"], p.failedRestores)
		}
	}
}

// A write RouterOS ignores or hides is marked as such, not only explained.
func TestProbeArgFlags(t *testing.T) {
	f := &fakeRouter{values: map[string]string{"a": "old"}, behavior: map[string]string{"a": "ignore"}}
	if b, _ := probeFake(f, "s1", "s2"); !b.Ignored || b.Hidden || b.Obs != obsUnknown ||
		!strings.Contains(b.Why, "as before") {
		t.Errorf("ignore: %+v", b)
	}
	f = &fakeRouter{values: map[string]string{"a": "old"}, behavior: map[string]string{"a": "rewrite"}}
	if b, _ := probeFake(f, "s1", "s2"); b.Ignored || b.Obs != obsUnknown {
		t.Errorf("rewrite is not ignore: %+v", b)
	}
	f = &fakeRouter{values: map[string]string{"a": "old"}, behavior: map[string]string{"a": "hidden"}}
	if b, _ := probeFake(f, "s1", "s2"); !b.Hidden || b.Read != nil {
		t.Errorf("hidden: %+v", b)
	}
	// Refused at once: nothing written, nothing read back.
	f = &fakeRouter{values: map[string]string{"a": "old"}, behavior: map[string]string{"a": "needs-b"}}
	if b, _ := probeFake(f, "s1", "s2"); b.Values != nil || b.Read != nil {
		t.Errorf("needs-b: %+v", b)
	}
}

// print .json: read after the first write, or from the item as it was when
// the write is refused; an array gives a verdict where the probe has none.
func TestProbeArgJSON(t *testing.T) {
	for behavior, want := range map[string]string{"array": "array", "text": "string", "refuse-two": "string"} {
		f := &fakeRouter{values: map[string]string{"a": "old"}, behavior: map[string]string{"a": behavior}, json: true}
		if b, _ := probeFake(f, "s1", "s2"); b.JSON != want || b.jsonDisagrees() {
			t.Errorf("%s: json %q, want %q (%+v)", behavior, b.JSON, want, b)
		}
	}
	// No .json (7.24, 7.25): nothing recorded.
	f := &fakeRouter{values: map[string]string{"a": "old"}, behavior: map[string]string{"a": "array"}}
	if b, _ := probeFake(f, "s1", "s2"); b.JSON != "" {
		t.Errorf("json without .json: %q", b.JSON)
	}
	// Refused until another argument is set: no verdict, but the item's
	// .json before the probe shows an array.
	f = &fakeRouter{values: map[string]string{"a": "old"}, behavior: map[string]string{"a": "needs-b"}, json: true}
	p := &prober{r: f, json: true}
	tg := &probeTarget{path: "/m", id: "*1", values: map[string]string{"a": "old"}, json: map[string]any{"a": []any{}}}
	b := p.probeArg(context.Background(), tg, "a", []string{"s1", "s2"})
	if b.Obs != obsUnknown || b.JSON != "array" || b.verdict() != obsList {
		t.Errorf("needs-b with .json: %+v, verdict %s", b, b.verdict())
	}
}

func TestVerdictAndDisagreement(t *testing.T) {
	for _, tt := range []struct {
		b        argBehavior
		verdict  listObservation
		disagree bool
	}{
		{argBehavior{Obs: obsUnknown, JSON: "array"}, obsList, false},
		{argBehavior{Obs: obsUnknown, JSON: "string"}, obsUnknown, false},
		{argBehavior{Obs: obsList, JSON: "string"}, obsList, true},
		{argBehavior{Obs: obsList, JSON: "array"}, obsList, false},
		{argBehavior{Obs: obsSingle, JSON: "array"}, obsSingle, true},
		{argBehavior{Obs: obsBoth, JSON: "string"}, obsBoth, false},
		{argBehavior{Obs: obsBoth, JSON: "array"}, obsBoth, false},
		{argBehavior{Obs: obsList}, obsList, false},
	} {
		if v, d := tt.b.verdict(), tt.b.jsonDisagrees(); v != tt.verdict || d != tt.disagree {
			t.Errorf("%+v: verdict %s disagrees %v", tt.b, v, d)
		}
	}
}

func TestBehaviorLine(t *testing.T) {
	for _, b := range []argBehavior{
		{Obs: obsList, JSON: "array", Order: "kept", Dup: "dropped", Values: []string{"192.0.2.1", "192.0.2.2"},
			Read: []string{"192.0.2.1/32", "192.0.2.2/32"}},
		{Obs: obsUnknown, Why: "taken, but not shown when read back", Values: []string{"a b", "c,d"}, Hidden: true},
		{Obs: obsUnknown, Why: `x written, "y" read back`, Values: []string{"x"}, Read: []string{""}, Ignored: true},
		{Obs: obsSingle, Values: []string{"50%", "#1"}},
	} {
		line := b.line("/p a")
		k, got, err := parseBehavior(line)
		if err != nil || k != "/p a" || fmt.Sprint(got) != fmt.Sprint(b) {
			t.Errorf("%q: got %+v %v, want %+v", line, got, err, b)
		}
	}
	for _, bad := range []string{"/p a lsit", "/p a list order=maybe", "/p a list values=a,b read=a",
		"/p a list hidden=yes", "/p a list json=object", "/p a"} {
		if _, _, err := parseBehavior(bad); err == nil {
			t.Errorf("%q taken", bad)
		}
	}
	b := argBehavior{Values: []string{"192.0.2.1", "x"}, Read: []string{"192.0.2.1/32", "x"}}
	if n := b.normalised(); !slices.Equal(n, []string{"192.0.2.1>192.0.2.1/32"}) {
		t.Errorf("normalised %q", n)
	}
}

func TestAddedFile(t *testing.T) {
	menus := map[string]menuFresh{
		"/ip/address": {Added: true, Required: []string{"address", "interface"}, Compared: true,
			Values: map[string]freshValue{"network": {Value: "192.0.2.0", Picked: true, JSON: "string"}}},
		"/interface/bridge": {Added: true, Values: map[string]freshValue{
			"name": {Value: "bridge1", Picked: true}, "arp": {Value: "enabled"}, "comment": {Value: "a b,c"}}},
		"/routing/bgp/connection": {Added: true, Required: []string{"name"}, Filled: []string{"instance"},
			Values: map[string]freshValue{}},
		"/x": {Why: "setup /y: failure: no"},
	}
	file := filepath.Join(t.TempDir(), "v.txt")
	if err := writeAdded(file, "7.26rc2", menus); err != nil {
		t.Fatal(err)
	}
	got, err := loadAdded(file)
	if err != nil || fmt.Sprint(got) != fmt.Sprint(menus) {
		t.Errorf("got %+v %v, want %+v", got, err, menus)
	}
}

// A secret RouterOS picks (the private key of a new WireGuard interface) is
// written as redacted: the file says it is picked, not what it was.
func TestAddedFileSecret(t *testing.T) {
	menus := map[string]menuFresh{"/interface/wireguard": {Added: true, Compared: true, Values: map[string]freshValue{
		"private-key": {Value: "c2VjcmV0LWtleS1mb3ItdGhlLXRlc3Qtb25seS0wMDA=", Picked: true},
		"public-key":  {Value: "pub=", Picked: true},
		"mtu":         {Value: "1420"},
	}}}
	file := filepath.Join(t.TempDir(), "v.txt")
	if err := writeAdded(file, "7.26rc2", menus); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(file)
	if strings.Contains(string(b), "c2VjcmV0") || !strings.Contains(string(b), "private-key picked=redacted") ||
		!strings.Contains(string(b), "public-key picked=pub=") {
		t.Errorf("written:\n%s", b)
	}
	got, err := loadAdded(file)
	if err != nil || !got["/interface/wireguard"].Values["private-key"].Picked {
		t.Errorf("read back %+v %v", got, err)
	}
}

// fakeMenu is a menu /f a user adds items to: add requires interface,
// RouterOS picks the name and the MAC address and gives mtu 1500.
type fakeMenu struct {
	items   map[string]map[string]string
	next    int
	removed []string
	failAdd error // every add fails with this
	failTwo bool  // a second item is refused
}

func (f *fakeMenu) run(sentence ...string) ([]map[string]string, map[string]string, error) {
	args := map[string]string{}
	for _, w := range sentence[1:] {
		if k, v, ok := strings.Cut(strings.TrimPrefix(w, "="), "="); ok {
			args[k] = v
		}
	}
	switch sentence[0] {
	case "/f/print":
		var rows []map[string]string
		for id, it := range f.items {
			if slices.Contains(sentence, "?.id="+id) || !strings.Contains(strings.Join(sentence, " "), "?.id") {
				rows = append(rows, it)
			}
		}
		if slices.Contains(sentence, "=.json=") {
			var objs []map[string]any
			for _, it := range rows {
				o := map[string]any{}
				for k, v := range it {
					o[k] = v
				}
				o["mtu"] = 1500
				o["interface"] = []string{it["interface"]}
				objs = append(objs, o)
			}
			b, _ := json.Marshal(objs)
			return []map[string]string{{".json": string(b)}}, nil, nil
		}
		return rows, nil, nil
	case "/f/add":
		if f.failAdd != nil {
			return nil, nil, f.failAdd
		}
		if args["interface"] == "" {
			return nil, nil, errors.New("from RouterOS device: failure: missing =interface=")
		}
		if f.failTwo && f.next > 0 {
			return nil, nil, errors.New("failure: already have such item")
		}
		f.next++
		id := fmt.Sprintf("*A%d", f.next)
		it := map[string]string{".id": id, "name": fmt.Sprintf("f%d", f.next), "mtu": "1500",
			"mac-address": fmt.Sprintf("02:00:00:00:00:0%d", f.next), "running": "false"}
		maps.Copy(it, args)
		if f.items == nil {
			f.items = map[string]map[string]string{}
		}
		f.items[id] = it
		return nil, map[string]string{"ret": id}, nil
	case "/f/remove", "/routing/bgp/instance/remove":
		f.removed = append(f.removed, sentence[0]+" "+args[".id"])
		delete(f.items, args[".id"])
		return nil, nil, nil
	case "/routing/bgp/instance/add":
		return nil, map[string]string{"ret": "*B1"}, nil
	}
	return nil, nil, fmt.Errorf("unexpected %v", sentence)
}

var freshDump = syntaxDump{
	"/f disabled":    {Syntax: []syntaxNode{{Kind: "d", Symbol: "Disabled", Text: "yes | no"}}},
	"/f interface":   {Completion: map[string][]string{"none": {"ether1", "ether2", "ether3"}}},
	"/f name":        {Syntax: []syntaxNode{{Kind: "d", Symbol: "Name", Text: "string value"}}},
	"/f mtu":         {Syntax: []syntaxNode{{Kind: "d", Symbol: "Mtu", Text: "68..65535"}}},
	"/f mac-address": {Syntax: []syntaxNode{{Kind: "d", Symbol: "MacAddress", Text: "AB[:CD]"}}},
	"/f comment":     {Syntax: []syntaxNode{{Kind: "d", Symbol: "Comment", Text: "string value"}}},
}

func TestFresh(t *testing.T) {
	ctx := context.Background()
	f := &fakeMenu{}
	p := &prober{r: routerFunc(f.run), json: true}
	m, ok := p.fresh(ctx, "/f", freshDump)
	want := menuFresh{Added: true, Required: []string{"interface"}, Compared: true, Values: map[string]freshValue{
		"name":        {Value: "f1", Picked: true, JSON: "string"},
		"mac-address": {Value: "02:00:00:00:00:01", Picked: true, JSON: "string"},
		"mtu":         {Value: "1500", JSON: "number"},
	}}
	if !ok || fmt.Sprint(m) != fmt.Sprint(want) {
		t.Errorf("got %+v, want %+v", m, want)
	}
	// Both items removed; the second had the second sample of interface.
	if len(f.items) != 0 || len(f.removed) != 2 || len(p.failedRestores) != 0 {
		t.Errorf("left %v, removed %v, failed %v", f.items, f.removed, p.failedRestores)
	}

	// A second item refused: defaults only, nothing called picked.
	f = &fakeMenu{failTwo: true}
	p = &prober{r: routerFunc(f.run)}
	m, _ = p.fresh(ctx, "/f", freshDump)
	if !m.Added || m.Compared || m.Values["name"].Picked || m.Values["name"].JSON != "" || len(f.items) != 0 {
		t.Errorf("one item: %+v, left %v", m, f.items)
	}

	// No item can be added: the reason, and what was added for it (a BGP
	// instance for a connection) removed again.
	f = &fakeMenu{failAdd: errors.New("failure: something else")}
	r := routerFunc(func(s ...string) ([]map[string]string, map[string]string, error) {
		s[0] = strings.Replace(s[0], "/routing/bgp/connection/", "/f/", 1)
		return f.run(s...)
	})
	p = &prober{r: r}
	m, ok = p.fresh(ctx, "/routing/bgp/connection", freshDump)
	if !ok || m.Added || !strings.Contains(m.Why, "something else") ||
		!slices.Equal(f.removed, []string{"/routing/bgp/instance/remove *B1"}) {
		t.Errorf("no item: %+v, removed %v", m, f.removed)
	}

	// A menu without items has nothing to add.
	r = routerFunc(func(s ...string) ([]map[string]string, map[string]string, error) {
		return []map[string]string{{"servers": ""}}, nil, nil
	})
	if _, ok := (&prober{r: r}).fresh(ctx, "/s", freshDump); ok {
		t.Error("a menu without items was probed")
	}
}

func TestMissingArgs(t *testing.T) {
	dump := syntaxDump{"/m name": {}, "/m regexp": {}, "/m remote.address": {}, "/m chain": {}}
	for _, tt := range []struct {
		err   string
		names []string
		sure  bool
	}{
		{"failure: missing =chain=", []string{"chain"}, true},
		{"failure: missing value(s) of argument(s) a,b", []string{"a", "b"}, true},
		{"from RouterOS device: failure: remote.address required", []string{"remote.address"}, true},
		{"failure: name or regexp required", []string{"name", "regexp"}, false},
		{"failure: input does not match", nil, false},
	} {
		names, sure := missingArgs(errors.New(tt.err), "/m", dump, map[string]string{})
		if !slices.Equal(names, tt.names) || sure != tt.sure {
			t.Errorf("%s: got %v %v", tt.err, names, sure)
		}
	}
}

func testResource(attrs map[string]*schema.Schema) *schema.Resource {
	attrs[routeros.MetaResourcePath] = &schema.Schema{Type: schema.TypeString, Optional: true, Default: "/t"}
	return &schema.Resource{Schema: attrs}
}

func TestBehaviorProblems(t *testing.T) {
	str := &schema.Schema{Type: schema.TypeString, Optional: true}
	timed := &schema.Schema{Type: schema.TypeString, Optional: true, DiffSuppressFunc: routeros.TimeEqual}
	list := &schema.Schema{Type: schema.TypeList, Optional: true, Elem: &schema.Schema{Type: schema.TypeString}}
	set := &schema.Schema{Type: schema.TypeSet, Optional: true, Elem: &schema.Schema{Type: schema.TypeString}}
	res := testResource(map[string]*schema.Schema{"s": str, "time": timed, "l": list, "set": set})
	kinds := func(tf string, attr *schema.Schema, b argBehavior) string {
		var k []string
		for _, p := range behaviorProblems(res, tf, attr, b) {
			k = append(k, p.Kind+":"+p.Detail)
		}
		return strings.Join(k, " ")
	}
	for _, tt := range []struct {
		tf   string
		attr *schema.Schema
		b    argBehavior
		want string
	}{
		{"set", set, argBehavior{Obs: obsList, Order: "kept", Dup: "kept"}, "set-order:"},
		{"set", set, argBehavior{Obs: obsList, Order: "sorted", Dup: "dropped"}, ""},
		{"l", list, argBehavior{Obs: obsList, Order: "kept", Dup: "kept"}, ""},
		{"l", list, argBehavior{Obs: obsList, Order: "sorted", Dup: "dropped"}, "list-sorted:sorted, duplicates dropped"},
		{"l", list, argBehavior{Obs: obsBoth, Order: "kept", Dup: "dropped"}, "list-sorted:duplicates dropped"},
		{"l", list, argBehavior{Obs: obsList, Order: "other", Dup: "kept"}, "list-sorted:another order read back"},
		{"l", list, argBehavior{Obs: obsList, Order: "ignored", Dup: "kept"},
			"list-sorted:a write that only reorders is ignored"},
		{"set", set, argBehavior{Obs: obsList, Order: "ignored", Dup: "dropped"}, ""},
		{"l", list, argBehavior{Obs: obsList, Order: "refused", Dup: "other"},
			"list-sorted:another order refused, duplicates read back otherwise"},
		{"s", str, argBehavior{Obs: obsSingle, Values: []string{"192.0.2.1"}, Read: []string{"192.0.2.1/32"}},
			"normalised:192.0.2.1 > 192.0.2.1/32"},
		// TimeEqual takes 1m for 60s.
		{"time", timed, argBehavior{Obs: obsSingle, Values: []string{"60s"}, Read: []string{"1m"}}, ""},
		{"time", timed, argBehavior{Obs: obsSingle, Values: []string{"60s"}, Read: []string{"2m"}}, "normalised:60s > 2m"},
	} {
		if got := kinds(tt.tf, tt.attr, tt.b); got != tt.want {
			t.Errorf("%s %+v: got %q, want %q", tt.tf, tt.b, got, tt.want)
		}
	}
}

func TestAddProblems(t *testing.T) {
	opt := &schema.Schema{Type: schema.TypeString, Optional: true}
	optDefault := &schema.Schema{Type: schema.TypeString, Optional: true, Default: "x"}
	req := &schema.Schema{Type: schema.TypeString, Required: true}
	computed := &schema.Schema{Type: schema.TypeString, Optional: true, Computed: true}
	present := &schema.Schema{Type: schema.TypeString, Optional: true,
		DiffSuppressFunc: routeros.AlwaysPresentNotUserProvided}
	res := testResource(map[string]*schema.Schema{"opt": opt, "opt_default": optDefault, "req": req,
		"computed": computed, "present": present, "name": req})
	m := menuFresh{Added: true, Required: []string{"opt", "opt-default"}, Filled: []string{"filled"},
		Compared: true, Values: map[string]freshValue{
			"computed": {Value: "a1", Picked: true}, "present": {Value: "a1", Picked: true},
			"req": {Value: "d"}, "opt": {Value: "p", Picked: true},
		}}
	for _, tt := range []struct {
		tf, arg string
		attr    *schema.Schema
		m       menuFresh
		want    string
	}{
		{"opt", "opt", opt, m, "required not-computed"},
		{"opt_default", "opt-default", optDefault, m, ""}, // the Default is sent
		{"req", "req", req, m, "not-required"},
		{"req", "filled", req, m, ""}, // needed here, not proven optional
		{"name", "name", req, m, ""},  // RouterOS picks bridge1, the provider asks for a name
		{"computed", "computed", computed, m, ""},
		{"present", "present", present, m, ""}, // a value nobody set is not a change
		{"req", "req", req, menuFresh{Why: "no item"}, ""},
	} {
		var got []string
		for _, p := range addProblems(res, tt.tf, tt.arg, tt.attr, tt.m) {
			got = append(got, p.Kind)
		}
		if strings.Join(got, " ") != tt.want {
			t.Errorf("%s: got %v, want %q", tt.tf, got, tt.want)
		}
	}
}

// The JSON type of a new item counts where the probe wrote nothing.
func TestArgOf(t *testing.T) {
	d := probeDump{
		Args: map[string]argBehavior{"/p a": {Obs: obsUnknown, Why: "no sample value"}, "/p c": {Obs: obsSingle}},
		Menus: map[string]menuFresh{"/p": {Added: true, Values: map[string]freshValue{
			"a": {JSON: "array"}, "b": {Value: "x", JSON: "array"}, "c": {JSON: "array"}}}},
	}
	for arg, want := range map[string]listObservation{"a": obsList, "b": obsList, "c": obsSingle, "z": ""} {
		b, ok := d.argOf("/p", arg)
		if b.verdict() != want || ok != (want != "") {
			t.Errorf("%s: %+v %v", arg, b, ok)
		}
	}
	if b, _ := d.argOf("/p", "c"); !b.jsonDisagrees() {
		t.Error("single with an array in a new item agrees")
	}
}

// An argument print does not show is put back to the value RouterOS
// scripting has, not unset.
func TestProbeArgHiddenRestore(t *testing.T) {
	f := &fakeRouter{values: map[string]string{"a": "x,y"}, behavior: map[string]string{"a": "hidden"}}
	p := &prober{r: f}
	target := &probeTarget{path: "/m", id: "*1", values: map[string]string{}}
	p.probeArg(context.Background(), target, "a", []string{"s1", "s2"})
	if f.values["a"] != "x,y" || len(p.failedRestores) != 0 {
		t.Errorf("hidden not restored: %q %v", f.values["a"], p.failedRestores)
	}
	// Without a value (nil) it is unset.
	f = &fakeRouter{values: map[string]string{}, behavior: map[string]string{"a": "hidden"}}
	p = &prober{r: f}
	p.probeArg(context.Background(), &probeTarget{path: "/m", id: "*1", values: map[string]string{}}, "a",
		[]string{"s1", "s2"})
	if _, ok := f.values["a"]; ok || len(p.failedRestores) != 0 {
		t.Errorf("nil not unset: %v %v", f.values, p.failedRestores)
	}
}

// An error that names no argument: the arguments the menu is known to need
// (probeSetup) are given, as filled, not required.
func TestFreshSetupArgs(t *testing.T) {
	var removed []string
	r := routerFunc(func(s ...string) ([]map[string]string, map[string]string, error) {
		switch s[0] {
		case "/interface/bridge/port/print":
			if slices.Contains(s, "?.id=*P1") {
				return []map[string]string{{".id": "*P1", "bridge": "bridge", "interface": "ether4", "pvid": "1"}}, nil, nil
			}
			return nil, nil, nil
		case "/interface/bridge/port/add":
			if !slices.Contains(s, "=bridge=bridge") || !slices.Contains(s, "=interface=ether4") {
				return nil, nil, errors.New("failure: device not found")
			}
			return nil, map[string]string{"ret": "*P1"}, nil
		case "/interface/bridge/port/remove":
			removed = append(removed, s[1])
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("unexpected %v", s)
	})
	dump := syntaxDump{"/interface/bridge/port disabled": {}, "/interface/bridge/port pvid": {}}
	m, ok := (&prober{r: r}).fresh(context.Background(), "/interface/bridge/port", dump)
	if !ok || !m.Added || len(m.Required) != 0 || !slices.Equal(m.Filled, []string{"bridge", "interface"}) ||
		m.Values["pvid"].Value != "1" || len(removed) == 0 {
		t.Errorf("got %+v, removed %v", m, removed)
	}
}

// An error that only mentions arguments can name two of which RouterOS takes one: the probe gives those of the setup first.
func TestAddLeastOneOf(t *testing.T) {
	const path = "/interface/vpls"
	dump := syntaxDump{path + " cisco-static-id": {}, path + " peer": {}, path + " vpls-id": {}}
	samples := []sampleLine{{path: path, arg: "cisco-static-id", values: []string{"1"}}, {path: path, arg: "peer", values: []string{"192.0.2.9"}},
		{path: path, arg: "vpls-id", values: []string{"65001:9"}}}
	one := func(cisco, vpls bool) error {
		if cisco == vpls {
			return errors.New("failure: must set either vpls-id or cisco-static-id")
		}
		return nil
	}
	both := func(cisco, vpls bool) error {
		if !cisco || !vpls {
			return errors.New("failure: must set vpls-id and cisco-static-id")
		}
		return nil
	}
	missing := func(cisco, vpls bool) error {
		if !cisco || !vpls {
			return errors.New("missing value(s) of argument(s) vpls-id,cisco-static-id")
		}
		return nil
	}
	sampled := map[string]string{"peer": "192.0.2.9", "cisco-static-id": "1", "vpls-id": "65001:9"}
	for _, c := range []struct {
		name      string
		check     func(cisco, vpls bool) error
		given     map[string]string
		args      map[string]string
		required  []string // besides peer
		filled    []string
		fromSetup []string
		err       string
		adds      int
	}{
		{"one of two, and the setup gives it", one, map[string]string{"peer": "192.0.2.1", "vpls-id": "65001:1"},
			map[string]string{"peer": "192.0.2.1", "vpls-id": "65001:1"}, nil, []string{"vpls-id"}, []string{"peer", "vpls-id"}, "", 3},
		{"both, and the setup gives one", both, map[string]string{"vpls-id": "65001:1"},
			map[string]string{"peer": "192.0.2.9", "vpls-id": "65001:1", "cisco-static-id": "1"},
			nil, []string{"vpls-id", "cisco-static-id"}, []string{"vpls-id"}, "", 4},
		{"an error that is sure, and the setup gives one", missing, map[string]string{"vpls-id": "65001:1"},
			map[string]string{"peer": "192.0.2.9", "vpls-id": "65001:1", "cisco-static-id": "1"},
			[]string{"vpls-id", "cisco-static-id"}, nil, []string{"vpls-id"}, "", 3},
		{"both, and no setup", both, nil, sampled, nil, []string{"vpls-id", "cisco-static-id"}, nil, "", 3},
		{"one of two, and no setup", one, nil, sampled, nil, []string{"vpls-id", "cisco-static-id"}, nil, "must set either", 3},
		{"one of two, and a setup without them", one, map[string]string{"peer": "192.0.2.1"},
			map[string]string{"peer": "192.0.2.1", "cisco-static-id": "1", "vpls-id": "65001:9"},
			nil, []string{"vpls-id", "cisco-static-id"}, []string{"peer"}, "must set either", 4},
	} {
		t.Run(c.name, func(t *testing.T) {
			adds := 0
			r := routerFunc(func(s ...string) ([]map[string]string, map[string]string, error) {
				if s[0] != path+"/add" {
					return nil, nil, fmt.Errorf("unexpected %v", s)
				}
				adds++
				has := func(arg string) bool {
					return slices.ContainsFunc(s, func(w string) bool { return strings.HasPrefix(w, "="+arg+"=") })
				}
				if !has("peer") {
					return nil, nil, errors.New("missing =peer=")
				}
				if err := c.check(has("cisco-static-id"), has("vpls-id")); err != nil {
					return nil, nil, err
				}
				return nil, map[string]string{"ret": "*1"}, nil
			})
			l, err := (&prober{r: r, samples: samples}).addLeast(context.Background(), path, dump, c.given)
			if c.err == "" && err != nil || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
				t.Errorf("got error %v, want %q", err, c.err)
			}
			if !maps.Equal(l.args, c.args) || !slices.Equal(l.required, append([]string{"peer"}, c.required...)) || !slices.Equal(l.filled, c.filled) ||
				!slices.Equal(slices.Sorted(maps.Keys(l.fromSetup)), c.fromSetup) || adds != c.adds {
				t.Errorf("got %+v after %d adds, want %+v", l, adds, c)
			}
		})
	}
}

// The answer to a refused duplicate is kept, and survives the file.
func TestDupErr(t *testing.T) {
	f := &fakeRouter{values: map[string]string{"a": "old"}, behavior: map[string]string{"a": "array-refuse-dup"}}
	b, _ := probeFake(f, "s1", "s2")
	if b.Dup != "refused" || b.DupErr != "failure: duplicate value" {
		t.Fatalf("got dup=%q duperr=%q", b.Dup, b.DupErr)
	}
	b.DupErr = "failure: 1, 2 # x"
	_, back, err := parseBehavior(b.line("/m a"))
	if err != nil || back.DupErr != b.DupErr {
		t.Errorf("round trip: %q %v", back.DupErr, err)
	}
}

// required is breaking (ADR-0003, decision 7): group (c).
func TestRequiredIsBreaking(t *testing.T) {
	if !strings.HasSuffix(problemKinds["required"], "(c)") {
		t.Errorf("required: %s", problemKinds["required"])
	}
}

// The probe runs only on a router of make testenv-up.
type certRouter struct{ certs int }

func (c certRouter) run(_ context.Context, sentence ...string) ([]map[string]string, map[string]string, error) {
	if sentence[0] != "/certificate/print" || len(sentence) != 2 || sentence[1] != "?name="+testenvMarker {
		return nil, nil, errors.New("unexpected " + strings.Join(sentence, " "))
	}
	return make([]map[string]string, c.certs), nil, nil
}

func TestIsTestenv(t *testing.T) {
	if err := isTestenv(context.Background(), certRouter{1}); err != nil {
		t.Error(err)
	}
	if err := isTestenv(context.Background(), certRouter{0}); err == nil {
		t.Error("a router without the marker passed")
	}
}
