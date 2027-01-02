package routeros

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// A line that was in the configuration and is removed from it sets the attribute to what a
// new item has, and the plan shows it. What only the router has stays, and so does what
// nobody has measured.
func TestRemovedLines(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{})
	const bridges, ports = "/interface/bridge", "/interface/bridge/port"
	config := func(bridge, port string) string {
		return fmt.Sprintf(`
resource "routeros_interface_bridge" "test" {
  name = "lan"
  %s
}
resource "routeros_interface_bridge_port" "test" {
  bridge    = routeros_interface_bridge.test.name
  interface = "ether2"
  %s
}
`, bridge, port)
	}
	tf := newTerraformCLI(t)
	const bridge, port = "routeros_interface_bridge.test", "routeros_interface_bridge_port.test"
	onRouter := func(path string, want MikrotikItem) {
		t.Helper()
		f.mu.Lock()
		defer f.mu.Unlock()
		for field, value := range want {
			if got := f.menus[path][0][field]; got != value {
				t.Errorf("%s of %s is %q, want %q", field, path, got, value)
			}
		}
	}
	byHand := func(path string, set MikrotikItem) {
		f.mu.Lock()
		defer f.mu.Unlock()
		for field, value := range set {
			f.menus[path][0][field] = value
		}
	}
	full := config("arp = \"disabled\"\n  priority = \"0x1000\"\n  ageing_time = \"10m\"\n  mtu = \"1400\"\n  vlan_filtering = true\n  fast_forward = false\n  dhcpv6_snooping = true\n  ra_guard = false",
		"pvid = 20\n  path_cost = \"10\"\n  internal_path_cost = 12\n  learn = \"no\"\n  trusted_ra = true")
	tf.apply(full).does("create "+bridge, "create "+port)
	tf.plan(full).does()
	left := config("", "")
	goes := tf.plan(left).does("update "+bridge, "update "+port).quiet().changes(bridge, planned{"arp": {"disabled", "enabled"}, "priority": {"0x1000", "0x8000"}, "ageing_time": {"10m", "5m"},
		"vlan_filtering": {true, false}, "fast_forward": {false, true}, "dhcpv6_snooping": {true, false}})
	goes.changes(port, planned{"pvid": {20, 1}, "path_cost": {"10", nil}, "internal_path_cost": {12, nil}, "learn": {"no", "auto"}, "trusted_ra": {true, false}})
	tf.apply(left).does("update "+bridge, "update "+port)
	onRouter(bridges, MikrotikItem{"arp": "enabled", "priority": "0x8000", "ageing-time": "5m", "mtu": "1400",
		"vlan-filtering": "no", "fast-forward": "yes", "dhcpv6-snooping": "no"})
	onRouter(ports, MikrotikItem{"pvid": "1", "learn": "auto", "path-cost": "", "internal-path-cost": "", "trusted-ra": "no"})
	tf.plan(left).does()

	// What somebody sets by hand after that, or never was in the configuration, stays.
	byHand(bridges, MikrotikItem{"arp": "proxy-arp", "vlan-filtering": "yes"})
	byHand(ports, MikrotikItem{"pvid": "30", "path-cost": "40"})
	tf.plan(left).does()
	commented := config("comment = \"a\"", "comment = \"a\"")
	tf.plan(commented).changes(bridge, planned{"comment": {nil, "a"}}).changes(port, planned{"comment": {nil, "a"}})
	tf.apply(commented).does("update "+bridge, "update "+port)
	onRouter(bridges, MikrotikItem{"arp": "proxy-arp", "vlan-filtering": "yes"})
	onRouter(ports, MikrotikItem{"pvid": "30", "path-cost": "40"})

	// A bool that somebody has switched since stays, and a text that somebody has changed goes.
	tf.apply(full).does("update "+bridge, "update "+port)
	byHand(bridges, MikrotikItem{"ra-guard": "yes", "arp": "reply-only"})
	tf.plan(config("ageing_time = \"10m\"", "path_cost = \"10\"")).includes(bridge, planned{"arp": {"reply-only", "enabled"}, "ra_guard": {}})

	// The same value in another form is no change.
	tf.apply(full)
	byHand(bridges, MikrotikItem{"ageing-time": "300s", "priority": "0x8000", "arp": "enabled"})
	tf.plan(left).includes(bridge, planned{"ageing_time": {}, "priority": {}, "arp": {}, "vlan_filtering": {true, false}})

	// The router refuses it: the next plan has it again.
	tf.apply(full)
	f.mu.Lock()
	f.refuses["pvid=1"] = "not now"
	f.mu.Unlock()
	tf.applyFails(left).refuses(port, "not now")
	f.mu.Lock()
	delete(f.refuses, "pvid=1")
	f.mu.Unlock()
	tf.plan(left).does("update "+port).includes(port, planned{"pvid": {20, 1}, "path_cost": {"10", nil}})
	tf.apply(left).does("update " + port)
	onRouter(ports, MikrotikItem{"pvid": "1", "path-cost": ""})

	// ignore_changes leaves it.
	tf.apply(full)
	tf.plan(config("lifecycle { ignore_changes = all }", "lifecycle { ignore_changes = all }")).does()

	// Nobody knows whether an import, or a state of an older release, had the line.
	tf.stateRm(bridge)
	f.mu.Lock()
	id := f.menus[bridges][0][".id"]
	f.mu.Unlock()
	tf.imports(left, bridge, id)
	tf.plan(left).includes(bridge, planned{"arp": {}, "vlan_filtering": {}})
}

