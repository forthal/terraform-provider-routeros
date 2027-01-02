package routeros

import (
	"errors"
	"fmt"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-exec/tfexec"
	tfjson "github.com/hashicorp/terraform-json"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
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

	// The menu is read first, so nothing is sent to one that RouterOS does not have.
	broken := errors.New("no such command prefix")
	menu := []MikrotikItem{{".id": "*1"}, {".id": "*2"}}
	for transport, sent := range map[TransportType]string{TransportAPI: "/ip/firewal/nat", TransportREST: "/ip/firewal/nat/move"} {
		for what, tt := range map[string]struct {
			c    Client
			want string
			sent int
		}{
			"the read":       {readFails{&staticTestClient{}, broken}, "reading the items of the menu /ip/firewal/nat: no such command prefix", 0},
			"the move":       {&staticTestClient{items: menu, fail: broken}, "moving items in the menu /ip/firewal/nat (move 1 of 1): no such command prefix", 1},
			"the read after": {&staticTestClient{items: menu, failRead: broken}, "the items were moved, but it is not known whether they are in order: reading the items of the menu /ip/firewal/nat: no such command prefix", 1},
			"no effect": {&staticTestClient{items: menu}, "the items were moved, but the menu /ip/firewal/nat does not have the order of the configuration: *1 comes before *2. " +
				"Something else changes the menu at the same time. The next apply tries again", 1},
			"gone after": {&staticTestClient{items: menu, gone: true}, "the items were moved, but the menu /ip/firewal/nat does not have the order of the configuration: " +
				"sequence has the item \"*2\", and the menu /ip/firewal/nat has none with this id. It takes the id of an existing item, such as *1A. " +
				"Something else changes the menu at the same time. The next apply tries again", 1},
		} {
			c, ok := tt.c.(*staticTestClient)
			if !ok {
				c = tt.c.(readFails).staticTestClient
			}
			c.transport = transport
			state, diags := staticTestApplyTo(t, r, &sdkterraform.InstanceState{}, config(cty.StringVal("routeros_ip_firewal_nat"), none), tt.c)
			if len(diags) != 1 || diags[0].Summary != tt.want {
				t.Errorf("%v, %s: %v, want %s", transport, what, diags, tt.want)
			}
			if state != nil && state.ID != "" {
				t.Errorf("%v, %s: it is in the state: %v", transport, what, state)
			}
			if len(c.writes) != tt.sent || tt.sent > 0 && c.writes[0].path != sent {
				t.Errorf("%v, %s: sent %v, want %d to %s", transport, what, c.writes, tt.sent, sent)
			}
		}
	}
}

// readFails is a router that answers each read with an error.
type readFails struct {
	*staticTestClient
	err error
}

func (c readFails) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	if method == crudRead {
		return c.err
	}
	return c.staticTestClient.SendRequest(method, url, item, result)
}

// testMoveRows are items with these ids. One with a ! is dynamic.
func testMoveRows(ids ...string) (rows []MikrotikItem) {
	for _, id := range ids {
		id, dynamic := strings.CutPrefix(id, "!")
		row := MikrotikItem{".id": id}
		if dynamic {
			row[KeyDynamic] = "true"
		}
		rows = append(rows, row)
	}
	return rows
}

func testMoveIds(rows []MikrotikItem) (ids []string) {
	for _, row := range rows {
		ids = append(ids, row[".id"])
	}
	return ids
}

// fewestMoves tries every choice of items that stay: how few have to move, and how few of these then go up past one that
// is not listed.
func fewestMoves(o itemOrder, rows []MikrotikItem) (moved, past int) {
	at, all := itemPlaces(rows), o.all()
	moved = len(all)
	for choice := range 1 << len(all) {
		var stay []string
		up := 0
		for i, id := range all {
			if choice>>i&1 == 1 {
				stay = append(stay, id)
			}
		}
		if !slices.Contains(stay, o.anchor) || !slices.IsSortedFunc(stay, func(a, b string) int { return at[a] - at[b] }) {
			continue
		}
		for i, id := range all {
			next := slices.IndexFunc(all[i:], func(id string) bool { return slices.Contains(stay, id) })
			if next > 0 && at[id] > at[all[i+next]] && slices.ContainsFunc(rows[at[all[i+next]]:at[id]],
				func(row MikrotikItem) bool { return !slices.Contains(all, row[".id"]) }) {
				up++
			}
		}
		if n := len(all) - len(stay); n < moved || n == moved && up < past {
			moved, past = n, up
		}
	}
	return moved, past
}

