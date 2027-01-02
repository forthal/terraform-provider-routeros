package routeros

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// neverRead are the sensitive attributes that no reply of RouterOS sets, by the reason.
var neverRead = map[string][]string{
	"only sent: RouterOS reports the certificate, not what it came from": {
		"routeros_system_certificate.import.cert_file_content",
		"routeros_system_certificate.import.key_file_content",
		"routeros_system_certificate.import.passphrase",
		"routeros_system_certificate.sign_via_scep.challenge_password",
	},
	"made by the provider, without a router": {
		"routeros_wireguard_keys.keys",
		"routeros_wireguard_keys.keys.preshared",
		"routeros_wireguard_keys.keys.private",
		"routeros_wireguard_keys.keys.public",
	},
}

// secretAttributes calls f for each sensitive attribute of the resources, also
// in a block or in a list that is sensitive as a whole.
func secretAttributes(resources map[string]*schema.Resource, f func(resource, attribute string, attr *schema.Schema)) {
	var walk func(resource, prefix string, s map[string]*schema.Schema, hidden bool)
	walk = func(resource, prefix string, s map[string]*schema.Schema, hidden bool) {
		for name, attr := range s {
			if hidden || attr.Sensitive {
				f(resource, prefix+name, attr)
			}
			if block, ok := attr.Elem.(*schema.Resource); ok {
				walk(resource, prefix+name+".", block.Schema, hidden || attr.Sensitive)
			}
		}
	}
	for name, r := range resources {
		walk(name, "", r.Schema, false)
	}
}

// hiddenSecretValues returns two values of the attribute as RouterOS reports
// them and as they are in a configuration, and the field that has them.
func hiddenSecretValues(r *schema.Resource, name string, attr *schema.Schema) (field string, reply [2]string, config [2]cty.Value) {
	field = routerOSField(r)(name)
	for i, v := range []string{strings.Repeat("0a", 32), strings.Repeat("0b", 32)} {
		reply[i] = v
		switch attr.Type {
		case schema.TypeList:
			config[i] = cty.ListVal([]cty.Value{cty.StringVal(v)})
		case schema.TypeSet:
			config[i] = cty.SetVal([]cty.Value{cty.StringVal(v)})
		case schema.TypeMap:
			config[i] = cty.MapVal(map[string]cty.Value{"passphrase": cty.StringVal(v), "wps": cty.StringVal("disable")})
		default:
			config[i] = cty.StringVal(v)
		}
	}
	if attr.Type == schema.TypeMap {
		field += ".passphrase"
	}
	return field, reply, config
}

