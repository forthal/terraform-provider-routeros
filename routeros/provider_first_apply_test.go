package routeros

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-plugin"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5/tf5server"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// testTerraform is Terraform itself, for what the test framework does not show:
// the warnings, and -refresh-only.
type testTerraform struct {
	t   *testing.T
	dir string
}

// run runs a command with a provider, and returns what Terraform prints. It has
// to fail if the command starts with "!".
func (tf testTerraform) run(server func() tfprotov5.ProviderServer, config, command string) string {
	tf.t.Helper()
	const name = "registry.terraform.io/hashicorp/routeros"
	ctx, cancel := context.WithCancel(tf.t.Context())
	started, closed := make(chan *plugin.ReattachConfig), make(chan struct{})
	go func() {
		if err := tf5server.Serve(name, server, tf5server.WithDebug(ctx, started, closed),
			tf5server.WithGoPluginLogger(hclog.NewNullLogger()), tf5server.WithLoggingSink(tf.t)); err != nil {
			tf.t.Error(err)
		}
	}()
	at := <-started
	defer func() { cancel(); <-closed }()
	reattach, err := json.Marshal(map[string]any{name: map[string]any{"Protocol": string(at.Protocol), "ProtocolVersion": at.ProtocolVersion,
		"Pid": at.Pid, "Test": true, "Addr": map[string]string{"Network": at.Addr.Network(), "String": at.Addr.String()}}})
	if err != nil {
		tf.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tf.dir, "main.tf"), []byte(providerConfig+config), 0o600); err != nil {
		tf.t.Fatal(err)
	}
	command, fails := strings.CutPrefix(command, "!")
	// The provider runs already, so there is nothing to init.
	cmd := exec.CommandContext(ctx, "terraform", append(strings.Fields(command), "-no-color")...)
	cmd.Dir = tf.dir
	cmd.Env = append(os.Environ(), "TF_REATTACH_PROVIDERS="+string(reattach))
	b, err := cmd.CombinedOutput()
	if (err != nil) != fails {
		tf.t.Fatalf("terraform %s: %v\n%s", command, err, b)
	}
	return string(b)
}

// testInFakeProcess tells whether this is the process of testFakeProcess, and
// otherwise starts it.
func testInFakeProcess(t *testing.T) bool {
	t.Helper()
	if os.Getenv(envFakeProcess) != "" {
		return true
	}
	if os.Getenv("TF_ACC") != "" || testing.Short() {
		t.Skip("runs Terraform against a fake router")
	}
	if _, err := exec.LookPath("terraform"); err != nil {
		t.Skip("needs terraform in PATH")
	}
	t.Parallel()
	if out, err := testFakeProcess(t, ""); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	return false
}

// released is the provider of the test without the record, as before.
func released() tfprotov5.ProviderServer {
	p := Provider()
	maps.DeleteFunc(p.ResourcesMap, func(name string, _ *schema.Resource) bool { return testAccProvider.ResourcesMap[name] == nil })
	return schema.NewGRPCProviderServer(p)
}

// contains tells what of want is not in the output, or, with a "!", is.
func (tf testTerraform) contains(out string, want ...string) {
	tf.t.Helper()
	out = strings.Join(strings.Fields(out), " ")
	for _, text := range want {
		text, no := strings.CutPrefix(text, "!")
		if strings.Contains(out, text) == no {
			tf.t.Errorf("want %v of %q in:\n%s", !no, text, out)
		}
	}
}

