package main

import (
	"cmp"
	"context"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// prefixOf is what an argument keeps of a network: refused bits, or only the network.
func prefixOf(refuseHost, keepHost, single bool) func(map[string]string, string) (string, error) {
	return func(_ map[string]string, v string) (string, error) {
		v = strings.Replace(v, "/255.255.255.0", "/24", 1)
		if a, err := netip.ParseAddr(v); err == nil && single {
			return netip.PrefixFrom(a, a.BitLen()).String(), nil
		}
		p, err := netip.ParsePrefix(v)
		if err != nil || refuseHost && p != p.Masked() {
			return "", refusal("invalid value for argument address")
		}
		if keepHost {
			return p.String(), nil
		}
		return p.Masked().String(), nil
	}
}

// The probe asks every argument that takes an address on an item of its own, and the
// generator knows from the answers how to compare and to check it.
func TestAddresses(t *testing.T) {
	v4, v6 := words("A.B.C.D/M    (IP prefix)"), words("IPv6/0..128    (IPv6 prefix)")
	text := argSyntax{Syntax: []syntaxNode{{Kind: "e", Symbol: "X", Text: "string value"}}}
	dump := syntaxDump{"/m source": v4, "/m sender": v4, "/m source6": v6, "/m link-address": words("see documentation"), "/m server": words("IPv4 | Hostname"),
		"/m odd": v6, "/m silent": v4, "/m note": text, "/m timeout": words("see documentation"), "/m mac": words("AB[:|-|.]CD    (MAC address)"),
		"/m neighbor": {Syntax: []syntaxNode{{Kind: "e", Symbol: "Address", Text: "Address[%Interface]"}, {Kind: "e", Symbol: "IPv6", Text: "IPv6 address"}}}}
	f := &clearRouter{t: t, hidden: []string{"silent"}, set: map[string]func(map[string]string, string) (string, error){
		"source": prefixOf(true, false, false), "sender": prefixOf(false, true, false), "source6": prefixOf(false, false, true), "silent": prefixOf(false, true, true),
		"link-address": func(_ map[string]string, v string) (string, error) {
			a, err := netip.ParseAddr(v)
			if err != nil || a.Is4() {
				return "", refusal("invalid value for argument link-address")
			}
			return a.String(), nil
		},
		"server": func(_ map[string]string, v string) (string, error) {
			if strings.Contains(v, "/") {
				return "", refusal("invalid value for argument server")
			}
			return v, nil
		},
		"neighbor": func(_ map[string]string, v string) (string, error) {
			a, err := netip.ParseAddr(v)
			if err != nil || a.Zone() == "" {
				return "", refusal("invalid value for argument neighbor")
			}
			return a.String(), nil
		},
		"odd": func(map[string]string, string) (string, error) { return "2001:db8:9::/64", nil },
	}}
	p := f.probe()
	got := p.addresses(context.Background(), "/m", dump)
	if len(f.items) != 0 || len(p.failedRestores) != 0 {
		t.Errorf("left on the router: %v %v", f.items, p.failedRestores)
	}
	for arg, want := range map[string]struct{ compare, validate, why string }{
		"source":       {"singleHostEqual", "ipv4Network{first: true}.Validate", ""},
		"sender":       {"singleHostEqual", "ipv4Network{}.Validate", ""},
		"source6":      {"singleHostEqual", "", ""},
		"link-address": {"ipTextEqual", "validateIPv6LocalAddress", ""},
		"server":       {"", "", ""},            // a name is no wrong address
		"neighbor":     {"ipTextEqual", "", ""}, // with an interface
		"odd":          {"", "", "2001:db8::1 written, and RouterOS shows 2001:db8:9::/64"},
		"silent":       {"", "", "nothing shows it"},
	} {
		a, ok := got["/m "+arg]
		if !ok || !strings.Contains(a.why, want.why) || (want.why == "") != (len(a.shown) > 0) {
			t.Errorf("%s: %+v", arg, a)
			continue
		}
		if want.why != "" {
			continue
		}
		compare, validate, err := addressRules(a.shown, "", onlyAddresses(dump["/m "+arg]))
		if err != nil || compare != want.compare || validate != want.validate {
			t.Errorf("%s: %q, %q, %v; want %q, %q (%v)", arg, compare, validate, err, want.compare, want.validate, a.shown)
		}
	}
	if len(got) != 8 {
		t.Errorf("asked %v", slices.Sorted(maps.Keys(got)))
	}
	file := filepath.Join(t.TempDir(), "x.txt")
	if err := writeAddresses(file, "1", got); err != nil {
		t.Fatal(err)
	}
	back, err := loadAddresses(file)
	if err != nil || len(back) != len(got) || !maps.Equal(back["/m source"].shown, got["/m source"].shown) || back["/m silent"].why != got["/m silent"].why {
		t.Errorf("%v, read back %v", err, back)
	}
}

// The files write a % as %25, as all files of the probe do: RouterOS answers fe80::1%bridge.
// An answer that really has %25 is another text in them, and it comes back as it was.
func TestAddressWithInterface(t *testing.T) {
	const asked, short = "FE80:0:0::1%bridge", "fe80::1%bridge"
	for shown, written := range map[string]string{short: "fe80::1%25bridge", "fe80::1%25bridge": "fe80::1%2525bridge"} {
		a := map[string]addressAnswers{"/m a": {shown: map[string]string{asked: shown, short: shown}}}
		file := filepath.Join(t.TempDir(), "x.txt")
		if err := writeAddresses(file, "1", a); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(file)
		if err != nil || !strings.Contains(string(b), "\n/m a "+short+"="+written+" "+asked+"="+written+"\n") {
			t.Errorf("%v, written:\n%s", err, b)
		}
		back, err := loadAddresses(file)
		if err != nil || !maps.Equal(back["/m a"].shown, a["/m a"].shown) {
			t.Errorf("%v, read back %v", err, back)
		}
		// Only the answer with the interface as it was asked is one that a comparison knows.
		compare, _, err := addressRules(back["/m a"].shown, "", false)
		if shown == short && (compare != "ipTextEqual" || err != nil) || shown != short && err == nil {
			t.Errorf("%s: %q, %v", shown, compare, err)
		}
	}
}

// Answers that no comparison or check explains are a gap for a person, and so are two
// releases that differ.
func TestAddressRulesUnknown(t *testing.T) {
	for want, answers := range map[string]map[string]string{
		"no comparison knows that": {"2001:db8::1": "2001:db8::", "2001:db8::77/64": "2001:db8::/64"},
		"no check does the same":   {"192.0.2.1": "192.0.2.1", "192.0.2.1/32": "refused", "192.0.2.77/24": "192.0.2.77/24"},
	} {
		if c, v, err := addressRules(answers, "", true); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %q, %q, %v", want, c, v, err)
		}
	}
	// A comparison that takes two addresses for the same is none for an argument that keeps them apart.
	keeps := map[string]string{"2001:db8::1": "2001:db8::1/128", "2001:db8::77/64": "2001:db8::77/64", "2001:db8::/64": "2001:db8::/64"}
	if c, _, err := addressRules(keeps, "", true); c != "networkForm{}.Equal" || err != nil {
		t.Errorf("an argument that keeps the host: %q, %v", c, err)
	}
	f := &facts{addresses: map[string]map[string]addressAnswers{
		"1": {"/m a": {shown: map[string]string{"192.0.2.1": "192.0.2.1"}}}, "2": {"/m a": {shown: map[string]string{"192.0.2.1": "refused"}}}}}
	if _, err := f.addressesOf("/m", "a"); err == nil || !strings.Contains(err.Error(), "another release") {
		t.Error(err)
	}
	if _, err := f.addressesOf("/m", "b"); err == nil || !strings.Contains(err.Error(), "not measured") {
		t.Error(err)
	}
}

