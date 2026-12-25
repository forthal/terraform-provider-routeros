package main

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// riskyFields are fields where a value restarts the router, cuts the connection
// or takes away the way back in. The probe writes only the values here, also in a
// menu that has no own part, and so do the generated tests. No values: nobody
// writes it. An own part can allow less, not more; the entry disabled gives way to
// one that names what makes a rule safe, such as its chain.
//
// Next to them: probeSkipPaths and accessPaths (whole menus), onlyArgs
// (/system/routerboard/settings), hardwareSkip (power out of a port), and
// everything on ether1.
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
	{`^/routing/rule$`, "disabled", []string{"yes"}, "a rule can take the way back from the connection"},
}

// riskyOf are the risky fields of a menu, by attribute.
func riskyOf(menu string) map[string]ownCareful {
	out := map[string]ownCareful{}
	for _, r := range riskyFields {
		if regexp.MustCompile(r.menu).MatchString(menu) {
			out[r.attribute] = ownCareful{Only: r.only, Why: r.why}
		}
	}
	return out
}

// withRisky adds the risky fields of a menu to what its own part calls careful.
func withRisky(menu string, own map[string]ownCareful) (map[string]ownCareful, error) {
	all := riskyOf(menu)
	if len(own) > 0 {
		delete(all, "disabled")
	}
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(own)) {
		risky, ok := all[name]
		for _, v := range slices.Concat(own[name].Only, own[name].Disabled) {
			if ok && !risky.allows(v, false) {
				errs = append(errs, fmt.Errorf("careful: %s %s: not %s, only %s: %s", menu, name, v,
					strings.Join(risky.Only, ", "), risky.Why))
			}
		}
		all[name] = own[name]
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
