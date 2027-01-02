package routeros

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	ctyjson "github.com/hashicorp/go-cty/cty/json"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// allWriteOnly has every secret that is a text and that the provider sends, also those without a twin so far.
func allWriteOnly(p *schema.Provider) map[string][]string {
	table := map[string][]string{}
	for resource, r := range p.ResourcesMap {
		for name, attr := range r.Schema {
			if attr.Sensitive && attr.Type == schema.TypeString && (attr.Required || attr.Optional) {
				table[resource] = append(table[resource], name)
			}
		}
		slices.Sort(table[resource])
	}
	return table
}

// writeOnlyServer talks to the provider as Terraform does, and looks for the secrets in each answer.
type writeOnlyServer struct {
	t       *testing.T
	server  *leftOutServer
	f       *fakeRouter
	name    string
	ty      cty.Type
	secrets []string
	state   cty.Value
	private []byte
}

func newWriteOnlyServer(t *testing.T, server *leftOutServer, f *fakeRouter, resource string) *writeOnlyServer {
	ty := server.writeOnly[resource].stateType
	return &writeOnlyServer{t: t, server: server, f: f, name: resource, ty: ty, state: cty.NullVal(ty)}
}

func (w *writeOnlyServer) encode(v cty.Value) *tfprotov5.DynamicValue {
	w.t.Helper()
	b, err := msgpack.Marshal(v, w.ty)
	if err != nil {
		w.t.Fatal(err)
	}
	return &tfprotov5.DynamicValue{MsgPack: b}
}

func (w *writeOnlyServer) decode(v *tfprotov5.DynamicValue) cty.Value {
	w.t.Helper()
	object, err := msgpack.Unmarshal(v.MsgPack, w.ty)
	if err != nil {
		w.t.Fatal(err)
	}
	return object
}

// clean checks that no byte of an answer is of a secret or of the placeholder.
func (w *writeOnlyServer) clean(what string, diags []*tfprotov5.Diagnostic, private []byte, state *tfprotov5.DynamicValue) {
	w.t.Helper()
	all := slices.Concat([]byte(diagText(diags)), private)
	if state != nil {
		all = slices.Concat(all, state.MsgPack, state.JSON)
	}
	for _, secret := range append(w.secrets, writeOnlyPlaceholder) {
		if bytes.Contains(all, []byte(secret)) {
			w.t.Errorf("%s: the %s has %q", w.name, what, secret)
		}
	}
}

func (w *writeOnlyServer) config(values map[string]cty.Value) cty.Value {
	attrs := nullAttributes(w.ty)
	maps.Copy(attrs, values)
	return cty.ObjectVal(attrs)
}

// plan plans a configuration. ignored are the attributes of ignore_changes, for which Terraform has the value of the state.
func (w *writeOnlyServer) plan(config cty.Value, ignored ...string) *tfprotov5.PlanResourceChangeResponse {
	w.t.Helper()
	if !w.state.IsNull() {
		for _, name := range ignored {
			config = withValues(config, map[string]cty.Value{name: w.state.GetAttr(name)})
		}
	}
	proposed := config.AsValueMap()
	schema := w.server.provider.ResourcesMap[w.name].Schema
	for name := range proposed {
		if attr := schema[name]; attr != nil && attr.WriteOnly {
			proposed[name] = cty.NullVal(cty.String)
		} else if !w.state.IsNull() && proposed[name].IsNull() && (name == "id" || attr != nil && attr.Computed) {
			proposed[name] = w.state.GetAttr(name)
		}
	}
	resp, err := w.server.PlanResourceChange(w.t.Context(), &tfprotov5.PlanResourceChangeRequest{TypeName: w.name, PriorState: w.encode(w.state),
		ProposedNewState: w.encode(cty.ObjectVal(proposed)), Config: w.encode(config), PriorPrivate: w.private})
	if err != nil {
		w.t.Fatalf("%s: %v", w.name, err)
	}
	w.clean("plan", resp.Diagnostics, resp.PlannedPrivate, resp.PlannedState)
	return resp
}

// apply plans and applies, and says what went wrong.
func (w *writeOnlyServer) apply(config cty.Value, ignored ...string) string {
	w.t.Helper()
	plan := w.plan(config, ignored...)
	if hasError(plan.Diagnostics) {
		return diagText(plan.Diagnostics)
	}
	if !w.state.IsNull() && w.decode(plan.PlannedState).RawEquals(w.state) {
		return "" // Terraform has nothing to apply.
	}
	resp, err := w.server.ApplyResourceChange(w.t.Context(), &tfprotov5.ApplyResourceChangeRequest{TypeName: w.name, PriorState: w.encode(w.state),
		PlannedState: plan.PlannedState, Config: w.encode(config), PlannedPrivate: plan.PlannedPrivate})
	if err != nil {
		w.t.Fatalf("%s: %v", w.name, err)
	}
	w.clean("apply", resp.Diagnostics, resp.Private, resp.NewState)
	w.state, w.private = w.decode(resp.NewState), resp.Private
	if hasError(resp.Diagnostics) {
		return diagText(resp.Diagnostics)
	}
	planned := w.decode(plan.PlannedState)
	for _, name := range w.server.writeOnly[w.name].secrets {
		p, now := planned.GetAttr(name), w.state.GetAttr(name)
		if p.IsNull() && now.RawEquals(cty.StringVal("")) && w.version(name) < 0 {
			continue // The secret itself: some resources read it so, and Terraform lets them.
		}
		if p.IsKnown() && !p.RawEquals(now) {
			w.t.Errorf("%s: %s was planned as %#v, and is %#v", w.name, name, p, now)
		}
	}
	return ""
}

