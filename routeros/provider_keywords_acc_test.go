package routeros

import (
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// keywordMenus are items to try the words of keywordTable on, for the menus that
// unsettableMenus and otherMenus lack.
var keywordMenus = map[string]unsettableMenu{
	"/interface/wifi/configuration": {item: MikrotikItem{"name": "t035"}},
	"/user-manager/attribute":       {item: MikrotikItem{"name": "t035", "type-id": "250", "value-type": "string"}},
	"/system/logging":               {item: MikrotikItem{"topics": "t035", "action": "memory", "disabled": "yes"}},
}

// keywordSettings are menus with one item whose words are tried and put back,
// besides keptSettings.
var keywordSettings = []string{
	"/disk/settings", "/ip/cloud", "/ip/dhcp-server/config", "/ip/settings", "/system/clock",
}

// keywordNeeds is what RouterOS wants set with a field, as in decidingNeeds, for
// every word of the field.
var keywordNeeds = map[string]MikrotikItem{
	"/ip/firewall/filter address-list-timeout":   {"action": "add-src-to-address-list", "address-list": "t035"},
	"/ip/firewall/mangle address-list-timeout":   {"action": "add-src-to-address-list", "address-list": "t035"},
	"/ip/firewall/nat address-list-timeout":      {"action": "add-src-to-address-list", "address-list": "t035"},
	"/ip/firewall/raw address-list-timeout":      {"action": "add-src-to-address-list", "address-list": "t035"},
	"/ipv6/firewall/filter address-list-timeout": {"action": "add-src-to-address-list", "address-list": "t035"},
	"/ipv6/firewall/mangle address-list-timeout": {"action": "add-src-to-address-list", "address-list": "t035"},
	"/ipv6/firewall/nat address-list-timeout":    {"action": "add-src-to-address-list", "address-list": "t035"},
	"/ip/firewall/mangle new-priority":           {"action": "set-priority"},
	"/ip/firewall/mangle new-ttl":                {"action": "change-ttl"},
	"/ipv6/firewall/mangle new-priority":         {"action": "set-priority"},
	"/ipv6/firewall/mangle new-hop-limit":        {"action": "change-hop-limit"},
	"/queue/type cake-ack-filter":                {"kind": "cake"},
	"/queue/type cake-atm":                       {"kind": "cake"},
	"/queue/type cake-diffserv":                  {"kind": "cake"},
	"/queue/type cake-overhead-scheme":           {"kind": "cake"},
}

// wordWithNumber are the fields with a number after the word.
var wordWithNumber = []string{"ttl", "hop-limit", "new-ttl", "new-hop-limit"}

// abbreviationsOf returns the values to try: each start of a word, or, of a long
// list, the word without its last letter and its first two letters.
func abbreviationsOf(k Keywords) []string {
	var res []string
	words := k.Words
	for _, w := range words {
		for i := 1; i < len(w); i++ {
			if len(words) > 40 && i != 2 && i != len(w)-1 {
				continue
			}
			if _, full := k.Abbreviated(w[:i]); len(full) > 0 && !slices.Contains(res, w[:i]) {
				res = append(res, w[:i])
			}
		}
	}
	return res
}

// The provider refuses the start of a word only where RouterOS does not take it
// for a value of its own: RouterOS refuses it, too, or reads back a full word.
// An attribute that fails here takes names besides the words, and belongs into
// tools/schema_changes/known_types.txt.
func TestAccKeywordAbbreviations(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	testSetTransportEnv(t, "API")
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeClient)

	byPath := map[string]map[string]Keywords{}
	for _, set := range keywordTable {
		for _, a := range set.attributes {
			path, attr, _ := strings.Cut(a, " ")
			if byPath[path] == nil {
				byPath[path] = map[string]Keywords{}
			}
			byPath[path][attr] = Keywords{strings.Split(set.words, "|"), set.numbers}
		}
	}
	schemas := map[string]map[string]*schema.Schema{}
	for _, r := range Provider().ResourcesMap {
		schemas[r.Schema[MetaResourcePath].Default.(string)] = r.Schema
	}
	completed, refused := 0, 0
	for _, path := range slices.Sorted(maps.Keys(byPath)) {
		t.Run(strings.ReplaceAll(path[1:], "/", "."), func(t *testing.T) {
			menu, isMenu := keywordMenus[path]
			for _, menus := range []map[string]unsettableMenu{unsettableMenus, otherMenus} {
				if m, ok := menus[path]; ok && !isMenu {
					menu, isMenu = m, true
				}
			}
			var read func() MikrotikItem
			var write func(MikrotikItem) error
			if isMenu {
				u := addUnsettableItem(t, c, path, menu)
				read = u.read
				write = func(item MikrotikItem) error {
					_, err := UpdateItem(&ItemId{Id, u.id}, path, maps.Clone(item), c)
					return err
				}
			} else if slices.Contains(keptSettings, path) || slices.Contains(keywordSettings, path) {
				read = func() MikrotikItem {
					item := MikrotikItem{}
					if err := c.SendRequest(crudRead, &URL{Path: path}, nil, &item); err != nil {
						t.Skipf("not on this router: %v", err)
					}
					return item
				}
				write = func(item MikrotikItem) error { return c.SendRequest(crudPost, &URL{Path: path}, item, nil) }
			} else {
				t.Skip("no item to try it on")
			}
			first, fields := read(), attributeFields(schemas[path])
			for _, name := range slices.Sorted(maps.Keys(byPath[path])) {
				keywords := byPath[path][name]
				words := keywords.Words
				top, sub, isSub := strings.Cut(name, ".")
				field := fields[top]
				if isSub {
					field += "." + SnakeToKebab(sub)
				}
				if _, ok := first[field]; !isMenu && !ok {
					t.Logf("%s: not tried, as RouterOS does not report the value to restore", field)
					continue
				}
				back, not := map[string]string{}, 0
				for _, v := range abbreviationsOf(keywords) {
					suffix := ""
					if slices.Contains(wordWithNumber, field) {
						suffix = ":5"
					}
					item := MikrotikItem{field: v + suffix}
					maps.Copy(item, keywordNeeds[path+" "+field])
					if err := write(item); err != nil {
						not++
						continue
					}
					got, ok := read()[field]
					got = strings.TrimSuffix(got, suffix)
					switch {
					case !ok || got == "":
						back["not reported"] = v
					case got == v:
						t.Errorf("%s %s: RouterOS keeps %q, the start of a word, as a value of its own", path, name, v)
						back[got] = v
					case !slices.Contains(words, yesNo(got)) && !strings.HasPrefix(got, v): // address:0.0.0.0 for a
						t.Errorf("%s %s: RouterOS reads %q back as %q, which is none of the words", path, name, v, got)
					default:
						back[got] = v
					}
				}
				if !isMenu {
					if err := write(MikrotikItem{field: yesNo(first[field])}); err != nil {
						t.Errorf("restoring %s: %v", field, err)
					}
				}
				completed, refused = completed+len(back), refused+not
				t.Logf("%s: %d refused, completed: %v", field, not, fmt.Sprint(back))
			}
		})
	}
	if completed == 0 {
		t.Error("RouterOS completed no word")
	}
	t.Logf("%d words completed, %d abbreviations refused", completed, refused)
}

// An abbreviation is refused at the plan, and the full word shows no change.
func TestAccKeywordsRefusedAtPlan(t *testing.T) {
	config := func(horizon string) string {
		return providerConfig + `
resource "routeros_interface_bridge" "test" {
	name = "t035"
}

resource "routeros_interface_vxlan" "test" {
	name = "t035v"
	vni  = 4735
}

resource "routeros_interface_bridge_port" "test" {
	bridge    = routeros_interface_bridge.test.name
	interface = routeros_interface_vxlan.test.name
	horizon   = "` + horizon + `"
}
`
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck:          func() { testAccPreCheck(t); testSetTransportEnv(t, name) },
				ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config:      config("no"),
						ExpectError: regexp.MustCompile(`"no"\s+is\s+an\s+abbreviation\s+of\s+"none"`),
					},
					{
						Config: config("none"),
						Check:  resource.TestCheckResourceAttr("routeros_interface_bridge_port.test", "horizon", "none"),
					},
				},
			})
		})
	}
}
