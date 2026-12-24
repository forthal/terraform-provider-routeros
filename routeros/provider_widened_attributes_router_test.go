package routeros

import (
	"context"
	"maps"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// widenedRouter is a router with one item. It keeps what it gets, and leaves an
// argument out of its reply that has the value hides gives.
type widenedRouter struct {
	item, hides, sent MikrotikItem
	stores            map[string]string // another form for a value: 0s as unspecified
}

func (r *widenedRouter) GetExtraParams() *ExtraParams { return &ExtraParams{} }
func (r *widenedRouter) GetTransport() TransportType  { return TransportREST }
func (r *widenedRouter) SendRequest(method crudMethod, _ *URL, item MikrotikItem, result interface{}) error {
	if method == crudCreate || method == crudUpdate || method == crudPost {
		r.sent = maps.Clone(item)
		for k, v := range item {
			if k[0] == '!' {
				delete(r.item, k[1:])
			} else {
				if stored, ok := r.stores[v]; ok {
					v = stored
				}
				r.item[k] = v
			}
		}
	}
	shown := maps.Clone(r.item)
	for k, v := range r.hides {
		if shown[k] == v {
			delete(shown, k)
		}
	}
	switch res := result.(type) {
	case *[]MikrotikItem:
		*res = []MikrotikItem{shown}
	case *MikrotikItem:
		*res = shown
	}
	return nil
}

// widenedRun is a resource of Terraform and the router it is on.
type widenedRun struct {
	t      *testing.T
	name   string
	router *widenedRouter
	server *schema.GRPCProviderServer
	state  *tfprotov5.DynamicValue
}

// newWidenedRun starts with the state after an import: nothing but the ID.
func newWidenedRun(t *testing.T, name string, router *widenedRouter) *widenedRun {
	t.Helper()
	provider := Provider()
	provider.SetMeta(router)
	router.item[".id"] = "*1"
	return &widenedRun{t: t, name: name, router: router, server: schema.NewGRPCProviderServer(provider),
		state: testObject(t, name, map[string]string{"id": "*1"})}
}

func (r *widenedRun) values(v *tfprotov5.DynamicValue) map[string]cty.Value {
	r.t.Helper()
	val, err := msgpack.Unmarshal(v.MsgPack, Provider().ResourcesMap[r.name].CoreConfigSchema().ImpliedType())
	if err != nil {
		r.t.Fatal(err)
	}
	return val.AsValueMap()
}

// get is an attribute of the state, "" for null.
func (r *widenedRun) get(attr string) string { return textOf(r.values(r.state)[attr]) }

func textOf(v cty.Value) string {
	if v.IsNull() {
		return ""
	}
	return v.AsString()
}

func (r *widenedRun) read() {
	r.t.Helper()
	res, err := r.server.ReadResource(context.Background(), &tfprotov5.ReadResourceRequest{TypeName: r.name, CurrentState: r.state})
	if err != nil || len(res.Diagnostics) > 0 {
		r.t.Fatal(err, res.Diagnostics)
	}
	r.state = res.NewState
}

// plan is the value of attr in the plan, and apply applies it.
func (r *widenedRun) plan(attr string, config map[string]string) (value string, apply func()) {
	r.t.Helper()
	s := Provider().ResourcesMap[r.name]
	ty := s.CoreConfigSchema().ImpliedType()
	conf := testObject(r.t, r.name, config)
	proposed, state := r.values(conf), r.values(r.state)
	for k, v := range proposed {
		if v.IsNull() && (k == "id" || s.Schema[k] != nil && s.Schema[k].Computed) {
			proposed[k] = state[k]
		}
	}
	b, err := msgpack.Marshal(cty.ObjectVal(proposed), ty)
	if err != nil {
		r.t.Fatal(err)
	}
	plan, err := r.server.PlanResourceChange(context.Background(), &tfprotov5.PlanResourceChangeRequest{TypeName: r.name,
		PriorState: r.state, ProposedNewState: &tfprotov5.DynamicValue{MsgPack: b}, Config: conf})
	if err != nil || len(plan.Diagnostics) > 0 {
		r.t.Fatal(err, plan.Diagnostics)
	}
	return textOf(r.values(plan.PlannedState)[attr]), func() {
		r.t.Helper()
		r.router.sent = nil
		res, err := r.server.ApplyResourceChange(context.Background(), &tfprotov5.ApplyResourceChangeRequest{TypeName: r.name,
			PriorState: r.state, PlannedState: plan.PlannedState, Config: conf, PlannedPrivate: plan.PlannedPrivate})
		if err != nil || len(res.Diagnostics) > 0 {
			r.t.Fatal(err, res.Diagnostics)
		}
		r.state = res.NewState
	}
}

// with is the map m with one value more.
func with(m map[string]string, k, v string) map[string]string {
	m = maps.Clone(m)
	m[k] = v
	return m
}

// The values RouterOS does not show, or that the provider drops (unspecified).
func TestHiddenValues(t *testing.T) {
	nd := map[string]string{"interface": "b"}
	server := map[string]string{"name": "d", "interface": "b"}
	network := map[string]string{"address": "192.0.2.0/24"}
	user := map[string]string{"name": "u"}
	queue := map[string]string{"name": "q", "target": "192.0.2.1/32"}
	for _, c := range []struct {
		resource     string
		required     map[string]string
		attr         string
		hidden, word string // on the router and in the state
		other        string
		isDefault    bool // the value of an attribute that is left out
	}{
		{"routeros_ipv6_neighbor_discovery", nd, "mtu", "unspecified", "unspecified", "1400", false},
		{"routeros_ipv6_neighbor_discovery", nd, "hop_limit", "unspecified", "unspecified", "33", false},
		{"routeros_ipv6_neighbor_discovery", nd, "reachable_time", "unspecified", "0s", "5s", false},
		{"routeros_ipv6_neighbor_discovery", nd, "retransmit_interval", "unspecified", "0s", "5s", false},
		{"routeros_ip_dhcp_server", server, "client_mac_limit", "unlimited", "unlimited", "5", false},
		{"routeros_ip_dhcp_server_network", network, "netmask", "0", "0", "25", true},
		{"routeros_ip_hotspot_user", user, "address", "0.0.0.0", "0.0.0.0", "192.0.2.5", false},
		{"routeros_ip_hotspot_user", user, "limit_uptime", "0s", "0s", "1h", false},
		{"routeros_ip_hotspot_user", user, "mac_address", "00:00:00:00:00:00", "00:00:00:00:00:00", "02:00:00:00:01:0A", false},
		{"routeros_queue_simple", queue, "total_burst_time", "0s", "0s", "5s", false},
	} {
		t.Run(c.resource+" "+c.attr, func(t *testing.T) {
			field := SnakeToKebab(c.attr)
			words := []string{c.word, c.hidden}
			if c.hidden == "unspecified" && c.word == "0s" {
				words = append(words, "") // the default of a variable of a module
			}
			start := func(value string) *widenedRun {
				router := &widenedRouter{item: MikrotikItem{field: value}, hides: MikrotikItem{field: c.hidden}}
				if c.hidden == "unspecified" {
					router.hides, router.stores = nil, map[string]string{"0s": "unspecified", "": "unspecified"}
				}
				for k, v := range c.required {
					router.item[SnakeToKebab(k)] = v
				}
				r := newWidenedRun(t, c.resource, router)
				r.read()
				return r
			}
			state := func(r *widenedRun, when, want string) {
				t.Helper()
				if got := r.get(c.attr); got != want {
					t.Errorf("%s: %q in the state, want %q", when, got, want)
				}
			}

			// An import of the hidden value: no change for it.
			r := start(c.hidden)
			state(r, "import", c.word)
			for _, v := range words {
				if got, _ := r.plan(c.attr, with(c.required, c.attr, v)); got != c.word {
					t.Errorf("imported, %q configured: %q planned", v, got)
				}
			}

			// Changed on the router to the hidden value, left out of the
			// configuration: an update of something else does not change it back.
			if r = start(c.other); !c.isDefault {
				state(r, "before", c.other)
				r.router.item[field] = c.hidden
				r.read()
				state(r, "changed outside", c.word)
				_, apply := r.plan(c.attr, with(c.required, "comment", "x"))
				apply()
				if r.router.sent["comment"] != "x" || r.router.item[field] != c.hidden {
					t.Errorf("an update of the comment sent %v", r.router.sent)
				}
				state(r, "after the update", c.word)
			}

			// The same with a value in the configuration: the plan shows it.
			r = start(c.other)
			r.router.item[field] = c.hidden
			r.read()
			got, apply := r.plan(c.attr, with(c.required, c.attr, c.other))
			if got != c.other || r.get(c.attr) == c.other {
				t.Errorf("changed outside, configured: %q planned for %q", got, r.get(c.attr))
			}
			apply()
			if r.router.sent[field] != c.other {
				t.Errorf("changed outside, configured: sent %v", r.router.sent)
			}

			// Set to the hidden value.
			_, apply = r.plan(c.attr, with(c.required, c.attr, c.word))
			apply()
			state(r, "set", c.word)
			if r.router.sent[field] != c.word {
				t.Errorf("set to the hidden value: sent %v", r.router.sent)
			}
			r.read()
			state(r, "set, read again", c.word)
			for _, v := range words {
				if got, _ := r.plan(c.attr, with(c.required, c.attr, v)); got != c.word {
					t.Errorf("set, %q configured: %q planned", v, got)
				}
			}
			if len(words) == 3 {
				r = start(c.other)
				_, apply = r.plan(c.attr, with(c.required, c.attr, ""))
				apply()
				r.read()
				if got, _ := r.plan(c.attr, with(c.required, c.attr, "")); got != c.word || r.router.item[field] != c.hidden {
					t.Errorf("an empty text over %q: %q on the router, %q planned again", c.other, r.router.item[field], got)
				}
			}
		})
	}
}

// A read that fails keeps the state.
func TestHiddenValueReadError(t *testing.T) {
	r := Provider().ResourcesMap["routeros_ip_hotspot_user"]
	d := r.TestResourceData()
	d.SetId("*1")
	if err := d.Set("address", "192.0.2.5"); err != nil {
		t.Fatal(err)
	}
	if diags := r.ReadContext(t.Context(), d, failingReadClient{}); !diags.HasError() || d.Get("address") != "192.0.2.5" {
		t.Errorf("address = %q, %v", d.Get("address"), diags)
	}
}

type failingReadClient struct{ nameToIdTestClient }

func (failingReadClient) SendRequest(crudMethod, *URL, MikrotikItem, interface{}) error {
	return context.DeadlineExceeded
}

// RouterOS gets yes and no, and the state has true and false.
func TestBoolWordsSentAndRead(t *testing.T) {
	for _, c := range []struct {
		resource string
		required map[string]string
		attr     string
		word     string
	}{
		{"routeros_interface_l2tp_server", nil, "use_ipsec", "required"},
		{"routeros_interface_ovpn_client", map[string]string{"name": "c", "connect_to": "192.0.2.1", "user": "u"}, "use_peer_dns", "exclusively"},
		{"routeros_interface_sstp_client", map[string]string{"name": "c", "connect_to": "192.0.2.1", "user": "u"}, "pfs", "required"},
		{"routeros_interface_sstp_server", nil, "pfs", "required"},
		{"routeros_ipv6_dhcp_server", map[string]string{"name": "d", "interface": "b", "address_pool": "p"}, "use_radius", "accounting"},
		{"routeros_ipv6_neighbor_discovery", map[string]string{"interface": "b"}, "advertise_dns", "self"},
	} {
		t.Run(c.resource, func(t *testing.T) {
			field := SnakeToKebab(c.attr)
			router := &widenedRouter{item: MikrotikItem{}}
			required := map[string]string{}
			for k, v := range c.required {
				router.item[SnakeToKebab(k)], required[k] = v, v
			}
			r := newWidenedRun(t, c.resource, router)
			for _, v := range [][2]string{{"true", "yes"}, {"false", "no"}, {c.word, c.word}, {"yes", "yes"}, {"no", "no"}} {
				want := boolWord(v[0])
				_, apply := r.plan(c.attr, with(required, c.attr, v[0]))
				apply()
				if router.sent[field] != v[1] || r.get(c.attr) != want {
					t.Errorf("%q: sent %q, %q in the state", v[0], router.sent[field], r.get(c.attr))
				}
				if r.read(); r.get(c.attr) != want {
					t.Errorf("%q: read as %q", v[0], r.get(c.attr))
				}
				if got, _ := r.plan(c.attr, with(required, c.attr, v[0])); got != want {
					t.Errorf("%q: planned %q again", v[0], got)
				}
			}
			// Left out, the value of the router is not sent back with an update of something else.
			other := KeyComment
			if Provider().ResourcesMap[c.resource].Schema[other] == nil {
				other = "default_profile"
			}
			left := [][2]string{{"yes", "true"}, {"no", "false"}, {c.word, c.word}}
			if Provider().ResourcesMap[c.resource].Schema[c.attr].Default != nil {
				left = left[:1] // the plan changes another one to the default
			}
			for _, v := range left {
				router.item[field] = v[0]
				r.read()
				_, apply := r.plan(c.attr, with(required, other, "t035 "+v[0]))
				apply()
				if got, ok := router.sent[field]; ok || router.sent[SnakeToKebab(other)] != "t035 "+v[0] || r.get(c.attr) != v[1] {
					t.Errorf("%q on the router, left out: sent %q (%v), %q in the state", v[0], got, router.sent, r.get(c.attr))
				}
			}
			// In the configuration, it goes with an update of something else in the form RouterOS takes.
			for _, v := range [][2]string{{"true", "yes"}, {"false", "no"}} {
				config := with(required, c.attr, v[0])
				_, apply := r.plan(c.attr, with(config, other, "a"))
				apply()
				_, apply = r.plan(c.attr, with(config, other, "b"))
				apply()
				if router.sent[field] != v[1] || router.sent[SnakeToKebab(other)] != "b" || r.get(c.attr) != v[0] {
					t.Errorf("%q kept: sent %v, %q in the state", v[0], router.sent, r.get(c.attr))
				}
			}
			// So does the default that takes the place of a removed value.
			if def, ok := Provider().ResourcesMap[c.resource].Schema[c.attr].Default.(string); ok {
				got, apply := r.plan(c.attr, required)
				apply()
				if got != def || router.sent[field] != "yes" || r.get(c.attr) != def {
					t.Errorf("false removed: planned %q, sent %v, %q in the state", got, router.sent, r.get(c.attr))
				}
			}
		})
	}
}

// Left out, the ports of a switch rule and the STP matchers are removed on the
// router, not set to 0.
func TestWidenedMatchersRemoved(t *testing.T) {
	stp := map[string]string{"chain": "forward", "action": "accept"}
	rule := map[string]string{"switch": "switch1", "ports": "ether4"}
	for _, c := range []struct {
		resource string
		required map[string]string
		attrs    []string
	}{
		{"routeros_interface_ethernet_switch_rule", rule, []string{"dst_port", "src_port"}},
		{"routeros_interface_bridge_filter", stp, []string{"arp_hardware_type", "ingress_priority", "vlan_id", "vlan_priority",
			"stp_forward_delay", "stp_hello_time", "stp_max_age", "stp_port",
			"stp_root_cost", "stp_root_priority", "stp_sender_priority"}},
	} {
		for _, attr := range c.attrs {
			field := SnakeToKebab(attr)
			router := &widenedRouter{item: MikrotikItem{field: "0"}}
			for k, v := range c.required {
				router.item[SnakeToKebab(k)] = v
			}
			r := newWidenedRun(t, c.resource, router)
			r.read()
			if got := r.get(attr); got != "0" {
				t.Errorf("%s: read %q", attr, got)
			}
			_, apply := r.plan(attr, c.required)
			apply()
			if v, ok := router.item[field]; ok {
				t.Errorf("%s: %q stays on the router, sent %v", attr, v, router.sent)
			}
		}
	}
}

// The data source reads a rule whose DSCP is a word.
func TestMangleDataSourceNewDscp(t *testing.T) {
	r := DatasourceIPFirewall()
	d := schema.TestResourceDataRaw(t, r.Schema, map[string]any{"mangle": []any{map[string]any{}}})
	c := &widenedRouter{item: MikrotikItem{".id": "*1", "chain": "prerouting", "action": "change-dscp", "new-dscp": "from-priority"}}
	if diags := r.ReadContext(t.Context(), d, c); diags.HasError() {
		t.Fatal(diags)
	}
	if got := d.Get("mangle.0.new_dscp"); got != "from-priority" {
		t.Errorf("new_dscp = %#v", got)
	}
}
