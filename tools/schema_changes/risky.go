package main

import (
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// riskyFields are fields where a value restarts the router, cuts the connection
// or takes away the way back in. The probe writes only the values here, also in a
// menu that has no own part, and so do the generated tests. No values: nobody
// writes it. An own part can allow less, not more. Only the entry disabled gives
// way: to an own one, or to one of the attribute that makes an enabled rule safe
// (safeBy), such as a chain that nothing jumps to.
//
// Next to them: probeSkipPaths and accessPaths (whole menus), onlyArgs
// (/system/routerboard/settings), hardwareSkip (power out of a port),
// enabledMenus, and everything on ether1.
var riskyFields = []struct {
	menu, attribute string
	only            []string
	why             string
}{
	{`^/system/watchdog$`, "watch_address", []string{"none", "127.0.0.1", "::1"},
		"the router restarts when the address does not answer"},
	{`^/system/health/settings$`, "cpu_overtemp_check", []string{"no"}, "a router that is too warm turns itself off"},
	{`^/system/health/settings$`, "cpu_overtemp_threshold", nil, "a router above it turns itself off"},
	{`^/system/ups$`, "disabled", []string{"yes"}, "on battery the router turns itself off"},
	{`^/system/routerboard/settings$`, "boot_device", nil, "the router does not start RouterOS any more"},
	{`^/system/routerboard/settings$`, "boot_os", nil, "the router starts something else than RouterOS"},
	{`^/system/routerboard/settings$`, "force_backup_booter", []string{"no"}, "the router starts with the old boot loader"},
	{`^/system/routerboard/settings$`, "protected_routerboot", []string{"disabled"},
		"the reset button and netinstall stop working, and the router can be lost"},
	{`^/system/routerboard/settings$`, "reformat_hold_button", nil, "it erases the router"},
	{`^/system/routerboard/settings$`, "reformat_hold_button_max", nil, "it erases the router"},
	{`^/system/console$`, "disabled", []string{"no"}, "the serial console is the last way in"},
	{`^/system/console$`, "port", nil, "the serial console is the last way in"},
	{`^/system/gps$`, "set_system_time", []string{"no"}, "with another time the certificates are no longer valid"},
	{`^/system/package/local-update/mirror$`, "enabled", []string{"no"}, "it downloads the packages of every release"},
	{`^/tool/netinstall$`, "disabled", []string{"yes"}, "it installs the routers next to it anew"},
	{`^/tr069-client$`, "enabled", []string{"no"}, "a server takes over the configuration"},
	{`^/app$`, "disabled", []string{"yes"}, "it downloads and starts containers"},
	{`^/(ip|ipv6)/firewall/(filter|nat|mangle|raw|calea)$`, "disabled", []string{"yes"}, "a rule can drop the connection"},
	{`^/interface/bridge/(filter|nat|calea)$`, "disabled", []string{"yes"}, "a rule can drop the connection"},
	{`^/interface/ethernet/switch/rule$`, "disabled", []string{"yes"}, "a rule can drop the connection"},
	{`^/ip/ipsec/policy$`, "disabled", []string{"yes"}, "a policy can take the connection into a tunnel"},
	{`^/(ip|ipv6)/route$`, "disabled", []string{"yes"}, "a route can take the way back from the connection"},
	{`^/(ip|ipv6)/settings$`, "max_neighbor_entries", []string{"8000", "9000"}, "with too few the router no longer finds the other end of the connection"},
	{`^/ip/socks$`, "enabled", []string{"no"}, "without a password everybody can go through the router"},
	{`^/ip/service/webserver$`, "rest_plain", []string{"yes"}, "the tests connect over REST"},
	{`^/ip/service/webserver$`, "rest_secure", []string{"yes"}, "the tests connect over REST"},
	{`^/ip/cloud$`, "ddns_enabled", []string{"no", "auto"}, "it gives the address of the router a public name"},
	{`^/ip/cloud$`, "back_to_home_vpn", []string{"revoked-and-disabled"}, "it opens a way into the router from outside"},
	{`^/routing/rule$`, "disabled", []string{"yes"}, "a rule can take the way back from the connection"},
}

// safeBy is the attribute that makes an enabled item safe, in the menus where one does.
// risky tells whether a value of it is not safe after all.
var safeBy = []struct {
	menu, attribute string
	risky           func(v string) bool
}{
	{`^/(ip|ipv6)/firewall/(filter|nat|mangle|raw|calea)$`, "chain", builtinChain},
	{`^/interface/bridge/(filter|nat|calea)$`, "chain", builtinChain},
	{`^/(ip|ipv6)/route$`, "dst_address", func(v string) bool {
		p, err := netip.ParsePrefix(v)
		return err != nil || p.Bits() < 16 || !slices.ContainsFunc(documentationNets, func(n netip.Prefix) bool { return n.Overlaps(p) })
	}},
}

// documentationNets are the addresses that nobody has (RFC 5737, RFC 3849).
var documentationNets = []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("2001:db8::/32")}

