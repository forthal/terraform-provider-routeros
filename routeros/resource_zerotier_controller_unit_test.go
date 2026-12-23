package routeros

import (
	"context"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// The network RouterOS made up is not sent back with another instance, and the
// plan does not show it as known.
func TestZerotierControllerUpdate(t *testing.T) {
	r := ResourceZerotierController()
	ty := r.CoreConfigSchema().ImpliedType()
	client := &queueTypeTestClient{item: MikrotikItem{".id": "*1", "name": "c", "instance": "zt2", "network": "2234567890000001"}}
	p := &schema.Provider{ResourcesMap: map[string]*schema.Resource{"c": r}}
	p.SetMeta(client)
	server := schema.NewGRPCProviderServer(p)
	object := func(values map[string]string) *tfprotov5.DynamicValue {
		attrs := nullAttributes(ty)
		for k, v := range values {
			attrs[k] = cty.StringVal(v)
		}
		b, err := msgpack.Marshal(cty.ObjectVal(attrs), ty)
		if err != nil {
			t.Fatal(err)
		}
		return &tfprotov5.DynamicValue{MsgPack: b}
	}
	network := func(v *tfprotov5.DynamicValue) cty.Value {
		o, err := msgpack.Unmarshal(v.MsgPack, ty)
		if err != nil {
			t.Fatal(err)
		}
		return o.GetAttr("network")
	}
	prior := object(map[string]string{"id": "*1", "name": "c", "instance": "zt1", "network": "1234567890000001"})
	config := object(map[string]string{"name": "c", "instance": "zt2"})
	plan, err := server.PlanResourceChange(context.Background(), &tfprotov5.PlanResourceChangeRequest{TypeName: "c", PriorState: prior,
		ProposedNewState: object(map[string]string{"id": "*1", "name": "c", "instance": "zt2", "network": "1234567890000001"}), Config: config})
	if err != nil || len(plan.Diagnostics) > 0 {
		t.Fatal(err, plan.Diagnostics)
	}
	if n := network(plan.PlannedState); n.IsKnown() {
		t.Errorf("the plan has the network %#v", n)
	}
	res, err := server.ApplyResourceChange(context.Background(), &tfprotov5.ApplyResourceChangeRequest{TypeName: "c", PriorState: prior,
		PlannedState: plan.PlannedState, Config: config, PlannedPrivate: plan.PlannedPrivate})
	if err != nil || len(res.Diagnostics) > 0 {
		t.Fatal(err, res.Diagnostics)
	}
	if v, ok := client.sent["network"]; ok || client.sent["instance"] != "zt2" {
		t.Errorf("sent network %q, instance %q", v, client.sent["instance"])
	}
	if n := network(res.NewState); !n.RawEquals(cty.StringVal("2234567890000001")) {
		t.Errorf("network = %#v in the state", n)
	}
}