func (w *writeOnlyServer) refresh() {
	w.t.Helper()
	resp, err := w.server.ReadResource(w.t.Context(), &tfprotov5.ReadResourceRequest{TypeName: w.name, CurrentState: w.encode(w.state), Private: w.private})
	if err != nil || hasError(resp.Diagnostics) {
		w.t.Fatalf("%s: %v %s", w.name, err, diagText(resp.Diagnostics))
	}
	w.clean("refresh", resp.Diagnostics, resp.Private, resp.NewState)
	w.state, w.private = w.decode(resp.NewState), resp.Private
}

// version is the one of a secret in the state, or -1.
func (w *writeOnlyServer) version(name string) int64 {
	v := w.state.GetAttr(name + writeOnlyVersionSuffix)
	if v.IsNull() {
		return -1
	}
	n, _ := v.AsBigFloat().Int64()
	return n
}

// writeOnlyTestServer is a provider with the twins of a table, and a fake router that has what it gets.
func writeOnlyTestServer(t *testing.T, table func(*schema.Provider) map[string][]string) (*leftOutServer, *fakeRouter) {
	t.Helper()
	f := testFakeRouter(t, &lifecycleRun{})
	p := Provider()
	server := serverWith(p, table(p)).(*leftOutServer)
	ty := schema.InternalMap(p.Schema).CoreConfigSchema().ImpliedType()
	b, err := msgpack.Marshal(cty.ObjectVal(nullAttributes(ty)), ty)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.ConfigureProvider(t.Context(), &tfprotov5.ConfigureProviderRequest{Config: &tfprotov5.DynamicValue{MsgPack: b}})
	if err != nil || hasError(resp.Diagnostics) {
		t.Fatal(err, diagText(resp.Diagnostics))
	}
	return server, f
}

// valueFor is a value that an attribute of the type can have.
func valueFor(typ cty.Type, text string) cty.Value {
	switch {
	case typ == cty.String:
		return cty.StringVal(text)
	case typ == cty.Number:
		return cty.NumberIntVal(1)
	case typ == cty.Bool:
		return cty.False
	case typ.IsListType():
		return cty.ListVal([]cty.Value{valueFor(typ.ElementType(), text)})
	case typ.IsSetType():
		return cty.SetVal([]cty.Value{valueFor(typ.ElementType(), text)})
	case typ.IsMapType():
		return cty.MapVal(map[string]cty.Value{"a": valueFor(typ.ElementType(), text)})
	}
	return cty.NullVal(typ)
}

// writeOnlyCase is a resource with some of its secrets.
type writeOnlyCase struct {
	resource string
	secrets  []string
	needs    map[string]cty.Value
}

// writeOnlyCases are all resources of a server with a secret.
func writeOnlyCases(server *leftOutServer) []writeOnlyCase {
	text, on, off := cty.StringVal, cty.True, map[string]cty.Value{KeyAllowFastPath: cty.False}
	needs := map[string]map[string]cty.Value{
		"routeros_interface_gre": off, "routeros_gre": off, "routeros_interface_eoip": off, "routeros_interface_ipip": off, "routeros_ipip": off,
		"routeros_routing_bgp_connection": {"instance": text("a")},
	}
	cases := []writeOnlyCase{
		{"routeros_disk", []string{"nvme_tcp_server_password", "smb_password", "smb_server_password"}, map[string]cty.Value{"type": text("smb"),
			"smb_sharing": on, "nvme_tcp_export": on, "nvme_tcp_server_allow_host_name": text("a")}},
		{"routeros_disk", []string{"sshfs_password"}, map[string]cty.Value{"type": text("sshfs")}},
		{"routeros_disk", []string{"nvme_tcp_password"}, map[string]cty.Value{"type": text("nvme-tcp")}},
	}
	for resource, w := range server.writeOnly {
		if resource != "routeros_disk" { // Each kind takes only its own secrets.
			cases = append(cases, writeOnlyCase{resource, w.secrets, needs[resource]})
		}
	}
	return cases
}

// required are values for what the resource cannot be without, but for the secrets.
func (c writeOnlyCase) required(s map[string]*schema.Schema, ty cty.Type) map[string]cty.Value {
	values := map[string]cty.Value{}
	for name, attr := range s {
		if attr.Required {
			values[name] = valueFor(ty.AttributeType(name), "a")
		}
	}
	maps.Copy(values, c.needs)
	return values
}