// A login without the policy sensitive gets asterisks for a secret. For every
// sensitive attribute the state then keeps the secret, a real other value on the
// router still shows, an import does not take the asterisks for the secret, and
// a refused update leaves a change to plan. The asterisks an older release saved
// in the state are gone after a read (but for the keys of a WireGuard peer), and no create or update sends them. A new
// attribute is in this test on its own.
func TestHiddenSecretsOfAllResources(t *testing.T) {
	staticTestSetVersion(t)
	resources := Provider().ResourcesMap
	reasons, used, count, updated, created := map[string]string{}, map[string]bool{}, 0, 0, 0
	for reason, attributes := range neverRead {
		for _, a := range attributes {
			reasons[a] = reason
		}
	}
	secretAttributes(resources, func(resource, name string, attr *schema.Schema) {
		key := resource + "." + name
		if reasons[key] != "" {
			used[key] = true
			return
		}
		count++
		t.Run(key, func(t *testing.T) {
			if strings.Contains(name, ".") {
				t.Fatal("keepHidden does not look into blocks: extend it, or add the attribute to neverRead with the reason")
			}
			r, ctx := resources[resource], context.Background()
			if since := MinVersionAttributes()[GetMetadata(r.Schema).Path][name]; since != "" { // The plan refuses it before.
				defer func(v string) { RouterOSVersion = v }(RouterOSVersion)
				RouterOSVersion = since
			}
			field, reply, value := hiddenSecretValues(r, name, attr)

			// The item, with what the resource requires.
			config, state, item := map[string]cty.Value{}, map[string]string{"id": "*1"}, MikrotikItem{".id": "*1"}
			for n, a := range r.Schema {
				if !a.Required || n == name {
					continue
				}
				switch a.Type {
				case schema.TypeInt:
					config[n], state[n] = cty.NumberIntVal(1), "1"
				case schema.TypeString:
					config[n], state[n] = cty.StringVal("x"), "x"
				default:
					continue
				}
				item[routerOSField(r)(n)] = state[n]
			}
			if resource == "routeros_container" {
				// An update waits until it is stopped, and then until it runs.
				item["stopped"], state["running"], config["running"] = "true", "false", cty.False
			}
			switch resource { // what a create asks for
			case "routeros_interface_wireless":
				item["interface-type"] = "IPQ4019"
			case "routeros_routing_bgp_connection":
				config["instance"] = cty.StringVal("x")
			case "routeros_disk":
				config["type"], item["type"], state["type"] = cty.StringVal("ramdisk"), "ramdisk", "ramdisk"
				for prefix, more := range map[string][]string{"smb_server_": {"smb_sharing"}, "nvme_tcp_server_": {"nvme_tcp_export", "nvme_tcp_server_allow_host_name"}} {
					if !strings.HasPrefix(name, prefix) {
						continue
					}
					for _, n := range more {
						if config[n], item[routerOSField(r)(n)], state[n] = cty.StringVal("x"), "x", "x"; r.Schema[n].Type == schema.TypeBool {
							config[n], item[routerOSField(r)(n)], state[n] = cty.True, "true", "true"
						}
					}
				}
				for kind, attributes := range diskArguments {
					if slices.Contains(attributes, name) {
						config["type"], item["type"], state["type"] = cty.StringVal(kind), kind, kind
					}
				}
			}
			client := func(secret string) *staticTestClient {
				i := maps.Clone(item)
				i[field] = secret
				if attr.Type == schema.TypeMap {
					i[strings.TrimSuffix(field, "passphrase")+"wps"] = "disable"
				}
				return &staticTestClient{transport: TransportREST, items: []MikrotikItem{i}}
			}
			read := func(state *terraform.InstanceState, secret string) *terraform.InstanceState {
				t.Helper()
				d := r.Data(state)
				if diags := r.ReadContext(ctx, d, client(secret)); diags.HasError() {
					t.Fatal(diags)
				}
				return d.State()
			}
			// secretIn returns the attributes of the state that have the secret, without the count of a list.
			secretIn := func(state *terraform.InstanceState) string {
				var res []string
				for k, v := range state.Attributes {
					if (k == name || strings.HasPrefix(k, name+".")) && !strings.HasSuffix(k, "#") && !strings.HasSuffix(k, "%") &&
						!strings.HasSuffix(k, ".wps") && v != "" {
						res = append(res, v)
					}
				}
				return strings.Join(res, " ")
			}
			first := read(&terraform.InstanceState{ID: "*1", Attributes: state}, reply[0])
			if got := secretIn(first); got != reply[0] {
				t.Fatalf("a shown secret is %q in the state, want %q: is %s the field?", got, reply[0], field)
			}
			if got := secretIn(read(first, hiddenSecret)); got != reply[0] {
				t.Errorf("a hidden secret is %q in the state, want the one before", got)
			}
			if got := secretIn(read(first, reply[1])); got != reply[1] {
				t.Errorf("another secret on the router is %q in the state, want %q", got, reply[1])
			}
			if got := secretIn(read(&terraform.InstanceState{ID: "*1"}, hiddenSecret)); got != "" {
				t.Errorf("after an import the state has %q", got)
			}

			// A state of an older release has the asterisks.
			stale := func() *terraform.InstanceState {
				t.Helper()
				d := r.Data(&terraform.InstanceState{ID: "*1", Attributes: maps.Clone(state)})
				var v interface{} = hiddenSecret
				switch attr.Type {
				case schema.TypeList, schema.TypeSet:
					v = []interface{}{hiddenSecret}
				case schema.TypeMap:
					v = map[string]interface{}{"passphrase": hiddenSecret, "wps": "disable"}
				}
				if err := d.Set(name, v); err != nil {
					t.Fatal(err)
				}
				if got := secretIn(d.State()); got != hiddenSecret {
					t.Fatalf("the old state has %q", got)
				}
				return d.State()
			}
			// planned tells whether the plan changes the secret.
			planned := func(state *terraform.InstanceState) bool {
				t.Helper()
				diff, err := staticTestDiff(r, state, config)
				if err != nil {
					t.Fatal(err)
				}
				if diff != nil {
					for k, a := range diff.Attributes {
						if (k == name || strings.HasPrefix(k, name+".")) && a.Old != a.New {
							return true
						}
					}
				}
				return false
			}
			// The keys of a WireGuard peer keep the asterisks as the sign of a key that nobody has seen (keepUnseen).
			unseen := ""
			if r.Schema[MetaResourcePath].Default == "/interface/wireguard/peers" {
				unseen = hiddenSecret
			}
			refreshed := read(stale(), hiddenSecret)
			if got := secretIn(refreshed); got != unseen {
				t.Errorf("after a read the old state has %q, want %q", got, unseen)
			}
			if got := secretIn(read(stale(), reply[1])); got != reply[1] {
				t.Errorf("a secret on the router is %q in the old state, want %q", got, reply[1])
			}
			if attr.Computed && !attr.Optional {
				return
			}
			if !attr.Required && planned(refreshed) {
				t.Error("without a secret in the configuration the plan changes the one of an old state")
			}

			// A create.
			config[name] = value[0]
			if c := client(hiddenSecret); r.CreateContext != nil && resource != "routeros_container" {
				created++
				after, diags := staticTestApplyTo(t, r, &terraform.InstanceState{}, config, c)
				if diags.HasError() || !slices.ContainsFunc(c.writes, func(w staticTestWrite) bool { return w.item[field] == reply[0] }) {
					t.Fatalf("create: %v, sent %v", diags, c.writes)
				}
				if got := secretIn(after); got != reply[0] {
					t.Errorf("after a create %q is in the state, want %q", got, reply[0])
				}
			}
			if attr.ForceNew {
				return
			}

			// Another change of the resource does not send a secret that is not in the configuration, nor the
			// asterisks that ignore_changes puts there, also when nothing has refreshed the old state.
			changed := false
			for _, n := range slices.Sorted(maps.Keys(r.Schema)) {
				a := r.Schema[n]
				if n == name || !a.Optional || a.Sensitive || a.ForceNew || a.Type != schema.TypeString || reMetadataFields.MatchString(n) {
					continue
				}
				delete(config, name)
				config[n] = cty.StringVal("t035")
				diff, err := staticTestDiff(r, stale(), config)
				if err != nil && strings.Contains(err.Error(), "set the secret itself") {
					t.Fatalf("the plan of another change refuses the asterisks of the old state: %v", err)
				}
				if err != nil || diff == nil || diff.Attributes[n] == nil || diff.RequiresNew() {
					delete(config, n)
					continue
				}
				changed = true
				var ignored cty.Value
				switch attr.Type {
				case schema.TypeList:
					ignored = cty.ListVal([]cty.Value{cty.StringVal(hiddenSecret)})
				case schema.TypeSet:
					ignored = cty.SetVal([]cty.Value{cty.StringVal(hiddenSecret)})
				case schema.TypeMap:
					ignored = cty.MapVal(map[string]cty.Value{"passphrase": cty.StringVal(hiddenSecret), "wps": cty.StringVal("disable")})
				default:
					ignored = cty.StringVal(hiddenSecret)
				}
				for what, tc := range map[string]struct {
					state  *terraform.InstanceState
					secret cty.Value
				}{
					"refreshed":                    {refreshed, cty.NilVal},
					"not refreshed":                {stale(), cty.NilVal},
					"not refreshed and is ignored": {stale(), ignored},
				} {
					delete(config, name)
					if tc.secret == cty.NilVal && attr.Required {
						continue
					}
					if tc.secret != cty.NilVal {
						config[name] = tc.secret
					}
					c := client(hiddenSecret)
					after, diags := staticTestApply(t, r, maps.Clone(tc.state.Attributes), config, c)
					if diags.HasError() || len(c.writes) == 0 {
						t.Fatalf("%s: %v, sent %v", what, diags, c.writes)
					}
					for _, w := range c.writes {
						_, set := w.item[field]
						if _, unset := w.item["!"+field]; set || unset {
							t.Errorf("%s: the secret was sent: %v", what, w.item)
						}
					}
					if got := secretIn(after); got != unseen {
						t.Errorf("%s: %q is in the state after the update, want %q", what, got, unseen)
					}
				}
				// Only a state that has them lets them pass.
				config[name] = ignored
				other := refreshed
				if unseen != "" {
					other = first
				}
				if _, err := staticTestDiff(r, other.DeepCopy(), config); err == nil || !strings.Contains(err.Error(), "set the secret itself") {
					t.Errorf("the plan takes the asterisks for a secret: error %v", err)
				}
				delete(config, n)
				break
			}
			if !changed {
				t.Error("no other attribute to change")
			}

			// Another secret: planned for the item with the first one, after an import and in an old state.
			config[name] = value[1]
			if !planned(refreshed) || !planned(stale()) {
				t.Error("the secret of the configuration is not planned for an old state")
			}
			imported := read(&terraform.InstanceState{ID: "*1"}, hiddenSecret)
			if diff, err := staticTestDiff(r, imported, config); err != nil || diff == nil || diff.Empty() {
				t.Errorf("after an import nothing is planned, error %v", err)
			}
			if r.UpdateContext == nil {
				t.Fatal("no update")
			}
			updated++
			for _, refused := range []bool{false, true} {
				c := client(hiddenSecret)
				if refused {
					c.fail = errors.New("refused")
				}
				after, diags := staticTestApply(t, r, maps.Clone(first.Attributes), config, c)
				if diags.HasError() != refused {
					t.Fatalf("refused %v: %v", refused, diags)
				}
				sent := slices.ContainsFunc(c.writes, func(w staticTestWrite) bool { return w.item[field] == reply[1] })
				if !sent {
					t.Errorf("the new secret was not sent: %v", c.writes)
				}
				want := reply[1]
				if refused {
					want = reply[0]
				}
				if got := secretIn(after); got != want {
					t.Errorf("refused %v: %q is in the state, want %q", refused, got, want)
				}
				if got := planned(read(after, hiddenSecret)); got != refused {
					t.Errorf("refused %v: a change of the secret is planned: %v", refused, got)
				}
			}
			// The same once from an old state, also when nothing has refreshed it.
			for _, old := range []*terraform.InstanceState{refreshed, stale()} {
				c := client(hiddenSecret)
				after, diags := staticTestApply(t, r, maps.Clone(old.Attributes), config, c)
				sent := slices.ContainsFunc(c.writes, func(w staticTestWrite) bool { return w.item[field] == reply[1] })
				if diags.HasError() || !sent || secretIn(after) != reply[1] || planned(read(after, hiddenSecret)) {
					t.Errorf("old state with %q: %v, sent %v, the state has %q", secretIn(old), diags, c.writes, secretIn(after))
				}
			}
		})
	})
	for a, reason := range reasons {
		if !used[a] {
			t.Errorf("neverRead has %s (%s), which does not exist or is not sensitive", a, reason)
		}
	}
	if count < 90 || updated < 75 || created < 75 {
		t.Errorf("only %d attributes, updates of %d, and creates of %d", count, updated, created)
	}
}

