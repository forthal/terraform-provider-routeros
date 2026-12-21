package routeros

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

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
func testRuleUnitTest(t *testing.T, p *schema.Provider, c *ruleTestClient, steps ...resource.TestStep) {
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
	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: map[string]func() (*schema.Provider, error){
			"routeros": func() (*schema.Provider, error) { return p, nil },
		},
		Steps: steps,
	})
}

// A bool or number matcher removed from the configuration is unset, not sent
// as fragment=no or dscp=0; a string matcher is unset in the update itself.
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
	testRuleUnitTest(t, Provider(), c,
		resource.TestStep{Config: config(`dscp = 10
  fragment = true
  priority = 0
  connection_state = "established"`)},
		resource.TestStep{
			Config: config(`priority = 0`),
			Check: func(*terraform.State) error {
				if len(c.updates) != 2 {
					return fmt.Errorf("%d updates, want 2: %v", len(c.updates), c.updates)
				}
				for _, k := range []string{"dscp", "fragment", "!dscp", "!fragment", "!priority"} {
					if _, ok := c.updates[0][k]; ok {
						return fmt.Errorf("first update sends %s: %v", k, c.updates[0])
					}
				}
				if _, ok := c.updates[0]["!connection-state"]; !ok {
					return fmt.Errorf("first update does not unset connection-state: %v", c.updates[0])
				}
				want := MikrotikItem{"!dscp": "", "!fragment": ""}
				if fmt.Sprint(c.updates[1]) != fmt.Sprint(want) {
					return fmt.Errorf("second update %v, want %v", c.updates[1], want)
				}
				for _, it := range c.items {
					for _, k := range []string{"dscp", "fragment", "connection-state"} {
						if _, ok := it[k]; ok {
							return fmt.Errorf("%s still set: %v", k, it)
						}
					}
					if it["priority"] != "0" {
						return fmt.Errorf("priority = 0 was lost: %v", it)
					}
				}
				return nil
			},
		},
		// Nothing left to change.
		resource.TestStep{Config: config(`priority = 0`), PlanOnly: true},
	)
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