// Every resource with a secret, also those with functions of their own: no answer has a byte of a secret, and no request
// has the placeholder, or anything for a secret that stays. That is so, too, for a login from which RouterOS hides them.
func TestWriteOnlySecretsOfAllResources(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	server, f := writeOnlyTestServer(t, allWriteOnly)
	f.version = "7.26" // The newest one has all fields.
	RouterOSVersion = f.version
	var requests []string
	f.broken = func(method, path string, item MikrotikItem) bool {
		b, _ := json.Marshal(item)
		requests = append(requests, method+" "+path+" "+string(b))
		return false
	}
	text, cases := cty.StringVal, writeOnlyCases(server)
	for _, c := range cases {
		t.Run(c.resource+"/"+c.secrets[0], func(t *testing.T) {
			w := newWriteOnlyServer(t, server, f, c.resource)
			s := server.provider.ResourcesMap[c.resource].Schema
			path := s[MetaResourcePath].Default.(string)
			f.menus[path] = nil
			if item, ok := writeOnlySettings[path]; ok {
				f.settings[path], f.menus[path] = true, []MikrotikItem{maps.Clone(item)}
			}
			item := func() MikrotikItem { return f.menus[path][len(f.menus[path])-1] }
			values := c.required(s, w.ty)
			fields := map[string]string{} // of the router, by secret
			use := func(version int64) {
				w.secrets = nil
				for i, name := range c.secrets {
					secret := fmt.Sprintf("Secret-%d-of-version-%d", i, version)
					if strings.HasSuffix(name, "private_key") || name == "preshared_key" {
						secret = strings.Repeat(string(rune('A'+i)), 41) + string(rune('A'+version)) + "E="
					}
					w.secrets = append(w.secrets, secret)
					values[name+writeOnlySuffix], values[name+writeOnlyVersionSuffix] = text(secret), cty.NumberIntVal(version)
					delete(values, name)
				}
			}
			apply := func(what string) {
				t.Helper()
				requests = nil
				if err := w.apply(w.config(values)); err != "" {
					t.Fatalf("%s: %s", what, err)
				}
				w.refresh()
				plan := w.plan(w.config(values))
				if hasError(plan.Diagnostics) || !w.decode(plan.PlannedState).RawEquals(w.state) {
					t.Fatalf("the plan after %s: %s\n%#v\n%#v", what, diagText(plan.Diagnostics), w.decode(plan.PlannedState), w.state)
				}
			}
			has := func(what string) {
				t.Helper()
				for i, secret := range w.secrets {
					found := false
					for field, v := range item() {
						if v == secret {
							found, fields[c.secrets[i]] = true, field
						}
					}
					if !found {
						t.Errorf("after %s the router does not have %s: %v", what, c.secrets[i], item())
					}
				}
			}
			use(1)
			apply("the create")
			has("the create")

			other := ""
			for name, attr := range s {
				if name == KeyComment || attr.Optional && !attr.Sensitive && !attr.ForceNew && !attr.Computed && attr.Type == schema.TypeString && values[name] == cty.NilVal &&
					attr.ValidateFunc == nil && !reMetadataFields.MatchString(name) && other != KeyComment && (other == "" || name < other) && diskTakes(c, name) {
					other = name
				}
			}
			if other == "" && s[KeyDisabled] != nil {
				other = KeyDisabled
			}
			if other == "" {
				if !slices.Contains(writeOnlyNoOther, c.resource) {
					t.Errorf("there is nothing else to change")
				}
				return
			}
			for i, hidden := range []bool{false, true} {
				before := map[string]string{}
				for _, field := range fields {
					if hidden {
						item()[field] = hiddenSecret
					}
					before[field] = item()[field]
				}
				values[other] = text(fmt.Sprint("other", i))
				if other == KeyDisabled {
					values[other] = cty.BoolVal(!hidden)
				}
				apply("a change of " + other)
				if len(requests) == 0 {
					t.Error("nothing was sent")
				}
				for field, v := range before {
					if item()[field] != v {
						t.Errorf("after a change of %s the router has %s = %q, want %q", other, field, item()[field], v)
					}
					if sent := strings.Join(requests, "\n"); strings.Contains(sent, `"`+field+`"`) || strings.Contains(sent, writeOnlyPlaceholder) {
						t.Errorf("a change of %s sends %s", other, sent)
					}
				}
			}
			use(2)
			if !server.provider.ResourcesMap[c.resource].Schema[c.secrets[0]].ForceNew {
				apply("another version")
				has("another version")
			}
		})
	}
	if len(cases) < 75 {
		t.Errorf("only %d resources", len(cases))
	}
}

// staysOnRouter tells whether the removal of a line leaves the secret on the router.
func staysOnRouter(server *leftOutServer, resource, name string) bool {
	return !server.resources[resource].takenAway(name)
}

// diskTakes tells whether the disk of the case can have the attribute.
func diskTakes(c writeOnlyCase, name string) bool {
	return c.resource != "routeros_disk" || name == KeyComment || name == "slot"
}

var (
	// writeOnlySettings has the menus that have their item already.
	writeOnlySettings = map[string]MikrotikItem{
		"/container/config": {}, "/interface/l2tp-server/server": {}, "/snmp": {}, "/tool/e-mail": {}, "/tool/sms": {}, "/tr069-client": {},
		"/user-manager/advanced": {}, "/interface/lte": {".id": "*9", "name": "a"}, "/interface/w60g": {".id": "*9", "name": "a"},
	}
	// writeOnlyNoOther are the resources where each change makes a new item.
	writeOnlyNoOther = []string{"routeros_file", "routeros_ip_ipsec_key_psk", "routeros_system_user_sshkeys"}
)

