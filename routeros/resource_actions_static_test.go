package routeros

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// staticTestClient answers every read with items and keeps the writes.
type staticTestClient struct {
	transport TransportType
	items     []MikrotikItem
	writes    []staticTestWrite
}

type staticTestWrite struct {
	method crudMethod
	path   string
	item   MikrotikItem
}

func (c *staticTestClient) GetExtraParams() *ExtraParams { return &ExtraParams{} }
func (c *staticTestClient) GetTransport() TransportType  { return c.transport }
func (c *staticTestClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	if method == crudRead {
		switch res := result.(type) {
		case *[]MikrotikItem:
			*res = append([]MikrotikItem{}, c.items...)
		case *MikrotikItem: // the settings of a menu
			*res = c.items[0]
		}
		return nil
	}
	c.writes = append(c.writes, staticTestWrite{method, url.Path, item})
	return nil
}

func staticTestSetVersion(t *testing.T) {
	prev := RouterOSVersion
	RouterOSVersion = "7.25.3"
	t.Cleanup(func() { RouterOSVersion = prev })
}

// staticTestConfig is a configuration with the given values and the rest unset.
func staticTestConfig(r *schema.Resource, values map[string]cty.Value) cty.Value {
	config := map[string]cty.Value{}
	for name, ty := range r.CoreConfigSchema().ImpliedType().AttributeTypes() {
		config[name] = cty.NullVal(ty)
		if v, ok := values[name]; ok {
			config[name] = v
		}
	}
	return cty.ObjectVal(config)
}

// staticTestDiff plans as the SDK does for Terraform: the configuration goes
// along with the state and with the plan.
func staticTestDiff(r *schema.Resource, state *terraform.InstanceState, values map[string]cty.Value) (*terraform.InstanceDiff, error) {
	config := staticTestConfig(r, values)
	state.RawConfig = config
	return r.SimpleDiff(context.Background(), state, terraform.NewResourceConfigShimmed(config, r.CoreConfigSchema()), nil)
}

// A value unset on the router outside Terraform leaves the state, and the plan
// sets it again. A read that finds nothing changed plans nothing.
func TestReadAnew(t *testing.T) {
	staticTestSetVersion(t)
	r := ResourceRoutingOspfInterface()
	prior := map[string]string{"id": "*1", "area": "a", "auth": "sha256", "auth_key": "key", "passive": "true",
		"auth_id": "7", "comment": "c", "cost": "20", "dr": "192.0.2.1", "state": "dr"}
	config := map[string]cty.Value{"area": cty.StringVal("a"), "auth": cty.StringVal("sha256"),
		"auth_key": cty.StringVal("key"), "auth_id": cty.NumberIntVal(7), "comment": cty.StringVal("c"),
		"passive": cty.True}
	full := MikrotikItem{".id": "*1", "area": "a", "auth": "sha256", "auth-key": "key", "auth-id": "7", "comment": "c",
		"passive": "", "cost": "20", "dr": "192.0.2.1", "state": "dr"}

	for _, transport := range []TransportType{TransportAPI, TransportREST} {
		for _, tc := range []struct{ missing, attribute, want string }{
			{"", "", ""},
			{"auth", "auth", ""},
			{"auth-key", "auth_key", ""},
			{"auth-id", "auth_id", "0"},
			{"comment", "comment", ""},
			{"passive", "passive", "false"},
			{"dr", "dr", ""},
			{"state", "state", ""},
		} {
			t.Run(fmt.Sprintf("%v/%s", transport, tc.missing), func(t *testing.T) {
				item := MikrotikItem{}
				for k, v := range full {
					if k != tc.missing {
						item[k] = v
					}
				}
				d := r.Data(&terraform.InstanceState{ID: "*1", Attributes: prior})
				c := &staticTestClient{transport: transport, items: []MikrotikItem{item}}
				if diags := r.ReadContext(context.Background(), d, c); len(diags) != 0 {
					t.Fatal(diags)
				}
				state := d.State()
				for name, want := range prior {
					if name == tc.attribute {
						want = tc.want
					}
					if got := state.Attributes[name]; got != want {
						t.Errorf("%s = %q in the state, want %q", name, got, want)
					}
				}
				diff, err := staticTestDiff(r, state, config)
				if err != nil {
					t.Fatal(err)
				}
				_, configured := config[tc.attribute]
				if planned := diff != nil && !diff.Empty(); planned != configured {
					t.Errorf("planned a change: %v, want %v (%v)", planned, configured, diff)
				}
			})
		}
	}
}

