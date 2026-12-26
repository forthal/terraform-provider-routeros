package main

import (
	"context"
	"errors"
	"net"
	"slices"
	"strings"
	"testing"
)

func TestHardwareAddress(t *testing.T) {
	for _, tt := range []struct{ name, host, want string }{
		{"hapac3", "192.168.88.1", "192.168.88.1:8729"},
		{"hapac3", "10.0.0.2", "10.0.0.2:8729"},
		{"hapac3", "fe80::1", "not an IPv4 address"},
		{"hapac3", "fd00::1", "not an IPv4 address"},
		{"hapac3", "8.8.8.8", "not an address of a private network"},
		{"hapac3", "router.lan", "not an IP address"},
		{"hapac3", "", "not an IP address"},
		{"hAP ac3", "192.168.88.1", "lower case letters and digits"},
		{"../x", "192.168.88.1", "lower case letters and digits"},
	} {
		t.Setenv("ROS_PROBE_HOST", tt.host)
		got, err := hardwareAddress(tt.name)
		if err != nil {
			got = err.Error()
		}
		if !strings.Contains(got, tt.want) {
			t.Errorf("%s %s: got %q, want %q", tt.name, tt.host, got, tt.want)
		}
		// The probe takes the host back out for bareRouter, IPv6 included.
		if err == nil {
			if host, _, err := net.SplitHostPort(got); err != nil || host != tt.host {
				t.Errorf("%s: host of %q is %q (%v)", tt.host, got, host, err)
			}
		}
	}
}

func TestHardwareVersion(t *testing.T) {
	for in, want := range map[string]string{"7.25.3": "7.25.3-hapac3", "7.25.3-arm64": "7.25.3-hapac3"} {
		if got := hardwareVersion(in, "hapac3"); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
	// Sorted after the CHR of its version.
	if got := sortVersions([]string{"7.25.3-hapac3", "7.26rc2", "7.25.3"}); strings.Join(got, " ") != "7.25.3 7.25.3-hapac3 7.26rc2" {
		t.Errorf("sorted: %v", got)
	}
	want := "7.9 7.10 7.26beta2 7.26beta10 7.26rc2 7.26rc9 7.26rc10 7.26rc10-arm64 7.26 7.26.1 docs"
	in := strings.Fields(want)
	slices.Reverse(in)
	if got := strings.Join(sortVersions(in), " "); got != want {
		t.Errorf("sorted: %s, want %s", got, want)
	}
}

// menuRouter answers print of a menu with its rows.
type menuRouter map[string][]map[string]string

func (m menuRouter) run(_ context.Context, sentence ...string) ([]map[string]string, map[string]string, error) {
	path, ok := strings.CutSuffix(sentence[0], "/print")
	if !ok || len(sentence) != 1 {
		return nil, nil, errors.New("unexpected " + strings.Join(sentence, " "))
	}
	return m[path], nil, nil
}

func TestBareRouter(t *testing.T) {
	bare := func() menuRouter {
		return menuRouter{"/ip/address": {
			{"address": "10.9.9.1/24", "interface": "ether2"},
			{"address": "192.168.88.1/24", "interface": "ether1"},
		}}
	}
	if err := bareRouter(context.Background(), bare(), "192.168.88.1"); err != nil {
		t.Errorf("bare: %v", err)
	}
	defconf := menuRouter{
		"/ip/address":       {{"address": "192.168.88.1/24", "interface": "bridge"}},
		"/interface/bridge": {{"name": "bridge", "comment": "defconf"}},
	}
	firewall := bare()
	firewall["/ip/firewall/filter"] = []map[string]string{{"chain": "input", "comment": "defconf"}}
	bridge := bare()
	bridge["/interface/bridge/port"] = []map[string]string{{"bridge": "br", "interface": "ether1"}}
	// The bridge of provision-hardware, without ether1.
	other := bare()
	other["/interface/bridge"] = []map[string]string{{"name": "bridge"}}
	other["/interface/bridge/port"] = []map[string]string{{"bridge": "bridge", "interface": "ether2"}}
	if err := bareRouter(context.Background(), other, "192.168.88.1"); err != nil {
		t.Errorf("a bridge without ether1: %v", err)
	}
	for name, tt := range map[string]struct {
		r    menuRouter
		want string
	}{
		"address on the bridge": {defconf, `is on "bridge", not on ether1`},
		"no address":            {menuRouter{}, `is on "", not on ether1`},
		"default firewall":      {firewall, "/ip/firewall/filter has 1 item(s)"},
		"ether1 in a bridge":    {bridge, "ether1 is a port of br"},
	} {
		err := bareRouter(context.Background(), tt.r, "192.168.88.1")
		if err == nil || !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), "no-defaults=yes") {
			t.Errorf("%s: got %v, want %q", name, err, tt.want)
		}
	}
}

