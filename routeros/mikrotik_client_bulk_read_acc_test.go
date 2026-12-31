package routeros

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// An item of a menu that is read as a whole has to be the one a read by its id
// gives: the same fields with the same values, for a login that sees secrets and
// for one that does not. It compares the items the router has in every menu of
// the provider, and one it adds where the tests know how.
func TestAccBulkReadSameItems(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)

	paths := map[string]bool{}
	for _, r := range Provider().ResourcesMap {
		if m := GetMetadata(r.Schema); m.IdType == Id {
			paths[m.Path] = true
		}
	}

	for _, transport := range testNames {
		t.Run(transport, func(t *testing.T) {
			testSetTransportEnv(t, transport)
			c, closeClient, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(closeClient)
			samples := map[string]unsettableMenu{}
			for path, menu := range unsettableMenus {
				if path != "/container" { // needs an image
					samples[path] = unsettableMenu{needs: menu.needs, item: menu.item}
				}
			}
			for _, i := range secretItems() {
				if i.since != "" && !testCheckMinVersion(t, i.since) {
					continue // RouterOS does not take the item
				}
				item := maps.Clone(i.item)
				for _, fields := range []MikrotikItem{i.hidden, i.shown, i.either} {
					for f, v := range fields {
						if v != "" {
							item[f] = v
						}
					}
				}
				samples[i.path] = unsettableMenu{needs: i.needs, item: item}
			}
			low := testUserWithoutSensitive(t, c, testPolicyWithoutSensitive)
			for _, path := range slices.Sorted(maps.Keys(paths)) {
				t.Run(strings.ReplaceAll(path[1:], "/", "."), func(t *testing.T) {
					if menu, ok := samples[path]; ok {
						addUnsettableItem(t, c, path, menu)
					}
					for name, client := range map[string]Client{"all": c, "without sensitive": low} {
						testSameItems(t, client, path, name)
					}
				})
			}
		})
	}
}

func testSameItems(t *testing.T, c Client, path, login string) {
	t.Helper()
	all, err := ReadItems(nil, path, c)
	if err != nil {
		t.Skipf("not on this router: %v", err)
	}
	readMenu := func() *bulkReadList {
		bulk := newBulkReadClient(t.Context(), c)
		list := &bulkReadList{done: make(chan struct{})}
		bulk.menus[path] = &bulkReadMenu{list: list}
		bulk.readMenu(path, list)
		if bulk.menus[path].failed {
			t.Fatalf("%s, login %s: RouterOS does not take the read of the menu", path, login)
		}
		return list
	}
	list := readMenu()
	for _, item := range *all {
		id, dynamic := item[Id.String()], item["dynamic"] == "true"
		if id == "" || (list.rows[id] != nil) != dynamic {
			continue
		}
		// It may have come or gone between the two reads.
		if now, err := ReadItems(&ItemId{Id, id}, path, c); err != nil || len(*now) == 1 && ((*now)[0]["dynamic"] == "true") == dynamic {
			t.Errorf("%s %s, login %s: dynamic: %v, in the read of the menu: %v (%v)", path, id, login, dynamic, list.rows[id] != nil, err)
		}
	}
	ids := slices.Sorted(maps.Keys(list.rows))
	t.Logf("%s, login %s: %d items", path, login, len(ids))
	if len(ids) > 10 {
		ids = ids[len(ids)-10:]
	}
	for _, id := range ids {
		read := func() MikrotikItem {
			res, err := ReadItems(&ItemId{Id, id}, path, c)
			if err != nil || len(*res) != 1 {
				t.Fatalf("%s %s, login %s: %v, %d items", path, id, login, err, len(*res))
			}
			return (*res)[0]
		}
		got, want := list.rows[id], read()
		if maps.Equal(got, want) {
			continue
		}
		for _, f := range differentFields([2]MikrotikItem{got, readMenu().rows[id]}, [2]MikrotikItem{want, read()}) {
			_, inMenu := got[f]
			_, byID := want[f]
			t.Errorf("%s, login %s: %s is in the menu %v (same value %v), by the id %v", path, login, f, inMenu, got[f] == want[f], byID)
		}
	}
}

// differentFields returns the fields that the read of the menu gives another value
// than the read by the id, or that only one of them has. Each was read twice, and a
// field that changed between two equal reads is a counter or a time: it can also
// change between the read of the menu and the one by the id.
func differentFields(menu, byID [2]MikrotikItem) (fields []string) {
	same := func(a, b MikrotikItem, f string) bool {
		v, ok := a[f]
		w, has := b[f]
		return v == w && ok == has
	}
	for _, f := range slices.Sorted(maps.Keys(fieldsOf(menu[0], byID[0]))) {
		if !same(menu[0], byID[0], f) && same(menu[0], menu[1], f) && same(byID[0], byID[1], f) {
			fields = append(fields, f)
		}
	}
	return fields
}

