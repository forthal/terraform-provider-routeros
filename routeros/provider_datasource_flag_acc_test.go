package routeros

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// RouterOS reports some flags without a value, and only where they are set. Whether a query
// with flag=true finds such an item depends on the menu, on the other words of the query
// and on the item. So the words of datasourceFlagWords are tried next to other words, with
// .proplist and without, and for items that are disabled.
func TestAccDatasourceFlagWords(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("asks a router")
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
			add := func(path string, items ...MikrotikItem) string {
				t.Helper()
				item := MikrotikItem{}
				for _, i := range items {
					for k, v := range i {
						item[k] = v
					}
				}
				res, err := CreateItem(t.Context(), item, path, c)
				if err != nil {
					t.Fatalf("%s %v: %v", path, item, err)
				}
				id := res.GetID(Id)
				t.Cleanup(func() {
					if err := DeleteItem(&ItemId{Id, id}, path, c); err != nil {
						t.Errorf("%s: %v", path, err)
					}
				})
				return id
			}
			add("/routing/ospf/instance", MikrotikItem{"name": "t062"})
			both := MikrotikItem{"comment": "t062"}
			for _, tt := range []struct {
				path, attribute string
				both            MikrotikItem
				key             string
				values          [4]string
			}{
				{"/ip/route", "blackhole", MikrotikItem{"gateway": "192.0.2.1"}, "dst-address",
					[4]string{"198.51.100.0/26", "198.51.100.64/26", "198.51.100.128/26", "198.51.100.192/26"}},
				{"/ipv6/route", "blackhole", MikrotikItem{"gateway": "2001:db8::1"}, "dst-address",
					[4]string{"2001:db8:62::/64", "2001:db8:63::/64", "2001:db8:64::/64", "2001:db8:65::/64"}},
				{"/routing/table", "fib", nil, "name", [4]string{"t062-a", "t062-b", "t062-c", "t062-d"}},
				{"/routing/ospf/area", "no_summaries", MikrotikItem{"instance": "t062", "type": "stub"}, "area-id",
					[4]string{"0.0.0.62", "0.0.0.63", "0.0.0.64", "0.0.0.65"}},
			} {
				flag := SnakeToKebab(tt.attribute)
				var ids [4]string // with the flag, without it, and the same two disabled
				for i, v := range tt.values {
					own := MikrotikItem{tt.key: v, "disabled": []string{"no", "yes"}[i/2]}
					if i%2 == 0 {
						own[flag] = ""
					}
					if tt.path == "/routing/ospf/area" {
						own["name"] = "t062-" + v
					}
					ids[i] = add(tt.path, both, tt.both, own)
				}
				words := datasourceFlagWords[tt.path+" "+tt.attribute]
				for i, query := range [][]string{words.yes, words.no} {
					for _, others := range [][]string{{"comment=t062"}, {"comment=t062", "disabled=true"}, {".id=" + ids[0]}, {".id=" + ids[1]},
						{".id=" + ids[2]}, {".id=" + ids[3]}} {
						for _, query := range [][]string{slices.Concat(others, query), slices.Concat(query, others)} {
							var want []string
							for n, id := range ids {
								if n%2 == i && (others[0] == ".id="+id || others[0] == "comment=t062" && (len(others) == 1 || n >= 2)) {
									want = append(want, id)
								}
							}
							for _, fields := range []string{"", ".id", ".id,comment," + flag} {
								args := MikrotikItem{}
								if fields != "" {
									args[".proplist"] = fields
								}
								items, err := PrintItems(tt.path, query, args, c)
								if err != nil {
									t.Fatalf("%s %q: %v", tt.path, query, err)
								}
								got := []string{}
								for _, item := range items {
									got = append(got, item[".id"])
								}
								if slices.Sort(got); !slices.Equal(got, slices.Sorted(slices.Values(want))) {
									t.Errorf("%s %q, .proplist=%s: finds %q, want %q of %q", tt.path, strings.Join(query, " "), fields, got, want, ids)
								}
							}
						}
					}
				}
			}
		})
	}
}