// The first apply with a state from a release before the record: the plan warns
// about what it clears, and says what stays.
func TestFirstApply(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const path, pin = "/interface/lte", "lifecycle-Test-1"
	r, err := newLifecycleRun(t, lifecycleInterfaceLte, lifecycleOwn{
		values: map[string]ownValue{"name": {pair{"lte1", "lte1"}, "the modem"}},
		fixed:  why{"the modem": {"name"}},
		untested: why{"not part of this": {"allow_roaming", "apn_profiles", "band", "disabled", "modem_init", "mtu", "network_mode",
			"nr_band", "operator", "pin", "sms_protocol", "sms_read"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	f := testFakeRouter(t, r)
	const lte1 = 1 // The first item of the menu is another one.
	onRouter := func(want MikrotikItem) {
		t.Helper()
		f.mu.Lock()
		defer f.mu.Unlock()
		got := f.menus[path][lte1]
		for field, v := range want {
			if got[field] != v {
				t.Errorf("%s on the router is %q, want %q", field, got[field], v)
			}
		}
	}
	f.menus[path][lte1].set(MikrotikItem{"comment": "by hand", "band": "3,7", "pin": pin})
	before := MikrotikItem{"comment": "by hand", "band": "3,7", "pin": pin}

	tf := testTerraform{t, t.TempDir()}
	contains := func(out string, want ...string) {
		t.Helper()
		tf.contains(out, append(want, "!"+pin)...)
	}
	modem := func(args string) string {
		return "resource \"routeros_interface_lte\" \"test\" {\n  name = \"lte1\"\n" + args + "}\n"
	}
	const warning = "Not in the configuration, and cleared on the router: comment; kept on the router: band, pin"

	tf.run(released, modem(""), "apply -auto-approve")
	onRouter(before)
	contains(tf.run(NewProviderServer, modem(""), "plan"), warning, `- comment = "by hand" -> null`, `!  comment = "by hand"`,
		"The provider cannot clear band, pin.", "- band = [", "Plan: 0 to add, 1 to change")
	contains(tf.run(NewProviderServer, modem(""), "plan -refresh-only"), "No changes", "!Warning")
	contains(tf.run(NewProviderServer, modem("  comment = \"by hand\"\n"), "plan"), "No changes", "!Warning")
	contains(tf.run(NewProviderServer, modem(""), "destroy -auto-approve"), "Destroy complete! Resources: 1 destroyed.")
	onRouter(before)

	tf.run(released, modem(""), "apply -auto-approve")
	contains(tf.run(NewProviderServer, modem(""), "apply -auto-approve"), "1 changed")
	after := MikrotikItem{"comment": "", "band": "3,7", "pin": pin}
	onRouter(after)
	contains(tf.run(NewProviderServer, modem(""), "plan"), "No changes", "!Warning")
	f.menus[path][lte1].set(before) // By hand, again: not in the configuration.
	contains(tf.run(NewProviderServer, modem(""), "plan"), "No changes", "!Warning")
	contains(tf.run(NewProviderServer, modem(""), "plan -refresh-only"), "No changes", "!Warning")

	// Back to the release, which writes the values of the router into the state again.
	contains(tf.run(released, modem(""), "apply -auto-approve"), "1 changed")
	f.menus[path][lte1].set(before)
	tf.run(released, modem(""), "apply -refresh-only -auto-approve")
	contains(tf.run(NewProviderServer, modem(""), "plan"), warning, "The provider cannot clear band, pin.", "!Error")
	contains(tf.run(NewProviderServer, modem("  band = [3]\n"), "apply -auto-approve"),
		"Not in the configuration, and cleared on the router: comment; kept on the router: pin")
	contains(tf.run(NewProviderServer, modem(""), "!plan"), "!Warning", "band cannot be removed from the configuration", "The router has band = [3].")
	contains(tf.run(NewProviderServer, modem(""), "!destroy -auto-approve"), "band cannot be removed", "terraform destroy -refresh=false")
	contains(tf.run(NewProviderServer, modem(""), "destroy -auto-approve -refresh=false"), "Destroy complete!")
}

// Another resource refers to what a first apply takes out of the state: a false of
// the router, and what the provider cannot clear.
func TestFirstApplyReferences(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const path = "/ip/dhcp-server/network"
	f := testFakeRouter(t, &lifecycleRun{})
	network := func(name, args string) string {
		return "resource \"routeros_ip_dhcp_server_network\" \"" + name + "\" {\n  address = \"192.0.2." + args + "\n}\n"
	}
	const text = "resource \"terraform_data\" \"text\" {\n  input = \"new\"\n}\n"
	for _, tt := range []struct{ before, comment, want string }{
		{"old", `"new"`, "2 added, 1 changed"},
		{"old", "terraform_data.text.output", "2 added, 1 changed"},
		{"new", "terraform_data.text.output", "2 added, 0 changed"}, // It turns out to be the old one.
	} {
		f.menus[path] = nil
		tf := testTerraform{t, t.TempDir()}
		tf.run(released, network("a", "0/25\"\n  comment = \""+tt.before+"\"\n"), "apply -auto-approve")
		f.menus[path][0].set(MikrotikItem{"dns-none": "no"})
		both := text + network("a", "0/25\"\n  comment = "+tt.comment) +
			network("b", "128/25\"\n  dns_none = routeros_ip_dhcp_server_network.a.dns_none\n  comment = \"b\"")
		tf.contains(tf.run(NewProviderServer, both, "apply -auto-approve"), tt.want, "!Warning")
		tf.contains(tf.run(NewProviderServer, both, "plan"), "No changes")
		if a, b := f.menus[path][0], f.menus[path][1]; a["comment"] != "new" || a["dns-none"] != "no" || len(f.menus[path]) != 2 {
			t.Errorf("on the router: %v and %v", a, b)
		}
	}
}

// Only the first apply warns about a default of the provider, also for a resource
// that has nothing to clear.
func TestFirstApplyDefaults(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{})
	f.settings["/interface/bridge/settings"], f.menus["/interface/bridge/settings"] = true, []MikrotikItem{{}}
	for _, tt := range []struct{ name, path, required, field, attribute, byHand, now string }{
		{"routeros_snmp_community", "/snmp/community", "name = \"a\"", "security", "security = \"private\"", "private", "none"},
		{"routeros_interface_bridge_settings", "/interface/bridge/settings", "", "use-ip-firewall", "use_ip_firewall = true", "yes", "no"},
	} {
		tf := testTerraform{t, t.TempDir()}
		config := func(args string) string {
			return fmt.Sprintf("resource %q \"test\" {\n  %s\n  %s\n}\n", tt.name, tt.required, args)
		}
		byHand := func(want string) {
			t.Helper()
			if got := f.menus[tt.path][0][tt.field]; got != want {
				t.Errorf("%s on the router is %q, want %q", tt.field, got, want)
			}
			f.menus[tt.path][0].set(MikrotikItem{tt.field: tt.byHand})
		}
		attribute, _, _ := strings.Cut(tt.attribute, " ")
		warning := "Not in the configuration. These protect the router or its clients, and are set to a default of the provider: " + attribute
		tf.run(released, config(""), "apply -auto-approve")
		byHand(tt.now)
		tf.contains(tf.run(NewProviderServer, config(tt.attribute), "plan"), "!Warning")
		tf.contains(tf.run(NewProviderServer, config(""), "plan"), warning, "1 to change")
		tf.contains(tf.run(NewProviderServer, config(""), "apply -auto-approve"), warning, "1 changed")
		byHand(tt.now)
		tf.contains(tf.run(NewProviderServer, config(""), "apply -auto-approve"), "!Warning", "1 changed")
		byHand(tt.now)
	}
}

func TestZeroIsSet(t *testing.T) {
	for _, tt := range []struct {
		resource, name string
		v              cty.Value
		want           bool
	}{
		{"routeros_ip_upnp", "show_dummy_rule", cty.False, true},                     // yes
		{"routeros_ip_upnp", "show_dummy_rule", cty.True, false},                     // no zero value
		{"routeros_ip_upnp", "allow_disable_external_interface", cty.False, false},   // no
		{"routeros_wifi_security", "ft", cty.False, true},                            // unset
		{"routeros_tool_netwatch", "ttl", cty.Zero, true},                            // unset
		{"routeros_queue_simple", "total_priority", cty.Zero, true},                  // 8
		{"routeros_queue_simple", "total_limit_at", cty.Zero, false},                 // 0
		{"routeros_routing_ospf_area", "no_summaries", cty.False, false},             // a flag
		{"routeros_capsman_datapath", "mtu", cty.Zero, false},                        // nothing clears it
		{"routeros_routing_id", "disabled", cty.False, false},                        // no
		{"routeros_interface_ethernet_switch", "cpu_flow_control", cty.False, false}, // assumed
		{"routeros_ip_firewall_nat", "same_not_by_dst", cty.False, false},            // the action does not have it
		{"routeros_ip_pool", "next_pool", cty.StringVal(""), false},                  // none
		{"routeros_wifi_security", "passphrase", cty.StringVal(""), false},           // unset
	} {
		l := newLeftOutTest(t, tt.resource)
		r := l.server.(*leftOutServer).resources[tt.resource]
		none := cty.ObjectVal(nullAttributes(l.ty))
		if got := r.zeroIsSet(tt.name, tt.v, none, none); got != tt.want {
			t.Errorf("%s of %s, %#v: %v, want %v", tt.name, tt.resource, tt.v, got, tt.want)
		}
	}
	// What no attribute has today: a default that nobody measured where an unset clears
	// it, and a number in MetaSetUnsetFields.
	assumedWays["/t075"], unsettableFields["/t075"] = map[string][]string{"unset": {"assumed"}}, []string{"assumed", "measured"}
	defer func() { delete(assumedWays, "/t075"); delete(unsettableFields, "/t075") }()
	number, flag := &schema.Schema{Type: schema.TypeInt, Optional: true}, &schema.Schema{Type: schema.TypeBool, Optional: true}
	r := leftOutResource{schema: map[string]*schema.Schema{MetaResourcePath: PropResourcePath("/t075"), MetaSetUnsetFields: PropSetUnsetFields("number", "flag"),
		"assumed": number, "measured": number, "number": number, "flag": flag}}
	none := cty.NullVal(cty.EmptyObject)
	for name, want := range map[string]bool{"assumed": false, "measured": true, "number": true} {
		if got := r.zeroIsSet(name, cty.Zero, none, none); got != want {
			t.Errorf("the 0 of %s: %v, want %v", name, got, want)
		}
	}
	if r.zeroIsSet("flag", cty.False, none, none) {
		t.Error("the false of a flag is a value")
	}
}

// A false or a 0 that somebody set, where the router has another value without it:
// the first apply clears it like any other. What the router leaves out is no false.
func TestFirstApplyFalse(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{})
	for _, tt := range []struct{ name, path, args, attribute, zero, field, onRouter, cleared string }{
		{"routeros_ip_dhcp_server", "/ip/dhcp-server", "name = \"a\"\n  interface = \"b\"", "conflict_detection", "false", "conflict-detection", "no", "yes"},
		{"routeros_routing_bgp_template", "/routing/bgp/template", "name = \"a\"\n  as = \"65000\"", "use_bfd", "false", "use-bfd", "no", ""},
		{"routeros_tool_netwatch", "/tool/netwatch", "host = \"192.0.2.1\"\n  type = \"icmp\"", "ttl", "0", "ttl", "0", ""},
	} {
		f.menus[tt.path], f.hides = nil, map[string]string{tt.field: "yes"}
		config := func(args string) string {
			return fmt.Sprintf("resource %q \"test\" {\n  %s\n  %s\n}\n", tt.name, tt.args, args)
		}
		zero := tt.attribute + " = " + tt.zero
		warning, removal := "cleared on the router: "+tt.attribute, "- "+zero+" -> null"
		onRouter := func(want string) {
			t.Helper()
			if got := f.menus[tt.path][0][tt.field]; got != want {
				t.Errorf("%s on the router is %q, want %q", tt.field, got, want)
			}
		}
		first := func(tf testTerraform) {
			t.Helper()
			tf.contains(tf.run(NewProviderServer, config(zero), "plan"), "!Warning", "!"+tt.attribute)
			tf.contains(tf.run(NewProviderServer, config(""), "apply -auto-approve"), warning, removal, "1 changed")
			onRouter(tt.cleared)
			tf.contains(tf.run(NewProviderServer, config(""), "plan"), "No changes", "!Warning")
			f.menus[tt.path][0].set(MikrotikItem{tt.field: tt.onRouter}) // By hand: not in the configuration.
			tf.contains(tf.run(NewProviderServer, config(""), "plan"), "No changes", "!Warning")
		}
		imported := func() testTerraform {
			tf := testTerraform{t, t.TempDir()}
			tf.run(NewProviderServer, config(""), "import "+tt.name+".test "+f.menus[tt.path][0][".id"])
			return tf
		}
		tf := testTerraform{t, t.TempDir()}
		tf.run(released, config(zero), "apply -auto-approve")
		onRouter(tt.onRouter)
		tf.contains(tf.run(released, config(""), "apply -auto-approve"), "0 changed") // The release does not see it.
		first(tf)
		first(imported())

		if delete(f.menus[tt.path][0], tt.field); tt.cleared != "" {
			f.menus[tt.path][0][tt.field] = tt.cleared
		}
		tf.contains(imported().run(NewProviderServer, config(""), "plan"), "No changes", "!Warning")
		f.menus[tt.path], tf = nil, testTerraform{t, t.TempDir()}
		tf.run(released, config(""), "apply -auto-approve")
		tf.contains(tf.run(NewProviderServer, config(""), "plan"), "No changes", "!Warning")
	}
}

// A new routing ID does not report disabled, and one that was cleared reports a
// false: that is no change for the next plan.
func TestReportedAfterClearing(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const path = "/routing/id"
	f := testFakeRouter(t, &lifecycleRun{})
	config := func(args string) string {
		return "resource \"routeros_routing_id\" \"test\" {\n  name = \"a\"\n  router_id = \"192.0.2.1\"\n  " + args + "\n}\n"
	}
	set := func(item MikrotikItem) { f.menus[path] = []MikrotikItem{item} }
	item := func(disabled string) MikrotikItem {
		item := MikrotikItem{".id": "*A1", "name": "a", "id": "192.0.2.1", "disabled": disabled}
		if disabled == "" {
			delete(item, "disabled")
		}
		return item
	}
	quiet := func(tf testTerraform, args string) {
		t.Helper()
		for _, command := range []string{"plan", "plan -refresh-only", "apply -auto-approve", "plan"} {
			tf.contains(tf.run(NewProviderServer, config(args), command), "No changes", "!Warning")
		}
	}
	onRouter := func(want string, reported bool) {
		t.Helper()
		if got, ok := f.menus[path][0]["disabled"]; got != want || ok != reported {
			t.Errorf("disabled on the router is %q (%v), want %q (%v)", got, ok, want, reported)
		}
	}
	const removal = "- disabled = true -> null"
	for i, by := range []func() tfprotov5.ProviderServer{NewProviderServer, released} {
		f.menus[path] = nil
		tf := testTerraform{t, t.TempDir()}
		tf.run(by, config(""), "apply -auto-approve")
		onRouter("", false)
		quiet(tf, "")
		f.menus[path][0]["disabled"] = "false" // RouterOS reports it from now on.
		if i == 0 {
			quiet(tf, "")
		} else { // Without a record, a refresh takes each value of the router into the state.
			tf.contains(tf.run(NewProviderServer, config(""), "plan"), "No changes", "!Warning")
			tf.contains(tf.run(NewProviderServer, config(""), "plan -refresh-only"), "+ disabled = false")
			tf.run(NewProviderServer, config(""), "apply -refresh-only -auto-approve")
			quiet(tf, "")
		}

		f.menus[path], tf = nil, testTerraform{t, t.TempDir()}
		tf.run(by, config("disabled = true"), "apply -auto-approve")
		tf.contains(tf.run(NewProviderServer, config(""), "apply -auto-approve"), removal, "1 changed")
		onRouter("no", true)
		quiet(tf, "")
	}
	for _, disabled := range []string{"", "false", "true"} {
		set(item(disabled))
		tf := testTerraform{t, t.TempDir()}
		tf.run(NewProviderServer, config(""), "import routeros_routing_id.test *A1")
		if disabled == "true" {
			tf.contains(tf.run(NewProviderServer, config(""), "apply -auto-approve"), removal, "cleared on the router: disabled", "1 changed")
			onRouter("no", true)
		} else { // Another change does not touch it.
			tf.contains(tf.run(NewProviderServer, config("comment = \"b\""), "apply -auto-approve"), "!Warning", "!- disabled = true", "1 changed")
			onRouter(disabled, disabled != "")
		}
		args := map[bool]string{false: "comment = \"b\""}[disabled == "true"]
		quiet(tf, args)
		f.menus[path][0]["disabled"] = "false"
		quiet(tf, args)
	}
}

// RouterOS has advertise by itself: a yes for a prefix length of 64, a no for any other,
// where it refuses a yes, and the whole update with it.
func TestFirstApplyAdvertise(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const path, own, other = "/ipv6/address", "2001:db8::1/64", "2001:db8::1/128"
	f := testFakeRouter(t, &lifecycleRun{})
	sent := []MikrotikItem{}
	f.broken = func(method, p string, item MikrotikItem) bool {
		if !strings.HasPrefix(p, path) || method != http.MethodPut && method != http.MethodPatch {
			return false
		}
		sent = append(sent, maps.Clone(item))
		address, ok := item["address"]
		if !ok {
			address = f.menus[path][0]["address"]
		}
		ends := strings.HasSuffix(address, "/64")
		clear(f.refuses)
		if refusal := "failure: cannot advertise address with prefix length not equal to 64 (use advertise=no)"; !ends {
			f.refuses["advertise=yes"] = refusal
			if _, sent := item["advertise"]; ok && !sent && method == http.MethodPatch && f.menus[path][0]["advertise"] == "yes" {
				f.refuses["address="+address] = refusal
			}
		}
		if _, ok := item["advertise"]; !ok && method == http.MethodPut {
			item["advertise"] = map[bool]string{true: "yes", false: "no"}[ends]
		}
		return false
	}
	config := func(address, args string) string {
		return fmt.Sprintf("resource \"routeros_ipv6_address\" \"test\" {\n  interface = \"a\"\n  address = %q\n  %s\n}\n", address, args)
	}
	onRouter := func(want string) {
		t.Helper()
		if got := f.menus[path][0]["advertise"]; got != want {
			t.Errorf("advertise on the router is %q, want %q", got, want)
		}
	}
	const off, warning = "advertise = false", "These protect the router or its clients, and are cleared: advertise"
	const removal = "- advertise = false -> null"
	for _, tt := range []struct{ address, cleared string }{{own, "yes"}, {other, "no"}} {
		start := func(args string, by func() tfprotov5.ProviderServer) testTerraform {
			f.menus[path] = nil
			tf := testTerraform{t, t.TempDir()}
			tf.run(by, config(tt.address, args), "apply -auto-approve")
			return tf
		}
		imported := func() testTerraform {
			tf := testTerraform{t, t.TempDir()}
			tf.run(NewProviderServer, config(tt.address, ""), "import routeros_ipv6_address.test "+f.menus[path][0][".id"])
			return tf
		}
		// Nobody set the no of a /128: neither the state of a release nor an import shows it.
		if tt.address == other {
			for _, tf := range []testTerraform{start("", released), imported()} {
				onRouter("no")
				tf.contains(tf.run(NewProviderServer, config(other, ""), "plan"), "No changes", "!Warning")
				sent = nil
				tf.contains(tf.run(NewProviderServer, config(other, "comment = \"b\""), "apply -auto-approve"), "!Warning", "1 changed")
				if len(sent) != 1 || slices.Contains(slices.Collect(maps.Keys(sent[0])), "advertise") {
					t.Errorf("sent %v", sent)
				}
				tf.contains(tf.run(NewProviderServer, config(other, "comment = \"b\""), "plan"), "No changes", "!Warning")
				delete(f.menus[path][0], "comment")
			}
		}
		// A configured one that is removed: by the first apply, and by a later one.
		start(off, released)
		tf := imported()
		out := tf.run(NewProviderServer, config(tt.address, ""), "apply -auto-approve")
		if tt.address == own {
			tf.contains(out, warning, removal, "1 changed")
		} else {
			tf.contains(out, "No changes", "!Warning")
		}
		onRouter(tt.cleared)
		tf = start(off, released)
		tf.run(NewProviderServer, config(tt.address, ""), "apply -auto-approve")
		onRouter(tt.cleared)
		for _, configured := range []string{off, "advertise = " + map[string]string{"yes": "true", "no": "false"}[tt.cleared]} {
			tf = start(configured, NewProviderServer)
			tf.contains(tf.run(NewProviderServer, config(tt.address, ""), "apply -auto-approve"), "!Warning", "1 changed")
			onRouter(tt.cleared)
			tf.contains(tf.run(NewProviderServer, config(tt.address, ""), "plan"), "No changes", "!Warning")
		}
	}
	// Together with another prefix length, with or without a line before.
	for _, tt := range []struct{ from, args, to, want, afterRelease string }{
		{own, "advertise = true", other, "no", "no"}, {own, off, other, "no", "no"},
		{other, off, own, "yes", "no"}, // The state of a release does not tell that it was configured.
		{own, "", other, "no", "no"}, {own, "", "2001:db8::1/127", "no", "no"}, {own, "", "2001:db8::1/56", "no", "no"},
		{own, "", "2001:db8::2/64", "yes", "yes"}, {other, "", own, "no", "no"}, // Nobody asked for a yes.
	} {
		for name, by := range map[string]func() tfprotov5.ProviderServer{"by this": NewProviderServer, "by a release": released} {
			f.menus[path] = nil
			tf := testTerraform{t, t.TempDir()}
			sent = nil
			tf.run(by, config(tt.from, tt.args), "apply -auto-approve")
			if _, ok := sent[0]["advertise"]; ok != (tt.args != "") {
				t.Errorf("%s with %q %s: created with %v", tt.from, tt.args, name, sent[0])
			}
			want := maps.Clone(f.menus[path][0])
			if want["address"], want["advertise"] = tt.to, tt.want; name == "by a release" {
				want["advertise"] = tt.afterRelease
			}
			tf.contains(tf.run(NewProviderServer, config(tt.to, ""), "apply -auto-approve"), "1 changed")
			if got := f.menus[path][0]; !maps.Equal(got, want) {
				t.Errorf("%s with %q %s to %s: the item is %v, want %v", tt.from, tt.args, name, tt.to, got, want)
			}
			tf.contains(tf.run(NewProviderServer, config(tt.to, ""), "plan"), "No changes", "!Warning")
		}
	}
}

// The SDK has the timeouts block in the private data, too. TestCertificateSignTerraform
// shows that it counts.
func TestRecordAndTimeouts(t *testing.T) {
	const minute = float64(time.Minute)
	private := func(b []byte) (create any, record []string, ok bool) {
		m, err := privateData(b)
		if err != nil {
			t.Fatal(err)
		}
		timeouts, _ := m[schema.TimeoutKey].(map[string]any)
		record, ok = configured(b)
		return timeouts[schema.TimeoutCreate], record, ok
	}
	if os.Getenv(envFakeProcess) == "" {
		// A resource with both, and a removal that only the record knows.
		l, veth := newLeftOutTest(t, "routeros_container"), cty.ListVal([]cty.Value{cty.StringVal("veth1")})
		state := map[string]cty.Value{"id": cty.StringVal("*1"), "interface": veth, "logging": cty.False, "hostname": cty.StringVal("a")}
		timeouts := nullAttributes(l.ty.AttributeType(schema.TimeoutsConfigKey))
		timeouts[schema.TimeoutCreate] = cty.StringVal("7m")
		state[schema.TimeoutsConfigKey] = cty.ObjectVal(timeouts)
		before, err := json.Marshal(map[string]any{schema.TimeoutKey: map[string]any{schema.TimeoutCreate: 7 * minute}, recordKey: []string{"hostname", "logging"}})
		if err != nil {
			t.Fatal(err)
		}
		resp := l.plan(state, map[string]cty.Value{"interface": veth, "hostname": cty.StringVal("a"),
			schema.TimeoutsConfigKey: cty.ObjectVal(timeouts)}, before)
		if hasError(resp.Diagnostics) || !l.value(resp.PlannedState, "logging").IsNull() {
			t.Errorf("logging is planned as %#v, want null: %s", l.value(resp.PlannedState, "logging"), diagText(resp.Diagnostics))
		}
		if create, record, _ := private(resp.PlannedPrivate); create != 7*minute || !slices.Equal(record, []string{"hostname"}) {
			t.Errorf("the plan has the timeout %v and the record %v", create, record)
		}
	}
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{})
	tf := testTerraform{t, t.TempDir()}
	inState := func(create float64, want bool) {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(tf.dir, "terraform.tfstate"))
		if err != nil {
			t.Fatal(err)
		}
		var state struct {
			Resources []struct{ Instances []struct{ Private []byte } }
		}
		if err := json.Unmarshal(b, &state); err != nil || len(state.Resources) != 1 {
			t.Fatalf("%v: %s", err, b)
		}
		got, record, ok := private(state.Resources[0].Instances[0].Private)
		if got != create*minute || ok != want {
			t.Errorf("the state has the timeout %v and the record %v (%v), want %v and %v", got, record, ok, create*minute, want)
		}
	}
	config := func(trusted, create string) string {
		return "resource \"routeros_system_certificate\" \"test\" {\n  name = \"a\"\n  common_name = \"a\"\n  trusted = " + trusted +
			"\n  timeouts {\n    create = \"" + create + "\"\n  }\n}\n"
	}
	tf.run(released, config("false", "7m"), "apply -auto-approve")
	inState(7, false)
	tf.contains(tf.run(NewProviderServer, config("false", "7m"), "plan"), "No changes", "!Warning")
	tf.contains(tf.run(NewProviderServer, config("true", "7m"), "apply -auto-approve"), "1 changed", "!Warning")
	inState(7, true)
	tf.contains(tf.run(NewProviderServer, config("true", "7m"), "plan"), "No changes")
	tf.contains(tf.run(NewProviderServer, config("false", "9m"), "apply -auto-approve"), "1 changed")
	inState(9, true)
	tf.contains(tf.run(NewProviderServer, config("false", "9m"), "plan"), "No changes")
	if n := len(f.menus["/certificate"]); n != 1 {
		t.Errorf("%d certificates on the router, want 1", n)
	}
}

