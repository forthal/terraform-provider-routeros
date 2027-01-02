package routeros

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-exec/tfexec"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// What a service needs next to enabled, and what a change of it that has nothing to do with enabled is.
var serviceArguments = map[string][2]string{
	"routeros_ip_proxy":     {"port = [8080]", "port = [8081]"},
	"routeros_ip_socks":     {"port = 1080", "port = 1081"},
	"routeros_ovpn_server":  {`name = "office"`, `name = "office"`},
	"routeros_tr069_client": {`acs_url = "http://127.0.0.1:9/a"`, `acs_url = "http://127.0.0.1:9/b"`},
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
			list := path == "/interface/ovpn-server/server"
			f := testFakeRouter(t, &lifecycleRun{path: path, settings: !list})
			host := strings.TrimPrefix(os.Getenv("ROS_HOSTURL"), "http://")
			shown := !slices.Contains(hiddenWhenLeftOut(r.Schema), KeyEnabled)
			config := func(lines ...string) string {
				return fmt.Sprintf("resource %q \"test\" {\n  %s\n}\n", name, strings.Join(append(lines, serviceArguments[name][0]), "\n  "))
			}
			const on, off = "enabled = true", "enabled = false"
			tf, test := newTerraformCLI(t), name+".test"
			router := func(change string) (is bool) {
				f.mu.Lock()
				defer f.mu.Unlock()
				if list { // It has disabled.
					if change != "" {
						f.menus[path][0]["disabled"] = BoolToMikrotikJSON(!BoolFromMikrotikJSON(change))
					}
					return !BoolFromMikrotikJSON(f.menus[path][0]["disabled"])
				}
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
			of := ""
			if list {
				of = " office"
			}
			var gone any // The plan shows the false of a new router, or nothing.
			if !shown {
				gone = false
			}
			warning := []string{services[path][1:] + of + " of " + host + " goes off: enabled was removed from this " + name, services[path], "put this line back into the resource: enabled = true", "safe_mode"}

			tf.apply(config(on)).does("create " + test)
			wantOn(true)
			tf.plan(config(on)).does().quiet()
			tf.plan(config()).does("update "+test).warns(test, warning...).changes(test, planned{"enabled": {true, gone}})
			tf.plan(config(on)).does().quiet() // The line is back: nothing happens.
			tf.apply(config()).does("update "+test).warns(test, warning...)
			wantOn(false)
			tf.plan(config()).does().quiet()

			// Turned on by hand, and never configured since.
			router("yes")
			tf.plan(config()).does().quiet()

			// Turned off with a line: no warning. Then by hand on, and the line goes.
			tf.apply(config(off)).does("update " + test).quiet()
			wantOn(false)
			if !shown {
				router("yes")
				tf.plan(config()).does().quiet()
				return
			}
			// Of an import, nobody knows whether the line was ever there: the warning of the first apply names it.
			router("yes")
			tf.stateRm(test)
			tf.imports(config(), test, ".")
			tf.plan(config()).warns(test, "cleared on the router: enabled").omits("goes off")
		})
	}
}

// Release 2.24 records the line, and still says that nothing changes when it is gone. So the first plan of a later
// release turns the service off, also without another change of the configuration: the guide and the release notes say
// so. Without services, the provider does what 2.24 does.
func TestServiceOffRemovedBeforeUpdate(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	testFakeRouter(t, &lifecycleRun{path: "/snmp", settings: true})
	const with, without = "resource \"routeros_snmp\" \"test\" {\n  enabled = true\n}\n", "resource \"routeros_snmp\" \"test\" {\n}\n"
	const test = "routeros_snmp.test"
	tf := newTerraformCLI(t)
	now := services
	services = nil
	defer func() { services = now }()
	tf.apply(with).does("create " + test)
	tf.apply(without).does().quiet()
	services = now
	tf = tf.with(NewProviderServer) // Of the later release.
	tf.plan(without).does("update "+test).warns(test, "SNMP of ", "goes off").changes(test, planned{"enabled": {true, false}})
	tf.plan(with).does().quiet()
}

