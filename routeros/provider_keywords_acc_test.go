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

// reBase64Key is a key of 32 bytes, as RouterOS generates one for WireGuard.
var reBase64Key = regexp.MustCompile(`^[A-Za-z0-9+/]{43}=$`)

// takenForWord tells how RouterOS, which read v back as got, takes v for the
// word, where it reads the word back as something else, too: as "the same
// value", or as "a new key each time", as it does for auto. It returns "" if
// RouterOS does something else for the word. set writes a value and returns what
// RouterOS reads back, for a login with the policy sensitive: any other login
// reads the same asterisks for every key, which would be "the same value".
func takenForWord(got, v, word string, set func(string) (string, error)) string {
	keys := []string{got}
	for _, value := range []string{word, word, v} {
		read, err := set(value)
		if err != nil {
			return ""
		}
		if len(keys) == 1 && read == got {
			return "the same value"
		}
		if !reBase64Key.MatchString(read) || slices.Contains(keys, read) {
			return ""
		}
		keys = append(keys, read)
	}
	if !reBase64Key.MatchString(got) {
		return ""
	}
	return "a new key each time"
}

// describeAnswer names what RouterOS reads back for the log, which is public:
// never a key, nor the text of a secret.
func describeAnswer(got, before string, words []string, secret bool) string {
	res := fmt.Sprintf("%q", got)
	switch {
	case got == "":
		return "nothing"
	case slices.Contains(words, yesNo(got)):
	case reBase64Key.MatchString(got):
		res = "a base64 key of 44 characters"
	case secret:
		res = fmt.Sprintf("another text of %d characters", len(got))
	}
	if got == before {
		res += ", the same as before"
	}
	return res
}

func TestTakenForWord(t *testing.T) {
	keys := 0
	newKey := func() string { keys++; return fmt.Sprintf("%043d=", keys) }
	fixed := strings.Repeat("A", 43) + "="
	for name, tt := range map[string]struct {
		word string
		read func(v, before string) string // what the router reads back
		want string
	}{
		"a new key for both":         {"auto", func(v, before string) string { return newKey() }, "a new key each time"},
		"the word keeps the old key": {"none", func(v, before string) string { return before }, "the same value"},
		"the same value for both":    {"none", func(v, before string) string { return fixed }, "the same value"},
		"a value of its own": {"auto", func(v, before string) string {
			if v == "auto" {
				return newKey()
			}
			return fixed
		}, ""},
		"only the word makes a key": {"auto", func(v, before string) string {
			if v == "auto" {
				return newKey()
			}
			return before
		}, ""},
		"each a key of its own": {"none", func(v, before string) string {
			return strings.Repeat("A", 43-len(v)) + v + "="
		}, ""},
		"a key of its own, and new ones for the abbreviation": {"auto", func(v, before string) string {
			if v == "auto" {
				return fixed
			}
			return newKey()
		}, ""},
		"another text":             {"none", func(v, before string) string { return "0x" + v }, ""},
		"a counter that is no key": {"auto", func(v, before string) string { keys++; return fmt.Sprint(keys) }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			value := newKey()
			set := func(v string) (string, error) { value = tt.read(v, value); return value, nil }
			got, _ := set(tt.word[:1])
			if res := takenForWord(got, tt.word[:1], tt.word, set); res != tt.want {
				t.Errorf("%q taken for %q: %q, want %q", tt.word[:1], tt.word, res, tt.want)
			}
		})
	}
	refuse := func(string) (string, error) { return "", fmt.Errorf("refused") }
	if takenForWord(fixed, "n", "none", refuse) != "" {
		t.Error("taken for a word that the router refuses")
	}
}

func TestDescribeAnswer(t *testing.T) {
	key, words := strings.Repeat("A", 43)+"=", []string{"auto", "none"}
	for _, tt := range []struct {
		got, before string
		secret      bool
		want        string
	}{
		{"", "", true, "nothing"},
		{"auto", "", true, `"auto"`},
		{key, "", false, "a base64 key of 44 characters"},
		{key, key, true, "a base64 key of 44 characters, the same as before"},
		{"hunter2", "", true, "another text of 7 characters"},
		{"0.0.0.0", "", false, `"0.0.0.0"`},
	} {
		if got := describeAnswer(tt.got, tt.before, words, tt.secret); got != tt.want {
			t.Errorf("got %s, want %s", got, tt.want)
		}
	}
}

// The provider refuses the start of a word only where RouterOS does not take it
// for a value of its own: RouterOS refuses it, too, reads back a full word, or
// does what it does for the full word, such as generating a key for auto.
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
				suffix := ""
				if slices.Contains(wordWithNumber, field) {
					suffix = ":5"
				}
				before, last := "", first[field]
				set := func(v string) (string, error) {
					item := MikrotikItem{field: v + suffix}
					maps.Copy(item, keywordNeeds[path+" "+field])
					if err := write(item); err != nil {
						return "", err
					}
					before, last = last, strings.TrimSuffix(read()[field], suffix)
					return last, nil
				}
				secret := schemas[path][top].Sensitive || secretField(path, field)
				back, not := map[string]string{}, 0
				for _, v := range abbreviationsOf(keywords) {
					got, err := set(v)
					if err != nil {
						not++
						continue
					}
					answer := describeAnswer(got, before, words, secret)
					back[describeAnswer(got, "", words, secret)] = v
					// No "name: text" here: the log of CI hides what follows the name of a secret and a colon.
					switch {
					case got == "", slices.Contains(words, yesNo(got)):
					case got == v:
						t.Errorf("%s %s, value %q: RouterOS keeps the start of a word as a value of its own", path, name, v)
					case !reBase64Key.MatchString(got) && strings.HasPrefix(got, v): // address:0.0.0.0 for a
					default:
						_, full := keywords.Abbreviated(v)
						how, as := "", ""
						for _, word := range full {
							if how = takenForWord(got, v, word, set); how != "" {
								as = word
								break
							}
						}
						if how == "" {
							t.Errorf("%s %s, value %q: RouterOS reads back %s, which is none of the words", path, name, v, answer)
							for _, word := range full {
								if got, err := set(word); err != nil {
									t.Logf("%s, value %q: RouterOS refuses it", field, word)
								} else {
									t.Logf("%s, value %q: RouterOS reads back %s", field, word, describeAnswer(got, before, words, secret))
								}
							}
							continue
						}
						t.Logf("%s, value %q: RouterOS reads back %s; for %q, too: %s", field, v, answer, as, how)
					}
				}
				if !isMenu {
					if err := write(MikrotikItem{field: yesNo(first[field])}); err != nil {
						t.Errorf("restoring %s: %v", field, err)
					}
				}
				completed, refused = completed+len(back), refused+not
				t.Logf("%s, %d refused, completed: %v", field, not, back)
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