// The same for values only some RouterOS menus leave out.
func TestReadAnewInterfaces(t *testing.T) {
	staticTestSetVersion(t)
	for _, tc := range []struct {
		resource                *schema.Resource
		attribute, value, unset string
	}{
		{ResourceInterfaceL2tpEther(), "unmanaged_mode", "true", "false"},
		{ResourceInterfaceIpipv6(), "keepalive", "10s,10", ""},
		{ResourceInterfaceBridgeHost(), "on_interface", "ether3", ""},
		{ResourceInterfaceBridgePortMstOverride(), "internal_path_cost", "100", "0"},
		{ResourceInterfaceBridgeMsti(), "comment", "t028", ""},
		{ResourceInterfaceIpipv6(), "ipsec_secret", "key", ""},
	} {
		d := tc.resource.Data(&terraform.InstanceState{ID: "*1", Attributes: map[string]string{"id": "*1",
			tc.attribute: tc.value}})
		c := &staticTestClient{transport: TransportREST, items: []MikrotikItem{{".id": "*1"}}}
		if diags := tc.resource.ReadContext(context.Background(), d, c); len(diags) != 0 {
			t.Fatal(diags)
		}
		if got := d.State().Attributes[tc.attribute]; got != tc.unset {
			t.Errorf("%s = %q in the state, want %q", tc.attribute, got, tc.unset)
		}
	}
}

func TestImportStatic(t *testing.T) {
	static := MikrotikItem{".id": "*1", "address": "192.0.2.1", "dynamic": "false"}
	unmarked := MikrotikItem{".id": "*2", "address": "192.0.2.1"}
	dynamic := MikrotikItem{".id": "*3", "address": "192.0.2.1", "dynamic": "true"}
	helper := MikrotikItem{".id": "*4", "name": "sip"}

	for _, tc := range []struct {
		resource  *schema.Resource
		id        string
		items     []MikrotikItem
		want, err string
	}{
		{ResourceIpArp(), "address=192.0.2.1", []MikrotikItem{static}, "*1", ""},
		{ResourceIpArp(), "address=192.0.2.1", []MikrotikItem{unmarked}, "*2", ""},
		{ResourceIpArp(), "address=192.0.2.1", []MikrotikItem{dynamic, static}, "*1", ""},
		{ResourceIpArp(), "*1", []MikrotikItem{static}, "*1", ""},
		{ResourceIpArp(), "address=192.0.2.1", []MikrotikItem{dynamic}, "", "is dynamic"},
		{ResourceIpArp(), "*3", []MikrotikItem{dynamic}, "", "is dynamic"},
		{ResourceIpArp(), "address=192.0.2.1", []MikrotikItem{static, unmarked}, "", "2 /ip/arp items"},
		{ResourceIpArp(), "address=192.0.2.1", nil, "", "no /ip/arp item"},
		{ResourceIpArp(), "192.0.2.1", []MikrotikItem{static}, "", "field=value"},
		// The bridge learns the address of a host on one port while another has a static entry for it.
		{ResourceInterfaceBridgeHost(), "mac-address=02:00:00:00:00:20", []MikrotikItem{dynamic, static}, "*1", ""},
		{ResourceInterfaceBridgeHost(), "mac-address=02:00:00:00:00:20", []MikrotikItem{dynamic}, "", "is dynamic"},
		{ResourceIpFirewallServicePort(), "sip", []MikrotikItem{helper}, "sip", ""},
		{ResourceIpFirewallServicePort(), "*4", []MikrotikItem{helper}, "sip", ""},
	} {
		d := tc.resource.Data(&terraform.InstanceState{ID: tc.id})
		res, err := tc.resource.Importer.StateContext(context.Background(), d,
			&staticTestClient{transport: TransportREST, items: tc.items})
		switch {
		case tc.err != "":
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%s: error %v, want %q", tc.id, err, tc.err)
			}
		case err != nil:
			t.Errorf("%s: %v", tc.id, err)
		case res[0].Id() != tc.want:
			t.Errorf("%s: ID %q, want %q", tc.id, res[0].Id(), tc.want)
		}
	}
}