// A router that went back to an older release does not know the newer attributes any more, and refuses the whole update for
// one of them. The value in the state is from before.
func TestRemovedLineAfterDowngrade(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{})
	config := func(lines string) string {
		return fmt.Sprintf("resource \"routeros_interface_bridge_port\" \"test\" {\n  bridge    = \"lan\"\n  interface = \"ether2\"\n  %s\n}\n", lines)
	}
	tf, test := newTerraformCLI(t), "routeros_interface_bridge_port.test"
	newer := "trusted_arp = true"
	tf.apply(config(newer + "\n  pvid = 20")).does("create " + test)
	tf.plan(config("")).changes(test, planned{"trusted_arp": {true, false}, "pvid": {20, 1}})
	f.mu.Lock()
	f.version = "7.24.8"
	delete(f.menus["/interface/bridge/port"][0], "trusted-arp")
	f.refuses["trusted-arp=no"] = "unknown parameter trusted-arp"
	f.mu.Unlock()
	tf.plan(config("")).changes(test, planned{"pvid": {20, 1}})
	tf.apply(config("")).does("update " + test)
	tf.plan(config("")).does()
	// Back on the newer release, the router has the value again, and the line is still gone.
	f.mu.Lock()
	f.version = "7.25.3"
	f.menus["/interface/bridge/port"][0]["trusted-arp"] = "yes"
	delete(f.refuses, "trusted-arp=no")
	f.mu.Unlock()
	tf.plan(config("")).changes(test, planned{"trusted_arp": {true, false}})
	tf.apply(config("")).does("update " + test)
	tf.plan(config("")).does()
}

// A removed line with an empty text takes nothing away, so there is no change to plan.
func TestRemovedLineWithEmptyText(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	testFakeRouter(t, &lifecycleRun{})
	tf := newTerraformCLI(t)
	const gre, netwatch = "routeros_interface_gre.test", "routeros_tool_netwatch.test"
	config := func(gre, netwatch string) string {
		return fmt.Sprintf(`
resource "routeros_interface_gre" "test" {
  name            = "branch"
  remote_address  = "192.0.2.1"
  allow_fast_path = false
  %s
}
resource "routeros_tool_netwatch" "test" {
  host = "192.0.2.1"
  type = "https-get"
  %s
}
`, gre, netwatch)
	}
	tf.apply(config(`ipsec_secret = ""`, `certificate = ""`)).does("create "+gre, "create "+netwatch)
	tf.plan(config("", "")).does()
	tf.apply(config(`ipsec_secret = "a-secret"`, `certificate = "a"`)).does("update "+gre, "update "+netwatch)
	tf.plan(config("", "")).does("update "+gre, "update "+netwatch).
		changes(gre, planned{"ipsec_secret": {"a-secret", nil}}).changes(netwatch, planned{"certificate": {"a", nil}})
}

// An apply that wrote and got no answer does not know what the router has. The next refresh does.
func TestRemovedLineAfterNoAnswer(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{})
	const menu = "/interface/bridge/port"
	config := func(lines string) string {
		return fmt.Sprintf("resource \"routeros_interface_bridge_port\" \"test\" {\n  bridge    = \"lan\"\n  interface = \"ether2\"\n  %s\n}\n", lines)
	}
	tf, test := newTerraformCLI(t), "routeros_interface_bridge_port.test"
	// write changes what the router does with the next writes.
	write := func(takes, answers bool) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.refuses = map[string]string{}
		for _, value := range []string{"pvid=20", "pvid=1"} {
			if !answers {
				f.refuses[value] = "no answer"
			}
		}
		f.broken = func(method, path string, sent MikrotikItem) bool {
			if takes && !answers && method == http.MethodPatch {
				f.menus[menu][0].set(sent)
			}
			return false
		}
	}
	byHand := func(pvid string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.menus[menu][0]["pvid"] = pvid
	}
	tf.apply(config("")).does("create " + test)
	byHand("1")

	write(true, false)
	tf.applyFails(config("pvid = 20")).refuses(test, "no answer")
	tf.plan(config("pvid = 20")).does()
	write(true, true)
	tf.plan(config("")).changes(test, planned{"pvid": {20, 1}}) // The line was there, and the router had taken it.

	write(true, false)
	tf.applyFails(config("")).refuses(test, "no answer")
	write(true, true)
	tf.refresh(config(""))
	byHand("30")
	tf.plan(config("")).does() // The line was gone, and somebody has set this since.

	byHand("1")
	write(false, false)
	tf.applyFails(config("pvid = 20")).refuses(test, "no answer")
	write(true, true)
	tf.refresh(config(""))
	byHand("20")
	tf.plan(config("")).does() // The router had not taken it.

	byHand("30")
	ignored := "pvid = 20\n  lifecycle { ignore_changes = [pvid] }\n  "
	tf.plan(config(ignored)).does()
	f.mu.Lock()
	f.refuses = map[string]string{"comment=a": "no answer"}
	f.mu.Unlock()
	tf.applyFails(config(ignored+"comment = \"a\"")).refuses(test, "no answer")
	write(true, true)
	tf.refresh(config(""))
	tf.plan(config("")).changes(test, planned{"comment": {"", nil}}) // The provider never wrote the line with pvid.
}

