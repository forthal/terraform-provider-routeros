package routeros

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const testMoveItems = "routeros_move_items.test"

func TestAccMoveItemsTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/firewall/mangle", "routeros_firewall_mangle"),
				Steps: []resource.TestStep{
					{
						// c is moved before a.
						Config: testAccMoveItemsConfig("routeros_firewall_mangle.c.id, routeros_firewall_mangle.a.id"),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testMoveItems, "id", "ip.firewall.mangle"),
							resource.TestCheckResourceAttr(testMoveItems, "sequence.#", "2"),
							testMoveItemsOrder("/ip/firewall/mangle", "t-move-c", "t-move-a", "t-move-b"),
						),
					},
					{
						// A single element leaves nothing to move.
						Config: testAccMoveItemsConfig("routeros_firewall_mangle.b.id"),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testMoveItems, "sequence.#", "1"),
							testMoveItemsOrder("/ip/firewall/mangle", "t-move-c", "t-move-a", "t-move-b"),
						),
					},
					{
						// An empty sequence (upstream issue #854) panicked the provider.
						Config: testAccMoveItemsConfig(""),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testMoveItems, "sequence.#", "0"),
							testMoveItemsOrder("/ip/firewall/mangle", "t-move-c", "t-move-a", "t-move-b"),
						),
					},
				},
			})
		})
	}
}

// An empty sequence on an empty table: creating it panicked the provider, and a read of an empty table removed
// the resource from the state.
func TestAccMoveItemsTest_emptyTable(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: providerConfig + `
resource "routeros_move_items" "test" {
	resource_path = "/ipv6/firewall/raw"
	sequence      = []
}
`,
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testMoveItems, "id", "ipv6.firewall.raw"),
							resource.TestCheckResourceAttr(testMoveItems, "sequence.#", "0"),
						),
					},
				},
			})
		})
	}
}

// Many menus have a hyphen in their path, such as /routing/filter/select-rule.
func TestMoveItemsPath(t *testing.T) {
	validate := ResourceMoveItems(nil).Schema["resource_path"].ValidateFunc
	for path, ok := range map[string]bool{
		"/ip/firewall/filter": true, "/routing/filter/select-rule": true, "/interface/bridge/port/mst-override": true,
		"": false, "/": false, "ip/firewall": false, "/ip/": false, "/ip//nat": false, "/-ip": false, "/ip-": false, "/ip/a b": false,
	} {
		if _, errs := validate(path, "resource_path"); (len(errs) == 0) != ok {
			t.Errorf("resource_path %q: %v, want it taken: %v", path, errs, ok)
		}
	}
}

// Each resource of a menu that can move its items is found by its name. A name that was good before, when each _ was a /,
// has the same menu as before.
func TestMoveItemsResourceName(t *testing.T) {
	moves := map[string]bool{}
	files, err := filepath.Glob("../tools/schema_changes/menus/*.txt")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.Lines(string(b)) {
			if f := strings.Fields(line); len(f) > 1 && slices.Contains(strings.Split(f[1], ","), "move") {
				moves[f[0]] = true
			}
		}
	}
	resources := Provider().ResourcesMap
	find := func(name string) *schema.Resource { return resources[name] }
	tried, before := 0, 0
	for name, r := range resources {
		path, ok := r.Schema[MetaResourcePath]
		if !ok {
			continue
		}
		got := menuOfResource(name, find)
		if moves[path.Default.(string)] {
			tried++
			if got != path.Default {
				t.Errorf("%s: %s, want %s", name, got, path.Default)
			}
		}
		if old := menuOfResource(name, func(string) *schema.Resource { return nil }); moves[old] {
			before++
			if got != old {
				t.Errorf("%s: %s, and it was %s before", name, got, old)
			}
		}
	}
	if tried < 30 || before < 15 || before >= tried {
		t.Errorf("%d resources with a move, %d of them found before: does the test still find them?", tried, before)
	}
	for name, want := range map[string]string{
		"routeros_routing_filter_select_rule": "/routing/filter/select-rule",
		"routeros_firewall_mangle":            "/ip/firewall/mangle",
		"routeros_interface_bridge_calea":     "/interface/bridge/calea", // no resource of the provider
	} {
		if got := menuOfResource(name, find); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}

func testAccMoveItemsConfig(sequence string) string {
	return providerConfig + fmt.Sprintf(`
resource "routeros_firewall_mangle" "a" {
	chain   = "t-move"
	action  = "passthrough"
	comment = "t-move-a"
}

resource "routeros_firewall_mangle" "b" {
	chain      = "t-move"
	action     = "passthrough"
	comment    = "t-move-b"
	depends_on = [routeros_firewall_mangle.a]
}

resource "routeros_firewall_mangle" "c" {
	chain      = "t-move"
	action     = "passthrough"
	comment    = "t-move-c"
	depends_on = [routeros_firewall_mangle.b]
}

resource "routeros_move_items" "test" {
	resource_name = "routeros_ip_firewall_mangle"
	sequence      = [%s]
}
`, sequence)
}

// testMoveItemsOrder checks the order of the rules whose comment starts with t-move- on the router.
func testMoveItemsOrder(path string, want ...string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		c, err := testProviderClient()
		if err != nil {
			return err
		}
		items, err := ReadItems(nil, path, c)
		if err != nil {
			return err
		}
		var got []string
		for _, item := range *items {
			if c := item["comment"]; strings.HasPrefix(c, "t-move-") {
				got = append(got, c)
			}
		}
		if !reflect.DeepEqual(got, want) {
			return fmt.Errorf("rule order: got %v, want %v", got, want)
		}
		return nil
	}
}