// A first apply that fails, and one that finds out what the plan did not know.
func TestFirstApplyFails(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{})
	onRouter := func(path, field, want string) {
		t.Helper()
		f.mu.Lock()
		defer f.mu.Unlock()
		if got := f.menus[path][0][field]; got != want {
			t.Errorf("%s %s on the router is %q, want %q", path, field, got, want)
		}
	}
	tf := testTerraform{t, t.TempDir()}
	radius := func(args string) string {
		return "resource \"routeros_radius\" \"test\" {\n  address = \"192.0.2.1\"\n" + args + "}\n"
	}
	const warning = "Not in the configuration, and cleared on the router: domain"
	tf.run(released, radius("  domain = \"a\"\n"), "apply -auto-approve")
	f.refuses["domain"] = "invalid value for argument domain"
	tf.contains(tf.run(NewProviderServer, radius(""), "!apply -auto-approve"), "invalid value for argument domain")
	onRouter("/radius", "domain", "a")
	tf.contains(tf.run(NewProviderServer, radius(""), "plan"), warning) // Still no record.
	delete(f.refuses, "domain")
	tf.contains(tf.run(NewProviderServer, radius(""), "apply -auto-approve"), warning, "1 changed")
	onRouter("/radius", "domain", "")
	tf.contains(tf.run(NewProviderServer, radius(""), "plan"), "No changes", "!Warning")

	// A new empty value that was not written is not forgotten.
	f.menus["/radius"][0]["domain"] = "by hand"
	f.refuses["domain"] = "invalid value for argument domain"
	for range 2 {
		tf.contains(tf.run(NewProviderServer, radius("  domain = \"\"\n"), "!apply -auto-approve"), "invalid value for argument domain")
	}
	delete(f.refuses, "domain")
	tf.contains(tf.run(NewProviderServer, radius("  domain = \"\"\n"), "apply -auto-approve"), "1 changed")
	onRouter("/radius", "domain", "")
	tf.contains(tf.run(NewProviderServer, radius("  domain = \"\"\n"), "plan"), "No changes")

	// Nor is one for which the router reports nothing, as it has the default. And a
	// removal that failed is still one: the state stays a record.
	server := func(args string) string {
		return "resource \"routeros_ip_dhcp_server\" \"test\" {\n  name = \"a\"\n  interface = \"ether4\"\n" + args + "}\n"
	}
	const off, on = "  conflict_detection = false\n", "  conflict_detection = false\n  lease_script = \"a\"\n"
	tf = testTerraform{t, t.TempDir()}
	tf.run(NewProviderServer, server(""), "apply -auto-approve")
	f.refuses["conflict-detection=no"] = "failure: not now"
	for range 2 {
		tf.contains(tf.run(NewProviderServer, server(off), "!apply -auto-approve"), "failure: not now")
	}
	delete(f.refuses, "conflict-detection=no")
	tf.contains(tf.run(NewProviderServer, server(on), "apply -auto-approve"), "1 changed")
	onRouter("/ip/dhcp-server", "conflict-detection", "no")
	tf.contains(tf.run(NewProviderServer, server(on), "plan"), "No changes")
	f.refuses["lease-script"] = "failure: not now"
	for range 2 {
		tf.contains(tf.run(NewProviderServer, server(off), "!apply -auto-approve"), "failure: not now", "!Warning")
	}

	// The plan does not know the action, and the router needs reject-with for one of them.
	for i, action := range []string{"reject", "accept"} {
		tf = testTerraform{t, t.TempDir()}
		rule := func(value, args string) string {
			return "resource \"routeros_ip_firewall_filter\" \"test\" {\n  chain = \"input\"\n  action = " + value + "\n" + args + "}\n" +
				"resource \"terraform_data\" \"action\" {\n  input = \"" + action + "\"\n}\n"
		}
		tf.run(released, rule(`"reject"`, "  reject_with = \"icmp-admin-prohibited\"\n"), "apply -auto-approve -target=routeros_ip_firewall_filter.test")
		unknown := rule("terraform_data.action.output", "")
		tf.contains(tf.run(NewProviderServer, unknown, "apply -auto-approve"),
			`reject_with = "icmp-admin-prohibited" -> (known after apply)`, "Not in the configuration, and maybe cleared on the router: reject_with",
			"Whether the provider can clear reject_with depends", fmt.Sprintf("1 added, %d changed", i))
		onRouter("/ip/firewall/filter", "reject-with", "icmp-admin-prohibited") // This router keeps what nobody sends.
		tf.contains(tf.run(NewProviderServer, unknown, "plan"), "No changes", "!Warning")
		tf.run(NewProviderServer, unknown, "destroy -auto-approve")
	}
}

