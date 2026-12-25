package routeros

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// ruleTestClient holds the items of one menu and records the updates.
type ruleTestClient struct {
	mu      sync.Mutex
	items   map[string]MikrotikItem
	updates []MikrotikItem
	next    int
	// onUpdate, when set, runs while an update is sent.
	onUpdate func() error
	errs     []error
}

func (c *ruleTestClient) GetExtraParams() *ExtraParams { return &ExtraParams{} }
func (c *ruleTestClient) GetTransport() TransportType  { return TransportREST }
func (c *ruleTestClient) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := url.Path[strings.LastIndex(url.Path, "/")+1:]
	switch method {
	case crudCreate:
		c.next++
		id = fmt.Sprintf("*%X", c.next)
		stored := MikrotikItem{".id": id}
		for k, v := range item {
			if k != "place-before" {
				stored[k] = v
			}
		}
		c.items[id] = stored
		*result.(*MikrotikItem) = copyItem(stored)
	case crudRead:
		var res []MikrotikItem
		for _, it := range c.items {
			res = append(res, copyItem(it))
		}
		*result.(*[]MikrotikItem) = res
	case crudUpdate:
		if c.onUpdate != nil {
			if err := c.onUpdate(); err != nil {
				c.errs = append(c.errs, err)
			}
		}
		c.updates = append(c.updates, copyItem(item))
		stored := c.items[id]
		for k, v := range item {
			if strings.HasPrefix(k, "!") {
				delete(stored, k[1:])
			} else if k != "place-before" {
				stored[k] = v
			}
		}
		*result.(*MikrotikItem) = copyItem(stored)
	case crudDelete:
		delete(c.items, id)
	}
	return nil
}

func copyItem(i MikrotikItem) MikrotikItem {
	res := MikrotikItem{}
	for k, v := range i {
		res[k] = v
	}
	return res
}

// testRuleUnitTest runs Terraform steps against the provider p with the fake
// client; the configurations get the provider block.
func testRuleUnitTest(t *testing.T, p *schema.Provider, c Client, steps ...resource.TestStep) {
	// The test sets the global RouterOSVersion, which acceptance tests
	// running at the same time read.
	if os.Getenv("TF_ACC") != "" {
		t.Skip("unit test, skipped when TF_ACC is set")
	}
	defer func(v string) { RouterOSVersion = v }(RouterOSVersion)
	RouterOSVersion = "7.25.3"

	p.ConfigureContextFunc = func(context.Context, *schema.ResourceData) (interface{}, diag.Diagnostics) {
		return c, nil
	}
	for i := range steps {
		steps[i].Config = `
provider "routeros" {
  hosturl  = "https://127.0.0.1:1"
  username = "admin"
}
` + steps[i].Config
	}
	p = testOnlyUsed(p, steps)
	resource.UnitTest(t, resource.TestCase{
		ProtoV5ProviderFactories: protoFactories{
			"routeros": func() (tfprotov5.ProviderServer, error) { return providerServer(p), nil },
		},
		Steps: steps,
	})
}

// A matcher removed from the configuration is unset, also a number or bool
// set to 0 or false: as an Int or Bool, removing dscp = 0 or fragment = false
// showed no change and the rule kept matching them.
func TestFirewallRuleUpdateUnsetsRemovedMatchers(t *testing.T) {
	c := &ruleTestClient{items: map[string]MikrotikItem{}}
	config := func(matchers string) string {
		return `
resource "routeros_ip_firewall_filter" "test" {
  chain  = "forward"
  action = "accept"
  ` + matchers + `
}
`
	}
	// lastUpdate checks the last update: the unsets it sends, the matchers it
	// sets, and that the rule on the router has only the matchers it keeps.
	lastUpdate := func(unset []string, set map[string]string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			if len(c.updates) == 0 {
				return fmt.Errorf("no update sent")
			}
			u := c.updates[len(c.updates)-1]
			for _, k := range unset {
				if _, ok := u["!"+k]; !ok {
					return fmt.Errorf("update does not unset %s: %v", k, u)
				}
			}
			for _, it := range c.items {
				for _, k := range []string{"dscp", "fragment", "priority", "connection-state"} {
					v, ok := it[k]
					if want, keep := set[k]; keep != ok || v != want {
						return fmt.Errorf("%s on the router: %q (set: %v), want %q (set: %v)", k, v, ok, want, keep)
					}
				}
			}
			return nil
		}
	}

	testRuleUnitTest(t, Provider(), c,
		resource.TestStep{Config: config(`dscp = 10
  fragment = true
  priority = 0
  connection_state = ["established"]`)},
		resource.TestStep{
			Config: config(`priority = 0
  dscp = 0
  fragment = false`),
			Check: lastUpdate([]string{"connection-state"}, map[string]string{"dscp": "0", "fragment": "false", "priority": "0"}),
		},
		// Removing a matcher set to 0 or false.
		resource.TestStep{
			Config: config(``),
			Check:  lastUpdate([]string{"dscp", "fragment", "priority"}, nil),
		},
		resource.TestStep{Config: config(``), PlanOnly: true},
		// RouterOS writes fragment as yes or no.
		resource.TestStep{Config: config(`fragment = "yes"`), Check: lastUpdate(nil, map[string]string{"fragment": "yes"})},
		resource.TestStep{Config: config(`fragment = true`), PlanOnly: true},
	)
}

