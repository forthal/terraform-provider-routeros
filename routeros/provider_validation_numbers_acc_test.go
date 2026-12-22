package routeros

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// The number of an autonomous system in each form RouterOS takes: the plan
// after each apply is empty (resource.Test checks it).
func TestAccAsNumbers(t *testing.T) {
	config := func(as, pair string) string {
		return fmt.Sprintf(`%s
resource "routeros_routing_bgp_instance" "t049" {
  name     = "t049as"
  as       = "%[3]s"
  disabled = true
}

resource "routeros_routing_bgp_template" "t049" {
  name     = "t049as"
  as       = "%[2]s"
  disabled = true
}

resource "routeros_routing_bgp_connection" "t049" {
  name     = "t049as"
  as       = "%[2]s"
  instance = routeros_routing_bgp_instance.t049.name
  disabled = true
  local {
    role = "ebgp"
  }
  remote {
    address = "192.0.2.9"
    as      = "%[3]s"
  }
}
`, providerConfig, as, pair)
	}
	check := func(as, pair string) resource.TestCheckFunc {
		return resource.ComposeAggregateTestCheckFunc(
			testCheckRouterItemAttr("routeros_routing_bgp_instance.t049", "/routing/bgp/instance", "as", pair),
			testCheckRouterItemAttr("routeros_routing_bgp_template.t049", "/routing/bgp/template", "as", as),
			testCheckRouterItemAttr("routeros_routing_bgp_connection.t049", "/routing/bgp/connection", "as", as),
			testCheckRouterItemAttr("routeros_routing_bgp_connection.t049", "/routing/bgp/connection", "remote.as", pair),
		)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy("/routing/bgp/connection", "routeros_routing_bgp_connection"),
				Steps: []resource.TestStep{
					{Config: config("1.10", "43/34"), Check: check("65546", "43/34")},
					{Config: config("65546", "43/34"), PlanOnly: true},
					{Config: config("0x2b", "65000.1/1.10"), Check: check("43", "4259840001/65546")},
					{Config: config("010", "0x2b/010"), Check: check("8", "43/8")},
				},
			})
		})
	}
}

// RouterOS reads each number of the tables of names back as the name that the
// provider takes for it: a wrong one would hide a change of a rule.
func TestAccNumberNames(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("needs a router (TF_ACC)")
	}
	testAccPreCheck(t)
	testSetTransportEnv(t, "API")
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeClient)

	const path = "/interface/bridge/filter"
	stp := MikrotikItem{"dst-mac-address": "01:80:C2:00:00:00/FF:FF:FF:FF:FF:FF"}
	for _, a := range []struct {
		arg     string
		names   numberNames
		with    MikrotikItem
		numbers uint64 // also every number below this one, to find a name that the table lacks
	}{
		{"arp-opcode", arpOpcodes, MikrotikItem{"mac-protocol": "arp"}, 30},
		{"ip-protocol", ipProtocols, MikrotikItem{"mac-protocol": "ip"}, 256},
		{"mac-protocol", macProtocols, nil, 100},
		{"vlan-encap", macProtocols, MikrotikItem{"mac-protocol": "vlan"}, 0},
		{"stp-flags", stpFlags, stp, 256},
		{"stp-type", stpTypes, stp, 256},
	} {
		t.Run(a.arg, func(t *testing.T) {
			item := MikrotikItem{"chain": "forward", "action": "accept", "disabled": "yes"}
			for k, v := range a.with {
				item[k] = v
			}
			res, err := CreateItem(t.Context(), item, path, c)
			if err != nil {
				t.Fatal(err)
			}
			id := &ItemId{Type: Id, Value: res.GetID(Id)}
			t.Cleanup(func() {
				if err := DeleteItem(id, path, c); err != nil {
					t.Errorf("deleting the item %s of %s: %v", id.Value, path, err)
				}
			})
			var numbers []uint64
			for n := range a.numbers {
				numbers = append(numbers, n)
			}
			for _, n := range a.names.names {
				if n >= a.numbers {
					numbers = append(numbers, n)
				}
			}
			slices.Sort(numbers)
			for _, n := range numbers {
				v := strconv.FormatUint(n, 10)
				if _, err := UpdateItem(id, path, MikrotikItem{a.arg: v}, c); err != nil {
					// A number without a name may be out of the range of the argument.
					if name, _ := a.names.value(v); name != v {
						t.Errorf("%s = %s (%s): %v", a.arg, v, name, err)
					}
					continue
				}
				items, err := ReadItems(id, path, c)
				if err != nil || len(*items) != 1 {
					t.Fatalf("%s: %v", path, err)
				}
				if got := (*items)[0][a.arg]; !a.names.Equal("", got, v, nil) {
					want, _ := a.names.value(v)
					t.Errorf("%s = %s: RouterOS reads it back as %q, the provider takes it for %q", a.arg, v, got, want)
				}
			}
		})
	}
}