// Neither the warning nor the error has a value that Terraform hides: the
// provider does not learn that it comes from a sensitive variable.
func TestSensitiveVariableStaysHidden(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const secret = "lifecycle-Test-1"
	f := testFakeRouter(t, &lifecycleRun{})
	tf := testTerraform{t, t.TempDir()}
	record := func(args string) string {
		return "variable \"s\" {\n  type = string\n  sensitive = true\n  default = \"" + secret + "\"\n}\n" +
			"resource \"routeros_ip_dns_record\" \"test\" {\n  name = \"a\"\n  type = \"CNAME\"\n" + args + "}\n"
	}
	all := record("  cname = var.s\n  comment = var.s\n")
	tf.contains(tf.run(released, all, "apply -auto-approve"), "1 added", "!"+secret)
	// Terraform keeps the mark of the values in the state.
	const warning = "Not in the configuration, and cleared on the router: comment"
	for _, command := range []string{"plan", "apply -auto-approve"} {
		tf.contains(tf.run(NewProviderServer, record("  cname = var.s\n"), command), warning, "- comment = (sensitive value)", "!"+secret)
	}
	tf.contains(tf.run(NewProviderServer, all, "apply -auto-approve"), "1 changed", "!"+secret)
	for _, command := range []string{"!plan", "!apply -auto-approve"} {
		tf.contains(tf.run(NewProviderServer, record("  comment = var.s\n"), command), "cname cannot be removed from the configuration",
			"The router has a value for cname. It is not shown here", "it is cname in the menu /ip/dns/static", "!"+secret)
	}
	if got := f.menus["/ip/dns/static"][0]["cname"]; got != secret {
		t.Errorf("cname on the router is %q", got)
	}
}