// Each state of the secret, each way to ignore changes, and each way the item has come to be, for each kind of secret. In no case a plan or a state has
// the secret (writeOnlyServer.clean), and the router gets it only with a version that the plan has shown.
func TestWriteOnlySecretIgnoredInEachState(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const refused = "password cannot be removed from the configuration"
	const old, first, next = "in-the-state", "First-Secret-1", "Second-Secret-2"
	const password, twin, version = "password", "password_wo", "password_wo_version"
	ignored := map[string][]string{"nothing": nil, "the version": {version}, "the twin": {twin}, "both": {twin, version},
		"the secret": {password}, "the secret and the twin": {password, twin}, "the secret and the version": {password, version}, "all": {password, twin, version}}
	server, f := writeOnlyTestServer(t, allWriteOnly)
	text := cty.StringVal
	for _, kind := range []struct {
		resource, menu string
		values         map[string]cty.Value
		other          string // what changes, too
		always         bool   // never without a password
		settings       bool   // nothing to import: the item is always there
		// both is what the plan or the apply says by the item, where both lines are ignored, if it is not that the twin would not be
		// sent: a plan already refuses to remove a secret that nothing clears, and leaves one that it does not know of.
		both map[string]string
	}{
		{"routeros_ppp_secret", "/ppp/secret", map[string]cty.Value{"name": text("a")}, "comment", false, false, nil},
		{"routeros_ip_socks_users", "/ip/socks/users", map[string]cty.Value{"name": text("a")}, "comment", true, false, map[string]string{"with a password": refused, "imported": ""}},
		{"routeros_system_user", "/user", map[string]cty.Value{"name": text("a"), "group": text("read")}, "comment", false, false, map[string]string{"with a password": refused}},
		{"routeros_tool_email", "/tool/e-mail", nil, "from", false, true, nil},
	} {
		menu := kind.menu
		for _, item := range []string{"with a password", "without one", "imported"} {
			if item == "without one" && kind.always || item == "imported" && kind.settings {
				continue
			}
			for _, before := range []int64{-1, 1, writeOnlyUnsure} { // -1 is no version.
				for what, ignore := range ignored {
					t.Run(fmt.Sprintf("%s/%s/%d/%s", kind.resource, item, before, what), func(t *testing.T) {
						f.menus[menu] = nil
						if kind.settings {
							f.settings[menu], f.menus[menu] = true, []MikrotikItem{{}}
						}
						w := newWriteOnlyServer(t, server, f, kind.resource)
						w.secrets = []string{first, next}
						values := maps.Clone(kind.values)
						if values == nil {
							values = map[string]cty.Value{}
						}
						had := old
						switch item {
						case "without one":
							had = ""
							fallthrough
						case "with a password":
							if had != "" {
								values[password] = cty.StringVal(had)
							}
							if err := w.apply(w.config(values)); err != "" {
								t.Fatal(err)
							}
						case "imported":
							f.menus[menu] = []MikrotikItem{{".id": "*7", "name": "a", "group": "read", password: had}}
							w.state = withValues(cty.ObjectVal(nullAttributes(w.ty)), map[string]cty.Value{"id": cty.StringVal("*7")})
							w.refresh()
						}
						delete(values, password)
						inState := had
						if before >= 0 {
							inState = ""
							values[twin], values[version] = cty.StringVal(first), cty.NumberIntVal(1)
							if before == writeOnlyUnsure {
								f.refuses[password+"="+first] = "refused"
							}
							if err := w.apply(w.config(values)); (err != "") != (before == writeOnlyUnsure) {
								t.Fatal(err)
							}
							clear(f.refuses)
							if before != writeOnlyUnsure {
								had = first
							}
						}

						values[twin], values[version], values[kind.other] = cty.StringVal(next), cty.NumberIntVal(2), cty.StringVal("b")
						err := w.apply(w.config(values), ignore...)
						noVersion, noTwin := slices.Contains(ignore, version), slices.Contains(ignore, twin)
						onRouter, now := next, int64(2)
						switch {
						case noVersion && !noTwin && before < 0:
							if !strings.Contains(err, "ignore_changes has password_wo_version") {
								t.Errorf("the plan says %q", err)
							}
							onRouter, now, err = had, before, ""
						case noVersion && before < 0 && slices.Contains(ignore, password):
							onRouter, now = had, before
						case noVersion && before < 0: // The configuration of this plan has no secret at all, and the old one would go.
							want := "password_wo would not be sent"
							if says, ok := kind.both[item]; ok {
								want = says
							}
							if had == "" {
								want = ""
							}
							if (err != "") != (want != "") || !strings.Contains(err, want) || strings.Contains(err, "has failed before") {
								t.Errorf("says %q, want %q", err, want)
							}
							onRouter, now, err = had, before, ""
						case noVersion:
							onRouter, now = had, before
						default:
							inState = ""
						}
						if err != "" {
							t.Fatal(err)
						}
						if got := f.menus[menu][0][password]; got != onRouter {
							t.Errorf("the router has %q, want %q", got, onRouter)
						}
						got := ""
						if v := w.state.GetAttr(password); !v.IsNull() {
							got = v.AsString()
						}
						if got != inState || w.version(password) != now {
							t.Errorf("the state has %q and version %d, want %q and %d", got, w.version(password), inState, now)
						}
					})
				}
			}
		}
	}
}

