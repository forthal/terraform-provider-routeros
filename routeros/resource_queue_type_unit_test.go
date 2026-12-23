package routeros

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

// queueTypeTestClient is a router with one item, such as a queue type: it keeps what an update
// sends, and answers with item.
type queueTypeTestClient struct {
	item, sent MikrotikItem
	refuse     error // the answer to an update
}

func (c *queueTypeTestClient) GetExtraParams() *ExtraParams { return &ExtraParams{} }
func (c *queueTypeTestClient) GetTransport() TransportType  { return TransportREST }
func (c *queueTypeTestClient) SendRequest(method crudMethod, _ *URL, item MikrotikItem, result interface{}) error {
	switch method {
	case crudRead:
		switch res := result.(type) {
		case *[]MikrotikItem:
			*res = []MikrotikItem{maps.Clone(c.item)}
		case *MikrotikItem: // the settings of a menu
			*res = maps.Clone(c.item)
		}
	case crudUpdate, crudCreate, crudPost:
		c.sent = maps.Clone(item)
		if c.refuse != nil {
			return c.refuse
		}
		if res, ok := result.(*MikrotikItem); ok {
			*res = maps.Clone(c.item)
		}
	}
	return nil
}

// An update sends what the plan changes, and not the values of the router for
// attributes that are left out of the configuration: another scheme or kind
// changes those.
func TestQueueTypeUpdate(t *testing.T) {
	r := ResourceQueueType()
	ty := r.CoreConfigSchema().ImpliedType()
	for _, c := range []struct {
		name                  string
		state, config, router map[string]string // router: after the update
		sent                  string
		after                 map[string]string // in the state
	}{
		{"scheme of the overhead",
			map[string]string{"kind": "cake", "cake_overhead_scheme": "pppoa-vcmux", "cake_atm": "atm", "cake_rtt": "100ms"},
			map[string]string{"kind": "cake", "cake_overhead_scheme": "docsis"},
			map[string]string{"kind": "cake", "cake-overhead-scheme": "docsis", "cake-rtt": "100ms"},
			"cake-overhead-scheme=docsis kind=cake name=q", map[string]string{"cake_atm": "", "cake_rtt": "100ms"}},
		{"scheme of the RTT",
			map[string]string{"kind": "cake", "cake_rtt_scheme": "lan", "cake_rtt": "1ms"},
			map[string]string{"kind": "cake", "cake_rtt_scheme": "metro"},
			map[string]string{"kind": "cake", "cake-rtt-scheme": "metro", "cake-rtt": "10ms"},
			"cake-rtt-scheme=metro kind=cake name=q", map[string]string{"cake_rtt": "10ms"}},
		{"RTT instead of a scheme",
			map[string]string{"kind": "cake", "cake_rtt_scheme": "lan", "cake_rtt": "1ms"},
			map[string]string{"kind": "cake", "cake_rtt": "50ms"},
			map[string]string{"kind": "cake", "cake-rtt": "50ms"},
			"cake-rtt=50ms cake-rtt-scheme=none kind=cake name=q", map[string]string{"cake_rtt": "50ms", "cake_rtt_scheme": ""}},
		{"kind",
			map[string]string{"kind": "codel", "codel_interval": "100ms", "codel_target": "5ms"},
			map[string]string{"kind": "cake"},
			map[string]string{"kind": "cake", "cake-rtt": "100ms"},
			"cake-overhead-scheme= kind=cake name=q", map[string]string{"cake_rtt": "100ms", "codel_interval": "", "codel_target": ""}},
		{"kind, with a value that a hidden scheme would set",
			map[string]string{"kind": "codel"},
			map[string]string{"kind": "cake", "cake_atm": "atm"},
			map[string]string{"kind": "cake", "cake-atm": "atm", "cake-rtt": "100ms"},
			"cake-atm=atm cake-overhead-scheme= kind=cake name=q", map[string]string{"cake_atm": "atm", "cake_overhead_scheme": ""}},
	} {
		t.Run(c.name, func(t *testing.T) {
			client := &queueTypeTestClient{item: MikrotikItem{".id": "*1", "name": "q", "default": "false"}}
			for k, v := range c.router {
				client.item[k] = v
			}
			p := &schema.Provider{ResourcesMap: map[string]*schema.Resource{"q": r}}
			p.SetMeta(client)
			server := schema.NewGRPCProviderServer(p)
			object := func(values map[string]string, id bool) *tfprotov5.DynamicValue {
				attrs := nullAttributes(ty)
				attrs["name"] = cty.StringVal("q")
				if id {
					attrs["id"], attrs["default"] = cty.StringVal("*1"), cty.False
				}
				for k, v := range values {
					attrs[k] = cty.StringVal(v)
				}
				b, err := msgpack.Marshal(cty.ObjectVal(attrs), ty)
				if err != nil {
					t.Fatal(err)
				}
				return &tfprotov5.DynamicValue{MsgPack: b}
			}
			prior, config := object(c.state, true), object(c.config, false)
			plan, err := server.PlanResourceChange(context.Background(), &tfprotov5.PlanResourceChangeRequest{TypeName: "q",
				PriorState: prior, ProposedNewState: object(c.config, true), Config: config})
			if err != nil || len(plan.Diagnostics) > 0 {
				t.Fatal(err, plan.Diagnostics)
			}
			res, err := server.ApplyResourceChange(context.Background(), &tfprotov5.ApplyResourceChangeRequest{TypeName: "q",
				PriorState: prior, PlannedState: plan.PlannedState, Config: config, PlannedPrivate: plan.PlannedPrivate})
			if err != nil || len(res.Diagnostics) > 0 {
				t.Fatal(err, res.Diagnostics)
			}
			var sent []string
			for _, k := range slices.Sorted(maps.Keys(client.sent)) {
				if k != ".id" {
					sent = append(sent, k+"="+client.sent[k])
				}
			}
			if got := strings.Join(sent, " "); got != c.sent {
				t.Errorf("sent %q, want %q", got, c.sent)
			}
			state, err := msgpack.Unmarshal(res.NewState.MsgPack, ty)
			if err != nil {
				t.Fatal(err)
			}
			for k, want := range c.after {
				got := ""
				if v := state.GetAttr(k); !v.IsNull() {
					got = v.AsString()
				}
				if got != want {
					t.Errorf("%s = %q in the state, want %q", k, got, want)
				}
			}
		})
	}
}