// leftOutTest talks to the provider as Terraform does, without Terraform.
type leftOutTest struct {
	t      *testing.T
	server tfprotov5.ProviderServer
	name   string
	ty     cty.Type
}

func (l leftOutTest) object(values map[string]cty.Value) *tfprotov5.DynamicValue {
	l.t.Helper()
	attrs := nullAttributes(l.ty)
	maps.Copy(attrs, values)
	b, err := msgpack.Marshal(cty.ObjectVal(attrs), l.ty)
	if err != nil {
		l.t.Fatal(err)
	}
	return &tfprotov5.DynamicValue{MsgPack: b}
}

func (l leftOutTest) value(v *tfprotov5.DynamicValue, name string) cty.Value {
	l.t.Helper()
	object, err := msgpack.Unmarshal(v.MsgPack, l.ty)
	if err != nil {
		l.t.Fatal(err)
	}
	return object.GetAttr(name)
}

// plan plans config for a resource with the state.
func (l leftOutTest) plan(state, config map[string]cty.Value, private []byte) *tfprotov5.PlanResourceChangeResponse {
	l.t.Helper()
	proposed := maps.Clone(config)
	for name, v := range state {
		if _, ok := config[name]; !ok && l.computed(name) {
			proposed[name] = v
		}
	}
	resp, err := l.server.PlanResourceChange(l.t.Context(), &tfprotov5.PlanResourceChangeRequest{TypeName: l.name,
		PriorState: l.object(state), ProposedNewState: l.object(proposed), Config: l.object(config), PriorPrivate: private})
	if err != nil {
		l.t.Fatal(err)
	}
	return resp
}

func (l leftOutTest) computed(name string) bool {
	return name == "id" || testAccProvider.ResourcesMap[l.name].Schema[name].Computed
}

func newLeftOutTest(t *testing.T, name string) leftOutTest {
	return leftOutTest{t, providerServer(testAccProvider), name, testAccProvider.ResourcesMap[name].CoreConfigSchema().ImpliedType()}
}

func diagText(diags []*tfprotov5.Diagnostic) string {
	texts := []string{}
	for _, d := range diags {
		texts = append(texts, fmt.Sprintf("%s: %s\n%s", d.Severity, d.Summary, d.Detail))
	}
	return strings.Join(texts, "\n\n")
}