// The asterisks are never a new secret: the plan refuses them, and a create and
// an update do before they send anything, where the plan did not know the value.
// So is writeOnlyPlaceholder, which nothing would send.
func TestHiddenSecretRefused(t *testing.T) {
	staticTestSetVersion(t)
	resources := Provider().ResourcesMap
	for _, tc := range []struct {
		resource, attribute string
		state               map[string]string
		value               cty.Value
	}{
		{"routeros_ppp_secret", "password", map[string]string{"password": "key"}, cty.StringVal(hiddenSecret)},
		{"routeros_wifi_configuration", "security.passphrase",
			map[string]string{"security.%": "2", "security.passphrase": "key", "security.wps": "disable"},
			cty.MapVal(map[string]cty.Value{"passphrase": cty.StringVal(hiddenSecret), "wps": cty.StringVal("disable")})},
		{"routeros_ppp_secret", "password", map[string]string{"password": "key"}, cty.StringVal(writeOnlyPlaceholder)},
		{"routeros_wifi_configuration", "security.passphrase",
			map[string]string{"security.%": "2", "security.passphrase": "key", "security.wps": "disable"},
			cty.MapVal(map[string]cty.Value{"passphrase": cty.StringVal(writeOnlyPlaceholder), "wps": cty.StringVal("disable")})},
		{"routeros_system_certificate", "import.passphrase", nil, cty.SetVal([]cty.Value{cty.ObjectVal(map[string]cty.Value{
			"cert_file_content": cty.NullVal(cty.String), "cert_file_name": cty.StringVal("a.pem"),
			"key_file_content": cty.NullVal(cty.String), "key_file_name": cty.NullVal(cty.String),
			"passphrase": cty.StringVal(hiddenSecret)})})},
		{"routeros_system_certificate", "sign_via_scep.challenge_password", nil, cty.SetVal([]cty.Value{cty.ObjectVal(
			map[string]cty.Value{"scep_url": cty.StringVal("http://192.0.2.1/scep"), "challenge_password": cty.StringVal(hiddenSecret),
				"ca_identity": cty.NullVal(cty.String), "on_smart_card": cty.NullVal(cty.Bool), "refresh": cty.NullVal(cty.Bool)})})},
	} {
		r := resources[tc.resource]
		name, _, _ := strings.Cut(tc.attribute, ".")
		says := tc.attribute + ` is "*****"`
		if hasText(tc.value, writeOnlyPlaceholder) {
			says = tc.attribute + " is the text that the provider has in place of a secret"
		}
		for _, id := range []string{"", "*1"} {
			state := &terraform.InstanceState{ID: id}
			if id != "" && tc.state == nil {
				continue // another value replaces the resource
			}
			if id != "" {
				state.Attributes = maps.Clone(tc.state)
				state.Attributes["id"], state.Attributes["name"] = id, "u"
			}
			config := map[string]cty.Value{"name": cty.StringVal("u"), name: tc.value}
			if _, ok := r.Schema["common_name"]; ok {
				config["common_name"] = cty.StringVal("u")
			}
			_, err := staticTestDiff(r, state, config)
			if err == nil || !strings.Contains(err.Error(), says) {
				t.Errorf("%s of %q: the plan has the error %v", tc.attribute, id, err)
			}

			// A plan that did not know the value, so the check of the plan passed.
			plan := *r
			plan.CustomizeDiff = nil
			c := &staticTestClient{transport: TransportREST, items: []MikrotikItem{{".id": "*1", "name": "u"}}}
			after, diags := staticTestApplyTo(t, &plan, state, config, c)
			if !diags.HasError() || !strings.Contains(diags[0].Summary, says) || len(c.writes) != 0 {
				t.Errorf("%s of %q: %v, sent %v", tc.attribute, id, diags, c.writes)
			}
			if id == "" && after != nil && after.ID != "" {
				t.Errorf("%s: created %v", tc.attribute, after)
			}
			if id != "" && after.Attributes[tc.attribute] != "key" {
				t.Errorf("%s: %q is in the state after the refused update", tc.attribute, after.Attributes[tc.attribute])
			}
		}
	}
}

