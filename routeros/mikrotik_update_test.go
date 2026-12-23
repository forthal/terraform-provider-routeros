package routeros

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// An update does not send the attributes that are not in the configuration
// (isEmpty), so RouterOS has to keep a field that a write lacks. This sets each
// of them, writes another field alone, and reads the first one again. A field
// it finds has to go with every update, as client-listen-port does
// (compatWriteFields). It needs ROS_TEST_ALL_PAIRS, as
// TestAccUnsettableFieldsDepending does.
func TestAccUpdateKeepsOtherFields(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	if os.Getenv("ROS_TEST_ALL_PAIRS") == "" {
		t.Skip("set ROS_TEST_ALL_PAIRS=1 to try all fields")
	}
	testRequireTestRouter(t)
	testSetTransportEnv(t, "API")
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeClient)
	resources, dumps, kept, untried := unsettableByPath(), readSyntaxDumps(t), 0, 0
	count := func(k, u int) { kept, untried = kept+k, untried+u }
	for _, r := range Provider().ResourcesMap {
		if path := GetMetadata(r.Schema).Path; resources[path] == nil {
			resources[path] = r
		}
	}
	menus := maps.Clone(unsettableMenus)
	maps.Copy(menus, otherMenus)
	delete(menus, "/container")
	for _, path := range slices.Sorted(maps.Keys(menus)) {
		r, ok := resources[path]
		if !ok {
			continue
		}
		t.Run(strings.ReplaceAll(path[1:], "/", "."), func(t *testing.T) {
			count(testKeptFields(t, c, path, menus[path], r.Schema, dumps))
		})
	}
	for _, path := range keptSettings {
		t.Run(strings.ReplaceAll(path[1:], "/", "."), func(t *testing.T) {
			count(testKeptSettings(t, c, path, resources[path].Schema, dumps))
		})
	}
	if kept == 0 {
		t.Error("RouterOS took no field")
	}
	t.Logf("%d fields; RouterOS took no other value than the one they have for %d more", kept, untried)
}

// lostWithoutThem are the fields RouterOS loses, which every update sends.
var lostWithoutThem = map[string][]string{
	"/interface/wireguard/peers": {"client-listen-port"},
}

// otherMenus are menus with nothing a read clears, which unsettableMenus lacks.
var otherMenus = map[string]unsettableMenu{
	"/ip/hotspot/profile":      {item: MikrotikItem{"name": "t047"}},
	"/ip/ipsec/mode-config":    {item: MikrotikItem{"name": "t047"}},
	"/ip/ipsec/profile":        {item: MikrotikItem{"name": "t047"}},
	"/ip/traffic-flow/target":  {item: MikrotikItem{"dst-address": "192.0.2.35"}},
	"/tool/graphing/interface": {item: MikrotikItem{"interface": "all"}},
	"/tool/graphing/queue":     {item: MikrotikItem{"simple-queue": "all"}},
	"/tool/graphing/resource":  {item: MikrotikItem{"allow-address": "192.0.2.35/32"}},
	"/user-manager/profile":    {item: MikrotikItem{"name": "t047", "validity": "unlimited"}},
}

// keptSettings are menus with one item, without those that can cut off the
// router, change its clock, or reach another host.
var keptSettings = []string{
	"/interface/l2tp-server/server",
	"/interface/sstp-server/server",
	"/ip/dns",
	"/ip/firewall/connection/tracking",
	"/ip/ipsec/settings",
	"/ip/neighbor/discovery-settings",
	"/ip/smb",
	"/ip/traffic-flow",
	"/ip/traffic-flow/ipfix",
	"/ppp/aaa",
	"/radius/incoming",
	"/snmp",
	"/system/note",
	"/system/ntp/server",
	"/tool/e-mail",
	"/tool/sniffer",
}

// otherSamples are values of fields without a fixed set of words.
var otherSamples = []string{"1400", "1", "10", "1600", "10s", "10m", "t035", "02:00:00:00:35:01", "192.0.2.1", "192.0.2.0/24"}