func TestDifferentFields(t *testing.T) {
	at := func(v string) MikrotikItem { return MikrotikItem{"name": "a", "expires-after": v} }
	for name, tt := range map[string]struct {
		menu, byID [2]MikrotikItem
		want       string
	}{
		"the same": {[2]MikrotikItem{at("9s"), at("9s")}, [2]MikrotikItem{at("9s"), at("9s")}, ""},
		"a time that changes after the read of the menu":  {[2]MikrotikItem{at("9s"), at("8s")}, [2]MikrotikItem{at("8s"), at("8s")}, ""},
		"a time that changes between the reads by the id": {[2]MikrotikItem{at("9s"), at("9s")}, [2]MikrotikItem{at("8s"), at("7s")}, ""},
		"another value":    {[2]MikrotikItem{at("9s"), at("9s")}, [2]MikrotikItem{at("8s"), at("8s")}, "expires-after"},
		"only in the menu": {[2]MikrotikItem{at(""), at("")}, [2]MikrotikItem{{"name": "a"}, {"name": "a"}}, "expires-after"},
		"only by the id":   {[2]MikrotikItem{{"name": "a"}, {"name": "a"}}, [2]MikrotikItem{at("9s"), at("9s")}, "expires-after"},
	} {
		if got := strings.Join(differentFields(tt.menu, tt.byID), " "); got != tt.want {
			t.Errorf("%s: %q, want %q", name, got, tt.want)
		}
	}
}

// Terraform with bulk_read_refresh: creates, plans, updates and destroys are the
// ones without it, also when somebody else changes or removes what it manages.
func TestAccBulkReadRefresh(t *testing.T) {
	const dns, list = "/ip/dns/static", "/ip/firewall/address-list"
	config := func(n int, comment string) string {
		return fmt.Sprintf(`
provider "routeros" {
  bulk_read_refresh = true
}

resource "routeros_ip_dns_record" "test" {
  count   = %[1]d
  name    = "t029-${count.index}.example"
  address = "192.0.2.${count.index}"
  type    = "A"
  comment = %[2]q
}

# With a timeout an entry is dynamic, so it is not in the read of the menu.
resource "routeros_ip_firewall_addr_list" "test" {
  count   = %[1]d
  list    = "t029"
  address = "192.0.2.${count.index}"
  timeout = count.index %% 2 == 0 ? null : "1h"
  comment = %[2]q

  lifecycle {
    ignore_changes = [timeout] # it counts down
  }
}
`, n, comment)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			if os.Getenv(resource.EnvTfAcc) == "" {
				t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
			}
			testRequireTestRouter(t)
			testSetTransportEnv(t, name)
			c, closeClient, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(closeClient)
			// find returns the id of the item with the address, past the provider.
			find := func(path, address string) string {
				res, err := ReadItemsFiltered([]string{"address=" + address}, path, c)
				if err != nil || len(*res) != 1 {
					t.Fatalf("%s %s: %v, %d items", path, address, err, len(*res))
				}
				return (*res)[0].GetID(Id)
			}
			comments := func(n int, want string) resource.TestCheckFunc {
				return func(*terraform.State) error {
					for _, path := range []string{dns, list} {
						res, err := ReadItemsFiltered([]string{"comment=" + want}, path, c)
						if err != nil || len(*res) != n {
							return fmt.Errorf("%s: %d items have the comment %q, want %d (%v)", path, len(*res), want, n, err)
						}
					}
					return nil
				}
			}
			empty := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { testAccPreCheck(t) },
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy(dns, "routeros_ip_dns_record"),
				Steps: []resource.TestStep{
					{Config: config(12, "t029 a"), Check: comments(12, "t029 a")},
					{Config: config(12, "t029 a"), ConfigPlanChecks: empty},
					{
						// Changed and removed on the router: one in the read of the menu, and one that is not.
						PreConfig: func() {
							for path, last := range map[string]string{dns: "192.0.2.10", list: "192.0.2.11"} {
								if _, err := UpdateItem(&ItemId{Id, find(path, "192.0.2.8")}, path, MikrotikItem{"comment": "other"}, c); err != nil {
									t.Fatal(err)
								}
								if err := DeleteItem(&ItemId{Id, find(path, last)}, path, c); err != nil {
									t.Fatal(err)
								}
							}
						},
						Config: config(12, "t029 a"),
						ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
							plancheck.ExpectResourceAction("routeros_ip_dns_record.test[7]", plancheck.ResourceActionNoop),
							plancheck.ExpectResourceAction("routeros_ip_dns_record.test[8]", plancheck.ResourceActionUpdate),
							plancheck.ExpectResourceAction("routeros_ip_dns_record.test[10]", plancheck.ResourceActionCreate),
							plancheck.ExpectResourceAction("routeros_ip_firewall_addr_list.test[7]", plancheck.ResourceActionNoop),
							plancheck.ExpectResourceAction("routeros_ip_firewall_addr_list.test[8]", plancheck.ResourceActionUpdate),
							plancheck.ExpectResourceAction("routeros_ip_firewall_addr_list.test[11]", plancheck.ResourceActionCreate),
						}},
						Check: comments(12, "t029 a"),
					},
					{Config: config(12, "t029 b"), Check: comments(12, "t029 b")},
					{Config: config(7, "t029 b"), Check: comments(7, "t029 b")},
				},
			})
		})
	}
}

func fieldsOf(items ...MikrotikItem) map[string]bool {
	res := map[string]bool{}
	for _, item := range items {
		for f := range item {
			res[f] = true
		}
	}
	return res
}