// An update reads again: what RouterOS no longer reports is not kept.
func TestUpdateReadsAnew(t *testing.T) {
	staticTestSetVersion(t)
	for _, tc := range []struct {
		name      string
		resource  *schema.Resource
		state     map[string]string
		config    map[string]cty.Value
		reply     MikrotikItem
		attribute string
	}{
		{"current_defaults", ResourceSystemCertificateSettings(),
			map[string]string{"builtin_trust_store.#": "1", "builtin_trust_store.0": "default",
				"current_defaults.#": "1", "current_defaults.0": "fetch"},
			map[string]cty.Value{"builtin_trust_store": cty.SetVal([]cty.Value{cty.StringVal("dns")})},
			MikrotikItem{"builtin-trust-store": "dns", "crl-use": "false"}, "current_defaults.#"},
		{"dr", ResourceRoutingOspfInterface(),
			map[string]string{"area": "a", "cost": "20", "dr": "192.0.2.1"},
			map[string]cty.Value{"area": cty.StringVal("a"), "cost": cty.NumberIntVal(30)},
			MikrotikItem{".id": "*1", "area": "a", "cost": "30"}, "dr"},
	} {
		for _, transport := range []TransportType{TransportAPI, TransportREST} {
			t.Run(fmt.Sprintf("%s/%v", tc.name, transport), func(t *testing.T) {
				state := &terraform.InstanceState{ID: "*1", Attributes: tc.state}
				diff, err := staticTestDiff(tc.resource, state, tc.config)
				if err != nil || diff == nil {
					t.Fatalf("diff %v, error %v", diff, err)
				}
				diff.RawConfig = staticTestConfig(tc.resource, tc.config)
				c := &staticTestClient{transport: transport, items: []MikrotikItem{tc.reply}}
				after, diags := tc.resource.Apply(context.Background(), state, diff, c)
				if diags.HasError() {
					t.Fatal(diags)
				}
				if len(c.writes) != 1 {
					t.Errorf("want one write, got %v", c.writes)
				}
				if got := after.Attributes[tc.attribute]; got != "" && got != "0" {
					t.Errorf("%s = %q in the state after the update", tc.attribute, got)
				}
			})
		}
	}
}

// RouterOS reports current-defaults only with the trust store default, so a
// change of the trust store makes them unknown, and nothing else does.
func TestCurrentDefaultsPlan(t *testing.T) {
	r := ResourceSystemCertificateSettings()
	for _, tc := range []struct {
		store, crlStore string
		unknown         bool
	}{{"dns", "ram", true}, {"default", "system", false}} {
		state := &terraform.InstanceState{ID: "x", Attributes: map[string]string{"builtin_trust_store.#": "1",
			"builtin_trust_store.0": "default", "crl_store": "ram", "current_defaults.#": "1", "current_defaults.0": "fetch"}}
		diff, err := staticTestDiff(r, state, map[string]cty.Value{"crl_store": cty.StringVal(tc.crlStore),
			"builtin_trust_store": cty.SetVal([]cty.Value{cty.StringVal(tc.store)})})
		if err != nil || diff == nil {
			t.Fatalf("%s: diff %v, error %v", tc.store, diff, err)
		}
		attr := diff.Attributes["current_defaults.#"]
		if unknown := attr != nil && attr.NewComputed; unknown != tc.unknown {
			t.Errorf("%s: known after apply %v, want %v (%v)", tc.store, unknown, tc.unknown, diff)
		}
	}
}

