package routeros

import (
	"fmt"
	"maps"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// clearedMenu is an item to try the arguments on that RouterOS cannot unset:
// "field=value", then the fields it needs set with it, as in unsettableMenu, then
// " | " and what clears it.
// Without an item it is the settings of a menu, or with pick an item that the router
// makes by itself, as the one of each interface: the one with these values, which the
// test puts back. A menu can be there more than once, with other items on the router (note).
//
// "as default-queue" is what clears an argument that has another default on each item:
// the value that the item itself shows in this field. The provider has no rule for that.
type clearedMenu struct {
	path, note string
	needs      []unsettableNeed
	item, pick MikrotikItem
	fields     string
	// The value of an argument that a new item does not report, where RouterOS
	// reports it after it was cleared. Only for a measured one, and never for a
	// whole type: such a yes or no can also be a yes (conflict-detection).
	unreported MikrotikItem
	// The release from which RouterOS shows an argument of this item: an older one takes it and shows nothing.
	shownSince MikrotikItem
}

// clearWays are the ways to clear an argument, in the order the test tries them.
var clearWays = []string{"unset", "empty", "none", "no", "0", "auto", "default"}

// clearOthers are more of them, for the arguments that none of clearWays clears:
// other values for nothing, and the defaults that RouterOS does not report.
var clearOthers = []string{"yes", "0.0.0.0", "::", "0.0.0.0/0", "::/0", "00:00:00:00:00:00", "0s", "no-mark", "all", "any",
	"first", "regular", "8", "default-small", "icmp-network-unreachable", "icmp-no-route"}

// clearNothing are the entries of clearedMenus that are no way to clear.
var clearNothing = []string{"action", "required", "never", "?"}

// clearWay is the way of a line of clearedMenus for the release.
func clearWay(t *testing.T, way string) string {
	t.Helper()
	way, err := url.PathUnescape(way) // A space in the value is %20.
	if err != nil {
		t.Fatalf("%q: %v", way, err)
	}
	old, now, ok := strings.Cut(way, ", ")
	if !ok {
		return way
	}
	old, release, _ := strings.Cut(old, " before ")
	newer, err := routerOSVersionAtLeast(release)
	if err != nil {
		t.Fatalf("%q: %v", way, err)
	}
	if newer {
		return now
	}
	return old
}

// clearItem is what an update sends to clear a field; base is what a new item has.
func clearItem(way, field, base string) (item MikrotikItem, ok bool) {
	switch way {
	case "unset":
		return MikrotikItem{"!" + field: ""}, true
	case "empty":
		return MikrotikItem{field: ""}, true
	case "default":
		// Another way has the other words already. The word default (the network of an app) is no other way.
		return MikrotikItem{field: base}, base == way || base != "" && !slices.Contains(clearWays, base)
	}
	return MikrotikItem{field: way}, true
}

// What clears each argument without an unset: it has to be again as in a new
// item. The test logs what every way does, and fails where the one of
// clearedMenus does not clear.
func TestAccClearFields(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	testWithClients(t, func(t *testing.T, c Client) {
		for _, menu := range clearedMenus {
			name := strings.ReplaceAll(menu.path[1:], "/", ".")
			if menu.note != "" {
				name += ", " + menu.note
			}
			t.Run(name, func(t *testing.T) { testClearMenu(t, c, menu) })
		}
	})
}

// testWithClients runs a test with the API and with REST.
func testWithClients(t *testing.T, test func(t *testing.T, c Client)) {
	for _, transport := range testNames {
		t.Run(transport, func(t *testing.T) {
			testSetTransportEnv(t, transport)
			c, closeClient, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(closeClient)
			test(t, testSeesNewItems(t, c))
		})
	}
}

// testAddItem adds an item, and removes it after the test. It skips the test
// where the router does not take the item.
func testAddItem(t *testing.T, c Client, path string, item MikrotikItem) string {
	ctx := t.Context()
	if path == "/ip/ipsec/key/rsa" {
		ctx = ctxSetCrudMethod(ctx, crudGenerateKey)
	}
	res, err := CreateItem(ctx, maps.Clone(item), path, c)
	if err != nil {
		t.Skipf("adding %s: %v", path, err)
	}
	id := res.GetID(Id)
	for deadline := time.Now().Add(time.Minute); id == ""; time.Sleep(time.Second) { // A key, which takes a while.
		items, err := ReadItems(&ItemId{Name, item["name"]}, path, c)
		if err == nil && len(*items) == 1 {
			id = (*items)[0].GetID(Id)
		} else if time.Now().After(deadline) {
			t.Fatalf("no %s %s after a minute: %v", path, item["name"], err)
		}
	}
	t.Cleanup(func() {
		if err := DeleteItem(&ItemId{Id, id}, path, c); err != nil {
			t.Errorf("removing %s %s: %v", path, id, err)
		}
	})
	return id
}

// testSign signs a certificate, and waits until it has its signature. RouterOS mostly
// answers a sign when it is done, which takes a second, but not always (seen once
// with REST on 7.26rc4), and until then no setting takes the certificate: "input
// does not match any value".
func testSign(t *testing.T, c Client, id string) {
	url := &URL{Path: "/certificate"}
	if c.GetTransport() == TransportREST {
		url.Path += "/sign"
	}
	if err := c.SendRequest(crudSign, url, MikrotikItem{"number": id}, nil); err != nil {
		t.Fatalf("signing certificate %s: %v", id, err)
	}
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		res, err := ReadItems(&ItemId{Id, id}, "/certificate", c)
		if err != nil || len(*res) != 1 {
			t.Fatalf("reading certificate %s: %v", id, err)
		}
		if (*res)[0]["fingerprint"] != "" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("certificate %s has no signature after 30 s", id)
		}
	}
}