// Each flag of a data source finds with true the items that show it, and with false the others: also those that only
// RouterOS sets, such as connect of a route. Not here are the firewall data sources, which have a filter in each section,
// and the flags with exactFlag, such as allow_dual_stack_queue of a lease.
func TestAccDatasourceFlags(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("asks a router")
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
			add := func(path string, item MikrotikItem) {
				t.Helper()
				res, err := CreateItem(t.Context(), maps.Clone(item), path, c)
				if err != nil {
					t.Fatalf("%s %v: %v", path, item, err)
				}
				t.Cleanup(func() {
					if err := DeleteItem(&ItemId{Id, res.GetID(Id)}, path, c); err != nil {
						t.Errorf("%s: %v", path, err)
					}
				})
			}
			add("/interface/bridge", MikrotikItem{"name": "t062-a"})
			add("/interface/bridge", MikrotikItem{"name": "t062-b"})
			add("/ip/address", MikrotikItem{"address": "192.0.2.1/25", "interface": "t062-a"})
			add("/ip/address", MikrotikItem{"address": "192.0.2.129/25", "interface": "t062-b", "disabled": "yes"})
			add("/ipv6/address", MikrotikItem{"address": "2001:db8:62::1/64", "interface": "t062-a"})
			add("/ip/route", MikrotikItem{"dst-address": "198.51.100.0/25", "gateway": "192.0.2.2"})
			add("/ipv6/route", MikrotikItem{"dst-address": "2001:db8:63::/64", "gateway": "2001:db8:62::2", "disabled": "yes"})
			add("/ip/arp", MikrotikItem{"address": "192.0.2.3", "mac-address": "02:00:00:00:62:03", "interface": "t062-a", "published": "yes"})

			seen := map[string]bool{}
			for _, source := range slices.Sorted(maps.Keys(Provider().DataSourcesMap)) {
				d := Provider().DataSourcesMap[source]
				list := dataSourceList(d)
				if d.Schema[MetaResourcePath] == nil || d.Schema[KeyFilter] == nil || list == "" {
					continue
				}
				path, attributes := d.Schema[MetaResourcePath].Default.(string), d.Schema[list].Elem.(*schema.Resource).Schema
				for _, attribute := range slices.Sorted(maps.Keys(attributes)) {
					if attributes[attribute].Type != schema.TypeBool || slices.Equal(datasourceFlagWords[path+" "+attribute].no, exactFlag(SnakeToKebab(attribute)).no) {
						continue
					}
					// A flag can change between two reads.
					var err error
					for range 3 {
						if err = flagFinds(c, attributes, path, attribute, seen); err == nil {
							break
						}
						time.Sleep(time.Second)
					}
					if err != nil {
						t.Error(err)
					}
				}
			}
			for _, flag := range []string{"/ip/address dynamic", "/ip/address disabled", "/ip/arp published", "/ip/route connect", "/ip/route dynamic",
				"/ip/route static", "/ipv6/route connect", "/ipv6/route dynamic", "/ip/vrf builtin", "/interface/list builtin"} {
				if !seen[flag] {
					t.Errorf("no item had %s: the test does not show anything for it", flag)
				}
			}
			t.Logf("seen: %q", slices.Sorted(maps.Keys(seen)))
		})
	}
}

// flagFinds compares what a query for a flag finds with what the items show.
func flagFinds(c Client, attributes map[string]*schema.Schema, path, attribute string, seen map[string]bool) error {
	items, err := PrintItems(path, nil, nil, c)
	if err != nil {
		return err
	}
	field := routerPropertyName(path, attribute)
	for _, value := range []string{"true", "false"} {
		found, err := PrintItems(path, valueWords(attributes, path, attribute, value), nil, c)
		if err != nil {
			return err
		}
		var want, got []string
		for _, item := range items {
			v, ok := item[field]
			if set := ok && (v == "" || BoolFromMikrotikJSON(v)); fmt.Sprint(set) == value {
				want = append(want, item[".id"])
				seen[path+" "+attribute] = seen[path+" "+attribute] || set
			}
		}
		for _, item := range found {
			got = append(got, item[".id"])
		}
		slices.Sort(want)
		if slices.Sort(got); !slices.Equal(got, want) {
			return fmt.Errorf("%s: %s=%s finds %q, want %q", path, attribute, value, got, want)
		}
	}
	return nil
}