func TestHardwareVerdict(t *testing.T) {
	for v, want := range map[string]bool{"7.25.3": false, "7.25.3-arm64": false, "7.26rc2": false, "7.25.3-hapac3": true} {
		if hardwareRelease(v) != want {
			t.Errorf("hardwareRelease(%s) = %v", v, !want)
		}
	}
	lists := map[string]probeDump{
		"7.25.3":       {Args: map[string]argBehavior{"/w mode": {Obs: obsUnknown}, "/w band": {Obs: obsUnknown}}},
		"7.25.3-arm64": {Args: map[string]argBehavior{"/w x": {Obs: obsSingle}}},
		"7.25.3-hapac3": {Args: map[string]argBehavior{
			"/w mode": {Obs: obsSingle}, "/w band": {Obs: obsUnknown},
		}},
	}
	for arg, want := range map[string]bool{"mode": true, "band": false, "x": false, "none": false} {
		if got := hardwareVerdict(lists, "/w", arg); got != want {
			t.Errorf("%s: %v", arg, got)
		}
	}
}

func TestCHRVerdict(t *testing.T) {
	lists := map[string]probeDump{
		"7.25.3":        {Args: map[string]argBehavior{"/c dns": {Obs: obsList}, "/c file": {Obs: obsUnknown}}},
		"7.25.3-arm64":  {Args: map[string]argBehavior{"/c routes": {Obs: obsList}}},
		"7.24.8":        {Args: map[string]argBehavior{"/c old": {Obs: obsSingle}}},
		"7.25.3-hapax3": {Args: map[string]argBehavior{}},
	}
	str := argSyntax{Cmd: "set", Syntax: []syntaxNode{{Kind: "e", Text: "string value"}}}
	ifaces := func(names string) argSyntax {
		return argSyntax{Cmd: "set", Syntax: []syntaxNode{{Kind: "d", Text: names}}}
	}
	dumps := map[string]syntaxDump{
		"7.25.3":        {"/c dns": str, "/c file": str, "/c iface": ifaces("lo | ether1")},
		"7.25.3-arm64":  {"/c routes": str},
		"7.24.8":        {"/c old": str},
		"7.25.3-hapax3": {"/c dns": str, "/c file": str, "/c routes": str, "/c old": str, "/c iface": ifaces("lo | wifi1")},
		"7.25.3-hapac3": {},
	}
	lists["7.25.3"].Args["/c iface"] = argBehavior{Obs: obsSingle}
	for _, tt := range []struct {
		v, arg string
		want   bool
	}{
		{"7.25.3-hapax3", "dns", true},
		{"7.25.3-hapax3", "routes", true},
		{"7.25.3-hapax3", "file", false}, // the CHR has no verdict either
		{"7.25.3-hapax3", "old", false},  // another version
		{"7.25.3", "routes", false},      // a CHR release is settled by its own probe
		{"7.25.3-hapac3", "missing", false},
		{"7.25.3-hapax3", "iface", false}, // another syntax on the router: maybe another argument
	} {
		if got := chrVerdict(lists, dumps, tt.v, "/c", tt.arg); got != tt.want {
			t.Errorf("chrVerdict(%s, %s) = %v", tt.v, tt.arg, got)
		}
	}
}

func TestNewMenuVerdict(t *testing.T) {
	str := argSyntax{Cmd: "set", Syntax: []syntaxNode{{Kind: "e", Text: "string value"}}}
	number := argSyntax{Cmd: "set", Syntax: []syntaxNode{{Kind: "d", Text: "0..9"}}}
	lists := map[string]probeDump{
		"7.25.3": {Args: map[string]argBehavior{"/n a": {Obs: obsSingle}, "/n b": {Obs: obsUnknown}, "/n c": {Obs: obsSingle},
			"/old a": {Obs: obsSingle}, "/less a": {Obs: obsSingle}}},
		"7.26rc2": {Args: map[string]argBehavior{"/old b": {Obs: obsSingle}}, Menus: map[string]menuFresh{"/less": {}}},
	}
	dumps := map[string]syntaxDump{
		"7.25.3":  {"/n a": str, "/n b": str, "/n c": str, "/old a": str, "/less a": str},
		"7.26rc2": {"/n a": str, "/n b": str, "/n c": number, "/old a": str, "/less a": str},
	}
	for _, tt := range []struct {
		path, arg string
		want      bool
	}{
		{"/n", "a", true},
		{"/n", "b", false},    // no verdict there either
		{"/n", "c", false},    // another syntax: maybe another argument
		{"/n", "d", false},    // not in the release
		{"/old", "a", false},  // the probe of the release was in the menu, and missed the argument
		{"/less", "a", false}, // the same, and it wrote only what add needs
	} {
		if got := newMenuVerdict(lists, dumps, "7.26rc2", tt.path, tt.arg); got != tt.want {
			t.Errorf("%s %s: %v", tt.path, tt.arg, got)
		}
	}
}