// What the first plan says of a state that is no record, and what it plans.
func TestFirstPlan(t *testing.T) {
	version := RouterOSVersion
	t.Cleanup(func() { RouterOSVersion = version })
	RouterOSVersion = "7.26"
	text, yes := cty.StringVal, cty.True
	type values = map[string]cty.Value
	none := cty.NullVal(cty.Bool)
	v6 := func(address string, advertise cty.Value, more ...any) values {
		v := values{"interface": text("a"), "address": text(address), "advertise": advertise}
		if len(more) > 0 {
			v[more[0].(string)] = more[1].(cty.Value)
		}
		return v
	}
	block := func(name string, v values) cty.Value { // of a BGP connection
		typ := testAccProvider.ResourcesMap["routeros_routing_bgp_connection"].CoreConfigSchema().ImpliedType().AttributeType(name).ElementType()
		attrs := nullAttributes(typ)
		maps.Copy(attrs, v)
		return cty.ListVal([]cty.Value{cty.ObjectVal(attrs)})
	}
	for name, tt := range map[string]struct {
		resource      string
		state, config values
		private       string
		want          string // the summaries, "" for none
		planned       values
		replaced      bool
	}{
		"nothing to clear": {resource: "routeros_ip_pool", state: values{"name": text("a")}, config: values{"name": text("a")}},
		"all names, in one": {resource: "routeros_ip_pool", state: values{"name": text("a"), "comment": text("b"), "next_pool": text("c")},
			config: values{"name": text("a")}, planned: values{"comment": cty.NullVal(cty.String)},
			want: "WARNING: Not in the configuration, and cleared on the router: comment, next_pool"},
		"a false is not shown": {resource: "routeros_ip_upnp", state: values{"allow_disable_external_interface": cty.False, "enabled": yes}, config: values{"enabled": yes},
			planned: values{"allow_disable_external_interface": cty.False}},
		"a false, and the default is yes": {resource: "routeros_ip_upnp", state: values{"show_dummy_rule": cty.False, "enabled": yes}, config: values{"enabled": yes},
			planned: values{"show_dummy_rule": cty.NullVal(cty.Bool)}, want: "WARNING: Not in the configuration, and cleared on the router: show_dummy_rule"},
		"a false that protects": {resource: "routeros_ipv6_address", state: v6("2001:db8::1/64", cty.False, "comment", text("b")),
			config: v6("2001:db8::1/64", none), planned: values{"advertise": none},
			want: "WARNING: Not in the configuration. These protect the router or its clients, and are cleared: advertise. Also cleared on the router: comment"},
		"a true, and only the false protects": {resource: "routeros_ipv6_address", state: v6("2001:db8::1/64", yes),
			config: v6("2001:db8::1/64", none), want: "WARNING: Not in the configuration, and cleared on the router: advertise"},
		// RouterOS has a false for a prefix length other than 64, and refuses a true.
		"a false of a /128": {resource: "routeros_ipv6_address", state: v6("2001:db8::1/128", cty.False), config: v6("2001:db8::1/128", none),
			planned: values{"advertise": cty.False}},
		"a false of a /128, and another change": {resource: "routeros_ipv6_address", state: v6("2001:db8::1/128", cty.False, "comment", text("b")),
			config: v6("2001:db8::1/128", none), planned: values{"advertise": none},
			want: "WARNING: Not in the configuration, and cleared on the router: comment"},
		"a false of a /127 that becomes a /64": {resource: "routeros_ipv6_address", state: v6("2001:db8::1/127", cty.False),
			config: v6("2001:db8::1/64", none), planned: values{"advertise": none}},
		"a false of a /64 that becomes a /128": {resource: "routeros_ipv6_address", state: v6("2001:db8::1/64", cty.False),
			config: v6("2001:db8::1/128", none), planned: values{"advertise": none}},
		"a true of a /64 that becomes a /128": {resource: "routeros_ipv6_address", state: v6("2001:db8::1/64", yes),
			config: v6("2001:db8::1/128", none), planned: values{"advertise": none}, want: "WARNING: Not in the configuration, and cleared on the router: advertise"},
		"a false of a /64, and the next address is not known": {resource: "routeros_ipv6_address", state: v6("2001:db8::1/64", cty.False),
			config: values{"interface": text("a"), "address": cty.UnknownVal(cty.String)}, planned: values{"advertise": cty.UnknownVal(cty.Bool)},
			want: "WARNING: Not in the configuration. These protect the router or its clients, and are cleared: advertise (maybe)"},
		"a true of a /64, and the next address is not known": {resource: "routeros_ipv6_address", state: v6("2001:db8::1/64", yes),
			config: values{"interface": text("a"), "address": cty.UnknownVal(cty.String)}, planned: values{"advertise": cty.UnknownVal(cty.Bool)},
			want: "WARNING: Not in the configuration, and maybe cleared on the router: advertise"},
		"a false of a /128, and the next address is not known": {resource: "routeros_ipv6_address", state: v6("2001:db8::1/128", cty.False),
			config: values{"interface": text("a"), "address": cty.UnknownVal(cty.String)}, planned: values{"advertise": cty.UnknownVal(cty.Bool)}},
		"a false, and the next address has no prefix length": {resource: "routeros_ipv6_address", state: v6("2001:db8::1/64", cty.False),
			config: v6("2001:db8::2", none), planned: values{"advertise": none}},
		"a true, and the next address has no prefix length": {resource: "routeros_ipv6_address", state: v6("2001:db8::1/64", yes),
			config: v6("2001:db8::2", none), planned: values{"advertise": none}, want: "WARNING: Not in the configuration, and kept on the router: advertise"},
		"a false of an address from a pool": {resource: "routeros_ipv6_address", state: v6("2001:db8::1/64", cty.False, "from_pool", text("p")),
			config: values{"interface": text("a"), "from_pool": text("p")}, planned: values{"advertise": none},
			want: "WARNING: Not in the configuration. These protect the router or its clients, and are cleared: advertise"},
		"a false of a /56 from a pool": {resource: "routeros_ipv6_address", state: v6("2001:db8::1/56", cty.False, "from_pool", text("p")),
			config: values{"interface": text("a"), "from_pool": text("p")}, planned: values{"advertise": cty.False}},
		"removed, and the address has no prefix length": {resource: "routeros_ipv6_address", state: v6("2001:db8::1/64", yes), private: `{"configured":["advertise"]}`,
			config: v6("2001:db8::2", none), want: "ERROR: advertise cannot be removed from the configuration"},
		"a false against logging in by MAC address": {resource: "routeros_ip_hotspot_user_profile", state: values{"name": text("a"), "add_mac_cookie": cty.False},
			config: values{"name": text("a")}, planned: values{"add_mac_cookie": none},
			want: "WARNING: Not in the configuration. These protect the router or its clients, and are cleared: add_mac_cookie"},
		"a false between clients": {resource: "routeros_capsman_access_list", state: values{"client_to_client_forwarding": cty.False},
			config: values{}, planned: values{"client_to_client_forwarding": none},
			want: "WARNING: Not in the configuration. These protect the router or its clients, and are cleared: client_to_client_forwarding"},
		"a false that DNS can need": {resource: "routeros_ip_dns_forwarders", state: values{"name": text("a"), "verify_doh_cert": cty.False},
			config: values{"name": text("a")}, planned: values{"verify_doh_cert": none},
			want: "WARNING: Not in the configuration. These protect the router or its clients, and are cleared: verify_doh_cert"},
		"a false to unset, and only the true protects": {resource: "routeros_wifi_datapath", state: values{"name": text("a"), "client_isolation": cty.False},
			config: values{"name": text("a")}, planned: values{"client_isolation": cty.NullVal(cty.Bool)},
			want: "WARNING: Not in the configuration, and cleared on the router: client_isolation"},
		"a false of a flag": {resource: "routeros_routing_ospf_area", state: values{"name": text("a"), "instance": text("b"), "no_summaries": cty.False},
			config: values{"name": text("a"), "instance": text("b")}},
		"a 0 to unset": {resource: "routeros_interface_ethernet_switch_rule",
			state:  values{"switch": text("a"), "ports": cty.SetVal([]cty.Value{text("b")}), "dscp": cty.Zero},
			config: values{"switch": text("a"), "ports": cty.SetVal([]cty.Value{text("b")})}, planned: values{"dscp": cty.NullVal(cty.Number)},
			want: "WARNING: Not in the configuration. These protect the router or its clients, and are cleared: dscp"},
		"a 0, and the default is another": {resource: "routeros_queue_simple", state: values{"name": text("a"), "total_priority": cty.Zero, "total_limit_at": cty.Zero},
			config: values{"name": text("a")}, planned: values{"total_priority": cty.NullVal(cty.Number)},
			want: "WARNING: Not in the configuration, and cleared on the router: total_priority"},
		"a 0 that cannot be cleared": {resource: "routeros_capsman_datapath", state: values{"name": text("a"), "mtu": cty.Zero},
			config: values{"name": text("a")}, planned: values{"mtu": cty.Zero}},
		"an empty text or list is not shown": {resource: "routeros_system_user",
			state: values{"name": text("a"), "group": text("read"), "comment": text(""), "address": cty.SetValEmpty(cty.String)}, config: values{"name": text("a"), "group": text("read")},
			planned: values{"comment": text(""), "address": cty.SetValEmpty(cty.String)}},
		"cannot be cleared": {resource: "routeros_capsman_datapath", state: values{"name": text("a"), "mtu": cty.NumberIntVal(1500)},
			config: values{"name": text("a")}, planned: values{"mtu": cty.NumberIntVal(1500)}},
		"needed": {resource: "routeros_ip_firewall_filter",
			state:  values{"chain": text("input"), "action": text("reject"), "reject_with": text("icmp-admin-prohibited")},
			config: values{"chain": text("input"), "action": text("reject")}, planned: values{"reject_with": text("icmp-admin-prohibited")}},
		"replaced for another reason": {resource: "routeros_ip_pool", state: values{"name": text("a"), "comment": text("b")},
			config: values{"name": text("c")}, planned: values{"comment": cty.NullVal(cty.String)}, replaced: true,
			want: "WARNING: Not in the configuration, and cleared on the router: comment"},
		"not replaced for what stays": {resource: "routeros_container", state: values{"interface": cty.ListVal([]cty.Value{text("veth1")}), "file": text("a.tar")},
			config: values{"interface": cty.ListVal([]cty.Value{text("veth1")})}, planned: values{"file": cty.NullVal(cty.String), "id": text("*1")},
			want: "WARNING: Not in the configuration, and kept on the router: file"},
		"a record, and replaced for what goes": {resource: "routeros_container", state: values{"interface": cty.ListVal([]cty.Value{text("veth1")}), "file": text("a.tar")},
			config: values{"interface": cty.ListVal([]cty.Value{text("veth1")})}, private: `{"configured":["file"]}`, replaced: true},
		// The apply takes them out of the state, and another resource can refer to them.
		"what stays, with a change": {resource: "routeros_ip_dhcp_server_network",
			state:  values{"address": text("192.0.2.0/24"), "dns_none": cty.False, "domain": text(""), "comment": text("a")},
			config: values{"address": text("192.0.2.0/24"), "comment": text("b")}, planned: values{"dns_none": cty.NullVal(cty.Bool), "domain": cty.NullVal(cty.String)}},
		"what stays, and maybe a change": {resource: "routeros_ip_dhcp_server_network",
			state:  values{"address": text("192.0.2.0/24"), "netmask": text("0"), "dns_none": cty.False, "comment": text("a")},
			config: values{"address": text("192.0.2.0/24"), "comment": cty.UnknownVal(cty.String)}, planned: values{"dns_none": cty.UnknownVal(cty.Bool)}},
		"what cannot be cleared, with a change": {resource: "routeros_capsman_datapath",
			state: values{"name": text("a"), "mtu": cty.NumberIntVal(1500)}, config: values{"name": text("a"), "comment": text("b")},
			planned: values{"mtu": cty.NullVal(cty.Number)},
			want:    "WARNING: Not in the configuration, and kept on the router: mtu"},
		"protection": {resource: "routeros_ip_hotspot_ip_binding",
			state:  values{"address": text("192.0.2.1"), "mac_address": text("02:00:00:00:00:01"), "type": text("bypassed"), "comment": text("a")},
			config: values{"address": text("192.0.2.1")}, planned: values{"mac_address": cty.NullVal(cty.String)},
			want: "WARNING: Not in the configuration. These protect the router or its clients, and are cleared: mac_address, type. Also cleared on the router: comment"},
		"blocks": {resource: "routeros_routing_bgp_connection",
			state: values{"name": text("a"), "input": block("input", values{"filter": text("in"), "accept_nlri": text("")}),
				"output": block("output", values{"filter_chain": text("out"), "network": text("n"), "keep_sent_attributes": cty.False}),
				"remote": block("remote", values{"address": text("192.0.2.1"), "port": cty.NumberIntVal(179), "ttl": cty.NumberIntVal(1)})},
			config: values{"name": text("a"), "remote": block("remote", values{"address": text("192.0.2.1")})},
			want: "WARNING: Not in the configuration. These protect the router or its clients, and are cleared: input.filter, output.filter_chain, remote.ttl. " +
				"Also cleared on the router: output.network"},
		"defaults": {resource: "routeros_snmp_community",
			state:  values{"name": text("a"), "security": text("private"), "authentication_protocol": text("SHA1"), "encryption_protocol": text("DES"), "comment": text("b")},
			config: values{"name": text("a")}, planned: values{"security": text("none"), "authentication_protocol": text("MD5")},
			want: "WARNING: Not in the configuration. These protect the router or its clients, and are set to a default of the provider: authentication_protocol, security. " +
				"Also cleared on the router: comment"},
		"a default, configured": {resource: "routeros_snmp_community", state: values{"name": text("a"), "security": text("private")},
			config: values{"name": text("a"), "security": text("none")}, planned: values{"security": text("none")}},
		"a default, and a record": {resource: "routeros_snmp_community", state: values{"name": text("a"), "security": text("private")},
			config: values{"name": text("a")}, private: `{"configured":["name"]}`, planned: values{"security": text("none")}},
		"a default, of a value that the state does not have": {resource: "routeros_snmp_community", state: values{"name": text("a")},
			config: values{"name": text("a")}, planned: values{"security": text("none")}},
		"a default that the plan does not set": {resource: "routeros_ppp_aaa", state: values{"interim_update": text("5m")},
			config: values{}, planned: values{"interim_update": text("5m")}},
		"a default, and nothing to clear in the resource": {resource: "routeros_interface_bridge_settings", state: values{"use_ip_firewall": yes},
			config: values{}, planned: values{"use_ip_firewall": cty.False},
			want: "WARNING: Not in the configuration. These protect the router or its clients, and are set to a default of the provider: use_ip_firewall"},
		"a default, and not of the router": {resource: "routeros_container", state: values{"interface": cty.ListVal([]cty.Value{text("veth1")}), "running": cty.False},
			config: values{"interface": cty.ListVal([]cty.Value{text("veth1")})}, planned: values{"running": yes}},
		"a default, and no attribute of a menu": {resource: "routeros_wireguard_keys", state: values{"number": cty.NumberIntVal(5)},
			config: values{}, planned: values{"number": cty.NumberIntVal(1)}, replaced: true},
		"a block with a default is gone": {resource: "routeros_routing_bgp_connection", state: values{"name": text("a"), "remote": block("remote", values{"port": cty.NumberIntVal(1790)})},
			config: values{"name": text("a")}, want: "WARNING: Not in the configuration, and cleared on the router: remote.port"},
		"a default of a DHCP lease": {resource: "routeros_ip_dhcp_server_lease", state: values{"address": text("192.0.2.1"), "mac_address": text("02:00:00:00:00:01"), "block_access": yes},
			config: values{"address": text("192.0.2.1"), "mac_address": text("02:00:00:00:00:01")}, planned: values{"block_access": cty.False},
			want: "WARNING: Not in the configuration. These protect the router or its clients, and are set to a default of the provider: block_access"},
		"a default of a rule": {resource: "routeros_ip_firewall_mangle", state: values{"chain": text("forward"), "action": text("accept"), "log": yes},
			config: values{"chain": text("forward"), "action": text("accept")}, planned: values{"log": cty.False},
			want: "WARNING: Not in the configuration, and set to a default of the provider: log"},
		"a default in a block, and no value of the router": {resource: "routeros_routing_bgp_connection",
			state:  values{"name": text("a"), "local": block("local", values{"role": text("ebgp"), "port": cty.Zero})},
			config: values{"name": text("a"), "local": block("local", values{"role": text("ebgp")})}},
		"a default in a block": {resource: "routeros_routing_bgp_connection",
			state:  values{"name": text("a"), "local": block("local", values{"role": text("ebgp"), "port": cty.NumberIntVal(1790)}), "listen": cty.False},
			config: values{"name": text("a"), "local": block("local", values{"role": text("ebgp")})}, planned: values{"listen": yes},
			want: "WARNING: Not in the configuration. These protect the router or its clients, and are set to a default of the provider: listen. " +
				"Also set to a default of the provider: local.port"},
		"always managed": {resource: "routeros_ip_route", state: values{"dst_address": text("192.0.2.0/24"), "blackhole": yes},
			config: values{"dst_address": text("192.0.2.0/24")}, planned: values{"blackhole": cty.NullVal(cty.Bool)},
			want: "WARNING: Not in the configuration. These protect the router or its clients, and are cleared: blackhole"},
		"a record, and a no that RouterOS does not change": {resource: "routeros_ip_ipsec_policy", state: values{"template": cty.False}, config: values{},
			private: `{"configured":["template"]}`, planned: values{"template": cty.NullVal(cty.Bool)}},
		"the router does not have it": {resource: "routeros_ip_firewall_filter",
			state:  values{"chain": text("input"), "action": text("accept"), "place_before": text("*2")},
			config: values{"chain": text("input"), "action": text("accept")}, planned: values{"place_before": cty.NullVal(cty.String)}, replaced: true},
		"the asterisks of an older release": {resource: "routeros_radius", state: values{"address": text("192.0.2.1"), "secret": text("*****")},
			config: values{"address": text("192.0.2.1")}, planned: values{"secret": cty.NullVal(cty.String)}},
		"a record": {resource: "routeros_ip_pool", state: values{"name": text("a"), "comment": text("b")}, config: values{"name": text("a")},
			private: `{"configured":["comment"]}`, planned: values{"comment": cty.NullVal(cty.String)}},
		"a record, and an error": {resource: "routeros_capsman_datapath", state: values{"name": text("a"), "mtu": cty.NumberIntVal(1500)},
			config: values{"name": text("a")}, private: `{"configured":["mtu"]}`, want: "ERROR: mtu cannot be removed from the configuration"},
		"a record, and an empty text that nothing clears": {resource: "routeros_capsman_datapath",
			state: values{"name": text("a"), "arp": text("")}, config: values{"name": text("a")},
			private: `{"configured":["arp"]}`, planned: values{"arp": cty.NullVal(cty.String)}},
		"a new false": {resource: "routeros_ip_upnp", state: values{}, config: values{"show_dummy_rule": cty.False},
			private: `{"configured":[]}`, planned: values{"show_dummy_rule": cty.False}},
		"a new false of what RouterOS has no longer": {resource: "routeros_ip_ssh_server", state: values{}, config: values{"allow_none_crypto": cty.False},
			private: `{"configured":[]}`, planned: values{"allow_none_crypto": cty.NullVal(cty.Bool)}},
		"what stays, and replaced for a value that is not known": {resource: "routeros_ip_pool", state: values{"name": text("a"), "comment": text("")},
			config: values{"name": cty.UnknownVal(cty.String)}, planned: values{"comment": cty.NullVal(cty.String)}, replaced: true},
		"a false that the router does not report": {resource: "routeros_ip_upnp", state: values{}, config: values{"show_dummy_rule": cty.False},
			private: `{"configured":["show_dummy_rule"]}`, planned: values{"show_dummy_rule": cty.NullVal(cty.Bool)}},
		"a new empty text, for which only a new item would do": {resource: "routeros_system_user_sshkeys",
			state: values{"user": text("a"), "key": text("b")}, config: values{"user": text("a"), "key": text("b"), "comment": text("")},
			private: `{"configured":[]}`, planned: values{"comment": cty.NullVal(cty.String)}},
		"a record that a release has refreshed": {resource: "routeros_capsman_datapath",
			state:  values{"name": text("a"), "comment": text("b"), "mtu": cty.NumberIntVal(1500)},
			config: values{"name": text("a")}, private: `{"configured":["comment"]}`, planned: values{"mtu": cty.NullVal(cty.Number)},
			want: "WARNING: Not in the configuration, and cleared on the router: comment; kept on the router: mtu"},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLeftOutTest(t, tt.resource)
			tt.state["id"] = text("*1")
			resp := l.plan(tt.state, tt.config, []byte(tt.private))
			summaries := []string{}
			for _, d := range resp.Diagnostics {
				summaries = append(summaries, fmt.Sprintf("%s: %s", d.Severity, d.Summary))
			}
			if got := strings.Join(summaries, "\n"); got != tt.want {
				t.Errorf("diagnostics %q, want %q", got, tt.want)
			}
			for name, want := range tt.planned {
				if got := l.value(resp.PlannedState, name); !got.RawEquals(want) {
					t.Errorf("%s is planned as %#v, want %#v", name, got, want)
				}
			}
			if got := len(resp.RequiresReplace) > 0; got != tt.replaced {
				t.Errorf("replaced: %v, want %v", got, tt.replaced)
			}
		})
	}
}

