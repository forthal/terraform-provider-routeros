package routeros

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// What an apply sends of the keys, and what the plan says of the public one.
func TestWireguardPeerKeysSent(t *testing.T) {
	const public, other = "QxC+CTcrDdU5+ny0+2ChUH3NegTrwoVCv53TllI5T0I=", "yGXQ7Y0p9ny/nrfx4z8dQ7S0mUHkV79+oF5yCkuGSQ4="
	before := RouterOSVersion
	t.Cleanup(func() { RouterOSVersion = before })
	type attrs = map[string]string
	for name, tt := range map[string]struct {
		version       string
		state, config attrs // nil state: a new peer
		want          MikrotikItem
		unknown       bool // the plan does not know the public key yet
		err           string
	}{
		"comment": {"7.25.3", attrs{"public_key": public, "private_key": testKey256}, attrs{"public_key": public, "comment": "a"},
			MikrotikItem{"comment": "a"}, false, ""},
		"another public": {"7.25.3", attrs{"public_key": public, "private_key": testKey256}, attrs{"public_key": other},
			MikrotikItem{"public-key": other}, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			RouterOSVersion = tt.version
			const resourceName = "routeros_interface_wireguard_peer"
			provider := Provider()
			client := &wireguardPeerTestClient{}
			provider.SetMeta(client)
			ty := provider.ResourcesMap[resourceName].CoreConfigSchema().ImpliedType()
			values := func(set attrs, computed bool) map[string]cty.Value {
				res := nullAttributes(ty)
				res["interface"], res["allowed_address"] = cty.StringVal("wg1"), cty.ListVal([]cty.Value{cty.StringVal("192.0.2.1/32")})
				for k, v := range set {
					res[k] = cty.StringVal(v)
				}
				if computed {
					res["id"] = cty.StringVal("*1")
				}
				return res
			}
			encode := func(v cty.Value) *tfprotov5.DynamicValue {
				b, err := msgpack.Marshal(v, ty)
				if err != nil {
					t.Fatal(err)
				}
				return &tfprotov5.DynamicValue{MsgPack: b}
			}
			prior, config := cty.NullVal(ty), values(tt.config, false)
			proposed := values(tt.config, false)
			if tt.state != nil {
				state := values(tt.state, true)
				prior, proposed["id"] = cty.ObjectVal(state), state["id"]
				if _, ok := tt.config["public_key"]; !ok {
					proposed["public_key"] = state["public_key"] // Computed
				}
			}
			server := schema.NewGRPCProviderServer(provider)
			plan, err := server.PlanResourceChange(context.Background(), &tfprotov5.PlanResourceChangeRequest{TypeName: resourceName,
				PriorState: encode(prior), ProposedNewState: encode(cty.ObjectVal(proposed)), Config: encode(cty.ObjectVal(config))})
			if err != nil {
				t.Fatal(err)
			}
			if tt.err != "" {
				if len(plan.Diagnostics) != 1 || !strings.Contains(plan.Diagnostics[0].Summary, tt.err) {
					t.Fatalf("got %v, want an error with %q", plan.Diagnostics, tt.err)
				}
				return
			}
			if len(plan.Diagnostics) != 0 {
				t.Fatal(plan.Diagnostics[0].Summary)
			}
			planned, err := msgpack.Unmarshal(plan.PlannedState.MsgPack, ty)
			if err != nil {
				t.Fatal(err)
			}
			if unknown := !planned.GetAttr("public_key").IsKnown(); unknown != tt.unknown {
				t.Errorf("public_key is not known in the plan: %v, want %v", unknown, tt.unknown)
			}
			if _, err := server.ApplyResourceChange(context.Background(), &tfprotov5.ApplyResourceChangeRequest{TypeName: resourceName,
				PriorState: encode(prior), PlannedState: plan.PlannedState, Config: encode(cty.ObjectVal(config)), PlannedPrivate: plan.PlannedPrivate}); err != nil {
				t.Fatal(err)
			}
			for _, field := range []string{"private-key", "preshared-key", "public-key", "comment"} {
				got, sent := client.sent[field]
				if want, ok := tt.want[field]; sent != ok || got != want {
					t.Errorf("%s: sent %v %q, want %v %q", field, sent, got, ok, want)
				}
			}
		})
	}
}

// wireguardPeerTestClient records what is written.
type wireguardPeerTestClient struct {
	nameToIdTestClient
	sent MikrotikItem
}

func (c *wireguardPeerTestClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	if method == crudCreate || method == crudUpdate {
		c.sent = item
	}
	switch res := result.(type) {
	case *MikrotikItem:
		*res = MikrotikItem{".id": "*1"}
	case *[]MikrotikItem:
		*res = []MikrotikItem{{".id": "*1"}}
	}
	return nil
}
