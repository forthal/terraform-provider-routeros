package routeros

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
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
	const none, bridges, ports = "No changes", "/interface/bridge", "/interface/bridge/port"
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
	tf := testTerraform{t, t.TempDir()}
	run := func(config, command string, want ...string) {
		t.Helper()
		tf.contains(tf.run(NewProviderServer, config, command), want...)
	}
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
	const plan, apply = "plan", "apply -auto-approve"
	full := config("arp = \"disabled\"\n  priority = \"0x1000\"\n  ageing_time = \"10m\"\n  mtu = \"1400\"\n  vlan_filtering = true\n  fast_forward = false\n  dhcpv6_snooping = true\n  ra_guard = false",
		"pvid = 20\n  path_cost = \"10\"\n  internal_path_cost = 12\n  learn = \"no\"\n  trusted_ra = true")
	run(full, apply, "2 added")
	run(full, plan, none)
	left := config("", "")
	run(left, plan, `arp = "disabled" -> "enabled"`, `priority = "0x1000" -> "0x8000"`, `ageing_time = "10m" -> "5m"`,
		"vlan_filtering = true -> false", "fast_forward = false -> true", "dhcpv6_snooping = true -> false",
		"pvid = 20 -> 1", `path_cost = "10" -> null`, "internal_path_cost = 12 -> null", `learn = "no" -> "auto"`, "trusted_ra = true -> false",
		"!mtu", "2 to change", "!Warning")
	run(left, apply, "2 changed")
	onRouter(bridges, MikrotikItem{"arp": "enabled", "priority": "0x8000", "ageing-time": "5m", "mtu": "1400",
		"vlan-filtering": "no", "fast-forward": "yes", "dhcpv6-snooping": "no"})
	onRouter(ports, MikrotikItem{"pvid": "1", "learn": "auto", "path-cost": "", "internal-path-cost": "", "trusted-ra": "no"})
	run(left, plan, none)

	// What somebody sets by hand after that, or never was in the configuration, stays.
	byHand(bridges, MikrotikItem{"arp": "proxy-arp", "vlan-filtering": "yes"})
	byHand(ports, MikrotikItem{"pvid": "30", "path-cost": "40"})
	run(left, plan, none)
	run(config("comment = \"a\"", "comment = \"a\""), apply, "2 changed", "!arp", "!pvid")
	onRouter(bridges, MikrotikItem{"arp": "proxy-arp", "vlan-filtering": "yes"})
	onRouter(ports, MikrotikItem{"pvid": "30", "path-cost": "40"})

	// A bool that somebody has switched since stays, and a text that somebody has changed goes.
	run(full, apply, "2 changed")
	byHand(bridges, MikrotikItem{"ra-guard": "yes", "arp": "reply-only"})
	run(config("ageing_time = \"10m\"", "path_cost = \"10\""), plan, `arp = "reply-only" -> "enabled"`, "!ra_guard")

	// The same value in another form is no change.
	run(full, apply)
	byHand(bridges, MikrotikItem{"ageing-time": "300s", "priority": "0x8000", "arp": "enabled"})
	run(left, plan, "!ageing_time", "!priority", "!arp ")

	// The router refuses it: the next plan has it again.
	run(full, apply)
	f.mu.Lock()
	f.refuses["pvid=1"] = "not now"
	f.mu.Unlock()
	run(left, "!"+apply, "not now")
	f.mu.Lock()
	delete(f.refuses, "pvid=1")
	f.mu.Unlock()
	run(left, plan, "pvid = 20 -> 1", `path_cost = "10" -> null`)
	run(left, apply, "1 changed")
	onRouter(ports, MikrotikItem{"pvid": "1", "path-cost": ""})

	// ignore_changes leaves it.
	run(full, apply)
	run(config("lifecycle { ignore_changes = all }", "lifecycle { ignore_changes = all }"), plan, none)

	// Nobody knows whether an import, or a state of an older release, had the line.
	run(left, "state rm routeros_interface_bridge.test")
	f.mu.Lock()
	id := f.menus[bridges][0][".id"]
	f.mu.Unlock()
	run(left, "import routeros_interface_bridge.test "+id)
	run(left, plan, "!arp", "!vlan_filtering")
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
	tf := testTerraform{t, t.TempDir()}
	run := func(config, command string, want ...string) {
		t.Helper()
		tf.contains(tf.run(NewProviderServer, config, command), want...)
	}
	const plan, apply = "plan", "apply -auto-approve"
	newer := "trusted_arp = true"
	run(config(newer+"\n  pvid = 20"), apply, "1 added")
	run(config(""), plan, "trusted_arp = true -> false", "pvid = 20 -> 1")
	f.mu.Lock()
	f.version = "7.24.8"
	delete(f.menus["/interface/bridge/port"][0], "trusted-arp")
	f.refuses["trusted-arp=no"] = "unknown parameter trusted-arp"
	f.mu.Unlock()
	run(config(""), plan, "!trusted_arp", "pvid = 20 -> 1")
	run(config(""), apply, "1 changed")
	run(config(""), plan, "No changes")
	// Back on the newer release, the router has the value again, and the line is still gone.
	f.mu.Lock()
	f.version = "7.25.3"
	f.menus["/interface/bridge/port"][0]["trusted-arp"] = "yes"
	delete(f.refuses, "trusted-arp=no")
	f.mu.Unlock()
	run(config(""), plan, "trusted_arp = true -> false", "!pvid")
	run(config(""), apply, "1 changed")
	run(config(""), plan, "No changes")
}