// RouterOS reports asterisks for a secret to a user without the policy
// "sensitive": the state keeps the secret, and the plan shows no change.
func TestHiddenSecrets(t *testing.T) {
	staticTestSetVersion(t)
	key := strings.Repeat("0a", 32)
	for _, tc := range []struct {
		name     string
		resource *schema.Resource
		config   map[string]cty.Value
		reply    MikrotikItem
		secret   string
		want     map[string]string
	}{
		{"string", ResourceRoutingOspfInterface(),
			map[string]cty.Value{"area": cty.StringVal("a"), "auth_key": cty.StringVal("key")},
			MikrotikItem{".id": "*1", "area": "a", "auth-key": hiddenSecret}, "auth_key",
			map[string]string{"auth_key": "key"}},
		{"list", ResourceToolRomon(),
			map[string]cty.Value{"secrets": cty.ListVal([]cty.Value{cty.StringVal("a"), cty.StringVal("b")})},
			MikrotikItem{"enabled": "false", "secrets": hiddenSecret}, "secrets",
			map[string]string{"secrets.#": "2", "secrets.0": "a", "secrets.1": "b"}},
		{"keymat", ResourceSystemKeymatProvider(),
			map[string]cty.Value{"name": cty.StringVal("k"), "type": cty.StringVal("hkdf"), "hkdf_secret": cty.StringVal(key)},
			MikrotikItem{".id": "*1", "name": "k", "type": "hkdf", "hkdf-secret": hiddenSecret}, "hkdf_secret",
			map[string]string{"hkdf_secret": key}},
		{"ipipv6", ResourceInterfaceIpipv6(),
			map[string]cty.Value{"name": cty.StringVal("t"), "remote_address": cty.StringVal("2001:db8::1"),
				"ipsec_secret": cty.StringVal("key")},
			MikrotikItem{".id": "*1", "name": "t", "remote-address": "2001:db8::1", "ipsec-secret": hiddenSecret},
			"ipsec_secret", map[string]string{"ipsec_secret": "key"}},
		{"l2tp_ether", ResourceInterfaceL2tpEther(),
			map[string]cty.Value{"name": cty.StringVal("t"), "circuit_id": cty.StringVal("c"), "ipsec_secret": cty.StringVal("key")},
			MikrotikItem{".id": "*1", "name": "t", "circuit-id": "c", "ipsec-secret": hiddenSecret},
			"ipsec_secret", map[string]string{"ipsec_secret": "key"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			r, c := tc.resource, &staticTestClient{transport: TransportREST, items: []MikrotikItem{tc.reply}}
			prior := map[string]string{"id": "*1"}
			for k, v := range tc.config {
				if k != tc.secret {
					prior[k] = v.AsString()
				}
			}
			state := &terraform.InstanceState{ID: "*1", Attributes: prior}
			diff, err := staticTestDiff(r, state, tc.config)
			if err != nil || diff == nil {
				t.Fatalf("diff %v, error %v", diff, err)
			}
			diff.RawConfig = staticTestConfig(r, tc.config)
			state, diags := r.Apply(ctx, state, diff, c)
			if diags.HasError() {
				t.Fatal(diags)
			}
			check := func(when string) {
				t.Helper()
				for k, want := range tc.want {
					if got := state.Attributes[k]; got != want {
						t.Errorf("%s: %s = %q, want %q", when, k, got, want)
					}
				}
			}
			check("update")
			d := r.Data(state)
			if diags := r.ReadContext(ctx, d, c); len(diags) != 0 {
				t.Fatal(diags)
			}
			state = d.State()
			check("refresh")
			if diff, err := staticTestDiff(r, state, tc.config); err != nil || diff != nil && !diff.Empty() {
				t.Errorf("planned %v, error %v", diff, err)
			}

			// An import has no secret to keep, and must not take the asterisks for one.
			d = r.Data(&terraform.InstanceState{ID: "*1"})
			if diags := r.ReadContext(ctx, d, c); len(diags) != 0 {
				t.Fatal(diags)
			}
			for k, v := range d.State().Attributes {
				if v == hiddenSecret {
					t.Errorf("import: %s = %q", k, v)
				}
			}
		})
	}
}

// The entry for all interfaces is taken over and left behind, and RouterOS
// gets no argument it refuses there.
func TestRomonPortAll(t *testing.T) {
	staticTestSetVersion(t)
	ctx := context.Background()
	r := ResourceToolRomonPort()
	all := MikrotikItem{".id": "*1", "interface": "all", "cost": "100", "forbid": "false", "disabled": "false"}

	for _, transport := range []TransportType{TransportAPI, TransportREST} {
		c := &staticTestClient{transport: transport, items: []MikrotikItem{all}}
		config := map[string]cty.Value{"interface": cty.StringVal("all"), "forbid": cty.True, "disabled": cty.False}

		diff, err := staticTestDiff(r, &terraform.InstanceState{}, config)
		if err != nil {
			t.Fatal(err)
		}
		diff.RawConfig = staticTestConfig(r, config)
		state, diags := r.Apply(ctx, &terraform.InstanceState{}, diff, c)
		if diags.HasError() || state.ID != "*1" {
			t.Fatalf("create: %v, ID %v", diags, state)
		}
		if len(c.writes) != 1 || c.writes[0].method != crudUpdate {
			t.Fatalf("create: want one update, got %v", c.writes)
		}

		d := r.Data(&terraform.InstanceState{ID: "*1", RawConfig: staticTestConfig(r, config),
			Attributes: map[string]string{"interface": "all", "forbid": "true"}})
		if diags := r.UpdateContext(ctx, d, c); diags.HasError() {
			t.Fatal(diags)
		}
		if len(c.writes) != 2 {
			t.Fatalf("update: want one more write, got %v", c.writes)
		}
		for _, w := range c.writes {
			_, iface := w.item["interface"]
			_, disabled := w.item["disabled"]
			if iface || disabled || w.item["forbid"] != "yes" && w.item["forbid"] != "true" {
				t.Errorf("sent %v, want forbid and neither interface nor disabled", w.item)
			}
		}

		diags = r.DeleteContext(ctx, d, c)
		if diags.HasError() || len(diags) != 1 || diags[0].Severity != diag.Warning {
			t.Errorf("delete: want one warning, got %v", diags)
		}
		if len(c.writes) != 2 || d.Id() != "" {
			t.Errorf("delete: writes %v, ID %q", c.writes[2:], d.Id())
		}
	}

	if _, err := staticTestDiff(r, &terraform.InstanceState{},
		map[string]cty.Value{"interface": cty.StringVal("all"), "disabled": cty.True}); err == nil {
		t.Error("disabled entry for all interfaces: no error")
	}

	// The disabled of the port before is not in the configuration.
	if _, err := staticTestDiff(r, &terraform.InstanceState{ID: "*2", Attributes: map[string]string{"id": "*2",
		"interface": "ether2", "disabled": "true"}},
		map[string]cty.Value{"interface": cty.StringVal("all")}); err != nil {
		t.Errorf("disabled port to all: %v", err)
	}

	// From one interface to all and back is another entry; between two interfaces it is not.
	for _, tc := range []struct {
		from, to string
		replace  bool
	}{{"all", "ether2", true}, {"ether2", "all", true}, {"ether2", "ether3", false}} {
		diff, err := staticTestDiff(r, &terraform.InstanceState{ID: "*1", Attributes: map[string]string{"id": "*1",
			"interface": tc.from}}, map[string]cty.Value{"interface": cty.StringVal(tc.to)})
		if err != nil || diff == nil {
			t.Fatalf("%v: %v %v", tc, diff, err)
		}
		if diff.RequiresNew() != tc.replace {
			t.Errorf("%s to %s: replaced %v, want %v", tc.from, tc.to, diff.RequiresNew(), tc.replace)
		}
	}
}