func testClearMenu(t *testing.T, c Client, menu clearedMenu) {
	var items *[]MikrotikItem
	var err error
	if items, err = ReadItems(nil, menu.path, c); err != nil {
		t.Skipf("not on this router: %v", err)
	}
	for _, need := range menu.needs {
		id := testAddItem(t, c, need.path, need.item)
		if need.path == "/certificate" {
			testSign(t, c, id)
		}
	}

	id, settings := "", menu.item == nil && menu.pick == nil
	var found MikrotikItem // what was there before the test
	switch {
	case settings:
		found = (*items)[0]
	case menu.pick != nil:
		i := slices.IndexFunc(*items, func(item MikrotikItem) bool {
			for k, v := range menu.pick {
				if item[k] != v {
					return false
				}
			}
			return true
		})
		if i < 0 {
			t.Skipf("no item with %v on this router", menu.pick)
		}
		found = (*items)[i]
		id = found.GetID(Id)
	}
	read := func() MikrotikItem {
		find := &ItemId{Id, id}
		if settings {
			find = nil
		}
		res, err := ReadItems(find, menu.path, c)
		if err != nil || len(*res) != 1 {
			t.Fatalf("reading %s: %v", menu.path, err)
		}
		return (*res)[0]
	}
	write := func(item MikrotikItem) error {
		item = maps.Clone(item)
		if !settings {
			_, err := UpdateItem(&ItemId{Id, id}, menu.path, item, c)
			return err
		}
		url := menu.path
		if c.GetTransport() == TransportREST {
			url += "/set"
		}
		return c.SendRequest(crudPost, &URL{Path: url}, item, nil)
	}

	lines, clears := []string{}, map[string]string{}
	for line := range strings.Lines(menu.fields) {
		value, way, _ := strings.Cut(strings.TrimSpace(line), " | ")
		lines = append(lines, value)
		field, _, _ := strings.Cut(value, "=")
		clears[field] = clearWay(t, way)
	}
	fields := parseUnsettableFields(t, strings.Join(lines, "\n"))
	// restore puts the settings back that a field was tried with.
	restore := func(t *testing.T, before MikrotikItem, field string) {
		with := maps.Clone(fields[field])
		delete(with, field)
		for _, k := range append([]string{field}, slices.Sorted(maps.Keys(with))...) { // it can need the others
			now, reported := read()[k]
			if _, ok := before[k]; ok == reported && now == before[k] {
				continue
			}
			// An empty value can become the only item there is, so not that first.
			item := MikrotikItem{k: before[k]}
			if _, ok := before[k]; !ok {
				item = MikrotikItem{"!" + k: ""}
			}
			err := write(item)
			if _, ok := before[k]; !ok && read()[k] != "" { // an unset that RouterOS takes and ignores
				err = write(MikrotikItem{k: ""})
			}
			if now = read()[k]; err != nil || now != before[k] {
				t.Errorf("%s %s is not as before: %v", menu.path, k, err)
			}
		}
	}
	for _, field := range slices.Sorted(maps.Keys(fields)) {
		t.Run(field, func(t *testing.T) {
			if min := minVersionAttributes[menu.path][KebabToSnake(field)]; min != "" && !testCheckMinVersion(t, min) {
				t.Skipf("only RouterOS %s and later have it", min)
			}
			if min := menu.shownSince[field]; min != "" && !testCheckMinVersion(t, min) {
				t.Skipf("only RouterOS %s and later show it on this item", min)
			}
			if menu.item != nil {
				item := maps.Clone(menu.item)
				// Only an item without the field shows the value that RouterOS gives, where the provider asks for one.
				if _, ok := item[field]; ok && !slices.Contains(clearWays, clears[field]) && !slices.Contains(clearNothing, clears[field]) {
					delete(item, field)
					if res, err := CreateItem(t.Context(), maps.Clone(item), menu.path, c); err != nil {
						item = menu.item
					} else if err := DeleteItem(&ItemId{Id, res.GetID(Id)}, menu.path, c); err != nil {
						t.Fatalf("removing %s: %v", menu.path, err)
					}
				}
				id = testAddItem(t, c, menu.path, item)
			} else {
				t.Cleanup(func() { restore(t, found, field) })
			}
			value, with := fields[field][field], maps.Clone(fields[field])
			delete(with, field)
			state, notTried := "new", ""
			if len(with) > 0 {
				if err := write(with); err != nil {
					state = "refused without it"
				}
			}
			if menu.unreported[field] != "" {
				time.Sleep(2 * time.Second) // As in testUnreported.
			}
			start := read()
			base, reported := start[field]
			want := clears[field]
			if from, ok := strings.CutPrefix(want, "as "); ok {
				if base = start[from]; base == "" {
					t.Fatalf("%s: the item shows no %s: %v", menu.path, from, start)
				}
				want = "default"
			}
			if menu.item != nil {
				if v, ok := menu.item[field]; ok && v == base {
					state = "required in this item"
				}
			}
			result := func(item MikrotikItem, err error) string {
				if err != nil {
					return "refused (" + clearError(err) + ")"
				}
				got, ok := item[field]
				switch {
				case got == base && ok == reported:
					return "CLEARS"
				case !reported && menu.unreported[field] != "" && sameAsWritten(got, menu.unreported[field]):
					return fmt.Sprintf("CLEARS (reported as %q)", got)
				case got == base:
					return "CLEARS (" + map[bool]string{true: "reported empty", false: "not reported"}[ok] + ")"
				case sameAsWritten(got, value):
					return "keeps the value"
				}
				return fmt.Sprintf("-> %q", got)
			}
			shown := fmt.Sprintf("%q", base)
			if menu.item == nil && base != "" && reSecretSetting.MatchString(field) {
				shown = "set"
			}
			out := []string{}
			for _, way := range []string{"unset", "empty"} {
				item, _ := clearItem(way, field, base)
				err := write(item)
				if r := result(read(), err); r != "CLEARS" {
					out = append(out, way+" of a new one: "+strings.Replace(r, "keeps the value", "SETS "+value, 1))
				}
				if read()[field] != base {
					back := MikrotikItem{field: base}
					if !reported {
						back = MikrotikItem{"!" + field: ""}
					}
					_ = write(back)
				}
			}
			results := map[string]string{}
			if value != "" {
				cleared := false
				ways := slices.Concat(clearWays, clearOthers)
				if !slices.Contains(ways, want) && !slices.Contains(clearNothing, want) {
					ways = slices.Insert(ways, len(clearWays), want)
				}
				for i, way := range ways {
					if cleared && i >= len(clearWays) {
						break
					}
					item, ok := clearItem(way, field, base)
					if !ok || (menu.item == nil && way == "auto" && base != "auto") {
						continue
					}
					set := maps.Clone(fields[field])
					if err := write(set); err != nil {
						notTried = "cannot set it: " + clearError(err)
						out = append(out, notTried)
						break
					}
					if got := read()[field]; got == base {
						notTried = value + " is not reported or the default"
						out = append(out, notTried)
						break
					}
					err := write(item)
					r := result(read(), err)
					cleared = cleared || strings.HasPrefix(r, "CLEARS")
					out, results[way] = append(out, way+": "+r), r
				}
			}
			if len(with) > 0 && menu.item != nil && write(fields[field]) == nil {
				back := MikrotikItem{}
				for k := range with {
					if v, ok := menu.item[k]; ok {
						back[k] = v
					}
				}
				if len(back) > 0 {
					err := write(back)
					results["action"] = result(read(), err)
					out = append(out, fmt.Sprintf("with %v: %s", back, results["action"]))
					// The same with the argument cleared in one update, as from a
					// configuration that loses both.
					if item, ok := clearItem(want, field, base); ok && !slices.Contains(clearNothing, want) && write(fields[field]) == nil {
						maps.Copy(item, back)
						err := write(item)
						if r := result(read(), err); err != nil || sameAsWritten(read()[field], value) {
							t.Errorf("%s together with %v does not clear %s: %q", want, back, field, r)
						}
					}
				}
			}
			if menu.unreported[field] != "" {
				testUnreported(t, read, write, start, field, value, want)
			}
			// Where a new item reports the default, that is one of the ways, too. And
			// the item, or the settings, can have a value that is not the default.
			r, tried := results[want]
			switch {
			case want == "never":
				for way, r := range results {
					if way != "default" && strings.HasPrefix(r, "CLEARS") { // That is the value of this item.
						t.Errorf("%s clears %s now", way, field)
					}
				}
			case want == "?" || want == "required" || value == "" || strings.HasPrefix(r, "CLEARS") || want == "empty" && r == `-> ""` ||
				sameAsWritten(base, want) && strings.HasPrefix(results["default"], "CLEARS"):
			case !tried && menu.item == nil && !sameAsWritten(base, want) && sameAsWritten(base, value):
				t.Logf("%s of this router is not the default", field)
			case !tried && sameAsWritten(value, want): // careful of its own part has no other value.
				t.Skipf("a test may write only %s to %s, and that is what clears it", value, field)
			case !tried:
				t.Errorf("%s was not tried on %s: %s", want, field, notTried)
			default:
				t.Errorf("%s does not clear %s any more: %q", want, field, r)
			}
			t.Logf("MEASURED\t%s\t%s\t%s\t%s\tdefault=%s\t%s", menu.path, menu.note, field, state, shown, strings.Join(out, "\t"))
		})
	}
}

