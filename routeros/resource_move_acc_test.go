package routeros

import (
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// testMoveMenu is a menu with a dynamic rule: RouterOS adds one that shows the counters of fasttrack.
const testMoveMenu = "/ip/firewall/filter"

// testMoveRules adds rules that do nothing, and returns their ids by name. They are gone after the test.
func testMoveRules(t *testing.T, c Client, names ...string) map[string]string {
	t.Helper()
	ids := map[string]string{}
	for _, name := range names {
		rule := MikrotikItem{"chain": "t-move", "action": "passthrough", "comment": "t-move-" + name}
		if name == "fasttrack" {
			rule = MikrotikItem{"chain": "forward", "action": "fasttrack-connection", "connection-state": "established", "comment": "t-move-fasttrack"}
		}
		item, err := CreateItem(t.Context(), rule, testMoveMenu, c)
		if err != nil {
			t.Fatal(err)
		}
		id := item.GetID(Id)
		ids[name] = id
		t.Cleanup(func() {
			if err := DeleteItem(&ItemId{Id, id}, testMoveMenu, c); err != nil {
				t.Error(err)
			}
		})
	}
	return ids
}

func testMoveNames(t *testing.T, c Client) string {
	t.Helper()
	items, err := ReadItems(nil, testMoveMenu, c)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, item := range *items {
		if name, ok := strings.CutPrefix(item["comment"], "t-move-"); ok {
			names = append(names, name)
		}
	}
	return strings.Join(names, " ")
}

// What the provider relies on, and why it looks at the items before it moves any. fakeRouter.move does the same.
func TestAccMoveItemsOfRouterOS(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testAccPreCheck(t)
			testSetTransportEnv(t, name)
			c, closeClient, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(closeClient)
			ids := testMoveRules(t, c, "a", "b", "c", "d", "last")
			ids["missing"], ids["nowhere"] = "*FFFFFF", ""
			for _, tt := range []struct{ numbers, destination, want, err string }{
				{"c d a", "last", "b c d a last", ""}, // as listed
				{"a b c", "nowhere", "d last a b c", ""},
				{"d a", "missing", "last b c d a", ""}, // to the end, without an error
				{"b missing c", "last", "b last c d a", "no such item|404"},
				{"c a last", "last", "b c a last d", "before itself"},
				{"a d", "b", "a d b c last", ""},
			} {
				var numbers []string
				for _, name := range strings.Fields(tt.numbers) {
					numbers = append(numbers, ids[name])
				}
				err := testMove(c, numbers, ids[tt.destination])
				if got := testMoveNames(t, c); got != tt.want {
					t.Errorf("%s before %s: %s, want %s", tt.numbers, tt.destination, got, tt.want)
				}
				if (err == nil) != (tt.err == "") || err != nil && !regexp.MustCompile(tt.err).MatchString(err.Error()) {
					t.Errorf("%s before %s: error %v, want %q", tt.numbers, tt.destination, err, tt.err)
				}
			}

			testMoveRules(t, c, "fasttrack")
			dynamic := ""
			for start := time.Now(); dynamic == ""; time.Sleep(100 * time.Millisecond) { // up to a second after the rule
				items, err := ReadItems(nil, testMoveMenu, c)
				if err != nil {
					t.Fatal(err)
				}
				for _, item := range *items {
					if item[KeyDynamic] == "true" {
						dynamic = item.GetID(Id)
					}
				}
				if time.Since(start) > 10*time.Second {
					t.Fatal("no dynamic rule")
				}
			}
			if err := testMove(c, []string{ids["a"]}, dynamic); err == nil {
				t.Error("RouterOS moves a rule before a dynamic one")
			}
			if err := testMove(c, []string{dynamic}, ids["last"]); err == nil {
				t.Error("RouterOS moves a dynamic rule")
			}
		})
	}
}

// Only the item that is out of place passes one that is not listed. And one that is not listed is removed just before the
// others move to its place: RouterOS puts them at the end of the menu, and the provider brings them back.
func TestAccMoveItemsTest_unlisted(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testAccPreCheck(t)
			testSetTransportEnv(t, name)
			c, closeClient, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(closeClient)
			ids := testMoveRules(t, c, "a", "other", "b", "c", "last")
			has := func(want string) {
				t.Helper()
				if got := testMoveNames(t, c); got != want {
					t.Errorf("the router has %s, want %s", got, want)
				}
			}
			if diags := testMoveCreate(t, c, testMoveMenu, []string{ids["b"], ids["c"], ids["a"]}, ids["last"], ""); len(diags) > 0 {
				t.Error(diags)
			}
			has("other b c a last")

			gone, err := CreateItem(t.Context(), MikrotikItem{"chain": "t-move", "action": "passthrough", "place-before": ids["b"]}, testMoveMenu, c)
			if err != nil {
				t.Fatal(err)
			}
			if err := testMove(c, []string{ids["c"], ids["a"]}, ids["other"]); err != nil {
				t.Fatal(err)
			}
			has("c a other b last")
			stray := &strayRouter{Client: c, before: []func(){func() {
				if err := DeleteItem(&ItemId{Id, gone.GetID(Id)}, testMoveMenu, c); err != nil {
					t.Error(err)
				}
			}}}
			if diags := testMoveCreate(t, stray, testMoveMenu, []string{ids["c"], ids["a"]}, "", ids["other"]); len(diags) > 0 {
				t.Error(diags)
			}
			has("other c a b last")
			if len(stray.moves) != 3 {
				t.Errorf("moves %v, want 2 and one back", stray.moves)
			}
		})
	}
}