// An import has every value that the router reports, also an empty text or list, a
// false and a 0. The first plan says nothing about them, and the first apply takes
// them out of the state and does not send them.
func TestImportOfEmptyValues(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const path, address = "/ip/dhcp-server/network", "routeros_ip_dhcp_server_network.test"
	f := testFakeRouter(t, &lifecycleRun{})
	f.menus[path] = []MikrotikItem{{".id": "*A1", "address": "192.0.2.0/24", "comment": "a", "domain": "", "dns-server": ""}}
	sent := []MikrotikItem{}
	f.broken = func(method, _ string, item MikrotikItem) bool {
		if method != http.MethodGet {
			sent = append(sent, maps.Clone(item))
		}
		return false
	}
	config := func(comment string) string {
		return fmt.Sprintf("%s\nresource \"routeros_ip_dhcp_server_network\" \"test\" {\n  address = \"192.0.2.0/24\"\n  comment = %q\n}\n", providerConfig, comment)
	}
	action := func(a plancheck.ResourceActionType) resource.ConfigPlanChecks {
		return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, a)}}
	}
	testUnitTest(t, resource.TestCase{ProtoV5ProviderFactories: testAccProviderFactories, Steps: []resource.TestStep{
		{
			Config: config("a"), ResourceName: address, ImportState: true, ImportStateId: "*A1", ImportStatePersist: true,
			ImportStateCheck: func(states []*terraform.InstanceState) error {
				if v, ok := states[0].Attributes["domain"]; v != "" || !ok {
					return fmt.Errorf("the domain of the import is %q (%v)", v, ok)
				}
				return nil
			},
		},
		{Config: config("a"), ConfigPlanChecks: action(plancheck.ResourceActionNoop)},
		{Config: config("b"), ConfigPlanChecks: action(plancheck.ResourceActionUpdate), Check: func(s *terraform.State) error {
			for _, item := range sent {
				for _, field := range []string{"domain", "!domain", "dns-server", "!dns-server"} {
					if _, ok := item[field]; ok {
						return fmt.Errorf("%s was sent: %v", field, item)
					}
				}
			}
			if v, ok := s.RootModule().Resources[address].Primary.Attributes["domain"]; ok {
				return fmt.Errorf("the domain is %q in the state after an apply", v)
			}
			return nil
		}},
	}})
}