// An apply of release 2.24 that changed the resource after the line was gone has written down that there is none. The
// plans of a later release show nothing, and the service stays on until enabled = false turns it off.
func TestServiceOffChangedBeforeUpdate(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{path: "/snmp", settings: true})
	config := func(lines string) string { return "resource \"routeros_snmp\" \"test\" {\n  " + lines + "\n}\n" }
	const test = "routeros_snmp.test"
	tf := newTerraformCLI(t)
	now := services
	services = nil
	defer func() { services = now }()
	tf.apply(config("enabled = true")).does("create " + test)
	tf.updates(config(`contact = "office"`), test, planned{"contact": {nil, "office"}}).quiet()
	services = now
	tf = tf.with(NewProviderServer) // Of the later release.
	tf.plan(config(`contact = "office"`)).does().quiet()
	tf.updates(config("contact = \"office\"\n  enabled = false"), test, planned{"enabled": {true, false}})
	f.mu.Lock()
	defer f.mu.Unlock()
	if BoolFromMikrotikJSON(f.menus["/snmp"][0]["enabled"]) {
		t.Error("SNMP is on")
	}
}

// A plan that also replaces the resource turns only the services off that the guide names: to create a resource does not
// send an enabled that the configuration does not have. With -replace the plan warns anyway. For a tainted resource it
// does not, as the provider does not get to see what was there before.
func TestServicesReplaced(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	guide, err := os.ReadFile("../templates/guides/removing_a_line.md")
	if err != nil {
		t.Fatal(err)
	}
	_, exceptions, _ := strings.Cut(string(guide), "service stays on in spite of the warning, except")
	exceptions, _, ok := strings.Cut(exceptions, ".")
	if !ok {
		t.Fatal("the guide does not say which services go off")
	}
	goesOff := 0
	for name, r := range servicesOf(t) {
		off := strings.Contains(exceptions, "`"+name+"`")
		if off {
			goesOff++
		}
		t.Run(name, func(t *testing.T) {
			path := r.Schema[MetaResourcePath].Default.(string)
			list := path == "/interface/ovpn-server/server"
			f := testFakeRouter(t, &lifecycleRun{path: path, settings: !list})
			tf, test := newTerraformCLI(t), name+".test"
			config := func(line string) string {
				return fmt.Sprintf("resource %q \"test\" {\n  %s\n  %s\n}\n", name, line, serviceArguments[name][0])
			}
			wantOn := func(want bool) {
				t.Helper()
				f.mu.Lock()
				defer f.mu.Unlock()
				on := BoolFromMikrotikJSON(f.menus[path][0]["enabled"])
				if list {
					on = !BoolFromMikrotikJSON(f.menus[path][0]["disabled"])
				}
				if on != want {
					t.Errorf("the service is on: %v, want %v", on, want)
				}
			}
			on, replaced := config("enabled = true"), []string{"delete " + test, "create " + test}
			tf.apply(on)
			wantOn(true)
			tf.apply(config(""), tfexec.Replace(test)).does(replaced...).about(test).warns(test, "goes off") // Most warn about the delete, too.
			wantOn(!off)
			tf.apply(on)
			wantOn(true)
			tf.taint(test)
			tf.apply(config("")).does(replaced...).omits("goes off")
			wantOn(!off)
		})
	}
	if goesOff != strings.Count(exceptions, "`")/2 || goesOff == 0 {
		t.Errorf("the guide has other names than services: %q", exceptions)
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
	guide, err := os.ReadFile("../templates/guides/removing_a_line.md")
	if err != nil {
		t.Fatal(err)
	}
	_, table, _ := strings.Cut(string(guide), "These services go off:")
	table, stay, _ := strings.Cut(table, "These stay on when the line goes")
	recorded, always, _ := strings.Cut(table, "If an apply of release 2.24 or later")
	if always == "" || stay == "" {
		t.Fatal("no lists in the guide")
	}
	for name, r := range servicesOf(t) {
		texts, in := []string{"turns " + services[r.Schema[MetaResourcePath].Default.(string)] + " off", "../index.md#safe-mode", "`safe_mode = true`", "`apis://`", "does not help others"}, always
		hidden := slices.Contains(hiddenWhenLeftOut(r.Schema), KeyEnabled)
		if hidden {
			in = recorded
		}
		if got := strings.Contains(r.Description, "write `enabled = false`"); got != hidden {
			t.Errorf("%s: the description says that the plan can show nothing: %v, want %v", name, got, hidden)
		}
		for _, text := range texts {
			if !strings.Contains(r.Description, text) {
				t.Errorf("%s: the description does not say %q", name, text)
			}
		}
		if !strings.Contains(in, "`"+name+"`") {
			t.Errorf("%s is not in its row of the guide", name)
		}
	}
	for _, name := range []string{"routeros_tool_bandwidth_server", "routeros_tool_mac_server_ping", "routeros_interface_wireless_cap"} {
		if !strings.Contains(stay, "`"+name+"`") || Provider().ResourcesMap[name] == nil {
			t.Errorf("%s is not in the guide as one that stays", name)
		}
	}
}

// An enabled that is known only in the apply, and is null then: the warning comes in the apply.
func TestServiceOffKnownLate(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{path: "/ip/upnp", settings: true})
	config := func(v string) string {
		return fmt.Sprintf("resource \"terraform_data\" \"it\" {\n  input = %q\n}\nresource \"routeros_ip_upnp\" \"test\" {\n  enabled = terraform_data.it.output == \"on\" ? true : null\n}\n", v)
	}
	const it, test = "terraform_data.it", "routeros_ip_upnp.test"
	tf := newTerraformCLI(t)
	tf.apply(config("on")).does("create "+it, "create "+test)
	tf.plan(config("off")).does("update "+it, "update "+test).quiet().changes(test, planned{"enabled": {true, unknownValue}})
	tf.apply(config("off")).does("update "+it, "update "+test).warns(test, "UPnP of 127.0.0.1", "goes off")
	f.mu.Lock()
	defer f.mu.Unlock()
	if BoolFromMikrotikJSON(f.menus["/ip/upnp"][0]["enabled"]) {
		t.Error("UPnP is on")
	}
}