// testUnreported shows by the other fields that a new item, which does not report
// the field, is like one that was cleared, and not like one with the value. start
// is the new item.
func testUnreported(t *testing.T, read func() MikrotikItem, write func(MikrotikItem) error, start MikrotikItem, field, value, way string) {
	t.Helper()
	others := func(item MikrotikItem) MikrotikItem {
		item = maps.Clone(item)
		maps.DeleteFunc(item, func(k, v string) bool {
			// RouterOS leaves out a flag, or reports it as false.
			return k == field || strings.HasPrefix(k, ".") || (k == "inactive" || k == "dynamic") && v == "false"
		})
		return item
	}
	written := func(v string) MikrotikItem {
		if err := write(MikrotikItem{field: v}); err != nil {
			t.Fatalf("%s=%s: %v", field, v, err)
		}
		time.Sleep(2 * time.Second) // The router can take a moment to go by it.
		return others(read())
	}
	with, cleared := written(value), written(way)
	if !maps.Equal(cleared, others(start)) {
		t.Errorf("after %s=%s the item is %v, and a new one is %v", field, way, cleared, others(start))
	}
	if maps.Equal(with, cleared) {
		t.Logf("%s=%s changes no other field, so none shows what a new item has", field, value)
	} else {
		t.Logf("%s=%s: %v, %s: %v", field, value, with, way, cleared)
	}
}

