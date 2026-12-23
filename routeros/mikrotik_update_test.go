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
	resources, dumps, kept := unsettableByPath(), readSyntaxDumps(t), 0
	for _, path := range slices.Sorted(maps.Keys(unsettableMenus)) {
		r, ok := resources[path]
		if !ok || path == "/container" {
			continue
		}
		t.Run(strings.ReplaceAll(path[1:], "/", "."), func(t *testing.T) {
			kept += testKeptFields(t, c, path, r.Schema, dumps)
		})
	}
	if kept == 0 {
		t.Error("RouterOS took no field")
	}
	t.Logf("%d fields", kept)
}

// lostWithoutThem are the fields RouterOS loses, which every update sends.
var lostWithoutThem = map[string][]string{
	"/interface/wireguard/peers": {"client-listen-port"},
}

func testKeptFields(t *testing.T, c Client, path string, s map[string]*schema.Schema, dumps []syntaxKeywords) (kept int) {
	menu := unsettableMenus[path]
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
			values := append(sweepValues(t, dumps, path+" "+field), "1", "10", "10s", "t035", "192.0.2.1", "192.0.2.0/24")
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
		t.Logf("%s: no value taken for %s", path, strings.Join(refused, ", "))
	}
	return kept
}
