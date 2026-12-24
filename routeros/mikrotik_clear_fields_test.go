package routeros

import (
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// clearedMenu is an item to try the arguments on that RouterOS cannot unset:
// "field=value", then the fields it needs set with it, as in unsettableMenu, then
// " | " and what clears it.
// Without an item it is the settings of a menu. A menu can be there more than
// once, with other items on the router (note).
type clearedMenu struct {
	path, note string
	needs      []unsettableNeed
	item       MikrotikItem
	fields     string
}

// clearWays are the ways to clear an argument, in the order the test tries them.
var clearWays = []string{"unset", "empty", "none", "no", "0", "auto", "default"}

// clearOthers are more of them, for the arguments that none of clearWays clears:
// other values for nothing, and the defaults that RouterOS does not report.
var clearOthers = []string{"yes", "0.0.0.0", "::", "0.0.0.0/0", "::/0", "00:00:00:00:00:00", "0s", "no-mark", "all", "any",
	"first", "regular", "8", "default-small", "icmp-network-unreachable", "icmp-no-route"}

// clearItem is what an update sends to clear a field; base is what a new item has.
func clearItem(way, field, base string) (item MikrotikItem, ok bool) {
	switch way {
	case "unset":
		return MikrotikItem{"!" + field: ""}, true
	case "empty":
		return MikrotikItem{field: ""}, true
	case "default":
		return MikrotikItem{field: base}, base != "" && !slices.Contains(clearWays, base)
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
	for _, transport := range testNames {
		t.Run(transport, func(t *testing.T) {
			testSetTransportEnv(t, transport)
			c, closeClient, err := testRouterClient()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(closeClient)
			for _, menu := range clearedMenus {
				name := strings.ReplaceAll(menu.path[1:], "/", ".")
				if menu.note != "" {
					name += ", " + menu.note
				}
				t.Run(name, func(t *testing.T) { testClearMenu(t, c, menu) })
			}
		})
	}
}

func testClearMenu(t *testing.T, c Client, menu clearedMenu) {
	add := func(t *testing.T, path string, item MikrotikItem) string {
		res, err := CreateItem(t.Context(), maps.Clone(item), path, c)
		if err != nil {
			t.Skipf("adding %s: %v", path, err)
		}
		id := res.GetID(Id)
		t.Cleanup(func() {
			if err := DeleteItem(&ItemId{Id, id}, path, c); err != nil {
				t.Errorf("removing %s %s: %v", path, id, err)
			}
		})
		return id
	}
	var items *[]MikrotikItem
	var err error
	if items, err = ReadItems(nil, menu.path, c); err != nil {
		t.Skipf("not on this router: %v", err)
	}
	for _, need := range menu.needs {
		id := add(t, need.path, need.item)
		if need.path == "/certificate" {
			url := &URL{Path: need.path}
			if c.GetTransport() == TransportREST {
				url.Path += "/sign"
			}
			if err := c.SendRequest(crudSign, url, MikrotikItem{"number": id}, nil); err != nil {
				t.Fatalf("signing %s: %v", need.item["name"], err)
			}
		}
	}

	id := ""
	read := func() MikrotikItem {
		find := &ItemId{Id, id}
		if menu.item == nil {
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
		if menu.item != nil {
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
		clears[field] = way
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
	open := []string{} // what clears the fields of which it is not known yet
	for _, field := range slices.Sorted(maps.Keys(fields)) {
		t.Run(field, func(t *testing.T) {
			if menu.item != nil {
				id = add(t, menu.path, menu.item)
			} else {
				t.Cleanup(func() { restore(t, (*items)[0], field) })
			}
			value, with := fields[field][field], maps.Clone(fields[field])
			delete(with, field)
			state := "new"
			if len(with) > 0 {
				if err := write(with); err != nil {
					state = "refused without it"
				}
			}
			start := read()
			base, reported := start[field]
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
			want, results := clears[field], map[string]string{}
			if value != "" {
				cleared := false
				ways := slices.Concat(clearWays, clearOthers)
				if !slices.Contains(append(ways, "action", "required", "?"), want) {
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
						out = append(out, "cannot set it: "+clearError(err))
						break
					}
					if got := read()[field]; got == base {
						out = append(out, fmt.Sprintf("%s is not reported or the default", value))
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
				}
			}
			// Where a new item reports the default, that is one of the ways, too. And
			// the item, or the settings, can have a value that is not the default.
			if r := results[want]; want != "?" && want != "required" && value != "" && !strings.HasPrefix(r, "CLEARS") &&
				(want != "empty" || r != `-> ""`) && (!sameAsWritten(base, want) || !strings.HasPrefix(results["default"], "CLEARS")) {
				t.Errorf("%s does not clear %s any more: %q", want, field, r)
			}
			if want == "?" && (strings.HasPrefix(menu.path, "/caps-man") || strings.HasPrefix(menu.path, "/interface/wireless")) {
				by := []string{}
				for _, way := range slices.Sorted(maps.Keys(results)) {
					if strings.HasPrefix(results[way], "CLEARS") {
						by = append(by, way)
					}
				}
				found := strings.Join(by, ",")
				if found == "" {
					found = "nothing"
					if len(results) == 0 && len(out) > 0 {
						found = out[len(out)-1]
					}
				}
				open = append(open, field+"("+base+")="+found)
			}
			t.Logf("MEASURED\t%s\t%s\t%s\t%s\tdefault=%s\t%s", menu.path, menu.note, field, state, shown, strings.Join(out, "\t"))
		})
	}
	if len(open) > 0 {
		t.Errorf("OPEN %s", strings.Join(open, "; "))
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