// reSecretSetting has the settings whose value of before does not go into the log.
var reSecretSetting = regexp.MustCompile(`password|secret|signature|key`)

// sameAsWritten compares what was written with what RouterOS reports: true for
// yes, 1000000 for 1M.
func sameAsWritten(got, value string) bool {
	switch value {
	case "yes":
		return got == value || got == "true"
	case "no":
		return got == value || got == "false"
	}
	return got == value || got == strings.ReplaceAll(value, "M", "000000")
}

var reRESTDetail = regexp.MustCompile(`(?s)details?: '(.*)'`)

// clearError is the message of RouterOS only.
func clearError(err error) string {
	s := strings.TrimSpace(err.Error())
	if i := strings.LastIndex(s, "from RouterOS device: "); i >= 0 {
		s = s[i+len("from RouterOS device: "):]
	}
	if m := reRESTDetail.FindStringSubmatch(s); m != nil {
		s = m[1]
	}
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 140 {
		s = s[:140]
	}
	return s
}

func TestClearItem(t *testing.T) {
	for _, tt := range []struct {
		way, base, want string
		ok              bool
	}{
		{"default", "default", "default", true}, // the network of an app
		{"default", "none", "none", false},      // none has a turn of its own
		{"default", "", "", false},
		{"default", "sim", "sim", true},
		{"none", "sim", "none", true},
	} {
		if item, ok := clearItem(tt.way, "network", tt.base); ok != tt.ok || item["network"] != tt.want {
			t.Errorf("%s of %q: %v, %v", tt.way, tt.base, item, ok)
		}
	}
}
