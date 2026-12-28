package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestValidateCommunity(t *testing.T) {
	for v, ok := range map[string]bool{
		"65001:1": true, "0:0": true, "65001:100": true, "no-export": true, "rt:192.0.2.1:2": true, "rt:65001:10": true,
		"65551:0:100": true, "9225060886715039744": true, "0x8006000000000000": false, "0xyz": false, "route-filter-xlate-4": true,
		"": false, "65001:010": false, "065001:1": false, "65551:01:2": false, "rt:65001:01": false,
		"65001:1,65001:2": false, "65001:1 ": false, "NO-EXPORT": false, "RT:65001:1": false,
	} {
		if _, errs := validateCommunity(v, "communities"); (len(errs) == 0) != ok {
			t.Errorf("%q: %v", v, errs)
		}
	}
}

func TestValidateExtCommunity(t *testing.T) {
	for v, ok := range map[string]bool{
		"rt:65001:1": true, "soo:192.0.2.1:2": true, "9225060886715039744": true,
		"r:65001:1": false, "s:65001:1": false, "ro:65001:1": false, "65001:1": false, ":65001:1": false,
		"RT:65001:1": false, "rt:065001:1": false, "0x8006000000000000": false, "": false,
		"0": true, "18446744073709551615": true, "18446744073709551616": false,
		"rt:65535:4294967295": true, "rt:65535:4294967296": false, "rt:65536:65535": true, "rt:65536:65536": false, "rt:99999:1": true,
		"rt:4294967295:1": true, "rt:4294967296:1": false, "soo:192.0.2.1:65535": true, "soo:192.0.2.1:65536": false,
		"rt:192.0.2:1": false, "rt:256.0.2.1:1": false, "rt:2001:db8::1:1": false, "rt:1": false, "rt:": false, "rt:1:": false, "rt::1": false,
		"rt:1:-1": false, "rt:-1:1": false, "rt:1:1:1": false,
	} {
		if _, errs := validateExtCommunity(v, "communities"); (len(errs) == 0) != ok {
			t.Errorf("%q: %v", v, errs)
		}
	}
}

func TestValidateNumList(t *testing.T) {
	for v, ok := range map[string]bool{
		"0": true, "20": true, "1-10": true, "0-4294967295": true,
		"": false, "5-5": false, "9-5": false, "05-010": false, "1..5": false, "1-5,8": false, "-5": false, "5-": false,
		"+5": false, "4294967296": false, "1-2-3": false,
	} {
		if _, errs := validateNumList(v, "range"); (len(errs) == 0) != ok {
			t.Errorf("%q: %v", v, errs)
		}
	}
}

// testOneOf has one item and changes from each attribute to the next one: RouterOS wants one of them, so the update has to
// clear the old one together with the new one. head is what stays, find is how to find the item on the router, and
// needs are the resources that it refers to. lines are the attributes with their values, and items what RouterOS shows then.
func testOneOf(t *testing.T, name, path, find, needs, head string, lines []string, items []MikrotikItem) {
	for _, transport := range testNames {
		t.Run(transport, func(t *testing.T) {
			var steps []resource.TestStep
			id := ""
			for i, line := range append(lines, lines[0]) {
				want := items[i%len(items)]
				steps = append(steps, resource.TestStep{
					Config: providerConfig + needs + fmt.Sprintf("\nresource %q \"test\" {\n  %s\n  %s\n}\n", name, head, line),
					Check: func(s *terraform.State) error {
						now := s.RootModule().Resources[name+".test"].Primary.ID
						if id != "" && now != id {
							return fmt.Errorf("a new item: %s, and it was %s", now, id)
						}
						id = now
						item, err := testReadItem(path, []string{find})
						if err != nil {
							return err
						}
						for _, all := range items {
							for k := range all {
								if v, has := item[k]; v != want[k] || has != (want[k] != "") {
									return fmt.Errorf("RouterOS has %s=%q after %s: %v", k, v, line, item)
								}
							}
						}
						return nil
					},
				})
			}
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, transport)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy(path, name),
				Steps:                    steps,
			})
		})
	}
}

func TestAccRoutingFilterCommunityListOneOf(t *testing.T) {
	testOneOf(t, "routeros_routing_filter_community_list", "/routing/filter/community-list", "list=lifecycle", "", "list = \"lifecycle\"\n  disabled = true",
		[]string{`communities = ["65001:1"]`, `regexp = "^65001:"`},
		[]MikrotikItem{{"communities": "65001:1"}, {"regexp": "^65001:"}})
}