// The host in the warning has no login and no usual port.
func TestRouterHost(t *testing.T) {
	api := func(host string) *ApiClient { return &ApiClient{HostURL: host} }
	for _, tt := range []struct {
		client any
		want   string
	}{
		{nil, ""},
		{&RestClient{}, ""},
		{&RestClient{HostURL: "https://router.example"}, "router.example"},
		{&RestClient{HostURL: "https://router.example:443/path"}, "router.example"},
		{&RestClient{HostURL: "http://router.example:80"}, "router.example"},
		{&RestClient{HostURL: "https://router.example:8443"}, "router.example:8443"},
		{&RestClient{HostURL: "https://user:secret@router.example"}, "router.example"},
		{api("192.0.2.1:8729"), "192.0.2.1"},
		{api("192.0.2.1:18729"), "192.0.2.1:18729"},
		{api("[2001:db8::1]:8728"), "2001:db8::1"},
		{newSafeModeClient(api("192.0.2.1:8729"), time.Second), "192.0.2.1"},
		{newBulkReadClient(t.Context(), newSafeModeClient(api("192.0.2.1:8729"), time.Second)), "192.0.2.1"},
	} {
		if got := routerHost(tt.client); got != tt.want {
			t.Errorf("%T %v: %q, want %q", tt.client, tt.client, got, tt.want)
		}
	}
}

// One module for two routers, with the provider as users run it: Terraform shows a warning for each of them.
func TestServicesOffTwoRouters(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	tf := newTerraformCLI(t).with(nil)
	dir := tf.exec.WorkingDir()
	write := func(path, text string) {
		t.Helper()
		path = filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("go", "build", "-o", filepath.Join(dir, "bin", "terraform-provider-routeros"), "..").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	write("terraformrc", fmt.Sprintf("provider_installation {\n  dev_overrides {\n    \"forthal/routeros\" = %q\n  }\n  direct {}\n}\n", filepath.Join(dir, "bin")))
	t.Setenv("TF_CLI_CONFIG_FILE", filepath.Join(dir, "terraformrc"))
	const needs = "terraform {\n  required_providers {\n    routeros = {\n      source = \"forthal/routeros\"\n    }\n  }\n}\n"
	main, hosts := needs, map[string]string{}
	for _, name := range []string{"a", "b"} {
		testFakeRouter(t, &lifecycleRun{path: "/ip/upnp", settings: true})
		url := os.Getenv("ROS_HOSTURL")
		hosts["module."+name+".routeros_ip_upnp.it"] = strings.TrimPrefix(url, "http://")
		main += fmt.Sprintf("provider \"routeros\" {\n  alias   = %[1]q\n  hosturl = %[2]q\n}\nmodule %[1]q {\n  source = \"./upnp\"\n  providers = {\n    routeros = routeros.%[1]s\n  }\n}\n", name, url)
	}
	upnp := func(line string) {
		t.Helper()
		write("upnp/main.tf", needs+"resource \"routeros_ip_upnp\" \"it\" {\n  "+line+"\n}\n")
	}
	upnp("enabled = true")
	tf.write(main)
	tf.works(tf.exec.Get(t.Context()))
	tf.apply(main)
	upnp("")
	plan := tf.plan(main)
	for address, host := range hosts { // Terraform warns about the dev_overrides, too.
		plan.about(address).warns(address, "UPnP of "+host+" goes off")
	}
}
