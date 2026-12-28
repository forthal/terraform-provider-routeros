package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestValidateSelect(t *testing.T) {
	for v, want := range map[string][2]bool{ // a group, a comparison
		"bgp-med>name":               {true, false},
		"bgp-med>smallest-none-best": {true, true},
		"dst>largest-none-worst":     {true, true},
		"bgp-med>":                   {}, "bgp-med": {}, ">name": {}, "": {}, "bgp-med>a>b": {}, "bgp-med > smallest-none-best": {},
	} {
		_, group := validateSelectGroup(v, "do_group_num")
		_, compare := validateSelectCompare(v, "do_select_num")
		if got := [2]bool{len(group) == 0, len(compare) == 0}; got != want {
			t.Errorf("%q: want %v, got %v (%v, %v)", v, want, got, group, compare)
		}
	}
}

func TestAccRoutingFilterSelectRuleOneOf(t *testing.T) {
	testOneOf(t, "routeros_routing_filter_select_rule", "/routing/filter/select-rule", "chain",
		[]string{`do_take = 2`, `do_where = "lifecycle-1"`, `do_jump = "lifecycle-1"`, `do_group_num = "bgp-med>lifecycle-1"`,
			`do_select_prfx = "gw>largest-none-best"`},
		[]MikrotikItem{{"do-take": "2"}, {"do-where": "lifecycle-1"}, {"do-jump": "lifecycle-1"}, {"do-group-num": "bgp-med>lifecycle-1"},
			{"do-select-prfx": "gw>largest-none-best"}})
}

// RouterOS goes through the rules of a chain in their order.
func TestAccRoutingFilterSelectRuleOrder(t *testing.T) {
	const menu, rule = "/routing/filter/select-rule", "routeros_routing_filter_select_rule"
	config := func(first, second string) string {
		return providerConfig + fmt.Sprintf(`
resource "routeros_routing_filter_select_rule" "two" {
  chain    = "t-move"
  comment  = "t-move-two"
  disabled = true
  do_take  = 2
}

resource "routeros_routing_filter_select_rule" "own" {
  chain    = "t-move"
  comment  = "t-move-own"
  disabled = true
  do_where = "t-move"

  depends_on = [routeros_routing_filter_select_rule.two]
}

resource "routeros_move_items" "test" {
  resource_path = "/routing/filter/select-rule"
  sequence      = [routeros_routing_filter_select_rule.%s.id, routeros_routing_filter_select_rule.%s.id]
}
`, first, second)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy(menu, rule),
				Steps: []resource.TestStep{
					{Config: config("own", "two"), Check: testMoveItemsOrder(menu, "t-move-own", "t-move-two")},
					{Config: config("two", "own"), Check: testMoveItemsOrder(menu, "t-move-two", "t-move-own")},
				},
			})
		})
	}
}