// What an apply without an answer writes down is in clear text in the state, and no secret is in there.
func TestNoSecretAfterNoAnswer(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{})
	tf, test := newTerraformCLI(t).hiding("a-secret"), "routeros_interface_gre.test"
	config := func(lines string) string {
		return "resource \"routeros_interface_gre\" \"test\" {\n  name = \"branch\"\n  remote_address = \"192.0.2.1\"\n  allow_fast_path = false\n  " + lines + "\n}\n"
	}
	tf.apply(config("")).does("create " + test)
	f.mu.Lock()
	f.refuses = map[string]string{"ipsec-secret=a-secret": "no answer"}
	f.mu.Unlock()
	both := config("ipsec_secret = \"a-secret\"\n  dont_fragment = \"inherit\"")
	tf.plan(both).changes(test, planned{"ipsec_secret": {nil, "a-secret"}, "dont_fragment": {nil, "inherit"}})
	tf.applyFails(both).refuses(test, "no answer")
	b, err := os.ReadFile(tf.stateFile())
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Resources []struct{ Instances []struct{ Private []byte } }
	}
	if err := json.Unmarshal(b, &state); err != nil {
		t.Fatal(err)
	}
	private := string(state.Resources[0].Instances[0].Private)
	if !strings.Contains(private, unreadKey) || !strings.Contains(private, "dont_fragment") || strings.Contains(private, "a-secret") {
		t.Errorf("want dont_fragment in %s, and no secret: %s", unreadKey, private)
	}
}

// What the plan does not set back although the line was removed.
func TestResetLeaves(t *testing.T) {
	texts, bools := &schema.Schema{Type: schema.TypeString, Optional: true}, &schema.Schema{Type: schema.TypeBool, Optional: true}
	r := leftOutResource{schema: map[string]*schema.Schema{MetaResourcePath: PropResourcePath("/a"), "text": texts, "switch": bools},
		stateType: cty.Object(map[string]cty.Type{"text": cty.String, "switch": cty.Bool}),
		resets:    map[string]cty.Value{"text": cty.StringVal("default"), "switch": cty.False}}
	config := cty.ObjectVal(map[string]cty.Value{"text": cty.NullVal(cty.String), "switch": cty.NullVal(cty.Bool)})
	private := []byte(`{"configured_hidden":{"text":null,"switch":true}}`)
	for name, tt := range map[string]struct {
		private []byte
		text    cty.Value
		on      cty.Value
		want    []string
	}{
		"both":                           {private, cty.StringVal("a"), cty.True, []string{"switch", "text"}},
		"no record":                      {nil, cty.StringVal("a"), cty.True, nil},
		"the asterisks of a secret":      {private, cty.StringVal("*****"), cty.True, []string{"switch"}},
		"switched since":                 {[]byte(`{"configured_hidden":{"text":null,"switch":false}}`), cty.StringVal("a"), cty.True, []string{"text"}},
		"a switch without its value":     {[]byte(`{"configured_hidden":{"switch":null}}`), cty.StringVal("a"), cty.True, nil},
		"what a new item has, and no on": {private, cty.StringVal("default"), cty.NullVal(cty.Bool), nil},
	} {
		prior := cty.ObjectVal(map[string]cty.Value{"text": tt.text, "switch": tt.on})
		if got := slices.Sorted(maps.Keys(r.reset(tt.private, prior, config))); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %v, want %v", name, got, tt.want)
		}
	}
}