// Every order that a menu of seven items can have, and every kind of anchor: the items get in order with as few moves as
// possible, and no step on the way has two of them in a wrong order that they did not have before. Those that are not in
// the list are left alone, and no more items than necessary go up past them.
func TestMoveItemsEveryStep(t *testing.T) {
	const menu = "/ip/firewall/filter"
	wants := map[string]itemOrder{
		"before":    newItemOrder([]string{"a", "b", "c", "d"}, "D", ""),
		"after":     newItemOrder([]string{"a", "b", "c", "d"}, "", "D"),
		"the last":  newItemOrder([]string{"a", "b", "c", "D"}, "", ""),
		"one":       newItemOrder([]string{"a"}, "D", ""),
		"one after": newItemOrder([]string{"a"}, "", "D"),
	}
	var every func(done, left []string, do func([]string))
	every = func(done, left []string, do func([]string)) {
		if len(left) == 0 {
			do(done)
		}
		for i := range left {
			every(append(slices.Clone(done), left[i]), slices.Delete(slices.Clone(left), i, i+1), do)
		}
	}
	tried := 0
	for name, o := range wants {
		every(nil, []string{"a", "b", "c", "d", "D", "x", "!y"}, func(ids []string) {
			tried++
			rows := testMoveRows(ids...)
			if err := o.refused(menu, rows); err != nil {
				t.Fatal(err)
			}
			f := &fakeRouter{menus: map[string][]MikrotikItem{menu: rows}}
			start, before := testMoveIds(rows), itemPlaces(rows)
			steps, all := 0, o.all()
			f.moved = func(_ string, rows []MikrotikItem) {
				steps++
				at := itemPlaces(rows)
				for i, first := range all {
					for _, second := range all[i+1:] {
						if at[first] > at[second] && before[first] < before[second] {
							t.Fatalf("%s, %v: %s is behind %s in %v, and it was not before", name, start, first, second, testMoveIds(rows))
						}
					}
				}
				if (at["x"] < at["y"]) != (before["x"] < before["y"]) {
					t.Fatalf("%s, %v: x and y have changed places", name, start)
				}
				before = at
			}
			moves := o.moves(rows)
			var moved []string
			for _, move := range moves {
				moved = append(moved, move.items...)
				if message := f.move(menu, MikrotikItem{"numbers": strings.Join(move.items, ","), "destination": move.before}); message != "" {
					t.Fatalf("%s, %v: %v: %s", name, start, moves, message)
				}
			}
			end := f.menus[menu]
			if why := o.wrong(end); why != "" {
				t.Fatalf("%s, %v: %v gives %v: %s", name, start, moves, testMoveIds(end), why)
			}
			if !slices.Equal(testMoveIds(end), afterMoves(rows, moves)) {
				t.Fatalf("%s, %v: %v gives %v, and afterMoves %v", name, start, moves, testMoveIds(end), afterMoves(rows, moves))
			}
			first, last, past := itemPlaces(rows), itemPlaces(end), 0
			for _, id := range moved {
				for _, other := range start {
					if !slices.Contains(all, other) && first[other] < first[id] && last[other] > last[id] {
						past++
						break
					}
				}
			}
			if fewest, fewestPast := fewestMoves(o, rows); steps != fewest || past != fewestPast {
				t.Fatalf("%s, %v: %d steps, %d of them up past others, want %d and %d", name, start, steps, past, fewest, fewestPast)
			}
			slices.Sort(moved)
			if len(moved) != len(slices.Compact(slices.Clone(moved))) || slices.Contains(moved, "D") || slices.Contains(moved, "x") || slices.Contains(moved, "y") {
				t.Fatalf("%s, %v: moved %v", name, start, moved)
			}
		})
	}
	if tried != 5*5040 {
		t.Errorf("tried %d", tried)
	}
}

