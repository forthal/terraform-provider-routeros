package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// minVersionLeftOut are attributes the dumps show as new in a release that the
// table of the provider leaves out on purpose, with the reason.
var minVersionLeftOut = map[string]string{
	"/user/ssh-keys info": "7.24 reports info but does not take it: a key imported with the info it has is a valid configuration there",
}

// The table of attributes that need a newer release than long-term
// (minVersionAttributes of the provider) has every attribute that the x86 CHR
// of the oldest release does not take and that of a newer one does, and no
// other. An attribute only other hardware or a package has does not show here:
// a menu the oldest release does not have at all is not compared.
func TestMinVersionTable(t *testing.T) {
	dumps, err := loadSyntaxDumps("syntax")
	if err != nil {
		t.Fatal(err)
	}
	versions := slices.DeleteFunc(sortedVersions(dumps), func(v string) bool { return strings.Contains(v, "-") })
	if len(versions) < 2 {
		t.Fatalf("syntax dumps of %v: want two releases or more", versions)
	}
	want := map[string]string{}
	for _, res := range routeros.Provider().ResourcesMap {
		p, ok := res.Schema[routeros.MetaResourcePath]
		if !ok {
			continue
		}
		path := p.Default.(string)
		takes := func(v, attr string) bool {
			arg, ok := providerArgs(res.Schema, routeros.AttributeDrift(reNumeric.FindString(v), path))[attr]
			if !ok {
				return false
			}
			_, ok = dumps[v].get(path, arg)
			return ok
		}
		if len(dumps[versions[0]].args(path)) == 0 {
			continue
		}
		for attr := range providerArgs(res.Schema, nil) {
			if takes(versions[0], attr) || minVersionLeftOut[path+" "+attr] != "" {
				continue
			}
			for _, v := range versions[1:] {
				if takes(v, attr) {
					want[path+" "+attr] = regexp.MustCompile(`^\d+\.\d+`).FindString(v)
					break
				}
			}
		}
	}
	got := map[string]string{}
	for path, attrs := range routeros.MinVersionAttributes() {
		for attr, v := range attrs {
			got[path+" "+attr] = v
		}
	}
	for _, key := range slices.Sorted(slices.Values(append(mapKeys(got), mapKeys(want)...))) {
		if got[key] != want[key] {
			t.Errorf("%s: minVersionAttributes has %s, the dumps of %s say %s", key, orNone(got[key]),
				strings.Join(versions, ", "), orNone(want[key]))
		}
	}
	if len(want) == 0 {
		t.Error("the dumps show no new attribute: the comparison does not work, or the table can go")
	}
}

func orNone(v string) string {
	if v == "" {
		return "no entry"
	}
	return fmt.Sprintf("%q", v)
}