// What goes back to no value is not planned where there is none: Terraform would show a change without saying which.
func TestResetOfNone(t *testing.T) {
	list := &schema.Schema{Type: schema.TypeList, Optional: true, Elem: &schema.Schema{Type: schema.TypeString}}
	types := map[string]cty.Type{"text": cty.String, "list": cty.List(cty.String), "number": cty.Number, "word": cty.String, "words": cty.List(cty.String)}
	r := leftOutResource{schema: map[string]*schema.Schema{MetaResourcePath: PropResourcePath("/a"), "list": list,
		"text": {Type: schema.TypeString, Optional: true}, "number": {Type: schema.TypeInt, Optional: true},
		"word": {Type: schema.TypeString, Optional: true}, "words": list}, stateType: cty.Object(types), resets: map[string]cty.Value{}}
	for name, typ := range types {
		r.resets[name] = cty.NullVal(typ)
	}
	config, private := cty.ObjectVal(maps.Clone(r.resets)), []byte(`{"configured_hidden":{"text":null,"list":null,"number":null,"word":null,"words":null}}`)
	r.resets["word"], r.resets["words"] = cty.StringVal("auto"), cty.ListVal([]cty.Value{cty.StringVal("a")}) // An empty one is no new item there.
	for _, tt := range []struct {
		text, list, number cty.Value
		want               []string
	}{
		{cty.StringVal(""), cty.ListValEmpty(cty.String), cty.Zero, []string{"number", "word", "words"}},
		{cty.StringVal("a"), cty.ListVal([]cty.Value{cty.StringVal("a")}), cty.NumberIntVal(1), []string{"list", "number", "text", "word"}},
	} {
		prior := cty.ObjectVal(map[string]cty.Value{"text": tt.text, "list": tt.list, "number": tt.number, "word": tt.text, "words": tt.list})
		if got := slices.Sorted(maps.Keys(r.reset(private, prior, config))); !slices.Equal(got, tt.want) {
			t.Errorf("%#v: %v, want %v", prior, got, tt.want)
		}
	}
}

// A line that has another name now is not removed.
func TestResetOfRenamed(t *testing.T) {
	texts := func(conflict string) *schema.Schema {
		return &schema.Schema{Type: schema.TypeString, Optional: true, Computed: true, ConflictsWith: []string{conflict, "output.0.other"}}
	}
	r := leftOutResource{schema: map[string]*schema.Schema{MetaResourcePath: PropResourcePath("/a"), "old": texts("new"), "new": texts("old")},
		stateType: cty.Object(map[string]cty.Type{"old": cty.String, "new": cty.String}),
		resets:    map[string]cty.Value{"old": cty.StringVal("default"), "new": cty.StringVal("default")}}
	object := func(before, now cty.Value) cty.Value {
		return cty.ObjectVal(map[string]cty.Value{"old": before, "new": now})
	}
	private, a, null := []byte(`{"configured_hidden":{"old":null}}`), cty.StringVal("a"), cty.NullVal(cty.String)
	if got := r.reset(private, object(a, a), object(null, a)); len(got) != 0 {
		t.Errorf("renamed: %v", got)
	}
	if got := r.reset(private, object(a, a), object(null, null)); len(got) != 1 || got["old"].IsNull() {
		t.Errorf("removed: %v", got)
	}
}

// Each value of the table is one that the attribute takes and the state can have.
func TestNewValues(t *testing.T) {
	paths := map[string]map[string]*schema.Schema{}
	for _, r := range Provider().ResourcesMap {
		if path, ok := r.Schema[MetaResourcePath]; ok {
			paths[path.Default.(string)] = r.Schema
		}
	}
	seen := 0
	for path, values := range generatedNewValues {
		s := paths[path]
		fields := attributeFields(s)
		for value, of := range values {
			for _, field := range of {
				names := []string{}
				for name, f := range fields {
					if f == field && slices.Contains(hiddenWhenLeftOut(s), name) {
						names = append(names, name)
					}
				}
				if len(names) != 1 {
					t.Errorf("%s: %s is that of %v, want one attribute whose removal a plan hides", path, field, names)
					continue
				}
				seen++
				attr := s[names[0]]
				v, ok := resetsOf(s)[names[0]]
				if !ok {
					t.Errorf("%s: a removed %s is not set to %q: it is no value of the type, or a default, or replaces the item", path, names[0], value)
					continue
				}
				if v.IsNull() {
					if c := clearingOf(s, names[0], cty.NullVal(cty.DynamicPseudoType)); c.key == "" || c.refused != "" {
						t.Errorf("%s: nothing clears %s: %+v", path, names[0], c)
					}
					continue
				}
				if v.Type() == cty.String && attr.ValidateFunc != nil {
					if _, errs := attr.ValidateFunc(v.AsString(), names[0]); len(errs) > 0 {
						t.Errorf("%s: %s: a user cannot write %q: %v", path, names[0], value, errs)
					}
				}
			}
		}
	}
	if seen < 40 {
		t.Errorf("only %d values", seen)
	}
}