// What is sent, for the cases a firewall has.
func TestMoveItemsMoves(t *testing.T) {
	long, rows := []string{}, []string{"D"}
	for i := range 120 {
		long = append(long, fmt.Sprint("n", i))
	}
	rows = append(rows, long...)
	for name, tt := range map[string]struct {
		rows          []string
		list          []string
		before, after string
		want          []itemMove
	}{
		"new rules behind the last drop":    {[]string{"a", "D", "b", "c"}, []string{"a", "b", "c"}, "D", "", []itemMove{{[]string{"b", "c"}, "D"}}},
		"a new rule between two":            {[]string{"a", "b", "D", "n"}, []string{"a", "n", "b"}, "D", "", []itemMove{{[]string{"n"}, "b"}}},
		"in order, with others in between":  {[]string{"a", "x", "b", "x2", "D"}, []string{"a", "b"}, "D", "", nil},
		"in order, the last is the anchor":  {[]string{"a", "x", "b", "D"}, []string{"a", "b", "D"}, "", "", nil},
		"to the end of the menu":            {[]string{"a", "D"}, []string{"a"}, "", "D", []itemMove{{[]string{"a"}, ""}}},
		"before what follows the anchor":    {[]string{"a", "b", "D", "x"}, []string{"a", "b"}, "", "D", []itemMove{{[]string{"b"}, "x"}, {[]string{"a"}, "b"}}},
		"not before a dynamic one":          {[]string{"a", "D", "!y", "x"}, []string{"a"}, "", "D", []itemMove{{[]string{"a"}, "x"}}},
		"one goes down, not the others up":  {[]string{"a", "x", "b", "c", "D"}, []string{"b", "c", "a", "D"}, "", "", []itemMove{{[]string{"a"}, "D"}}},
		"one by hand to the top":            {[]string{"c", "x", "a", "b", "D"}, []string{"a", "b", "c"}, "D", "", []itemMove{{[]string{"c"}, "D"}}},
		"the same behind an anchor":         {[]string{"P", "c", "x", "a", "b", "D"}, []string{"a", "b", "c"}, "", "P", []itemMove{{[]string{"c"}, "D"}}},
		"a choice: not up past another":     {[]string{"b", "x", "a", "D"}, []string{"a", "b"}, "D", "", []itemMove{{[]string{"b"}, "D"}}},
		"a choice that is the same":         {[]string{"b", "a", "x", "D"}, []string{"a", "b"}, "D", "", []itemMove{{[]string{"a"}, "b"}}},
		"up and down":                       {[]string{"c", "a", "b", "e", "D", "d"}, []string{"a", "b", "c", "d", "e"}, "D", "", []itemMove{{[]string{"d"}, "e"}, {[]string{"c"}, "d"}}},
		"behind the last one that is below": {[]string{"b", "D", "x", "a", "x2"}, []string{"a", "b"}, "", "D", []itemMove{{[]string{"b"}, "x2"}}},
		"at most 50 at once, for Safe Mode": {rows, long, "D", "", []itemMove{{long[:50], "D"}, {long[50:100], "D"}, {long[100:], "D"}}},
	} {
		if got := newItemOrder(tt.list, tt.before, tt.after).moves(testMoveRows(tt.rows...)); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: %v, want %v", name, got, tt.want)
		}
	}
}