// An answer that still has a secret is an error without it, also for a mistake that nobody knows of.
func TestWriteOnlySecretWouldBeSaved(t *testing.T) {
	const secret = "First-Secret-1"
	other := ""
	p := &schema.Provider{ResourcesMap: map[string]*schema.Resource{"routeros_test": {
		Schema: map[string]*schema.Schema{MetaResourcePath: PropResourcePath("/test"), MetaId: PropId(Id), KeyName: {Type: schema.TypeString, Optional: true,
			StateFunc: func(v any) string { return "hash" }}, "key": {Type: schema.TypeString, Optional: true, Sensitive: true},
			"made": {Type: schema.TypeString, Computed: true, StateFunc: func(any) string { return "hash" }}},
		CreateContext: func(_ context.Context, d *schema.ResourceData, _ any) diag.Diagnostics { d.SetId("*1"); return nil },
		DeleteContext: func(context.Context, *schema.ResourceData, any) diag.Diagnostics { return nil },
		UpdateContext: func(context.Context, *schema.ResourceData, any) diag.Diagnostics { return nil },
		ReadContext:   func(context.Context, *schema.ResourceData, any) diag.Diagnostics { return nil },
		CustomizeDiff: func(_ context.Context, d *schema.ResourceDiff, _ any) error {
			if other == "" {
				return nil
			}
			return d.SetNew("made", other)
		},
	}}}
	s := serverWith(p, map[string][]string{"routeros_test": {"key"}}).(*leftOutServer)
	w := newWriteOnlyServer(t, s, nil, "routeros_test")
	w.secrets = []string{secret}
	values := map[string]cty.Value{"key_wo": cty.StringVal(secret), "key_wo_version": cty.NumberIntVal(1)}

	// The SDK saves a value from before a StateFunc in the plan, here of an attribute that the resource makes of the secret.
	other = "with " + secret
	if got := w.apply(w.config(values)); !strings.Contains(got, "key_wo of routeros_test would be saved in the plan") {
		t.Errorf("the plan says %q", got)
	}
	other = ""

	// The attribute of the secret, its twin, and the private data after an apply.
	null := cty.ObjectVal(nullAttributes(w.ty))
	text := cty.StringVal(secret)
	for what, tt := range map[string]struct {
		state   map[string]cty.Value
		private string
		leaks   bool
	}{
		"the secret":  {map[string]cty.Value{"key": text}, "", true},
		"the twin":    {map[string]cty.Value{"key_wo": text}, "", true},
		"a name":      {map[string]cty.Value{KeyName: text}, "", false},
		"in private":  {nil, `{"saved":[{"a":"with ` + secret + `"}]}`, true},
		"no JSON":     {nil, secret, true},
		"own records": {nil, `{"configured":["` + secret + `"]}`, false},
	} {
		v := writeOnlyValues{values: map[string]string{"key": secret}} // No twins: the mistake.
		now := withValues(withValues(null, map[string]cty.Value{"id": cty.StringVal("*1")}), tt.state)
		resp := &tfprotov5.ApplyResourceChangeResponse{Private: []byte(tt.private)}
		if err := s.withoutSecrets(w.name, resp, v, w.config(values), now); err != nil {
			t.Fatal(err)
		}
		if got := diagText(resp.Diagnostics); strings.Contains(got, "key_wo of routeros_test would be saved in the state") != tt.leaks || strings.Contains(got, secret) {
			t.Errorf("%s: the apply says %q", what, got)
		}
		w.state = w.decode(resp.NewState)
		if tt.leaks {
			w.clean("apply", resp.Diagnostics, resp.Private, resp.NewState)
			if w.version("key") != writeOnlyUnsure || w.state.GetAttr("id").AsString() != "*1" {
				t.Errorf("%s: the state is %#v", what, w.state)
			}
		}
	}

	// Also a twin without a version, which a plan refuses before.
	r, config := s.writeOnly["routeros_test"], withValues(null, map[string]cty.Value{"key_wo": text})
	if taken := r.taken(null, config, r.values(null, config, nil).twins); !taken["key"].IsNull() || taken["key"].Type() != cty.String {
		t.Errorf("the secret stays: %#v", taken)
	}

	// The same text elsewhere is no mistake: a name, and what the provider saves in the private data itself.
	for _, same := range []string{"a", "key", "key_wo", "name", "configured", "0", "1", "a-long-name"} {
		w = newWriteOnlyServer(t, s, nil, "routeros_test")
		values[KeyName], values["key_wo"] = cty.StringVal(same), cty.StringVal(same)
		config := w.config(values)
		for range 2 {
			resp, err := s.PlanResourceChange(t.Context(), &tfprotov5.PlanResourceChangeRequest{TypeName: w.name, PriorState: w.encode(w.state),
				ProposedNewState: w.encode(withValues(config, map[string]cty.Value{"key_wo": cty.NullVal(cty.String)})), Config: w.encode(config), PriorPrivate: w.private})
			if err != nil || hasError(resp.Diagnostics) {
				t.Fatalf("%s: %v %s", same, err, diagText(resp.Diagnostics))
			}
			now, err := s.ApplyResourceChange(t.Context(), &tfprotov5.ApplyResourceChangeRequest{TypeName: w.name, PriorState: w.encode(w.state),
				PlannedState: resp.PlannedState, Config: w.encode(config), PlannedPrivate: resp.PlannedPrivate})
			if err != nil || hasError(now.Diagnostics) {
				t.Fatalf("%s: %v %s", same, err, diagText(now.Diagnostics))
			}
			w.state, w.private = w.decode(now.NewState), now.Private
			config = withValues(config, map[string]cty.Value{"key_wo_version": cty.NumberIntVal(2)})
		}
	}
}