func testMove(c Client, numbers []string, destination string) error {
	url, item := &URL{Path: testMoveMenu}, MikrotikItem{"numbers": strings.Join(numbers, ",")}
	if c.GetTransport() == TransportREST {
		url.Path += "/move"
	}
	if destination != "" {
		item["destination"] = destination
	}
	return c.SendRequest(crudMove, url, item, nil)
}

// The anchor and the check of the order, on a router. The rules are of a chain that no packet goes through.
func TestAccMoveItemsTest_anchor(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			// Behind the last rule, as every new one, and made in another order than that of the list.
			config := func(moves string) string {
				return providerConfig + `
resource "routeros_ip_firewall_filter" "last" {
  chain   = "t-move"
  action  = "drop"
  comment = "t-move-last"
}
resource "routeros_ip_firewall_filter" "other" {
  chain      = "t-move"
  action     = "passthrough"
  comment    = "t-move-other"
  depends_on = [routeros_ip_firewall_filter.last]
}
resource "routeros_ip_firewall_filter" "b" {
  chain      = "t-move"
  action     = "drop"
  comment    = "t-move-b"
  depends_on = [routeros_ip_firewall_filter.other]
}
resource "routeros_ip_firewall_filter" "a" {
  chain      = "t-move"
  action     = "accept"
  comment    = "t-move-a"
  depends_on = [routeros_ip_firewall_filter.b]
}
` + moves
			}
			move := func(name, args string, sequence ...string) string {
				for i, rule := range sequence {
					sequence[i] = "routeros_ip_firewall_filter." + rule + ".id"
				}
				return fmt.Sprintf("resource \"routeros_move_items\" %q {\n  resource_name = \"routeros_ip_firewall_filter\"\n"+
					"  sequence = [%s]\n  %s\n}\n", name, strings.Join(sequence, ", "), args)
			}
			before := move("test", "place_before = routeros_ip_firewall_filter.last.id", "a", "b")
			byHand := func(rule, destination string) func() {
				return func() {
					c := testProviderClientOf(t)
					items, err := ReadItems(nil, testMoveMenu, c)
					if err != nil {
						t.Fatal(err)
					}
					ids := map[string]string{}
					for _, item := range *items {
						ids[item["comment"]] = item.GetID(Id)
					}
					if err := testMove(c, []string{ids["t-move-"+rule]}, ids["t-move-"+destination]); err != nil {
						t.Fatal(err)
					}
				}
			}
			changes := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(testMoveItems, plancheck.ResourceActionUpdate)}}
			order := func(want ...string) resource.TestCheckFunc {
				return testMoveItemsOrder(testMoveMenu, want...)
			}
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy(testMoveMenu, "routeros_ip_firewall_filter"),
				Steps: []resource.TestStep{
					{Config: config(before), Check: order("t-move-a", "t-move-b", "t-move-last", "t-move-other")},
					// One that is not listed is no difference, also between the others.
					{PreConfig: byHand("other", "b"), Config: config(before), PlanOnly: true},
					// By hand: another order, and one that is behind the anchor.
					{PreConfig: byHand("b", "a"), Config: config(before), ConfigPlanChecks: changes,
						Check: order("t-move-a", "t-move-b", "t-move-other", "t-move-last")},
					{PreConfig: byHand("b", "nothing"), Config: config(before), ConfigPlanChecks: changes,
						Check: order("t-move-a", "t-move-other", "t-move-b", "t-move-last")},
					{PreConfig: byHand("last", "a"), Config: config(before), ConfigPlanChecks: changes,
						Check: order("t-move-a", "t-move-b", "t-move-last", "t-move-other")},
					{Config: config(move("test", "place_after = routeros_ip_firewall_filter.last.id", "a", "b")), ConfigPlanChecks: changes,
						Check: order("t-move-last", "t-move-a", "t-move-b", "t-move-other")},
					{PreConfig: byHand("a", "last"), Config: config(move("test", "place_after = routeros_ip_firewall_filter.last.id", "a", "b")),
						ConfigPlanChecks: changes, Check: order("t-move-last", "t-move-a", "t-move-b", "t-move-other")},
					// To the end of the menu, and two resources for one menu at the same time.
					{Config: config(move("test", "place_after = routeros_ip_firewall_filter.other.id", "last") +
						move("two", "place_after = routeros_ip_firewall_filter.b.id", "a")),
						Check: order("t-move-b", "t-move-a", "t-move-other", "t-move-last")},
					{Config: config(move("test", `place_before = "*FFFFFF"`, "a", "b")), PlanOnly: true,
						ExpectError: regexp.MustCompile(`(?s)place_before\s+has\s+the\s+item\s+"\*FFFFFF"`)},
				},
			})
		})
	}
}