func TestNewValueOf(t *testing.T) {
	texts := &schema.Schema{Type: schema.TypeString}
	for value, tt := range map[string]struct {
		attr *schema.Schema
		want cty.Value
	}{
		"10s,10": {&schema.Schema{Type: schema.TypeString, Optional: true}, cty.StringVal("10s,10")},
		"true":   {&schema.Schema{Type: schema.TypeBool, Optional: true}, cty.True},
		"7":      {&schema.Schema{Type: schema.TypeInt, Optional: true}, cty.NumberIntVal(7)},
		"a,b":    {&schema.Schema{Type: schema.TypeList, Optional: true, Elem: texts}, cty.ListVal([]cty.Value{cty.StringVal("a"), cty.StringVal("b")})},
		"b":      {&schema.Schema{Type: schema.TypeSet, Optional: true, Elem: texts}, cty.SetVal([]cty.Value{cty.StringVal("b")})},
		"":       {&schema.Schema{Type: schema.TypeSet, Optional: true, Elem: texts}, cty.SetValEmpty(cty.String)},
		"-":      {&schema.Schema{Type: schema.TypeInt, Optional: true}, cty.NullVal(cty.Number)},
		"auto":   {&schema.Schema{Type: schema.TypeInt, Optional: true}, cty.NilVal},
	} {
		got, err := newValueOf(tt.attr, value)
		if tt.want == cty.NilVal {
			if err == nil {
				t.Errorf("%q: %#v, want an error", value, got)
			}
		} else if err != nil || !got.RawEquals(tt.want) {
			t.Errorf("%q: %#v %v, want %#v", value, got, err, tt.want)
		}
	}
}