// Terraform with a fake router, over both transports: what the plan shows, and what is on the router.
func TestMoveItemsAnchor(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const menu = "/ip/firewall/filter"
	f := testFakeRouter(t, &lifecycleRun{})
	f.last = 0xFF // the ids of new items are *100 and up
	rest := os.Getenv("ROS_HOSTURL")
	for _, transport := range []string{"REST", "API"} {
		t.Setenv("ROS_HOSTURL", rest)
		if transport == "API" {
			testFakeAPI(t, f)
		}
		moves := 0
		f.moved = func(string, []MikrotikItem) { moves++ }
		set := func(ids ...string) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.menus[menu], moves = testMoveRows(ids...), 0
		}
		has := func(want string, moved int) {
			t.Helper()
			f.mu.Lock()
			defer f.mu.Unlock()
			if got := strings.Join(testMoveIds(f.menus[menu]), " "); got != want || moves != moved {
				t.Errorf("%s: the router has %s after %d moves, want %s after %d", transport, got, moves, want, moved)
			}
			moves = 0
		}
		config := func(sequence, anchor string) string {
			return fmt.Sprintf("resource \"routeros_move_items\" \"test\" {\n  resource_path = %q\n  sequence = [%s]\n%s\n}\n", menu, sequence, anchor)
		}
		tf, test := newTerraformCLI(t), "routeros_move_items.test"
		first := config(`"*1", "*2"`, `place_before = "*D"`)

		set("!*F", "*9", "*D", "*2", "*8", "*1")
		tf.apply(first).does("create " + test).quiet()
		has("*F *9 *1 *2 *D *8", 2)
		tf.plan(first).does().quiet()

		// Others in between, and others that move, are no difference.
		set("!*F", "*1", "*9", "*2", "*8", "*D")
		tf.plan(first).does().quiet()

		// By hand: the order, one behind the anchor, the anchor.
		set("*2", "*1", "*D")
		tf.plan(first).does("update "+test).quiet().changes(test, planned{"sequence": {[]string{"*2", "*1"}, []string{"*1", "*2"}}})
		tf.apply(first).does("update " + test)
		has("*1 *2 *D", 1)
		set("*1", "*D", "*2")
		tf.plan(first).does("update "+test).changes(test, planned{"place_before": {"", "*D"}}).warns(test, "The items are not where place_before places them", "on the router *2 is on the other side of *D. It has changed since the last apply")
		tf.apply(first).does("update " + test)
		has("*1 *2 *D", 1)
		set("*D", "*1", "*2")
		tf.apply(first).does("update " + test)
		has("*1 *2 *D", 2)
		set("*1", "*2")
		tf.planFails(first).errors().refuses(test, `place_before has the item "*D", and the menu /ip/firewall/filter has none with this id`)
		has("*1 *2", 0)

		// Behind the anchor, and without one: the last of the list is it then, as before there was one.
		set("*1", "*2", "*D", "*8")
		after := config(`"*1", "*2"`, `place_after = "*D"`)
		tf.updates(after, test, planned{"place_after": {nil, "*D"}, "place_before": {"*D", nil}})
		has("*D *1 *2 *8", 2)
		set("*1", "*D", "*2")
		tf.plan(after).does("update "+test).changes(test, planned{"place_after": {"", "*D"}}).warns(test, "on the router *1 is on the other side of *D")
		set("*D", "*1", "*2")
		tf.updates(config(`"*1", "*2"`, ""), test, planned{"place_after": {"*D", nil}})
		has("*D *1 *2", 0)
		for _, name := range []string{KeyPlaceBefore, KeyPlaceAfter} {
			tf.planFails(config(`"*1", "*2"`, name+` = ""`)).refuses(test, name+" is an empty text, which names no item")
		}
		tf.apply(config(`"*2", "*1"`, "")).does("update " + test)
		has("*D *2 *1", 1)
		tf.apply(config(`"*1"`, `place_before = "*D"`)).does("update " + test).quiet()
		has("*1 *D *2", 1)
		tf.apply(config("", `place_before = "*D"`)).does("update "+test).warns(test, "Nothing to move")
		tf.plan(config("", `place_before = "*D"`)).does().quiet()
		// Without a change there is nothing to check: the refresh is what finds out that the anchor is gone.
		set("*1", "*2")
		tf.plan(config("", `place_before = "*D"`), tfexec.Refresh(false)).does()

		// What the plan refuses.
		set("!*F", "*1", "*2", "*D")
		for _, tt := range [][]string{
			{`"*1", "*D"`, `place_before = "*D"`, "place_before has the item *D, which is also in the sequence"},
			{`"*1", "*2", "*1"`, `place_before = "*D"`, "sequence has the item *1 twice"},
			{`"*1", "*2"`, `place_before = "*F"`, "place_before has the item *F, which is dynamic"},
			{`"*1", "*2"`, `place_after = "*F"`, "place_after has the item *F, which is dynamic"},
			{`"*1", "*F"`, `place_after = "*D"`, "sequence has the item *F, which is dynamic"},
			{`"*1", "*7"`, `place_after = "*D"`, `sequence has the item "*7", and the menu`},
			{`"*1", "*2"`, `place_after = "0"`, `place_after has the item "0", and the menu`},
		} {
			tf.planFails(config(tt[0], tt[1])).refuses(test, tt[2])
		}
		for _, each := range tf.planFails(config(`"*1", "*2"`, "place_after = \"*D\"\nplace_before = \"*D\"")).split(2) {
			each.refuses(test, "conflicts with") // A text of the plugin SDK, which is part of the provider.
		}
		has("*F *1 *2 *D", 0)

		// An anchor that is made in the same apply: the plan checks what it knows, the apply the rest.
		made := func(sequence string) string {
			return "resource \"routeros_ip_firewall_filter\" \"last\" {\n  chain = \"input\"\n  action = \"drop\"\n}\n" +
				config(sequence, "place_before = routeros_ip_firewall_filter.last.id")
		}
		tf.planFails(made(`"*1", "*1"`)).refuses(test, "sequence has the item *1 twice")
		tf.apply(made(`"*2", "*1"`)).does("create routeros_ip_firewall_filter.last", "update "+test)
		f.mu.Lock()
		last := f.menus[menu][len(f.menus[menu])-1][".id"]
		f.mu.Unlock()
		has("*F *2 *1 *D "+last, 1)

		// The second of two moves fails: the state does not have what the router does not have, and the next apply goes on.
		set("*1", "*2", "*D")
		f.mu.Lock()
		f.broken = func(_, path string, sent MikrotikItem) bool {
			if strings.HasSuffix(path, "/move") && sent["numbers"] == "*1" {
				sent["numbers"] = "*7"
			}
			return false
		}
		f.mu.Unlock()
		after = config(`"*1", "*2"`, `place_after = "*D"`)
		tf.applyFails(after).errors().refuses(test, "moving items in the menu /ip/firewall/filter (move 2 of 2)")
		has("*1 *D *2", 1)
		f.mu.Lock()
		f.broken = nil
		f.mu.Unlock()
		tf.plan(after, tfexec.Refresh(false)).does("update "+test).changes(test, planned{"place_after": {nil, "*D"}, "place_before": {"", nil}})
		tf.apply(after).does("update " + test)
		has("*D *1 *2", 1)

		// Without an anchor of its own the plan is as before, and the apply refuses what RouterOS would do halfway, or
		// at the end of the menu.
		set("*1", "*2", "*D", "*8")
		tf.plan(config(`"*2", "*1", "*7"`, "")).does("update " + test)
		tf.applyFails(config(`"*2", "*1", "*7"`, "")).errors().refuses(test, "nothing was moved in the menu /ip/firewall/filter: sequence has the item")
		has("*1 *2 *D *8", 0)

		// The state of a release without the two arguments.
		tf.apply(config(`"*1", "*2", "*D"`, "")).does("update " + test)
		file := tf.stateFile()
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		old := regexp.MustCompile(`\s*"place_(after|before)": ?(null|"[^"]*"),`).ReplaceAll(b, nil)
		if len(old) == len(b) {
			t.Fatalf("no place_before in the state:\n%s", b)
		}
		if err := os.WriteFile(file, old, 0o600); err != nil {
			t.Fatal(err)
		}
		tf.plan(config(`"*1", "*2", "*D"`, "")).does().quiet()
		tf.destroy(config(`"*1", "*2", "*D"`, "")).does("delete " + test)
		has("*1 *2 *D *8", 0)
	}
}