// enabledMenus are the menus where the probe adds an item that is not disabled, or
// enables one, to measure disabled itself. Everywhere else its items stay disabled:
// with the sample values one can take every interface into a VRF, ask for a login on
// all ports, or leave one bit per second for everything. An item that another one
// needs (setup) is not meant here: a person has written what it has.
var enabledMenus = map[string]string{
	"/ip/dns/static":              "a name that nobody asks for",
	"/ip/firewall/address-list":   "a list that no rule names",
	"/ipv6/firewall/address-list": "a list that no rule names",
	"/ip/hotspot/user":            "a user of a hotspot that is not there",
	"/ppp/secret":                 "a user of a server that is not there",
}

// everyInterface are the values of an interface argument that take in the one that
// the probe is connected through.
var everyInterface = []string{"all", "any", "static", "dynamic", "ether1"}

// takesEveryInterface tells whether a value of an argument does that. "All but one"
// (!ether2) nearly always has the one of the connection in it, so it does, too.
func takesEveryInterface(arg, v string) bool {
	return strings.Contains(arg, "interface") && slices.ContainsFunc(strings.Split(v, ","), func(part string) bool {
		part = strings.TrimSpace(part)
		return strings.HasPrefix(part, "!") || slices.Contains(everyInterface, part)
	})
}

// whyNotEvery is the reason.
const whyNotEvery = "it takes in the interface of the connection"

// builtinChain is one that the router sends its own traffic through.
func builtinChain(v string) bool {
	return slices.Contains([]string{"", "input", "forward", "output", "prerouting", "postrouting", "srcnat", "dstnat"}, v)
}

var patterns sync.Map // of the tables here, by their text

// pattern compiles a regular expression of the tables here once: the generator asks for every menu.
func pattern(text string) *regexp.Regexp {
	re, ok := patterns.Load(text)
	if !ok {
		re, _ = patterns.LoadOrStore(text, regexp.MustCompile(text))
	}
	return re.(*regexp.Regexp)
}

// riskyOf are the risky fields of a menu, by attribute.
func riskyOf(menu string) map[string]ownCareful {
	out := map[string]ownCareful{}
	for _, r := range riskyFields {
		if pattern(r.menu).MatchString(menu) {
			out[r.attribute] = ownCareful{Only: r.only, Why: r.why}
		}
	}
	return out
}

// givesWay tells whether the own part has an entry that the risky one of disabled
// gives way to.
func givesWay(menu string, own map[string]ownCareful) bool {
	if _, ok := own["disabled"]; ok {
		return true
	}
	for _, by := range safeBy {
		c, ok := own[by.attribute]
		if ok && pattern(by.menu).MatchString(menu) && len(c.Only) > 0 {
			return !slices.ContainsFunc(c.Only, by.risky)
		}
	}
	return false
}

// safe is what the own part calls careful, with the risky fields of the menu. The
// error of withRisky is one of the own part, which generate reports.
func (o *ownPart) safe() map[string]ownCareful {
	all, _ := withRisky(o.Menu, o.Careful)
	return all
}

// withRisky adds the risky fields of a menu to what its own part calls careful.
func withRisky(menu string, own map[string]ownCareful) (map[string]ownCareful, error) {
	all := riskyOf(menu)
	if givesWay(menu, own) {
		delete(all, "disabled")
	}
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(own)) {
		risky, ok := all[name]
		more := false
		for _, v := range slices.Concat(own[name].Only, own[name].Disabled) {
			if ok && !risky.allows(v, false) {
				more = true
				errs = append(errs, fmt.Errorf("careful: %s %s: not %s, only %s: %s", menu, name, v,
					strings.Join(risky.Only, ", "), risky.Why))
			}
		}
		if !more {
			all[name] = own[name]
		}
	}
	return all, errors.Join(errs...)
}

// allCareful is withRisky for every menu of the dumps.
func allCareful(own map[string]map[string]ownCareful, menus []string) (map[string]map[string]ownCareful, error) {
	out := map[string]map[string]ownCareful{}
	var errs []error
	for _, menu := range uniqueSorted(slices.Concat(menus, slices.Collect(maps.Keys(own)))) {
		all, err := withRisky(menu, own[menu])
		errs = append(errs, err)
		if len(all) > 0 {
			out[menu] = all
		}
	}
	return out, errors.Join(errs...)
}