// described returns what the pages of the resources say, as Terraform gets it.
func described(t *testing.T) map[string]*tfprotov5.SchemaBlock {
	t.Helper()
	resp, err := NewProviderServer().GetProviderSchema(t.Context(), &tfprotov5.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	blocks := map[string]*tfprotov5.SchemaBlock{}
	for name, s := range resp.ResourceSchemas {
		blocks[name] = s.Block
	}
	return blocks
}

// The page of each attribute says what a removed line does, except where it means none.
func TestDescribeRemovals(t *testing.T) {
	blocks := described(t)
	descriptions := func(resource string) map[string]string {
		of := map[string]string{}
		for _, a := range blocks[resource].Attributes {
			of[a.Name] = a.Description
		}
		return of
	}
	back := func(value string) string { return fmt.Sprintf(removalBringsBack, value) }
	for resource, attributes := range map[string]map[string]string{
		"routeros_interface_bridge": {"priority": back("0x8000"), "fast_forward": back("true"), "vlan_filtering": "",
			"disabled": "Removing the line `disabled = true` turns it on, and the plan warns. One that RouterOS made itself stays as it is: `dynamic` says so.",
			"comment":  "", "name": ""},
		"routeros_interface_l2tp_server": {"keepalive_timeout": removalChangesNothing}, // A default that a removed line does not bring back.
		"routeros_interface_gre": {"ipsec_secret": "Removing the line turns the encryption of the tunnel off, and the plan warns.",
			"allow_fast_path": back("true") + " With `ipsec_secret` in the resource, that is an error in the plan: write `allow_fast_path = false`."},
		"routeros_interface_l2tp_client": {"use_ipsec": "Removing the line turns IPsec off, and the plan warns.", "default_route_distance": back("1")},
		"routeros_file_sync":             {"password": "Removing the line turns the encryption off, and the plan warns.", "user": back("admin")},
		"routeros_ip_route":              {"distance": back("1"), "blackhole": "", "comment": ""},
		"routeros_ip_dhcp_server":        {"conflict_detection": back("true"), "insert_queue_before": back("first"), "add_arp": ""},
		"routeros_ip_hotspot_ip_binding": {"type": back("regular")},
		"routeros_system_user":           {"password": removalRefused + "."},
		"routeros_ip_vrf":                {"disabled": "Removing the line `disabled = true` turns it on, and the plan warns."},
		"routeros_app":                   {"disabled": "Removing the line `disabled = false` turns it off, and the plan warns."},
		"routeros_ip_service":            {"disabled": removalChangesNothing},
		"routeros_interface_lte":         {"band": removalRefused + ".", "pin": removalRefused + "."},
		"routeros_ip_dns_record": {"cname": removalRefused + " while `type` is `CNAME`.", "regexp": removalRefused + " while `name` is not set.",
			"address": removalRefused + " while `type` is not set or `A` or `AAAA`."},
		"routeros_ip_ipsec_identity":     {"secret": removalRefused + " while `auth_method` is not set or `pre-shared-key`."},
		"routeros_ipv6_address":          {"advertise": "Removing the line sets it back to `true` for a prefix length of 64, and to `false` for another."},
		"routeros_container":             {"file": removalReplaces},
		"routeros_ip_firewall_filter":    {"place_before": removalReplaces, "src_address": ""},
		"routeros_interface_wireguard":   {"name": ""},
		"routeros_interface_gre6":        {"keepalive": back("10s,10"), "ipsec_secret": "Removing the line turns the encryption of the tunnel off, and the plan warns."},
		"routeros_system_logging_action": {"remember": back("true")},
	} {
		of := descriptions(resource)
		for name, want := range attributes {
			d, ok := of[name]
			if !ok || !strings.HasSuffix(d, want) || strings.Count(d, "Removing the line") > 1 || want == "" && strings.Contains(d, "Removing the line") {
				t.Errorf("%s: %s: %q, want at the end %q", resource, name, d, want)
			}
		}
	}
	// Which lines need the record of an apply, and where to read more.
	for resource, want := range map[string]string{"routeros_interface_vlan": "`arp`, `arp_accept`, `arp_timeout`, ", "routeros_system_logging": "`action`", "routeros_ip_upnp": "",
		"routeros_ip_firewall_filter": "`disabled`", "routeros_ip_route": "`disabled`", "routeros_ip_service": ""} {
		d, note := blocks[resource].Description, strings.Split(removalNeedsRecord, "%s")
		if has := strings.Contains(d, note[0]+want) && strings.Contains(d, note[1]); has != (want != "") || strings.Contains(d, "`enabled`, ") {
			t.Errorf("%s: %q", resource, d)
		}
	}
	// The schemas are as they were: resources share attributes.
	if d := Provider().ResourcesMap["routeros_interface_gre"].Schema[KeyIpsecSecret].Description + PropDisabledRw.Description; strings.Contains(d, "Removing") {
		t.Errorf("%q", d)
	}
}

// What a description says by hand, or from a generated file, is what the provider does.
func TestDescriptionsOfRemovals(t *testing.T) {
	stays := regexp.MustCompile(`(?i)(leaving (the attribute|it|the line) out|left out|removing it|without the line)[^.;]*(does not change|is kept|keeps|stays|nothing is written)`)
	goes := regexp.MustCompile(`(?i)(leaving (the attribute|it|the line) out|left out|removing it|without (the line|both|those))[^.;]*((is|are) cleared|stays (if|when|while))`)
	for resource, r := range NewProviderServer().(*leftOutServer).resources {
		sentence := r.removalSentences()
		for name, attr := range r.schema {
			if !attr.Optional || reMetadataFields.MatchString(name) || attr.Type == schema.TypeList && attr.MaxItems == 1 {
				continue
			}
			says := sentence(name)
			if said := strings.Contains(attr.Description, "Removing the line"); said && (says == "" || !strings.Contains(attr.Description, strings.TrimSuffix(says, "."))) {
				t.Errorf("%s: %s: the description says %q, and the provider does %q", resource, name, attr.Description, says)
			}
			if old := stays.FindString(attr.Description); old != "" && says != removalChangesNothing {
				t.Errorf("%s: %s: the description says %q, and the provider does %q", resource, name, old, says)
			}
			if old := goes.FindString(attr.Description); old != "" && says == removalChangesNothing && !strings.Contains(attr.Description, "changes nothing on the router while") {
				t.Errorf("%s: %s: the description says %q, and the provider does %q", resource, name, old, says)
			}
			path, field := r.path(), attributeFields(r.schema)[name]
			if slices.Contains(r.names, name) && slices.Contains(unsettableFields[path], field) && unsettableSince[path][field] != "" {
				t.Errorf("%s: %s: an older release cannot unset it: removalSentence has to say what happens there", resource, name)
			}
		}
	}
}

func TestWithSentence(t *testing.T) {
	for d, want := range map[string]string{
		"":                       "S.",
		"A text":                 "A text. S.",
		"A text. ":               "A text. S.",
		"**Only for CRS3xx.**":   "**Only for CRS3xx.** S.",
		"A list:\n  * a\n  * b":  "A list:\n  * a\n  * b\n\n  S.",
		"A list:\n- a\n- b.":     "A list:\n- a\n- b.\n\n  S.",
		"A list:\n  * a\nMore.":  "A list:\n  * a\nMore. S.",
		"A text.\n  > Note.  \n": "A text.\n  > Note.\n\n  S.",
		"1.5 by default":         "1.5 by default. S.",
	} {
		if got := withSentence(d, "S."); got != want {
			t.Errorf("%q: %q, want %q", d, got, want)
		}
	}
}

// The guide names the lines that protect and that a plan now sets back, of every resource and with their older names.
func TestGuideNamesWhatProtects(t *testing.T) {
	b, err := os.ReadFile("../templates/guides/removing_a_line.md")
	if err != nil {
		t.Fatal(err)
	}
	_, table, _ := strings.Cut(string(b), "## Lines that protect\n")
	table, _, _ = strings.Cut(table, "\n## ")
	code := regexp.MustCompile("`([^`]+)`")
	// The words that protect, for each attribute in the table with a fixed list of words.
	protecting := map[string][]string{
		"accept_redirects":             {"no"},
		"accept_router_advertisements": {"no"},
		"arp":                          {"disabled", "reply-only"},
		"frame_types":                  {"admit-only-untagged-and-priority-tagged", "admit-only-vlan-tagged"},
		"learn":                        {"no"},
		"mode": {"ro", "ro,noexec", "rw,noexec", // of a container mount
			"rx-only", "tx-only"}, // of the neighbor discovery
		"mvrp_registrar_state": {"fixed"},
	}
	oneOf := regexp.MustCompile(`to be one of \[(.*)\], got `)
	// testWords compares them with the lines of a resource: one without a value is for all words but that of a new item.
	testWords := func(resource string, lines []string) {
		given := map[string][]string{}
		for _, line := range lines {
			name, value, _ := strings.Cut(line, " = ")
			given[name] = append(given[name], strings.Trim(value, `"`))
		}
		s := Provider().ResourcesMap[resource].Schema
		for name, values := range given {
			if s[name] == nil || s[name].Type != schema.TypeString || s[name].ValidateFunc == nil {
				continue
			}
			_, errs := s[name].ValidateFunc("no such word", name)
			if len(errs) == 0 || !oneOf.MatchString(errs[0].Error()) {
				continue
			}
			words := strings.Split(strings.Trim(oneOf.FindStringSubmatch(errs[0].Error())[1], `"`), `" "`)
			others := slices.DeleteFunc(slices.Clone(words), func(word string) bool { return resetsOf(s)[name].RawEquals(cty.StringVal(word)) })
			if len(others) != len(words)-1 {
				t.Errorf("%s of %s: the value of a new item is none of %q", name, resource, words)
			}
			want := slices.DeleteFunc(slices.Clone(others), func(word string) bool { return !slices.Contains(protecting[name], word) })
			if slices.Equal(values, []string{""}) {
				values = others
			}
			if slices.Sort(values); !slices.Equal(values, slices.Sorted(slices.Values(want))) {
				t.Errorf("%s of %s: the guide says that %q protect, want %q", name, resource, values, want)
			}
		}
	}
	guide := map[string][]string{}
	for line := range strings.Lines(table) {
		cells := strings.Split(line, "|")
		if len(cells) != 4 || !strings.Contains(cells[1], "`") {
			continue
		}
		lines := []string{}
		for _, m := range code.FindAllStringSubmatch(cells[2], -1) {
			lines = append(lines, m[1])
		}
		for _, m := range code.FindAllStringSubmatch(cells[1], -1) {
			for _, line := range lines {
				testLineProtects(t, m[1], line)
			}
			if Provider().ResourcesMap[m[1]] != nil {
				testWords(m[1], lines)
			}
		}
		for i, line := range lines {
			if name, value, _ := strings.Cut(line, " = "); value != "false" {
				lines[i] = name
			}
		}
		for _, m := range code.FindAllStringSubmatch(cells[1], -1) {
			if guide[m[1]] != nil {
				t.Errorf("%s is there twice", m[1])
			}
			guide[m[1]] = slices.Compact(slices.Sorted(slices.Values(lines)))
		}
	}
	for name, r := range Provider().ResourcesMap {
		if r.Schema[MetaResourcePath] == nil {
			continue
		}
		path, lines := r.Schema[MetaResourcePath].Default.(string), []string{}
		for attribute := range resetsOf(r.Schema) {
			switch {
			case attribute == KeyDisabled || slices.Contains(switches(r.Schema), attribute): // They have sections of their own.
			case ProtectsOff(path, attribute):
				lines = append(lines, attribute+" = false")
			case Protects(path, attribute):
				lines = append(lines, attribute)
			}
		}
		slices.Sort(lines)
		if !slices.Equal(guide[name], lines) {
			t.Errorf("%s: the guide has %q, want %q", name, guide[name], lines)
		}
		delete(guide, name)
	}
	if len(guide) > 0 {
		t.Errorf("no such resources: %v", guide)
	}
}

// An empty timeout of an entry of an address list is the same as no line: RouterOS refuses it, and a replacement that sent
// it would delete the entry and not create it again.
func TestEmptyTimeoutIsNoTimeout(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	for resource, menu := range map[string]string{"routeros_ip_firewall_addr_list": "/ip/firewall/address-list",
		"routeros_firewall_addr_list": "/ip/firewall/address-list", "routeros_ipv6_firewall_addr_list": "/ipv6/firewall/address-list"} {
		f := testFakeRouter(t, &lifecycleRun{})
		f.refuses = map[string]string{"timeout": "invalid value for argument timeout"}
		tf, test := newTerraformCLI(t), resource+".test"
		config := func(lines string) string {
			address := "192.0.2.1"
			if strings.Contains(resource, "ipv6") {
				address = "2001:db8::1"
			}
			return fmt.Sprintf("resource %q \"test\" {\n  list    = \"a\"\n  address = %q\n  %s\n}\n", resource, address, lines)
		}
		onRouter := func(timeout, comment string) {
			t.Helper()
			f.mu.Lock()
			defer f.mu.Unlock()
			if items := f.menus[menu]; len(items) != 1 || items[0]["timeout"] != timeout || items[0]["comment"] != comment {
				t.Errorf("%s: the router has %v, want one entry with timeout %q and comment %q", resource, items, timeout, comment)
			}
		}
		const empty = `timeout = ""`

		// A new entry.
		tf.apply(config(empty)).does("create " + test)
		onRouter("", "")
		tf.plan(config(empty)).does()
		tf.plan(config("")).does()
		tf.updates(config(empty+"\ncomment = \"b\""), test, planned{"comment": {nil, "b"}})
		onRouter("", "b")

		// It had a timeout.
		tf.updates(config(`timeout = "1h"`), test, planned{"timeout": {nil, "1h"}, "comment": {"b", nil}})
		onRouter("1h", "")
		tf.plan(config(empty)).does("replace "+test).because(test, "cannot_update").forcedBy(test, "timeout").includes(test, planned{"timeout": {"1h", nil}})
		tf.apply(config(empty)).does("create "+test, "delete "+test)
		onRouter("", "")
		tf.plan(config(empty)).does()

		// A state of release 2.24, with a record and without one.
		none := any(nil) // What the state has of a comment: an update that removes one leaves an empty text.
		for _, record := range []bool{true, false} {
			testEditState(t, tf, func(attributes, private map[string]any) {
				attributes["timeout"] = ""
				private[recordKey] = []string{"timeout"}
				if !record {
					delete(private, recordKey)
				}
			})
			tf.plan(config(empty)).does()
			tf.plan(config("")).does()
			comment := fmt.Sprintf("record %t", record)
			commented := config(fmt.Sprintf("comment = %q", comment))
			tf.plan(commented).does("update "+test).changes(test, planned{"comment": {none, comment}, "timeout": {"", nil}}) // Terraform hides that one.
			tf.apply(commented).does("update " + test).omits("timeout")
			onRouter("", comment)
			tf.plan(commented).does()
			tf.apply(config(empty)).does("update " + test)
			none = ""
		}

		// No timeout in the state, and no record: a refresh by an older release, and an import.
		testEditState(t, tf, func(attributes, private map[string]any) {
			attributes["timeout"] = nil
			delete(private, recordKey)
		})
		tf.plan(config(empty)).does()
		f.mu.Lock()
		id := f.menus[menu][0][".id"]
		f.mu.Unlock()
		tf.stateRm(test)
		tf.imports(config(empty), test, id)
		tf.plan(config(empty)).does()
	}
}

// testEditState changes the attributes and the private data of the only resource in the state.
func testEditState(t *testing.T, tf terraformCLI, edit func(attributes, private map[string]any)) {
	t.Helper()
	file := tf.stateFile()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var state map[string]any
	if err := json.Unmarshal(b, &state); err != nil {
		t.Fatal(err)
	}
	instance := state["resources"].([]any)[0].(map[string]any)["instances"].([]any)[0].(map[string]any)
	private := map[string]any{}
	text, _ := instance["private"].(string)
	if b, err = base64.StdEncoding.DecodeString(text); err == nil && len(b) > 0 {
		err = json.Unmarshal(b, &private)
	}
	if err != nil {
		t.Fatal(err)
	}
	edit(instance["attributes"].(map[string]any), private)
	if b, err = json.Marshal(private); err != nil {
		t.Fatal(err)
	}
	instance["private"] = b // In base64.
	state["serial"] = state["serial"].(float64) + 1
	if b, err = json.Marshal(state); err == nil {
		err = os.WriteFile(file, b, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// testLineProtects checks a line of the guide: the provider takes its value, a new item has another one, and a bool has one.
func testLineProtects(t *testing.T, resource, line string) {
	t.Helper()
	name, value, given := strings.Cut(line, " = ")
	r := Provider().ResourcesMap[resource]
	if r == nil || r.Schema[name] == nil {
		t.Errorf("no such line: %s of %s", line, resource)
		return
	}
	attr := r.Schema[name]
	if !given {
		if attr.Type == schema.TypeBool {
			t.Errorf("%s of %s: say which value protects", line, resource)
		}
		return
	}
	value = strings.Trim(value, `"`)
	v, err := newValueOf(attr, value)
	if err != nil {
		t.Errorf("%s of %s: %v", line, resource, err)
		return
	}
	if resets := resetsOf(r.Schema); v.RawEquals(resets[name]) {
		t.Errorf("%s of %s: a new item has it, too", line, resource)
	}
	if attr.ValidateFunc != nil {
		if _, errs := attr.ValidateFunc(value, name); len(errs) > 0 {
			t.Errorf("%s of %s: %v", line, resource, errs)
		}
	}
}