// moveBetween is a router on which another resource gets its turn between the first read and the move of this one.
type moveBetween struct {
	Client
	other func()
}

func (c *moveBetween) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	err := c.Client.SendRequest(method, url, item, result)
	if other := c.other; other != nil {
		c.other = nil
		done := make(chan struct{})
		go func() { defer close(done); other() }()
		select { // It has to wait for this one, so it is not done yet.
		case <-done:
		case <-time.After(300 * time.Millisecond):
		}
	}
	return err
}

// Terraform puts several lists of one menu in order at the same time. *1 goes behind *D, that is before *2, and *2 goes
// before *D: if that came in between, *1 would get before *D, too.
func TestMoveItemsAtTheSameTime(t *testing.T) {
	staticTestSetVersion(t)
	const menu = "/ip/firewall/filter"
	f := &fakeRouter{menus: map[string][]MikrotikItem{menu: testMoveRows("*1", "*D", "*2")}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := &RestClient{ctx: t.Context(), HostURL: srv.URL, Transport: TransportREST, extra: &ExtraParams{}, Client: srv.Client()}
	r := ResourceMoveItems(func(string) *schema.Resource { return nil })
	apply := func(id, place string, c Client) diag.Diagnostics {
		d := r.TestResourceData()
		for k, v := range map[string]any{"resource_path": menu, "sequence": []any{id}, place: "*D"} {
			if err := d.Set(k, v); err != nil {
				t.Error(err)
			}
		}
		return r.CreateContext(t.Context(), d, c)
	}
	second := make(chan diag.Diagnostics, 1)
	first := apply("*1", KeyPlaceAfter, &moveBetween{c, func() { second <- apply("*2", KeyPlaceBefore, c) }})
	if diags := append(first, <-second...); len(diags) > 0 {
		t.Error(diags)
	}
	if got := testMoveIds(f.menus[menu]); !slices.Equal(got, []string{"*2", "*D", "*1"}) {
		t.Errorf("the router has %v", got)
	}
}

// strayRouter removes or adds items just before a move arrives, as another resource of the same apply does.
type strayRouter struct {
	Client
	before []func()
	moves  []string
}

func (c *strayRouter) SendRequest(method crudMethod, url *URL, item MikrotikItem, result interface{}) error {
	if method == crudMove {
		c.moves = append(c.moves, item["numbers"]+">"+item["destination"])
		if len(c.before) > 0 {
			c.before[0]()
			c.before = c.before[1:]
		}
	}
	return c.Client.SendRequest(method, url, item, result)
}

// RouterOS puts items at the end of the menu, without an error, if the one to put them before is gone. That can be behind
// the last drop *D, and in order all the same, so the apply has to bring them back.
func TestMoveItemsStray(t *testing.T) {
	staticTestSetVersion(t)
	const menu = "/ip/firewall/filter"
	for name, tt := range map[string]struct {
		rows, list    string
		before, after string
		gone          []string // before each move; with a + the item is added at the end, with a ^ at the start
		want, moves   string
		err           string
	}{
		"the next one":               {"*1 *A *2 *8 *D", "*1", "", "*A", []string{"*2"}, "*A *1 *8 *D", "*1>*2 *1>*8", ""},
		"the next two":               {"*1 *A *2 *8 *D", "*1", "", "*A", []string{"*2 *8"}, "*A *1 *D", "*1>*2 *1>*D", ""},
		"again on the way back":      {"*1 *A *2 *8 *D", "*1", "", "*A", []string{"*2", "*8"}, "*A *1 *D", "*1>*2 *1>*8 *1>*D", ""},
		"none is left":               {"*1 *A *2", "*1", "", "*A", []string{"*2"}, "*A *1", "*1>*2", ""},
		"a new last one instead":     {"*1 *A *D", "*1", "", "*A", []string{"*D +*E"}, "*A *1 *E", "*1>*D *1>*E", ""},
		"a new one, and none before": {"*1 *A", "*1", "", "*A", []string{"+*E"}, "*A *1 *E", "*1> *1>*E", ""},
		"not before a new first one": {"*1 *A *D", "*1", "", "*A", []string{"*D ^*E"}, "*E *A *1", "*1>*D", ""},
		"not before a dynamic one":   {"*1 *A *2 !*F *D", "*1", "", "*A", []string{"*2"}, "*A *F *1 *D", "*1>*2 *1>*D", ""},
		"those that follow it":       {"*1 *3 *A *2 *D", "*1 *3", "", "*A", []string{"*2"}, "*A *1 *3 *D", "*3>*2 *1>*3 *1,*3>*D", ""},
		"after the move":             {"*1 *3 *A *2 *D", "*1 *3", "", "*A", []string{"", "*2"}, "*A *1 *3 *D", "*3>*2 *1>*3", ""},
		"a listed one": {"*1 *3 *A *2 *D", "*1 *3", "", "*A", []string{"", "*3"}, "*A *1 *2 *D", "*3>*2 *1>*3 *1>*2",
			`sequence has the item "*3", and the menu`},
		"a listed one, up": {"*A *3 *D *1", "*1 *3", "*D", "", []string{"*3"}, "*A *1 *D", "*1>*3 *1>*D", `sequence has the item "*3", and the menu`},
		"the anchor":       {"*A *8 *D *1", "*1", "*8", "", []string{"*8"}, "*A *1 *D", "*1>*8 *1>*D", `place_before has the item "*8", and the menu`},
		"and then an error": {"*1 *3 *A *2 *D", "*1 *3", "", "*A", []string{"*2", "*1"}, "*A *3 *D", "*3>*2 *1>*3 *3>*D",
			"(move 2 of 2)"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeRouter{menus: map[string][]MikrotikItem{menu: testMoveRows(strings.Fields(tt.rows)...)}}
			srv := httptest.NewServer(f)
			defer srv.Close()
			c := &strayRouter{Client: &RestClient{ctx: t.Context(), HostURL: srv.URL, Transport: TransportREST, extra: &ExtraParams{}, Client: srv.Client()}}
			for _, gone := range tt.gone {
				c.before = append(c.before, func() {
					f.mu.Lock()
					defer f.mu.Unlock()
					for _, id := range strings.Fields(gone) {
						if id, ok := strings.CutPrefix(id, "+"); ok {
							f.menus[menu] = append(f.menus[menu], MikrotikItem{".id": id})
							continue
						}
						if id, ok := strings.CutPrefix(id, "^"); ok {
							f.menus[menu] = slices.Insert(slices.Clone(f.menus[menu]), 0, MikrotikItem{".id": id})
							continue
						}
						f.menus[menu] = slices.DeleteFunc(slices.Clone(f.menus[menu]), func(i MikrotikItem) bool { return i[".id"] == id })
					}
				})
			}
			diags := testMoveCreate(t, c, menu, strings.Fields(tt.list), tt.before, tt.after)
			if got := strings.Join(testMoveIds(f.menus[menu]), " "); got != tt.want {
				t.Errorf("the router has %s, want %s", got, tt.want)
			}
			if got := strings.Join(c.moves, " "); got != tt.moves {
				t.Errorf("moves %s, want %s", got, tt.moves)
			}
			if tt.err == "" && len(diags) > 0 || tt.err != "" && (len(diags) != 1 || !strings.Contains(diags[0].Summary, tt.err)) {
				t.Errorf("%v, want %q", diags, tt.err)
			}
		})
	}
}