// slowRouter does not know a new key for a while, as RouterOS does with those of NTP.
type slowRouter struct {
	clearRouter
	knows map[string]time.Time
	keys  int
	names string // the argument that it names in the refusal, key without one
}

func (f *slowRouter) run(ctx context.Context, s ...string) ([]map[string]string, map[string]string, error) {
	args, _ := sentenceArgs(s)
	switch s[0] {
	case "/keys/add":
		f.keys++
		f.knows[args["number"]] = time.Now().Add(20 * time.Millisecond)
		return nil, map[string]string{"ret": "*" + args["number"]}, nil
	case "/keys/remove":
		f.keys--
		delete(f.knows, strings.TrimPrefix(args[".id"], "*"))
		return nil, nil, nil
	case "/m/add", "/m/set":
		if key := args["key"]; key != "" {
			if at, ok := f.knows[key]; !ok || time.Now().Before(at) {
				return nil, nil, refusal("input does not match any value of " + cmp.Or(f.names, "key"))
			}
		}
	}
	return f.clearRouter.run(ctx, s...)
}

func TestLateReference(t *testing.T) {
	defer func(wait, pause time.Duration) { referenceWait, referencePause = wait, pause }(referenceWait, referencePause)
	referenceWait, referencePause = 200*time.Millisecond, 5*time.Millisecond
	text := argSyntax{Syntax: []syntaxNode{{Kind: "e", Symbol: "X", Text: "string value"}}}
	dump := syntaxDump{"/m key": text, "/m note": text}
	for name, late := range map[string]bool{"late": true, "at once": false, "another argument is": false} {
		f := &slowRouter{knows: map[string]time.Time{}}
		other := name == "another argument is"
		if other {
			f.names = "key-list"
		}
		f.t = t
		p := f.probe()
		p.r = f
		p.samples = []sampleLine{{path: "/m", arg: "key", values: []string{"101", "102"}}}
		p.setups = map[string]ownSetup{"/m": {Needs: []setupItem{{Menu: "/keys", Set: map[string]string{"number": "101"}}, {Menu: "/keys", Set: map[string]string{"number": "102"}}}}}
		if !late && !other {
			p.setups["/m"].Needs[0].Menu, p.setups["/m"].Needs[1].Menu = "/other", "/other"
			p.r = routerFunc(func(s ...string) ([]map[string]string, map[string]string, error) {
				if strings.HasPrefix(s[0], "/other/") {
					return nil, map[string]string{"ret": "*1"}, nil
				}
				return f.clearRouter.run(context.Background(), s...)
			})
		}
		m, ok := p.fresh(context.Background(), "/m", dump)
		if want := map[string]string{"key": "/keys"}; !ok || !m.Added || late != maps.Equal(m.Late, want) || !late && len(m.Late) != 0 {
			t.Errorf("%s: %+v", name, m)
		}
		if len(f.items) != 0 || f.keys != 0 || len(p.failedRestores) != 0 {
			t.Errorf("%s: left on the router: %v, %d keys, %v", name, f.items, f.keys, p.failedRestores)
		}
		if !late {
			continue
		}
		file := filepath.Join(t.TempDir(), "x.txt")
		if err := writeAdded(file, "1", map[string]menuFresh{"/m": m}); err != nil {
			t.Fatal(err)
		}
		if back, err := loadAdded(file); err != nil || !maps.Equal(back["/m"].Late, m.Late) {
			t.Errorf("%v, read back %+v", err, back)
		}
	}
}
