package routeros

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-plugin"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5/tf5server"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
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
	for _, args := range [][]string{{"init", "-no-color"}, append(strings.Fields(command), "-no-color")} {
		cmd := exec.CommandContext(ctx, "terraform", args...)
		cmd.Dir = tf.dir
		cmd.Env = append(os.Environ(), "TF_REATTACH_PROVIDERS="+string(reattach))
		b, err := cmd.CombinedOutput()
		if want := fails && args[0] != "init"; (err != nil) != want {
			tf.t.Fatalf("terraform %s: %v\n%s", strings.Join(args, " "), err, b)
		} else if args[0] != "init" {
			return string(b)
		}
	}
	return ""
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

// released is the provider without the record, as before.
func released() tfprotov5.ProviderServer { return schema.NewGRPCProviderServer(Provider()) }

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
	onRouter := func(want MikrotikItem) {
		t.Helper()
		f.mu.Lock()
		defer f.mu.Unlock()
		got := f.menus[path][0]
		for field, v := range want {
			if got[field] != v {
				t.Errorf("%s on the router is %q, want %q", field, got[field], v)
			}
		}
	}
	f.menus[path][0].set(MikrotikItem{"comment": "by hand", "band": "3,7", "pin": pin})
	before := MikrotikItem{"comment": "by hand", "band": "3,7", "pin": pin}

	tf := testTerraform{t, t.TempDir()}
	contains := func(out string, want ...string) {
		t.Helper()
		tf.contains(out, append(want, "!"+pin)...)
	}
	modem := func(args string) string {
		return "resource \"routeros_interface_lte\" \"test\" {\n  name = \"lte1\"\n" + args + "}\n"
	}
	const warning = "Not in the configuration, and cleared on the router: comment"

	tf.run(released, modem(""), "apply -auto-approve")
	onRouter(before)
	contains(tf.run(NewProviderServer, modem(""), "plan"), warning, `comment = "by hand"`, `- comment = "by hand" -> null`,
		"The provider cannot clear band, pin.", "!band = ", "Plan: 0 to add, 1 to change")
	contains(tf.run(NewProviderServer, modem(""), "plan -refresh-only"), "No changes", "!Warning")
	contains(tf.run(NewProviderServer, modem("  comment = \"by hand\"\n"), "plan"), "No changes", "!Warning")
	contains(tf.run(NewProviderServer, modem(""), "destroy -auto-approve"), "Destroy complete! Resources: 1 destroyed.")
	onRouter(before)

	tf.run(released, modem(""), "apply -auto-approve")
	contains(tf.run(NewProviderServer, modem(""), "apply -auto-approve"), "1 changed")
	after := MikrotikItem{"comment": "", "band": "3,7", "pin": pin}
	onRouter(after)
	contains(tf.run(NewProviderServer, modem(""), "plan"), "No changes", "!Warning")
	f.menus[path][0].set(before) // By hand, again: not in the configuration.
	contains(tf.run(NewProviderServer, modem(""), "plan"), "No changes", "!Warning")
	contains(tf.run(NewProviderServer, modem(""), "plan -refresh-only"), "No changes", "!Warning")

	// Back to the release, which writes the values of the router into the state again.
	contains(tf.run(released, modem(""), "apply -auto-approve"), "1 changed")
	f.menus[path][0].set(before)
	tf.run(released, modem(""), "apply -refresh-only -auto-approve")
	contains(tf.run(NewProviderServer, modem(""), "plan"), warning, "The provider cannot clear band, pin.", "!Error")
	contains(tf.run(NewProviderServer, modem("  band = [3]\n"), "apply -auto-approve"), warning)
	contains(tf.run(NewProviderServer, modem(""), "!plan"), "!Warning", "band cannot be removed from the configuration", "The router has band = [3].")
	contains(tf.run(NewProviderServer, modem(""), "!destroy -auto-approve"), "band cannot be removed", "terraform destroy -refresh=false")
	contains(tf.run(NewProviderServer, modem(""), "destroy -auto-approve -refresh=false"), "Destroy complete!")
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
			`reject_with = "icmp-admin-prohibited" -> (known after apply)`, fmt.Sprintf("1 added, %d changed", i))
		onRouter("/ip/firewall/filter", "reject-with", "icmp-admin-prohibited") // This router keeps what nobody sends.
		tf.contains(tf.run(NewProviderServer, unknown, "plan"), "No changes", "!Warning")
		tf.run(NewProviderServer, unknown, "destroy -auto-approve")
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
		"a false is not shown": {resource: "routeros_ip_upnp", state: values{"show_dummy_rule": cty.False, "enabled": yes}, config: values{"enabled": yes},
			planned: values{"show_dummy_rule": cty.False}},
		"cannot be cleared": {resource: "routeros_capsman_datapath", state: values{"name": text("a"), "mtu": cty.NumberIntVal(1500)},
			config: values{"name": text("a")}, planned: values{"mtu": cty.NumberIntVal(1500)}},
		"needed": {resource: "routeros_ip_firewall_filter",
			state:  values{"chain": text("input"), "action": text("reject"), "reject_with": text("icmp-admin-prohibited")},
			config: values{"chain": text("input"), "action": text("reject")}, planned: values{"reject_with": text("icmp-admin-prohibited")}},
		"replaced for another reason": {resource: "routeros_ip_pool", state: values{"name": text("a"), "comment": text("b")},
			config: values{"name": text("c")}, planned: values{"comment": cty.NullVal(cty.String)}, replaced: true,
			want: "WARNING: Not in the configuration, and cleared on the router: comment"},
		"not replaced for what stays": {resource: "routeros_container", state: values{"interface": cty.ListVal([]cty.Value{text("veth1")}), "file": text("a.tar")},
			config: values{"interface": cty.ListVal([]cty.Value{text("veth1")})}, planned: values{"file": text("a.tar"), "id": text("*1")}},
		"the router does not have it": {resource: "routeros_ip_firewall_filter",
			state:  values{"chain": text("input"), "action": text("accept"), "place_before": text("*2")},
			config: values{"chain": text("input"), "action": text("accept")}, planned: values{"place_before": cty.NullVal(cty.String)}, replaced: true},
		"the asterisks of an older release": {resource: "routeros_radius", state: values{"address": text("192.0.2.1"), "secret": text("*****")},
			config: values{"address": text("192.0.2.1")}, planned: values{"secret": cty.NullVal(cty.String)}},
		"a record": {resource: "routeros_ip_pool", state: values{"name": text("a"), "comment": text("b")}, config: values{"name": text("a")},
			private: `{"configured":["comment"]}`, planned: values{"comment": cty.NullVal(cty.String)}},
		"a record, and an error": {resource: "routeros_capsman_datapath", state: values{"name": text("a"), "mtu": cty.NumberIntVal(1500)},
			config: values{"name": text("a")}, private: `{"configured":["mtu"]}`, want: "ERROR: mtu cannot be removed from the configuration"},
		"a record that a release has refreshed": {resource: "routeros_capsman_datapath",
			state:  values{"name": text("a"), "comment": text("b"), "mtu": cty.NumberIntVal(1500)},
			config: values{"name": text("a")}, private: `{"configured":["comment"]}`, planned: values{"mtu": cty.NumberIntVal(1500)},
			want: "WARNING: Not in the configuration, and cleared on the router: comment"},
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