// The state of an older schema version is no record either, and the one of a
// record stays a record when the type of an attribute changes.
func TestFirstPlanAfterStateUpgrade(t *testing.T) {
	const name = "routeros_interface_lte" // apn_profiles was a string.
	for private, want := range map[string]string{
		"":                                  "WARNING: Not in the configuration, and cleared on the router: comment; kept on the router: band",
		`{"configured":["band","comment"]}`: "ERROR: band cannot be removed from the configuration",
	} {
		l := newLeftOutTest(t, name)
		upgraded, err := l.server.UpgradeResourceState(t.Context(), &tfprotov5.UpgradeResourceStateRequest{TypeName: name, Version: 0,
			RawState: &tfprotov5.RawState{JSON: []byte(`{"id": "lte1", "name": "lte1", "apn_profiles": "a,b", "band": [3, 7], "comment": "a"}`)}})
		if err != nil || len(upgraded.Diagnostics) > 0 {
			t.Fatal(err, diagText(upgraded.Diagnostics))
		}
		state, err := msgpack.Unmarshal(upgraded.UpgradedState.MsgPack, l.ty)
		if err != nil {
			t.Fatal(err)
		}
		if n := state.GetAttr("apn_profiles").LengthInt(); n != 2 {
			t.Fatalf("apn_profiles has %d values after the upgrade", n)
		}
		resp := l.plan(state.AsValueMap(), map[string]cty.Value{"name": cty.StringVal("lte1")}, []byte(private))
		if got := diagText(resp.Diagnostics); !strings.HasPrefix(got, want+"\n") || len(resp.Diagnostics) != 1 {
			t.Errorf("private data %s: %s\nwant %s", private, got, want)
		}
	}
}