// A removed line with an empty text takes nothing away, so there is no change to plan.
func TestRemovedLineWithEmptyText(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	testFakeRouter(t, &lifecycleRun{})
	tf := testTerraform{t, t.TempDir()}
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
	for _, lines := range [][2]string{{`ipsec_secret = ""`, `certificate = ""`}, {`ipsec_secret = "a-secret"`, `certificate = "a"`}} {
		tf.run(NewProviderServer, config(lines[0], lines[1]), "apply -auto-approve")
		want := []string{"No changes"}
		if !strings.Contains(lines[0], `""`) {
			want = []string{"- ipsec_secret", "- certificate", "2 to change"}
		}
		tf.contains(tf.run(NewProviderServer, config("", ""), "plan"), want...)
	}
}

// An apply that wrote and got no answer does not know what the router has. The next refresh does.
func TestRemovedLineAfterNoAnswer(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{})
	const menu, plan, apply = "/interface/bridge/port", "plan", "apply -auto-approve"
	config := func(lines string) string {
		return fmt.Sprintf("resource \"routeros_interface_bridge_port\" \"test\" {\n  bridge    = \"lan\"\n  interface = \"ether2\"\n  %s\n}\n", lines)
	}
	tf := testTerraform{t, t.TempDir()}
	run := func(config, command string, want ...string) {
		t.Helper()
		tf.contains(tf.run(NewProviderServer, config, command), want...)
	}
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
	run(config(""), apply, "1 added")
	byHand("1")

	write(true, false)
	run(config("pvid = 20"), "!"+apply, "no answer")
	run(config("pvid = 20"), plan, "No changes")
	write(true, true)
	run(config(""), plan, "pvid = 20 -> 1") // The line was there, and the router had taken it.

	write(true, false)
	run(config(""), "!"+apply, "no answer")
	write(true, true)
	run(config(""), "apply -auto-approve -refresh-only")
	byHand("30")
	run(config(""), plan, "No changes") // The line was gone, and somebody has set this since.

	byHand("1")
	write(false, false)
	run(config("pvid = 20"), "!"+apply, "no answer")
	write(true, true)
	run(config(""), "apply -auto-approve -refresh-only")
	byHand("20")
	run(config(""), plan, "No changes") // The router had not taken it.

	byHand("30")
	ignored := "pvid = 20\n  lifecycle { ignore_changes = [pvid] }\n  "
	run(config(ignored), plan, "No changes")
	f.mu.Lock()
	f.refuses = map[string]string{"comment=a": "no answer"}
	f.mu.Unlock()
	run(config(ignored+"comment = \"a\""), "!"+apply, "no answer")
	write(true, true)
	run(config(""), "apply -auto-approve -refresh-only")
	run(config(""), plan, "!pvid") // The provider never wrote the line.
}