// The warning has the names of secrets, and no value of one.
func TestFirstPlanHidesSecrets(t *testing.T) {
	version := RouterOSVersion
	t.Cleanup(func() { RouterOSVersion = version })
	RouterOSVersion = "7.26"
	const secret = "lifecycle-Test-1"
	tested := 0
	for name, r := range testAccProvider.ResourcesMap {
		if _, ok := r.Schema[MetaResourcePath]; !ok {
			continue
		}
		l := leftOutResource{r.CoreConfigSchema().ImpliedType(), shownWhenLeftOut(r.Schema), r.Schema}
		removed := removedValues{}
		for _, attribute := range l.names {
			if r.Schema[attribute].Sensitive && l.stateType.AttributeType(attribute) == cty.String {
				removed[attribute] = cty.StringVal(secret)
			}
		}
		if len(removed) == 0 {
			continue
		}
		tested += len(removed)
		text := diagText([]*tfprotov5.Diagnostic{l.firstApplyWarning(removed, nil, false)})
		for attribute := range removed {
			if strings.Contains(text, secret) || !strings.Contains(text, attribute+" (its value is not shown here)") {
				t.Errorf("%s.%s:\n%s", name, attribute, text)
			}
		}
	}
	if tested < 20 {
		t.Errorf("only %d secrets", tested)
	}
}

// The state of an older schema version is no record either, and the one of a
// record stays a record when the type of an attribute changes.
func TestFirstPlanAfterStateUpgrade(t *testing.T) {
	const name = "routeros_interface_lte" // apn_profiles was a string.
	for private, want := range map[string]string{
		"":                                  "WARNING: Not in the configuration, and cleared on the router: comment",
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
