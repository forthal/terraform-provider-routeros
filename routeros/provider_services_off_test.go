package routeros

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// What a service needs next to enabled, and what a change of it that has nothing to do with enabled is.
var serviceArguments = map[string][2]string{
	"routeros_ip_proxy": {"port = [8080]", "port = [8081]"},
	"routeros_ip_socks": {"port = 1080", "port = 1081"},
}

// The resources of services, by name. Older names of one are not here.
func servicesOf(t *testing.T) map[string]*schema.Resource {
	t.Helper()
	found, menus := map[string]*schema.Resource{}, map[string]bool{}
	for name, r := range Provider().ResourcesMap {
		if serviceOf(r.Schema) != "" {
			found[name], menus[r.Schema[MetaResourcePath].Default.(string)] = r, true
		}
	}
	if len(menus) != len(services) || len(found) != len(services) {
		t.Fatalf("%d resources of %d menus, want one for each of %d", len(found), len(menus), len(services))
	}
	return found
}

// A removed enabled = true turns the service off, and the plan warns. One that was never in the
// configuration stays, and so does one that the configuration had off and somebody has turned on.
func TestServicesOff(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	for name, r := range servicesOf(t) {
		t.Run(name, func(t *testing.T) {
			path := r.Schema[MetaResourcePath].Default.(string)
			f := testFakeRouter(t, &lifecycleRun{path: path, settings: true})
			shown := !slices.Contains(hiddenWhenLeftOut(r.Schema), KeyEnabled)
			config := func(lines ...string) string {
				return fmt.Sprintf("resource %q \"test\" {\n  %s\n}\n", name, strings.Join(append(lines, serviceArguments[name][0]), "\n  "))
			}
			const on, off, none = "enabled = true", "enabled = false", "No changes"
			tf := testTerraform{t, t.TempDir()}
			run := func(config, command string, want ...string) {
				t.Helper()
				tf.contains(tf.run(NewProviderServer, config, command), want...)
			}
			router := func(change string) (is bool) {
				f.mu.Lock()
				defer f.mu.Unlock()
				if change != "" {
					f.menus[path][0]["enabled"] = change
				}
				return BoolFromMikrotikJSON(f.menus[path][0]["enabled"])
			}
			wantOn := func(want bool) {
				t.Helper()
				if router("") != want {
					t.Errorf("the service is on: %v, want %v", !want, want)
				}
			}
			warning := []string{"goes off: enabled was removed from this " + name, "with " + name + ".test", services[path], "put this line back into the resource: enabled = true", "safe_mode"}

			run(config(on), "apply -auto-approve", "1 added")
			wantOn(true)
			run(config(on), "plan", none, "!Warning")
			run(config(), "plan", append(warning, "enabled = true ->", "1 to change")...)
			run(config(on), "plan", none, "!Warning") // The line is back: nothing happens.
			run(config(), "apply -auto-approve", append(warning, "1 changed")...)
			wantOn(false)
			run(config(), "plan", none, "!Warning")

			// Turned on by hand, and never configured since.
			router("yes")
			run(config(), "plan", none, "!Warning")

			// Turned off with a line: no warning. Then by hand on, and the line goes.
			run(config(off), "apply -auto-approve", "1 changed", "!Warning")
			wantOn(false)
			if !shown {
				router("yes")
				run(config(), "plan", none, "!Warning")
				return
			}
			// Of an import, nobody knows whether the line was ever there: the warning of the first apply names it.
			router("yes")
			run(config(), "state rm "+name+".test")
			run(config(), "import "+name+".test .")
			run(config(), "plan", "cleared on the router: enabled", "!goes off")
		})
	}
}

// Every enabled that is none of services is on this list for a reason: a new resource has to be in one of them.
func TestServicesKept(t *testing.T) {
	kept := map[string]string{
		"/tool/bandwidth-server":           "on in a new router: a removed line would turn it on",
		"/tool/mac-server/ping":            "on in a new router, too (7.24.8, 7.25.3 and 7.26rc4)",
		"/interface/wireless/cap":          "not measured: it takes a wireless interface",
		"/system/routerboard/mode-button":  "a button, no service",
		"/system/routerboard/reset-button": "a button, no service",
		"/system/routerboard/wps-button":   "a button, no service",
		"/interface/ovpn-server/server":    "an item and not the settings of a menu: not decided",
		"/tool/sniffer":                    "starts a capture, and has a default of true",
		"/ip/smb":                          "a text, auto on a new router: not measured as a service",
		"/ip/firewall/connection/tracking": "a text, auto on a new router, and no service",
	}
	found := map[string]bool{}
	for name, r := range Provider().ResourcesMap {
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		if attr := r.Schema[KeyEnabled]; attr == nil || !attr.Optional || serviceOf(r.Schema) != "" {
			continue
		}
		found[path] = true
		if kept[path] == "" {
			t.Errorf("%s (%s): is it a service that is off on a new router? Then add it to services, so that the plan warns when a removed enabled turns it off", name, path)
		}
	}
	for _, path := range slices.Sorted(maps.Keys(kept)) {
		if !found[path] {
			t.Errorf("%s: no such enabled any more", path)
		}
	}
}

// The page of every service says what a removed line does, and what Safe Mode does not cover.
func TestServicesDescribed(t *testing.T) {
	for name, r := range servicesOf(t) {
		for _, text := range []string{"turns " + services[r.Schema[MetaResourcePath].Default.(string)] + " off", "../index.md#safe-mode", "does not help others"} {
			if !strings.Contains(r.Description, text) {
				t.Errorf("%s: the description does not say %q", name, text)
			}
		}
	}
}
