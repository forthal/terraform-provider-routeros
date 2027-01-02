package routeros

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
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
		if p, now := planned.GetAttr(name), w.state.GetAttr(name); !p.RawEquals(now) {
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
			values := map[string]cty.Value{}
			for name, attr := range s {
				if attr.Required {
					values[name] = valueFor(w.ty.AttributeType(name), "a")
				}
			}
			maps.Copy(values, c.needs)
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

// Each state of the secret, each way to ignore changes, and each way the item has come to be. In no case a plan or a state has
// the secret (writeOnlyServer.clean), and the router gets it only with a version that the plan has shown.
func TestWriteOnlySecretIgnoredInEachState(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const menu, old, first, next = "/ppp/secret", "in-the-state", "First-Secret-1", "Second-Secret-2"
	const password, twin, version = "password", "password_wo", "password_wo_version"
	ignored := map[string][]string{"nothing": nil, "the version": {version}, "the twin": {twin}, "both": {twin, version},
		"the secret": {password}, "the secret and the twin": {password, twin}, "the secret and the version": {password, version}, "all": {password, twin, version}}
	server, f := writeOnlyTestServer(t, allWriteOnly)
	for _, item := range []string{"with a password", "without one", "imported"} {
		for _, before := range []int64{-1, 1, writeOnlyUnsure} { // -1 is no version.
			for what, ignore := range ignored {
				t.Run(fmt.Sprintf("%s/%d/%s", item, before, what), func(t *testing.T) {
					f.menus[menu] = nil
					w := newWriteOnlyServer(t, server, f, "routeros_ppp_secret")
					w.secrets = []string{first, next}
					values := map[string]cty.Value{"name": cty.StringVal("a")}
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
						f.menus[menu] = []MikrotikItem{{".id": "*7", "name": "a", password: had}}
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

					values[twin], values[version], values["comment"] = cty.StringVal(next), cty.NumberIntVal(2), cty.StringVal("b")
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
						if (had != "") != strings.Contains(err, "password_wo would not be sent") {
							t.Errorf("the apply says %q", err)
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
	if taken := r.taken(null, config, r.values(null, config).twins); !taken["key"].IsNull() || taken["key"].Type() != cty.String {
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