// testKeptSettings is testKeptFields for a menu with one item, which it leaves
// as it was. It does not turn a service on.
func testKeptSettings(t *testing.T, c Client, path string, s map[string]*schema.Schema, dumps []syntaxKeywords) (kept, untried int) {
	read := func() MikrotikItem {
		item := MikrotikItem{}
		if err := c.SendRequest(crudRead, &URL{Path: path}, nil, &item); err != nil {
			t.Fatal(err)
		}
		return item
	}
	write := func(item MikrotikItem) error { return c.SendRequest(crudPost, &URL{Path: path}, item, nil) }
	first := read()
	restore := func(fields ...string) {
		item := MikrotikItem{}
		for _, field := range fields {
			item[field] = first[field]
			if v, ok := map[string]string{"true": "yes", "false": "no"}[first[field]]; ok {
				item[field] = v
			}
		}
		if err := write(item); err != nil {
			t.Fatalf("%s: restoring %v: %v", path, item, err)
		}
	}

	taken, refused := map[string]string{}, []string{}
	for _, name := range slices.Sorted(maps.Keys(s)) {
		attr, field := s[name], SnakeToKebab(name)
		if reMetadataFields.MatchString(name) || !attr.Optional || attr.Elem != nil || name == KeyEnabled ||
			name == "allow_remote_requests" {
			continue
		}
		if _, ok := first[field]; !ok {
			refused = append(refused, field) // no way to restore it
			continue
		}
		for _, v := range append(sweepValues(t, dumps, path+" "+field), otherSamples...) {
			if emptyValue(attr.Type, v) || write(MikrotikItem{field: v}) != nil {
				continue
			}
			got := read()[field]
			restore(field)
			if got != first[field] {
				taken[field] = v
				break
			}
		}
		if taken[field] == "" {
			refused = append(refused, field)
		}
	}
	for _, field := range slices.Sorted(maps.Keys(taken)) {
		others, lost := 0, []string{}
		for _, other := range slices.Sorted(maps.Keys(taken)) {
			if other == field || others == 3 || write(MikrotikItem{field: taken[field]}) != nil {
				continue
			}
			before := read()[field]
			if write(MikrotikItem{other: taken[other]}) == nil {
				others++
				if after := read()[field]; after != before {
					lost = append(lost, other)
				}
			}
			restore(field, other)
		}
		// One field may change another. A field that is lost with every write is another matter.
		if others > 0 && len(lost) == others {
			t.Errorf("%s: a write without %s loses it (%v)", path, field, lost)
		} else if len(lost) > 0 {
			t.Logf("%s: %s changes with %v", path, field, lost)
		}
		if others > 0 {
			kept++
		}
	}
	if len(refused) > 0 {
		t.Logf("%s: no value taken for %d fields: %s", path, len(refused), strings.Join(refused, ", "))
	}
	last := read()
	for name, attr := range s {
		if field := SnakeToKebab(name); attr.Optional && first[field] != last[field] {
			t.Errorf("%s: %s was %q, and is %q", path, field, first[field], last[field])
		}
	}
	return kept, len(refused)
}

func testKeptFields(t *testing.T, c Client, path string, menu unsettableMenu, s map[string]*schema.Schema, dumps []syntaxKeywords) (kept, untried int) {
	u := addUnsettableItem(t, c, path, menu)
	write := func(item MikrotikItem) error {
		_, err := UpdateItem(&ItemId{Id, u.id}, path, u.own(item), c)
		return err
	}
	// The field that is written alone.
	other := MikrotikItem{}
	if _, ok := s[KeyComment]; ok {
		other[KeyComment] = "t035"
	} else if len(menu.item) > 0 {
		k := slices.Sorted(maps.Keys(menu.item))[0]
		if _, ok := menu.item[KeyName]; ok {
			k = KeyName
		}
		other[k] = menu.item[k]
	} else {
		t.Skip("no field to write alone")
	}
	samples, first := parseUnsettableFields(t, menu.fields), u.read()
	var refused []string
	for _, name := range slices.Sorted(maps.Keys(s)) {
		if reMetadataFields.MatchString(name) || !s[name].Optional || name == KeyComment || name == KeyPlaceBefore {
			continue
		}
		top := SnakeToKebab(name)
		if _, ok := menu.item[top]; ok {
			continue
		}
		fields := sweepFields(dumps, path, top, s[name])
		for _, field := range slices.Sorted(maps.Keys(fields)) {
			tries := []MikrotikItem{}
			if sample, ok := samples[field]; ok {
				tries = append(tries, sample)
			}
			values := append(sweepValues(t, dumps, path+" "+field), otherSamples...)
			for _, v := range values {
				if !emptyValue(fields[field], v) {
					tries = append(tries, MikrotikItem{field: v})
				}
			}
			taken := false
			for _, item := range tries {
				if write(item) != nil {
					continue
				}
				before := u.read()
				if !reports(before, field) || before[field] == first[field] {
					continue
				}
				taken = true
				if err := write(other); err != nil {
					t.Fatalf("%s: %v: %v", path, other, err)
				}
				after := u.read()
				if after[field] != before[field] && !slices.Contains(lostWithoutThem[path], field) {
					t.Errorf("%s: %s is %q, and %q after a write of %v", path, field, before[field], after[field], other)
				}
				break
			}
			if !taken {
				refused = append(refused, field)
				continue
			}
			kept++
			u.renew(t, c, path)
		}
	}
	if len(refused) > 0 {
		t.Logf("%s: no value taken for %d fields: %s", path, len(refused), strings.Join(refused, ", "))
	}
	return kept, len(refused)
}