// After an update RouterOS refuses, the state is the one before: the next plan
// shows the change again.
func TestQueueTypeUpdateRefused(t *testing.T) {
	r := ResourceQueueType()
	attrs := nullAttributes(r.CoreConfigSchema().ImpliedType())
	attrs["name"], attrs["kind"], attrs["cake_rtt"] = cty.StringVal("q"), cty.StringVal("cake"), cty.StringVal("50ms")
	config := cty.ObjectVal(attrs)
	state := &terraform.InstanceState{ID: "*1", RawConfig: config, Attributes: map[string]string{
		"id": "*1", "name": "q", "kind": "cake", "cake_rtt": "1ms", "cake_rtt_scheme": "lan"}}
	client := &queueTypeTestClient{item: MikrotikItem{".id": "*1", "name": "q", "kind": "cake"}, refuse: errors.New("refused")}
	diff, err := r.Diff(t.Context(), state, terraform.NewResourceConfigShimmed(config, r.CoreConfigSchema()), client)
	if err != nil {
		t.Fatal(err)
	}
	diff.RawConfig = config
	after, diags := r.Apply(t.Context(), state, diff, client)
	if !diags.HasError() {
		t.Fatal("no error")
	}
	for k, want := range map[string]string{"cake_rtt": "1ms", "cake_rtt_scheme": "lan"} {
		if got := after.Attributes[k]; got != want {
			t.Errorf("%s = %q in the state, want %q", k, got, want)
		}
	}
}
