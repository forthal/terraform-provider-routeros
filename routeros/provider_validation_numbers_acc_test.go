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
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/routing/bgp/connection", "routeros_routing_bgp_connection"),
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

// RouterOS stores each form of a rate as the provider reads it, and refuses
// what the provider does not read.
func TestAccRates(t *testing.T) {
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
	const path = "/queue/tree"
	res, err := CreateItem(t.Context(), MikrotikItem{"name": "t049rate", "parent": "global", "disabled": "yes"}, path, c)
	if err != nil {
		t.Fatal(err)
	}
	id := &ItemId{Type: Id, Value: res.GetID(Id)}
	t.Cleanup(func() {
		if err := DeleteItem(id, path, c); err != nil {
			t.Errorf("deleting the item %s of %s: %v", id.Value, path, err)
		}
	})
	for _, v := range []string{"0", "-0", "10", " 10", "+10", "010", "0x10", "+0x10", "0x1E", "0x", "1.5", "1.9", "0.5", "010.5", "08.5", " 1.5", "+1.5", "0x1.8", "1.", ".", ".5", "00", "0k", "10k",
		"10K", "1.5M", "2G", "1T", "1P", ".5k", "0.5k", "1.2345k", "1.0000000005G", "010k", "010.5k", "0x10k", "0x1.8k",
		"9223372036854775807", "08k", "09.5k", "+10k", " 1.5M", "1.k", "0XA", "10m", "10Mi", "1E", "1.5E", "k", "abc", "1k5"} {
		_, errs := ValidationRate(v, "max_limit")
		_, err := UpdateItem(id, path, MikrotikItem{"max-limit": v}, c)
		if (err == nil) != (len(errs) == 0) {
			t.Errorf("%q: RouterOS: %v, the provider: %v", v, err, errs)
		}
		if err != nil || len(errs) > 0 {
			continue
		}
		items, err := ReadItems(id, path, c)
		if err != nil || len(*items) != 1 {
			t.Fatalf("%s: %v", path, err)
		}
		if n, _ := ParseBitValues(v); (*items)[0]["max-limit"] != strconv.FormatUint(n, 10) {
			t.Errorf("%q: RouterOS stores %s, the provider reads %d", v, (*items)[0]["max-limit"], n)
		}
	}
}

// The Host-Uniq tag is bytes and no number: the plan after each apply is empty.
func TestAccPPPoEClientHostUniq(t *testing.T) {
	const name = "routeros_interface_pppoe_client.t049"
	config := func(tag string) string {
		return fmt.Sprintf(`%s
resource "routeros_interface_bridge" "t049" {
  name = "t049uniq"
}

resource "routeros_interface_pppoe_client" "t049" {
  name      = "t049uniq-out"
  interface = [routeros_interface_bridge.t049.name]
  user      = "t049"
  password  = "t049"
  host_uniq = "%s"
  disabled  = true
}
`, providerConfig, tag)
	}
	var steps []resource.TestStep
	for _, v := range [][2]string{{"0x0a1b", "0A1B"}, {"0010", "0010"}, {"10", "10"}, {"0x10", "10"}} {
		steps = append(steps, resource.TestStep{Config: config(v[0]),
			Check: testCheckRouterItemAttr(name, "/interface/pppoe-client", "host-uniq", v[1])})
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV5ProviderFactories: testAccProviderFactories,
		CheckDestroy:             testCheckResourceDestroy("/interface/pppoe-client", "routeros_interface_pppoe_client"),
		Steps:                    steps,
	})
}