// oldState is a resource as a release before the twins has created and refreshed it. testdata/states_with_secrets has those of
// 2.24.0 and 3.0.0, which the code of these tags wrote for the fake router, with every secret that has a twin now and that
// the release knows. Null attributes are left out. OnlyOnRouter is one without a line for the secrets, which the router has: RouterOS or
// somebody else has made them.
type oldState struct {
	Resource      string
	Version       int64 // of the schema
	Secrets       []string
	Config, State map[string]json.RawMessage
	Private       string
	OnlyOnRouter  bool         `json:"only_on_router"`
	Item          MikrotikItem // of the router
}

// onlyOnRouter has a value for each text and number of a resource that the state does not have and a record leaves out.
func onlyOnRouter(r leftOutResource, state map[string]json.RawMessage, item MikrotikItem) MikrotikItem {
	more, fields := MikrotikItem{}, attributeFields(r.schema)
	for _, name := range r.names {
		field := fields[name]
		if _, ok := item[field]; ok || field == "" || state[name] != nil {
			continue
		}
		switch typ := r.schema[name].Type; {
		case name == "address":
			more[field] = "0.0.0.0/0"
		case typ == schema.TypeString:
			more[field] = "only-on-the-router"
		case typ == schema.TypeInt:
			more[field] = "7"
		}
	}
	return more
}

