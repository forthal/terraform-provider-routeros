package routeros

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	sdkterraform "github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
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

// RouterOS does not say over the API which menu it does not have.
func TestAccMoveItemsTest_noMenu(t *testing.T) {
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
	resource_name = "routeros_ip_firewal_nat"
	sequence      = ["*1", "*2"]
}
`,
						ExpectError: regexp.MustCompile(`(?s)menu\s+/ip/firewal/nat`),
					},
					{
						Config: providerConfig + `
resource "routeros_move_items" "test" {
	resource_name = "routeros_wireguard_keys"
	sequence      = ["*1", "*2"]
}
`,
						PlanOnly:    true,
						ExpectError: regexp.MustCompile(`(?s)routeros_wireguard_keys\s+has\s+no\s+menu`),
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
	menu := func(name string, find func(string) *schema.Resource) string {
		got, err := menuOfResource(name, find)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		return got
	}
	tried, before := 0, 0
	for name, r := range resources {
		path, ok := r.Schema[MetaResourcePath]
		if !ok || name == "routeros_wireguard_keys" || name == "routeros_move_items" { // TestMoveItemsErrors has these two
			continue
		}
		got := menu(name, find)
		if !strings.HasPrefix(got, "/") {
			t.Errorf("%s: %q is not a menu", name, got)
		}
		if moves[path.Default.(string)] {
			tried++
			if got != path.Default {
				t.Errorf("%s: %s, want %s", name, got, path.Default)
			}
		}
		if old := menu(name, func(string) *schema.Resource { return nil }); moves[old] {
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
		if got := menu(name, find); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}

// The plan refuses a resource without a menu. A menu that RouterOS does not have, or that has no order, is in the error, as
// RouterOS does not name it over the API.
func TestMoveItemsErrors(t *testing.T) {
	staticTestSetVersion(t)
	r := Provider().ResourcesMap["routeros_move_items"]
	config := func(name, path cty.Value) map[string]cty.Value {
		return map[string]cty.Value{"resource_name": name, "resource_path": path,
			"sequence": cty.ListVal([]cty.Value{cty.StringVal("*2"), cty.StringVal("*1")})}
	}
	none, unknown := cty.NullVal(cty.String), cty.UnknownVal(cty.String)
	plan := func(name, path cty.Value) error {
		_, err := staticTestDiff(r, &sdkterraform.InstanceState{}, config(name, path))
		return err
	}
	for _, name := range []string{"routeros_wireguard_keys", "routeros_move_items"} {
		if err := plan(cty.StringVal(name), none); err == nil || !strings.Contains(err.Error(), "the resource "+name+" has no menu") {
			t.Errorf("%s: the plan has the error %v", name, err)
		}
		for what, path := range map[string]cty.Value{"with a path": cty.StringVal("/ip/firewall/nat"), "with an unknown path": unknown} {
			if err := plan(cty.StringVal(name), path); err != nil {
				t.Errorf("%s %s: %v", name, what, err)
			}
		}
	}
	if err := plan(unknown, none); err != nil {
		t.Errorf("an unknown name: %v", err)
	}

	// The name can be known at the apply only.
	d := r.TestResourceData()
	for k, v := range map[string]any{"resource_name": "routeros_wireguard_keys", "sequence": []any{"*2", "*1"}} {
		if err := d.Set(k, v); err != nil {
			t.Fatal(err)
		}
	}
	c := &staticTestClient{}
	if diags := r.CreateContext(t.Context(), d, c); !diags.HasError() || !strings.Contains(diags[0].Summary, "has no menu") || len(c.writes) > 0 {
		t.Errorf("the apply has %v and wrote %v", diags, c.writes)
	}

	for transport, sent := range map[TransportType]string{TransportAPI: "/ip/firewal/nat", TransportREST: "/ip/firewal/nat/move"} {
		for what, tt := range map[string]struct {
			c    *staticTestClient
			want string
		}{
			"the move": {&staticTestClient{fail: errors.New("no such command prefix")}, "moving items in the menu /ip/firewal/nat: no such command prefix"},
			"the read": {&staticTestClient{failRead: errors.New("no such command prefix")}, "reading the items of the menu /ip/firewal/nat: no such command prefix"},
		} {
			tt.c.transport = transport
			_, diags := staticTestApplyTo(t, r, &sdkterraform.InstanceState{}, config(cty.StringVal("routeros_ip_firewal_nat"), none), tt.c)
			if len(diags) != 1 || diags[0].Summary != tt.want {
				t.Errorf("%v, %s: %v, want %s", transport, what, diags, tt.want)
			}
			if len(tt.c.writes) != 1 || tt.c.writes[0].path != sent {
				t.Errorf("%v, %s: sent %v, want one to %s", transport, what, tt.c.writes, sent)
			}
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