// A resource whose only secret is in a block is checked too.
func TestHasSecretInBlock(t *testing.T) {
	for _, secret := range []bool{false, true} {
		block := &schema.Resource{Schema: map[string]*schema.Schema{"key": {Type: schema.TypeString, Optional: true, Sensitive: secret}}}
		r := &schema.Resource{Schema: map[string]*schema.Schema{"block": {Type: schema.TypeList, Optional: true, Elem: block}}}
		keepHiddenSecrets(map[string]*schema.Resource{"r": r})
		if checked := r.CustomizeDiff != nil; checked != secret {
			t.Errorf("a block with a secret %v: checked %v", secret, checked)
		}
	}
}

func TestUnhide(t *testing.T) {
	list := func(v ...interface{}) []interface{} { return v }
	for _, c := range []struct {
		name              string
		now, before, want interface{}
		hidden            bool
	}{
		{"shown", "new", "old", "new", false},
		{"hidden", hiddenSecret, "old", "old", true},
		{"part of the value", "a" + hiddenSecret, "old", "a" + hiddenSecret, false},
		{"list", list(hiddenSecret), list("a", "b"), list("a", "b"), true},
		{"list with the asterisks", list("a", hiddenSecret), list("a", "b"), list("a", hiddenSecret), false},
		{"map", map[string]interface{}{"passphrase": hiddenSecret, "wps": "disable", "eap_password": hiddenSecret},
			map[string]interface{}{"passphrase": "old", "wps": "push-button"},
			map[string]interface{}{"passphrase": "old", "wps": "disable"}, true},
		{"asterisks before", hiddenSecret, hiddenSecret, nil, true},
		{"asterisks before, shown now", "new", hiddenSecret, "new", false},
		{"list of the asterisks before", list(hiddenSecret), list(hiddenSecret), nil, true},
		{"map with the asterisks before", map[string]interface{}{"passphrase": hiddenSecret, "wps": "disable"},
			map[string]interface{}{"passphrase": hiddenSecret}, map[string]interface{}{"wps": "disable"}, true},
	} {
		got, hidden := unhide(c.now, c.before)
		if hidden != c.hidden || !equalValues(got, c.want) {
			t.Errorf("%s: %v (hidden %v), want %v (%v)", c.name, got, hidden, c.want, c.hidden)
		}
	}
}

func equalValues(a, b interface{}) bool {
	switch a := a.(type) {
	case []interface{}:
		return slices.Equal(a, b.([]interface{}))
	case map[string]interface{}:
		return maps.Equal(a, b.(map[string]interface{}))
	}
	return a == b
}