// The states of older releases, and a configuration with the secret itself: nothing changes.
func TestWriteOnlyStateOfAnOlderRelease(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	server, f := writeOnlyTestServer(t, func(*schema.Provider) map[string][]string { return writeOnlyTable })
	f.version, RouterOSVersion = "7.26", "7.26"
	without := serverWith(Provider(), nil)
	for release, resources := range map[string]int{"v2.24.0": 86, "v3.0.0": 94} {
		b, err := os.ReadFile("testdata/states_with_secrets/" + release + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var states []oldState
		if err := json.Unmarshal(b, &states); err != nil || len(states) != resources {
			t.Fatalf("%s has %d states: %v", release, len(states), err)
		}
		for _, old := range states {
			for _, private := range []string{old.Private, ""} { // The state of a release before that has none.
				for _, hidden := range []bool{false, true} { // From a login without the policy sensitive.
					t.Run(fmt.Sprintf("%s/%s/%s/%v/%v/%v", release, old.Resource, old.Secrets[0], old.OnlyOnRouter, private != "", hidden), func(t *testing.T) {
						r := Provider().ResourcesMap[old.Resource]
						path := r.Schema[MetaResourcePath].Default.(string)
						item := maps.Clone(old.Item)
						if private != "" { // What only the router has is not in the state of a record, and stays: in every attribute whose removal a plan shows.
							maps.Copy(item, onlyOnRouter(server.resources[old.Resource], old.State, item))
						}
						for field, v := range item {
							if hidden && strings.HasPrefix(v, "In-the-state-of-") {
								item[field] = hiddenSecret
							}
						}
						f.settings[path], f.menus[path] = writeOnlySettings[path] != nil, []MikrotikItem{item}

						w := newWriteOnlyServer(t, server, f, old.Resource)
						state, err := json.Marshal(old.State)
						if err != nil {
							t.Fatal(err)
						}
						upgraded, err := server.UpgradeResourceState(t.Context(), &tfprotov5.UpgradeResourceStateRequest{TypeName: old.Resource,
							Version: old.Version, RawState: &tfprotov5.RawState{JSON: state}})
						if err != nil || len(upgraded.Diagnostics) > 0 {
							t.Fatal(err, diagText(upgraded.Diagnostics))
						}
						w.state, w.private = w.decode(upgraded.UpgradedState), []byte(private)
						w.refresh()

						values := map[string]cty.Value{}
						for name, v := range old.Config {
							if values[name], err = ctyjson.Unmarshal(v, w.ty.AttributeType(name)); err != nil {
								t.Fatal(err)
							}
						}
						plan := w.plan(w.config(values))
						if got := f.menus[path][0]; !maps.Equal(got, item) {
							t.Errorf("the router has %v, and had %v", got, item)
						}
						if len(plan.Diagnostics) > 0 || len(plan.RequiresReplace) > 0 || !w.decode(plan.PlannedState).RawEquals(w.state) {
							t.Errorf("the plan: %s\n%#v\n%#v", diagText(plan.Diagnostics), w.decode(plan.PlannedState), w.state)
						}
						for _, name := range old.Secrets {
							if !slices.Contains(server.writeOnly[old.Resource].secrets, name) {
								t.Errorf("%s has no twin", name)
							} else if got := w.state.GetAttr(name); !got.RawEquals(cty.StringVal("In-the-state-of-"+name)) || w.version(name) != -1 {
								t.Errorf("%s is %#v with the version %d", name, got, w.version(name))
							}
						}

						// The check of the configuration says the same as without the twins: some values of these states are not valid.
						before := *w
						before.ty = r.CoreConfigSchema().ImpliedType()
						says := func(server tfprotov5.ProviderServer, w *writeOnlyServer, newer bool) string {
							t.Helper()
							resp, err := server.ValidateResourceTypeConfig(t.Context(), &tfprotov5.ValidateResourceTypeConfigRequest{TypeName: old.Resource,
								Config: w.encode(w.config(values)), ClientCapabilities: &tfprotov5.ValidateResourceTypeConfigClientCapabilities{WriteOnlyAttributesAllowed: newer}})
							if err != nil {
								t.Fatal(err)
							}
							all := []string{} // In the order of a map. Where one of two is needed, the twin is a third.
							for _, d := range resp.Diagnostics {
								all = append(all, strings.ReplaceAll(diagText([]*tfprotov5.Diagnostic{d}), ",private_key_wo,", ","))
							}
							return strings.Join(slices.Sorted(slices.Values(all)), "\n")
						}
						for _, what := range []string{"the secrets", "secrets from another resource"} {
							for _, newer := range []bool{false, true} { // Terraform older than 1.11, and a newer one.
								if got, want := says(server, w, newer), says(without, &before, newer); got != want {
									t.Errorf("%s: %q, and was %q", what, got, want)
								}
							}
							for _, name := range old.Secrets {
								values[name] = cty.UnknownVal(cty.String)
							}
						}
					})
				}
			}
		}
	}
}

// A secret that is there, and another item of the router: the name of an LTE interface selects it. The other modem gets the
// PIN with the same version, too, and no other change sends it: three wrong ones lock a SIM card.
func TestWriteOnlySecretOfAnotherItem(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const path, pin = "/interface/lte", "Pin-of-the-card"
	server, f := writeOnlyTestServer(t, func(*schema.Provider) map[string][]string { return writeOnlyTable })
	f.settings[path], f.menus[path] = true, []MikrotikItem{{".id": "*1", "name": "lte1"}, {".id": "*2", "name": "lte2"}}
	w := newWriteOnlyServer(t, server, f, "routeros_interface_lte")
	w.secrets = []string{pin}
	values := map[string]cty.Value{"name": cty.StringVal("lte1"), "pin_wo": cty.StringVal(pin), "pin_wo_version": cty.NumberIntVal(1)}
	sent := 0
	f.broken = func(_, _ string, item MikrotikItem) bool {
		if _, ok := item["pin"]; ok {
			sent++
		}
		return false
	}
	apply := func(what string, want int, ignored ...string) {
		t.Helper()
		sent = 0
		if err := w.apply(w.config(values), ignored...); err != "" {
			t.Fatalf("%s: %s", what, err)
		}
		w.refresh()
		if sent != want || w.version("pin") != 1 {
			t.Errorf("%s: the PIN was sent %d times, want %d, and the version is %d", what, sent, want, w.version("pin"))
		}
	}
	apply("the create", 1)
	values["comment"] = cty.StringVal("b")
	apply("another comment", 0)
	values["name"] = cty.StringVal("lte2")
	apply("another name", 1)
	if got := f.menus[path][1]["pin"]; got != pin {
		t.Errorf("the other modem has the PIN %q", got)
	}
	values["name"] = cty.StringVal("lte1")
	delete(f.menus[path][0], "pin")
	apply("another name, and the twin ignored", 1, "pin_wo")
	if got := f.menus[path][0]["pin"]; got != pin {
		t.Errorf("the first modem has the PIN %q", got)
	}
	// The state keeps lte1 with ignore_changes for the name, whatever the configuration says: each apply is for the same modem.
	values["name"] = cty.StringVal("lte2")
	for i, ignored := range [][]string{{"name"}, {"name"}, {"name", "pin_wo"}, {"name", "pin", "pin_wo", "pin_wo_version"}} {
		values["comment"] = cty.StringVal(fmt.Sprint("ignored ", i))
		apply(fmt.Sprintf("another comment with %v ignored", ignored), 0, ignored...)
		if got := f.menus[path][0]["comment"]; got != fmt.Sprint("ignored ", i) {
			t.Errorf("the first modem has the comment %q", got)
		}
	}
}

// A secret that had to be there in an older release is not in its record. The state is a record all the same: a removal that the router
// cannot do is refused, and not taken for what an import has brought in.
func TestWriteOnlyRecordOfAnOlderRelease(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const path, until = "/routing/rip/keys", "2030-01-01 00:00:00"
	server, f := writeOnlyTestServer(t, func(*schema.Provider) map[string][]string { return writeOnlyTable })
	f.menus[path] = []MikrotikItem{{".id": "*1", "chain": "a", "key": "in-the-state", "key-id": "1", "valid-till": until}}
	text := cty.StringVal
	values := map[string]cty.Value{"chain": text("a"), "key": text("in-the-state"), "key_id": cty.NumberIntVal(1)}
	w := newWriteOnlyServer(t, server, f, "routeros_routing_rip_keys")
	w.state = withValues(w.config(values), map[string]cty.Value{"id": text("*1"), "valid_till": text(until)})
	w.private = []byte(`{"configured":["valid_till"]}`)
	for _, refreshed := range []bool{false, true} {
		if refreshed {
			w.refresh()
		}
		if got := diagText(w.plan(w.config(values)).Diagnostics); !strings.Contains(got, "valid_till cannot be removed from the configuration") {
			t.Errorf("refreshed %v: the plan says %q", refreshed, got)
		}
	}
	delete(values, "key")
	values["valid_till"], values["key_wo"], values["key_wo_version"] = text(until), text("First-Secret-1"), cty.NumberIntVal(1)
	w.secrets = []string{"First-Secret-1"}
	if err := w.apply(w.config(values)); err != "" {
		t.Fatal(err)
	}
	if names, _ := configured(w.private); !slices.Equal(names, []string{"key", "valid_till"}) {
		t.Errorf("the record next to the twin has %v", names)
	}
}

// The secret is in the state, and the configuration has its twin instead, with ignore_changes for both of its lines: for each secret the
// plan looks like the removal, and nothing may clear it. An item without a secret loses nothing.
func TestWriteOnlySecretsOfAllResourcesBothIgnored(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	server, f := writeOnlyTestServer(t, func(*schema.Provider) map[string][]string { return writeOnlyTable })
	f.version, RouterOSVersion = "7.26", "7.26"
	n := 0
	for _, c := range writeOnlyCases(server) {
		for _, name := range c.secrets {
			n++
			for _, had := range []string{"in-the-state", ""} {
				if had == "" && slices.Contains(server.writeOnly[c.resource].required, name) {
					continue
				}
				t.Run(fmt.Sprintf("%s/%s/%v", c.resource, name, had != ""), func(t *testing.T) {
					w := newWriteOnlyServer(t, server, f, c.resource)
					s := Provider().ResourcesMap[c.resource].Schema
					path := s[MetaResourcePath].Default.(string)
					f.menus[path] = nil
					if item, ok := writeOnlySettings[path]; ok {
						f.settings[path], f.menus[path] = true, []MikrotikItem{maps.Clone(item)}
					}
					values := c.required(s, w.ty)
					if delete(values, name); had != "" {
						values[name] = cty.StringVal(had)
					}
					if err := w.apply(w.config(values)); err != "" {
						t.Fatal(err)
					}
					if had == "" { // As RouterOS shows it for some menus.
						f.menus[path][len(f.menus[path])-1][attributeFields(s)[name]] = ""
					}
					w.refresh()
					before, state := maps.Clone(f.menus[path][len(f.menus[path])-1]), w.state

					w.secrets = []string{"First-Secret-1"}
					delete(values, name)
					values[name+writeOnlySuffix], values[name+writeOnlyVersionSuffix] = cty.StringVal("First-Secret-1"), cty.NumberIntVal(1)
					if _, ok := s[KeyComment]; ok && had == "" { // Without another change there is no apply.
						values[KeyComment], before[KeyComment] = cty.StringVal("b"), "b"
					}
					err := w.apply(w.config(values), name+writeOnlySuffix, name+writeOnlyVersionSuffix)
					loses := had != "" && !staysOnRouter(server, c.resource, name)
					if refused := strings.Contains(err, name+"_wo would not be sent") || strings.Contains(err, name+" cannot be removed from the configuration"); refused != loses || err != "" && !refused {
						t.Errorf("says %q", err)
					}
					if got := f.menus[path][len(f.menus[path])-1]; !maps.Equal(got, before) {
						t.Errorf("the router has %v, and had %v", got, before)
					}
					if had != "" && !w.state.RawEquals(state) {
						t.Errorf("the state is %#v\nand was %#v", w.state, state)
					}
				})
			}
		}
	}
	if n < 103 {
		t.Errorf("only %d secrets", n)
	}
}

// The twin has sent the secret, and the configuration has another one itself, with ignore_changes for it and for the version: the plan shows
// neither, and the apply of another change does not send or clear anything.
func TestWriteOnlySecretItselfIgnored(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const path, first = "/ppp/secret", "First-Secret-1"
	server, f := writeOnlyTestServer(t, func(*schema.Provider) map[string][]string { return writeOnlyTable })
	for _, ignored := range [][]string{{"password", "password_wo_version"}, {"password", "password_wo", "password_wo_version"}} {
		f.menus[path] = nil
		w := newWriteOnlyServer(t, server, f, "routeros_ppp_secret")
		w.secrets = []string{first}
		values := map[string]cty.Value{"name": cty.StringVal("a"), "password_wo": cty.StringVal(first), "password_wo_version": cty.NumberIntVal(1)}
		if err := w.apply(w.config(values)); err != "" {
			t.Fatal(err)
		}
		delete(values, "password_wo")
		delete(values, "password_wo_version")
		values["password"], values["comment"] = cty.StringVal("another"), cty.StringVal("b")
		if err := w.apply(w.config(values), ignored...); err != "" {
			t.Fatal(err)
		}
		if item := f.menus[path][0]; item["password"] != first || item["comment"] != "b" || w.version("password") != 1 || !w.state.GetAttr("password").IsNull() {
			t.Errorf("%v: the router has %v, and the state %#v", ignored, item, w.state)
		}
	}
}