// With safe_mode: RouterOS turns it off at the 101st change of one check, and a move makes one for each item. More are
// moved in several checks. And a move that cuts the provider off is undone.
func TestAccMoveItemsTest_safeMode(t *testing.T) {
	rest, safe := testSafeModeRouter(t)
	t.Setenv("ROS_SAFE_MODE_TIMEOUT", "30")
	rule := func(item MikrotikItem) string {
		t.Helper()
		item["comment"] = safeModeMark // removeSafeModeItems removes them
		made, err := CreateItem(t.Context(), item, testMoveMenu, rest)
		if err != nil {
			t.Fatal(err)
		}
		return made.GetID(Id)
	}
	onRouter := func(want []string) error {
		rules, err := ReadItemsFiltered([]string{"comment=" + safeModeMark}, testMoveMenu, rest)
		if err != nil {
			return err
		}
		if got := testMoveIds(*rules); !reflect.DeepEqual(got, want) {
			return fmt.Errorf("the router has %v, want %v", got, want)
		}
		return nil
	}
	config := func(sequence []string, before string) string {
		return providerConfig + fmt.Sprintf("resource \"routeros_move_items\" \"test\" {\n  resource_path = %q\n  sequence = [\"%s\"]\n  place_before = %q\n}\n",
			testMoveMenu, strings.Join(sequence, `", "`), before)
	}

	accept := rule(MikrotikItem{"chain": "input", "action": "accept", "protocol": "tcp", "dst-port": "8728,8729"})
	drop := rule(MikrotikItem{"chain": "input", "action": "drop", "protocol": "tcp", "dst-port": "8728,8729"})
	last := rule(MikrotikItem{"chain": "t-move", "action": "drop"})
	many := make([]string, 120)
	for i := range many {
		many[len(many)-1-i] = rule(MikrotikItem{"chain": "t-move", "action": "passthrough"})
	}
	atFirst := slices.Concat([]string{accept, drop, last}, many)
	slices.Reverse(atFirst[3:])
	inOrder := slices.Concat([]string{accept, drop}, many, []string{last})

	if err := onRouter(atFirst); err != nil {
		t.Fatal(err)
	}
	client := safe()

	// Two moves in one check, the second one cuts the provider off: RouterOS puts the order back, although its history has
	// no undo for a move, and the error does not doubt it.
	made, err := client.SendInOrder(crudMove, &URL{Path: testMoveMenu}, []MikrotikItem{
		{"numbers": many[0], "destination": many[1]}, {"numbers": drop, "destination": accept}})
	wantSafeModeError(t, err, "the router undid it")
	if err != nil && (made != 0 || strings.Contains(err.Error(), "no undo") || strings.Contains(err.Error(), "did not put back")) {
		t.Errorf("made %d: %v", made, err)
	}
	if err := onRouter(atFirst); err != nil {
		t.Error(err)
	}

	var start time.Time
	resource.Test(t, resource.TestCase{
		ProtoV5ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(many, last),
				Check: func(*terraform.State) error {
					checkSafeModeFree(t, client)
					return onRouter(inOrder)
				},
			},
			{
				Config:      config([]string{drop, accept}, last),
				ExpectError: regexp.MustCompile(`(?s)Safe\s+Mode:.*the\s+router\s+undid\s+it`),
			},
			{
				PreConfig: func() {
					if err := onRouter(inOrder); err != nil {
						t.Errorf("after the undo: %v", err)
					}
				},
				Config: config([]string{accept, drop}, last),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(testMoveItems, plancheck.ResourceActionUpdate)}},
				Check: func(*terraform.State) error {
					checkSafeModeFree(t, client)
					return onRouter(inOrder)
				},
			},
			{
				// Down each item needs a move of its own. They share the checks: one for each would take more than 3 minutes.
				PreConfig: func() { start = time.Now() },
				Config:    strings.Replace(config(many, last), "place_before", "place_after", 1),
				Check: func(*terraform.State) error {
					took := time.Since(start)
					t.Logf("%d items down took %v", len(many), took)
					if took > time.Minute {
						t.Errorf("%d items down took %v", len(many), took)
					}
					checkSafeModeFree(t, client)
					return onRouter(slices.Concat([]string{accept, drop, last}, many))
				},
			},
		},
	})
}