// What an apply without an answer writes down is in clear text in the state, and no secret is in there.
func TestNoSecretAfterNoAnswer(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{})
	tf := testTerraform{t, t.TempDir()}
	config := func(lines string) string {
		return "resource \"routeros_interface_gre\" \"test\" {\n  name = \"branch\"\n  remote_address = \"192.0.2.1\"\n  allow_fast_path = false\n  " + lines + "\n}\n"
	}
	tf.run(NewProviderServer, config(""), "apply -auto-approve")
	f.mu.Lock()
	f.refuses = map[string]string{"ipsec-secret=a-secret": "no answer"}
	f.mu.Unlock()
	tf.contains(tf.run(NewProviderServer, config("ipsec_secret = \"a-secret\"\n  dont_fragment = \"inherit\""), "!apply -auto-approve"), "no answer")
	b, err := os.ReadFile(filepath.Join(tf.dir, "terraform.tfstate"))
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
		"routeros_interface_bridge": {"priority": back("0x8000"), "fast_forward": back("true"), "disabled": removalChangesNothing, "vlan_filtering": "",
			"comment": "", "name": ""},
		"routeros_interface_l2tp_server": {"keepalive_timeout": removalChangesNothing}, // A default that a removed line does not bring back.
		"routeros_interface_gre": {"ipsec_secret": "Removing the line turns the encryption of the tunnel off, and the plan warns.",
			"allow_fast_path": back("true") + " With `ipsec_secret` in the resource, that is an error in the plan: write `allow_fast_path = false`."},
		"routeros_interface_l2tp_client": {"use_ipsec": "Removing the line turns IPsec off, and the plan warns.", "default_route_distance": back("1")},
		"routeros_file_sync":             {"password": "Removing the line turns the encryption off, and the plan warns.", "user": back("admin")},
		"routeros_ip_route":              {"distance": back("1"), "blackhole": "", "comment": ""},
		"routeros_ip_dhcp_server":        {"conflict_detection": back("true"), "insert_queue_before": back("first"), "add_arp": ""},
		"routeros_ip_hotspot_ip_binding": {"type": back("regular")},
		"routeros_system_user":           {"password": removalRefused + "."},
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
		"routeros_ip_firewall_filter": "", "routeros_ip_route": ""} {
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
			case slices.Contains(switches(r.Schema), attribute): // They have a table of their own.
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
		tf := testTerraform{t, t.TempDir()}
		config := func(lines string) string {
			address := "192.0.2.1"
			if strings.Contains(resource, "ipv6") {
				address = "2001:db8::1"
			}
			return fmt.Sprintf("resource %q \"test\" {\n  list    = \"a\"\n  address = %q\n  %s\n}\n", resource, address, lines)
		}
		run := func(lines, command string, want ...string) {
			t.Helper()
			tf.contains(tf.run(NewProviderServer, config(lines), command), want...)
		}
		onRouter := func(timeout, comment string) {
			t.Helper()
			f.mu.Lock()
			defer f.mu.Unlock()
			if items := f.menus[menu]; len(items) != 1 || items[0]["timeout"] != timeout || items[0]["comment"] != comment {
				t.Errorf("%s: the router has %v, want one entry with timeout %q and comment %q", resource, items, timeout, comment)
			}
		}
		const plan, apply, empty = "plan", "apply -auto-approve", `timeout = ""`

		// A new entry.
		run(empty, apply, "1 added")
		onRouter("", "")
		run(empty, plan, "No changes")
		run("", plan, "No changes")
		run(empty+"\ncomment = \"b\"", apply, "1 changed")
		onRouter("", "b")

		// It had a timeout.
		run(`timeout = "1h"`, apply, "1 changed")
		onRouter("1h", "")
		run(empty, apply, `- timeout = "1h" -> null # forces replacement`, "1 added, 0 changed, 1 destroyed")
		onRouter("", "")
		run(empty, plan, "No changes")

		// A state of release 2.24, with a record and without one.
		for _, record := range []bool{true, false} {
			testEditState(t, tf, func(attributes, private map[string]any) {
				attributes["timeout"] = ""
				private[recordKey] = []string{"timeout"}
				if !record {
					delete(private, recordKey)
				}
			})
			run(empty, plan, "No changes")
			run("", plan, "No changes")
			comment := fmt.Sprintf("record %t", record)
			run(fmt.Sprintf("comment = %q", comment), apply, "1 changed", "!timeout")
			onRouter("", comment)
			run(fmt.Sprintf("comment = %q", comment), plan, "No changes")
			run(empty, apply, "1 changed")
		}

		// No timeout in the state, and no record: a refresh by an older release, and an import.
		testEditState(t, tf, func(attributes, private map[string]any) {
			attributes["timeout"] = nil
			delete(private, recordKey)
		})
		run(empty, plan, "No changes")
		f.mu.Lock()
		id := f.menus[menu][0][".id"]
		f.mu.Unlock()
		run(empty, "state rm "+resource+".test")
		run(empty, "import "+resource+".test "+id, "Import successful!")
		run(empty, plan, "No changes")
	}
}

// testEditState changes the attributes and the private data of the only resource in the state.
func testEditState(t *testing.T, tf testTerraform, edit func(attributes, private map[string]any)) {
	t.Helper()
	file := filepath.Join(tf.dir, "terraform.tfstate")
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
