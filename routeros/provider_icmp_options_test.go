package routeros

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

var icmpMenus = []string{"filter", "mangle", "nat", "raw"}

// icmpSteps write a type without a code to a new rule, and over a type with one. The plan after each apply has to be
// empty, which resource.Test looks at itself.
func icmpSteps(ip string, types ...string) []resource.TestStep {
	protocol := map[string]string{"ip": "icmp", "ipv6": "icmpv6"}[ip]
	step := func(value, shown string) resource.TestStep {
		config, checks := providerConfig, []resource.TestCheckFunc{}
		for _, menu := range icmpMenus {
			name := "routeros_" + ip + "_firewall_" + menu
			config += fmt.Sprintf(`
resource %q "icmp" {
  chain        = "icmp"
  action       = "accept"
  disabled     = true
  protocol     = %q
  icmp_options = %q
}
`, name, protocol, value)
			checks = append(checks, func(s *terraform.State) error {
				path, item := "/"+ip+"/firewall/"+menu, MikrotikItem{}
				if err := testCheckResourceExists(name+".icmp", path, &item)(s); err != nil {
					return err
				}
				if got := item["icmp-options"]; got != shown {
					return fmt.Errorf("%s: icmp-options = %q was written, and RouterOS reports %q, want %q", path, value, got, shown)
				}
				return nil
			})
		}
		return resource.TestStep{Config: config, Check: resource.ComposeAggregateTestCheckFunc(checks...)}
	}
	var steps []resource.TestStep
	for _, v := range types {
		steps = append(steps, step(v, v+":0"))
	}
	last := types[len(types)-1]
	return append(steps, step(last+":3", last+":3"), step(last, last+":0"))
}

func icmpDestroyed(ip string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		for _, menu := range icmpMenus {
			if err := testCheckResourceDestroy("/"+ip+"/firewall/"+menu, "routeros_"+ip+"_firewall_"+menu)(s); err != nil {
				return err
			}
		}
		return nil
	}
}

// What RouterOS makes of a type without a code. Only 0 has been measured by the probe, on IPv6. Each type is a test of
// its own, so that one run has the answers for all of them.
func TestAccIcmpTypeWithoutCode(t *testing.T) {
	for ip, types := range map[string][]string{"ip": {"0", "3", "8", "!8"}, "ipv6": {"0", "1", "128", "!128"}} {
		for _, value := range types {
			for _, name := range testNames {
				t.Run(ip+" "+value+" "+name, func(t *testing.T) {
					resource.Test(t, resource.TestCase{
						PreCheck:                 func() { testAccPreCheck(t); testSetTransportEnv(t, name) },
						ProtoV5ProviderFactories: testAccProviderFactories,
						CheckDestroy:             icmpDestroyed(ip),
						Steps:                    icmpSteps(ip, value),
					})
				})
			}
		}
	}
}

// The same on a router that shows a type without a code with the code 0.
func TestIcmpTypeWithoutCode(t *testing.T) {
	if !testInOwnProcess(t) {
		return
	}
	if os.Getenv(resource.EnvTfAcc) != "" {
		t.Skip("unit test, skipped when TF_ACC is set")
	}
	for ip, types := range map[string][]string{"ip": {"0", "8", "!8"}, "ipv6": {"0", "128", "!128"}} {
		f := testFakeRouter(t, &lifecycleRun{})
		f.broken = func(_, _ string, item MikrotikItem) bool {
			if v := item["icmp-options"]; v != "" && !strings.Contains(v, ":") {
				item["icmp-options"] = v + ":0"
			}
			return false
		}
		resource.UnitTest(t, resource.TestCase{
			ProtoV5ProviderFactories: testAccProviderFactories,
			CheckDestroy:             icmpDestroyed(ip),
			Steps:                    icmpSteps(ip, types...),
		})
	}
}

// Any other change still shows, a removal too.
func TestIcmpOptionsPlan(t *testing.T) {
	provider := Provider()
	provider.SetMeta(nameToIdTestClient{})
	server := schema.NewGRPCProviderServer(provider)
	for _, ip := range []string{"ip", "ipv6"} {
		for _, menu := range icmpMenus {
			name := "routeros_" + ip + "_firewall_" + menu
			ty := provider.ResourcesMap[name].CoreConfigSchema().ImpliedType()
			for _, tt := range []struct{ router, config, planned string }{
				{"8:0", "8", "8:0"}, {"!8:0", "!8", "!8:0"}, {"8:0", "8:0", "8:0"},
				{"8:0", "!8", "!8"}, {"!8:0", "8", "8"}, {"8:3", "8", "8"}, {"8:0", "8:3", "8:3"}, {"8:0", "0", "0"},
				{"8:0-255", "8", "8"}, {"8:0", "8:0-255", "8:0-255"}, {"8:0", "", ""},
			} {
				value := func(s string) cty.Value {
					if s == "" {
						return cty.NullVal(cty.String)
					}
					return cty.StringVal(s)
				}
				state := nullAttributes(ty)
				state["id"], state["icmp_options"] = cty.StringVal("*1"), value(tt.router)
				got := planAttribute(t, server, name, ty, cty.ObjectVal(state), "icmp_options", value(tt.config))
				if want := value(tt.planned); !got.RawEquals(want) {
					t.Errorf("%s: %q on the router, %q in the configuration: planned %#v, want %#v", name, tt.router, tt.config, got, want)
				}
			}
		}
	}
}