// If moving them back fails, the error says where they are, as a later plan may not show it.
func TestMoveItemsStrayStays(t *testing.T) {
	staticTestSetVersion(t)
	const menu = "/ip/firewall/filter"
	f := &fakeRouter{menus: map[string][]MikrotikItem{menu: testMoveRows("*1", "*A", "*2", "*D")}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	remove := func() { f.menus[menu] = testMoveRows("*1", "*A", "*D") }
	c := &strayRouter{Client: &RestClient{ctx: t.Context(), HostURL: srv.URL, Transport: TransportREST, extra: &ExtraParams{}, Client: srv.Client()}}
	c.before = []func(){remove, func() {
		f.broken = func(_, path string, sent MikrotikItem) bool { sent["numbers"] = "*7"; return false }
	}}
	diags := testMoveCreate(t, c, menu, []string{"*1"}, "", "*A")
	if len(diags) != 1 || !strings.Contains(diags[0].Summary, "RouterOS has put *1 at the end of the menu. Moving them back failed (move 1 of 1)") {
		t.Error(diags)
	}
}

func testMoveCreate(t *testing.T, c Client, menu string, list []string, before, after string) diag.Diagnostics {
	t.Helper()
	r := ResourceMoveItems(func(string) *schema.Resource { return nil })
	d := r.TestResourceData()
	for k, v := range map[string]any{"resource_path": menu, "sequence": list, KeyPlaceBefore: before, KeyPlaceAfter: after} {
		if err := d.Set(k, v); err != nil {
			t.Fatal(err)
		}
	}
	return r.CreateContext(t.Context(), d, c)
}

// An empty list: an anchor that is known only at the apply is checked there, too.
func TestMoveItemsEmptyWithAnchor(t *testing.T) {
	staticTestSetVersion(t)
	c := &staticTestClient{items: testMoveRows("*1", "!*2")}
	for anchor, want := range map[string]string{"*1": "", "*2": "place_before has the item *2, which is dynamic", "*7": `place_before has the item "*7", and the menu`} {
		diags := testMoveCreate(t, c, "/ip/firewall/filter", nil, anchor, "")
		if want == "" {
			if len(diags) != 1 || diags[0].Summary != "Nothing to move" {
				t.Errorf("%s: %v", anchor, diags)
			}
		} else if len(diags) != 1 || !diags.HasError() || !strings.Contains(diags[0].Summary, want) {
			t.Errorf("%s: %v, want %s", anchor, diags, want)
		}
	}
}

// With safe_mode the moves wait for their group, and the reads do not: the item that the first move goes before is
// removed in the same group. The moves share a check, and the ones that bring the items back have another one.
func TestMoveItemsStraySafeMode(t *testing.T) {
	staticTestSetVersion(t)
	r := newSafeModeRouter(t)
	for _, id := range []string{"*1", "*3", "*A", "*2", "*8", "*D"} {
		r.items = append(r.items, MikrotikItem{".id": id, "path": safeModeFilter})
	}
	c := r.patientClient()
	errs := inOneGroup(c,
		func() error { return DeleteItem(&ItemId{Id, "*2"}, safeModeFilter, c) },
		func() error {
			if diags := testMoveCreate(t, newBulkReadClient(t.Context(), c), safeModeFilter, []string{"*1", "*3"}, "", "*A"); len(diags) > 0 {
				return fmt.Errorf("%v", diags)
			}
			return nil
		})
	if err := errors.Join(errs...); err != nil {
		t.Error(err)
	}
	if got := strings.Join(testMoveIds(r.items), " "); got != "*A *1 *3 *8 *D" {
		t.Error("the router has", got)
	}
	groups := 0
	for _, command := range r.commands() {
		if command == "/safe-mode/take" {
			groups++
		}
	}
	if groups != 2 {
		t.Errorf("%d groups, want 2", groups)
	}
	r.clean()
}

// The example of the documentation: the firewall comes in the order of its lists, and so does a rule that is added later.
func TestMoveItemsExample(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	b, err := os.ReadFile("../examples/resources/routeros_move_items/resource.tf")
	if err != nil {
		t.Fatal(err)
	}
	f := testFakeRouter(t, &lifecycleRun{})
	f.last = 0xFF
	f.menus["/ip/firewall/nat"] = []MikrotikItem{{".id": "*1", "chain": "srcnat", "action": "masquerade", "comment": "defconf: masquerade"},
		{".id": "*2", "chain": "srcnat", "action": "accept", "comment": "other"}}
	has := func(want ...string) {
		t.Helper()
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, chain := range []string{"input", "forward"} {
			var got []string
			for _, rule := range f.menus["/ip/firewall/filter"] {
				if rule["chain"] == chain {
					got = append(got, rule["comment"])
				}
			}
			if chain == "input" && !slices.Equal(got, want) || chain == "forward" && !slices.Equal(got,
				[]string{"accept established", "drop invalid", "accept LAN", "accept web server", "drop the rest"}) {
				t.Errorf("%s: %q", chain, got)
			}
		}
		if got := testMoveIds(f.menus["/ip/firewall/nat"]); len(got) != 3 || got[0] != "*1" {
			t.Errorf("nat: %v", got)
		}
	}
	tf, example := newTerraformCLI(t), string(b)
	did := tf.apply(example).quiet().did
	if maps.DeleteFunc(did, func(_ string, a tfjson.Actions) bool { return !a.Create() }); len(did) != 14 {
		t.Errorf("the apply made %v, want 14 resources", did)
	}
	has("accept established", "drop invalid", "accept ICMP", "accept management", "drop the rest")
	tf.plan(example).does().quiet()

	const before = `    { name = "accept ICMP"`
	added := strings.Replace(example, before, `    { name = "drop a network", action = "drop", src_address = "192.0.2.0/24" },`+"\n"+before, 1)
	tf.apply(added).does("create routeros_ip_firewall_filter.input[\"drop a network\"]", "update routeros_move_items.input")
	has("accept established", "drop invalid", "drop a network", "accept ICMP", "accept management", "drop the rest")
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