// The state of schema version 0 had the number and bool matchers as numbers
// and bools, an unset one as 0 or false.
func TestFirewallRuleStateUpgradeV0(t *testing.T) {
	got, err := firewallRuleStateUpgradeV0(context.Background(), map[string]interface{}{
		"id": "*1", "chain": "forward",
		"dscp": float64(10), "priority": float64(0), "random": float64(50),
		"fragment": true, "ingress_priority": nil,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]interface{}{
		"id": "*1", "chain": "forward",
		"dscp": "10", "priority": "", "random": "50",
		"fragment": "true", "ingress_priority": nil,
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	got, _ = firewallRuleStateUpgradeV0(context.Background(), map[string]interface{}{"fragment": false}, nil)
	if got["fragment"] != "" {
		t.Fatalf("fragment = false became %q, want empty", got["fragment"])
	}

	// The type of version 0 decodes a state of version 0.
	for _, n := range []string{"routeros_ip_firewall_filter", "routeros_ipv6_firewall_mangle"} {
		r := Provider().ResourcesMap[n]
		if r.SchemaVersion != 2 || len(r.StateUpgraders) != 2 {
			t.Fatalf("%s: schema version %d, %d upgraders", n, r.SchemaVersion, len(r.StateUpgraders))
		}
		ty := r.StateUpgraders[0].Type
		if !ty.AttributeType("dscp").Equals(cty.Number) {
			t.Errorf("%s: dscp of version 0 is %s", n, ty.AttributeType("dscp").FriendlyName())
		}
	}
}

// Every matcher in the lists is a field of some firewall rule.
func TestFirewallRuleMatchersExist(t *testing.T) {
	var schemas []map[string]*schema.Schema
	for _, n := range []string{"routeros_ip_firewall_filter", "routeros_ip_firewall_nat", "routeros_ip_firewall_mangle",
		"routeros_ip_firewall_raw", "routeros_ipv6_firewall_filter", "routeros_ipv6_firewall_nat",
		"routeros_ipv6_firewall_mangle"} {
		schemas = append(schemas, testAccProvider.ResourcesMap[n].Schema)
	}
	for _, f := range append(append([]string{}, firewallRuleMatchers...), firewallRuleNumberMatchers...) {
		found := false
		for _, s := range schemas {
			if _, ok := s[f]; ok {
				found = true
			}
		}
		if !found {
			t.Errorf("%s is not a field of any firewall rule", f)
		}
	}
}

// Terraform upgrades a state of version 0 through the provider server: the
// JSON of version 0, with numbers and bools, becomes the strings of version 1.
func TestFirewallRuleStateUpgradeThroughProvider(t *testing.T) {
	server := schema.NewGRPCProviderServer(Provider())
	for name, raw := range map[string]string{
		"routeros_ip_firewall_filter":   `{"id":"*1","chain":"forward","action":"accept","dscp":10,"fragment":true,"priority":0,"random":50,"ingress_priority":0}`,
		"routeros_ipv6_firewall_mangle": `{"id":"*2","chain":"forward","action":"passthrough","dscp":0,"priority":3,"random":0,"ingress_priority":0}`,
	} {
		resp, err := server.UpgradeResourceState(context.Background(), &tfprotov5.UpgradeResourceStateRequest{
			TypeName: name,
			Version:  0,
			RawState: &tfprotov5.RawState{JSON: []byte(raw)},
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range resp.Diagnostics {
			t.Fatalf("%s: %s: %s", name, d.Summary, d.Detail)
		}
		ty := Provider().ResourcesMap[name].CoreConfigSchema().ImpliedType()
		v, err := msgpack.Unmarshal(resp.UpgradedState.MsgPack, ty)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]map[string]string{
			"routeros_ip_firewall_filter":   {"dscp": "10", "fragment": "true", "priority": "", "random": "50", "ingress_priority": ""},
			"routeros_ipv6_firewall_mangle": {"dscp": "", "priority": "3", "random": "", "ingress_priority": ""},
		}[name]
		for k, w := range want {
			got := v.GetAttr(k)
			if got.IsNull() || got.AsString() != w {
				t.Errorf("%s: %s = %#v, want %q", name, k, got, w)
			}
		}
	}
}
