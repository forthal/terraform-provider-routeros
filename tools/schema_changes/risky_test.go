package main

import (
	"context"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Every field of the list is in a dump: a typo would leave it open.
func TestRiskyFields(t *testing.T) {
	dumps, err := loadSyntaxDumps("syntax")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range riskyFields {
		if r.why == "" {
			t.Errorf("%s %s: no reason", r.menu, r.attribute)
		}
		menus := regexp.MustCompile(r.menu)
		found := false
		for _, dump := range dumps {
			for key := range dump {
				menu, arg, _ := strings.Cut(key, " ")
				found = found || snake(arg) == r.attribute && menus.MatchString(menu)
			}
		}
		if !found {
			t.Errorf("no dump has %s %s", r.menu, r.attribute)
		}
	}
}

// The probe does not write them, with an own part or without.
func TestRiskyRouter(t *testing.T) {
	const menu = "/system/watchdog"
	for name, own := range map[string]map[string]map[string]ownCareful{
		"without an own part":       nil,
		"with one of another field": {menu: {"ping_timeout": {Only: []string{"1m"}, Why: "."}}},
		"with one that says nothing about disabled": {
			"/ip/firewall/filter": {"log_prefix": {Only: []string{"a"}, Why: "."}},
			"/ipv6/route":         {"distance": {Only: []string{"1"}, Why: "."}},
			"/tool/netinstall":    {"address": {Only: []string{"192.0.2.1"}, Why: "."}},
			"/app":                {"network": {Only: []string{"a"}, Why: "."}},
		},
		"with a chain of the router": {"/ip/firewall/filter": {"chain": {Only: []string{"own", "input"}, Why: "."}}},
		"with a route to everything": {"/ipv6/route": {"dst_address": {Only: []string{"::/0"}, Why: "."}}},
		"with a route to half of it": {"/ipv6/route": {"dst_address": {Only: []string{"2001:db8::/32", "2000::/3"}, Why: "."}}},
	} {
		t.Run(name, func(t *testing.T) {
			careful, err := allCareful(own, []string{menu, "/system/health/settings", "/ip/firewall/filter", "/ip/dns",
				"/tool/netinstall", "/app", "/ipv6/route"})
			if err != nil {
				t.Fatal(err)
			}
			f := &clearRouter{settings: map[string]string{"watch-address": "none"}}
			c := &carefulRouter{probeRouter: f, careful: careful}
			for sentence, ok := range map[string]bool{
				menu + "/set =watch-address=127.0.0.1":                    true,
				menu + "/set =watch-address=192.0.2.1":                    false,
				"/system/health/settings/set =cpu-overtemp-threshold=100": false,
				"/ip/firewall/filter/add =chain=input =disabled=no":       false,
				"/ip/firewall/filter/add =chain=input":                    false,
				"/ip/firewall/filter/add =chain=own":                      false,
				"/ipv6/route/add =distance=1":                             false,
				"/tool/netinstall/add =address=192.0.2.1 =disabled=no":    false,
				"/tool/netinstall/add =address=192.0.2.1 =disabled=yes":   true,
				"/app/add =network=a =disabled=no":                        false,
			} {
				_, _, err := c.run(context.Background(), strings.Fields(sentence)...)
				if refused := err != nil && strings.Contains(err.Error(), "the probe does not write"); refused == ok {
					t.Errorf("%s: %v", sentence, err)
				}
			}
			if len(careful["/ip/dns"]) > 0 {
				t.Error("nothing is risky in /ip/dns")
			}
		})
	}
	_, err := allCareful(map[string]map[string]ownCareful{menu: {"watch_address": {Only: []string{"none", "192.0.2.1"}, Why: "."}}}, nil)
	if err == nil || !strings.Contains(err.Error(), "not 192.0.2.1") {
		t.Errorf("an own part that allows more: %v", err)
	}
}

// An own part lets an item be enabled when it says so, or has what makes it safe.
func TestRiskyGivesWay(t *testing.T) {
	for name, tt := range map[string]struct {
		menu string
		own  map[string]ownCareful
		only []string // of disabled
	}{
		"nothing":            {"/ip/firewall/filter", nil, []string{"yes"}},
		"a chain of its own": {"/ip/firewall/filter", map[string]ownCareful{"chain": {Only: []string{"own"}, Disabled: []string{"input"}}}, nil},
		"nobody's addresses": {"/ip/route", map[string]ownCareful{"dst_address": {Only: []string{"198.51.100.0/24"}}}, nil},
		"a chain elsewhere":  {"/routing/rule", map[string]ownCareful{"chain": {Only: []string{"own"}}}, []string{"yes"}},
		"disabled itself":    {"/routing/rule", map[string]ownCareful{"disabled": {Only: []string{"yes", "no"}}}, []string{"yes", "no"}},
	} {
		all, err := withRisky(tt.menu, tt.own)
		if err != nil || !slices.Equal(all["disabled"].Only, tt.only) {
			t.Errorf("%s: want %v, got %v %v", name, tt.only, all["disabled"].Only, err)
		}
	}
}

// These are risky whatever happens to the list.
func TestRiskyMenus(t *testing.T) {
	for _, key := range []string{
		"/system/watchdog watch_address", "/system/health/settings cpu_overtemp_check", "/system/health/settings cpu_overtemp_threshold",
		"/system/ups disabled", "/system/routerboard/settings boot_device", "/system/routerboard/settings boot_os",
		"/system/routerboard/settings force_backup_booter", "/system/routerboard/settings protected_routerboot",
		"/system/routerboard/settings reformat_hold_button", "/system/routerboard/settings reformat_hold_button_max",
		"/system/console disabled", "/system/console port", "/system/gps set_system_time", "/system/package/local-update/mirror enabled",
		"/tool/netinstall disabled", "/tr069-client enabled", "/app disabled", "/ip/firewall/filter disabled", "/ipv6/firewall/nat disabled",
		"/ip/firewall/mangle disabled", "/ip/firewall/raw disabled", "/interface/bridge/filter disabled", "/interface/bridge/nat disabled",
		"/interface/ethernet/switch/rule disabled", "/ip/ipsec/policy disabled", "/ip/route disabled", "/ipv6/route disabled",
		"/ip/settings max_neighbor_entries", "/ipv6/settings max_neighbor_entries", "/ip/service/webserver rest_plain",
		"/ip/service/webserver rest_secure", "/ip/cloud ddns_enabled", "/ip/cloud back_to_home_vpn", "/routing/rule disabled", "/ip/socks enabled",
	} {
		menu, attribute, _ := strings.Cut(key, " ")
		if riskyOf(menu)[attribute].Why == "" {
			t.Errorf("%s is not in riskyFields", key)
		}
	}
	if len(riskyFields) != 29 {
		t.Errorf("riskyFields has %d entries: this test needs the new one, too", len(riskyFields))
	}
}

// The probe enables an item only in the menus of the list, and no item takes in the
// interface that it is connected through.
func TestEnabledMenus(t *testing.T) {
	dumps, err := loadSyntaxDumps("syntax")
	if err != nil {
		t.Fatal(err)
	}
	for menu, why := range enabledMenus {
		if why == "" || !slices.ContainsFunc(slices.Collect(maps.Values(dumps)), func(d syntaxDump) bool { return switchedMenus(d)[menu] }) {
			t.Errorf("%s: no reason, or no dump has it with disabled", menu)
		}
	}
	// The router of the command has the rule, for the menus of the dump.
	c, err := newCarefulRouter(routerFunc(func(...string) ([]map[string]string, map[string]string, error) { return nil, nil, nil }), nil, dumps["7.25.3"])
	if err != nil {
		t.Fatal(err)
	}
	for sentence, want := range map[string]string{"/ip/vrf/add =name=x": "enabledMenus", "/ip/vrf/add =name=x =disabled=yes": "",
		"/routing/id/add =name=x":                 "",
		"/ip/cloud/set =back-to-home-vpn=enabled": "back-to-home-vpn"} {
		_, _, err := c.run(t.Context(), strings.Fields(sentence)...)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: want %q, got %v", sentence, want, err)
		}
	}
	const listed = "/ip/dns/static"
	for name, tt := range map[string]struct {
		item     map[string]string // *1, as it is now
		found    map[string]string // and as it was before the probe, if not the same
		setup    bool
		sentence string
		err      string
	}{
		"add":                      {sentence: "/m/add =a=b", err: "enabledMenus"},
		"add, a no":                {sentence: "/m/add =disabled=no", err: "enabledMenus"},
		"add, disabled":            {sentence: "/m/add =disabled=yes"},
		"add, listed":              {sentence: listed + "/add =a=b"},
		"add, for another item":    {setup: true, sentence: "/m/add =a=b"},
		"set":                      {item: map[string]string{"disabled": "true"}, sentence: "/m/set =.id=*1 =disabled=no", err: "enabledMenus"},
		"unset":                    {item: map[string]string{"disabled": "true"}, sentence: "/m/unset =.id=*1 =value-name=disabled", err: "enabledMenus"},
		"unset with a set":         {item: map[string]string{"disabled": "true"}, sentence: "/m/set =.id=*1 =!disabled=", err: "enabledMenus"},
		"set, listed":              {item: map[string]string{"disabled": "true"}, sentence: listed + "/set =.id=*1 =disabled=no"},
		"set, on before the probe": {item: map[string]string{"disabled": "true"}, found: map[string]string{"disabled": "false"}, sentence: "/m/set =.id=*1 =disabled=no"},
		"set, on already":          {item: map[string]string{"disabled": "false"}, sentence: "/m/set =.id=*1 =a=c"},
		"all":                      {sentence: listed + "/add =interface=all", err: "interface of the connection"},
		"any":                      {sentence: listed + "/add =interface=any", err: "interface of the connection"},
		"static":                   {sentence: listed + "/add =in-interface-list=!static", err: "interface of the connection"},
		"dynamic":                  {sentence: listed + "/add =interfaces=bridge1,dynamic", err: "interface of the connection"},
		"ether1":                   {sentence: listed + "/add =interfaces=ether2,ether1", err: "interface of the connection"},
		"all but one":              {sentence: listed + "/add =interface=!ether2", err: "interface of the connection"},
		"ether11":                  {sentence: listed + "/add =interfaces=ether2,ether11"},
		"all, for another item":    {setup: true, sentence: "/m/add =interface=all", err: "interface of the connection"},
		"all, disabled":            {sentence: "/m/add =interface=all =disabled=yes"},
		"all, on already":          {item: map[string]string{"disabled": "false"}, sentence: "/m/set =.id=*1 =interface=all", err: "interface of the connection"},
		"all, as before the probe": {item: map[string]string{"disabled": "false", "interface": "b"}, found: map[string]string{"interface": "all"}, sentence: "/m/set =.id=*1 =interface=all"},
		"all, enabled later":       {item: map[string]string{"disabled": "true", "interface": "all"}, sentence: listed + "/set =.id=*1 =disabled=no", err: "interface of the connection"},
		"another word all":         {sentence: listed + "/add =protocol=all"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &clearRouter{t: t, set: map[string]func(map[string]string, string) (string, error){}}
			f.probe()
			path := tt.sentence[:strings.LastIndex(strings.Fields(tt.sentence)[0], "/")]
			c := &carefulRouter{probeRouter: anyMenu{f, path}, switched: map[string]bool{"/m": true, listed: true}, found: map[string]string{}}
			if tt.item != nil {
				f.items["*1"], f.last = tt.item, 1
			}
			for arg, v := range tt.found {
				c.found[path+" *1 "+arg] = v
			}
			ctx := context.Background()
			if tt.setup {
				ctx = withSetup(ctx)
			}
			_, _, err := c.run(ctx, strings.Fields(tt.sentence)...)
			refused := err != nil && strings.Contains(err.Error(), "the probe does not write")
			if refused != (tt.err != "") || refused && !strings.Contains(err.Error(), tt.err) {
				t.Errorf("want %q, got %v", tt.err, err)
			}
		})
	}
}

// anyMenu has the menu /m of a clearRouter under another path.
type anyMenu struct {
	*clearRouter
	path string
}

func (m anyMenu) run(ctx context.Context, s ...string) ([]map[string]string, map[string]string, error) {
	return m.clearRouter.run(ctx, append([]string{"/m" + strings.TrimPrefix(s[0], m.path)}, s[1:]...)...)
}