// Another type is a new provider, without the secret of the old one.
func TestKeymatProviderType(t *testing.T) {
	r := ResourceSystemKeymatProvider()
	state := &terraform.InstanceState{ID: "*1", Attributes: map[string]string{"id": "*1", "name": "k", "type": "hkdf",
		"hkdf_secret": strings.Repeat("00", 32), "hkdf_hash": "sha256"}}
	config := map[string]cty.Value{"name": cty.StringVal("k"), "type": cty.StringVal("qkd"),
		"qkd_address": cty.StringVal("192.0.2.1")}
	diff, err := staticTestDiff(r, state, config)
	if err != nil {
		t.Fatal(err)
	}
	if !diff.RequiresNew() {
		t.Error("the type changes in place")
	}
	// Terraform then plans the new one without the old state.
	if diff, err = staticTestDiff(r, &terraform.InstanceState{}, config); err != nil {
		t.Fatal(err)
	}
	diff.RawConfig = staticTestConfig(r, config)
	c := &staticTestClient{transport: TransportREST}
	_, _ = r.Apply(context.Background(), &terraform.InstanceState{}, diff, c)
	for _, w := range c.writes {
		for k := range w.item {
			if strings.HasPrefix(k, "hkdf") {
				t.Errorf("sent %s to a qkd provider", k)
			}
		}
	}
	if len(c.writes) == 0 {
		t.Error("nothing was sent")
	}
}

func TestKeymatProviderKeySize(t *testing.T) {
	validate := ResourceSystemKeymatProvider().Schema["key_size"].ValidateFunc
	for size, valid := range map[int]bool{-8: false, 0: false, 8: true, 12: false, 128: true, 256: true} {
		if _, errs := validate(size, "key_size"); (len(errs) == 0) != valid {
			t.Errorf("%d: errors %v, want valid %v", size, errs, valid)
		}
	}
}

func TestBuiltinTrustStoreKeywordAlone(t *testing.T) {
	r := ResourceSystemCertificateSettings()
	for _, tc := range []struct {
		values []string
		valid  bool
	}{
		{[]string{"default"}, true}, {[]string{"untrusted"}, true}, {[]string{"dns", "fetch"}, true},
		{[]string{"default", "dns"}, false}, {[]string{"all", "fetch"}, false}, {[]string{"default", "untrusted"}, false},
	} {
		var values []cty.Value
		for _, v := range tc.values {
			values = append(values, cty.StringVal(v))
		}
		_, err := staticTestDiff(r, &terraform.InstanceState{},
			map[string]cty.Value{"builtin_trust_store": cty.SetVal(values)})
		if (err == nil) != tc.valid {
			t.Errorf("%v: error %v, want valid %v", tc.values, err, tc.valid)
		}
	}
}
