package main

import (
	"maps"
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
	// The release that added an attribute is after the last dump without it, and
	// not after the first dump with it: there need not be a dump of every
	// release.
	type span struct{ after, upTo string }
	want := map[string]span{}
	leftOut := map[string]bool{}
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
			first := slices.IndexFunc(versions, func(v string) bool { return takes(v, attr) })
			if first < 1 { // in the oldest release already, or in none
				continue
			}
			if key := path + " " + attr; minVersionLeftOut[key] != "" {
				leftOut[key] = true
			} else {
				want[key] = span{minorOf(versions[first-1]), minorOf(versions[first])}
			}
		}
	}
	got := map[string]string{}
	for path, attrs := range routeros.MinVersionAttributes() {
		for attr, v := range attrs {
			got[path+" "+attr] = v
		}
	}
	for _, key := range slices.Compact(slices.Sorted(slices.Values(append(mapKeys(got), mapKeys(want)...)))) {
		w, isNew := want[key]
		switch v, ok := got[key]; {
		case !isNew:
			t.Errorf("%s: remove it from minVersionAttributes (%q): the dumps of %s do not show it as new", key, v,
				strings.Join(versions, ", "))
		case !ok:
			t.Errorf("%s: add it to minVersionAttributes: new after %s, and %s has it", key, w.after, w.upTo)
		case !versionAfter(v, w.after) || versionAfter(v, w.upTo):
			t.Errorf("%s: minVersionAttributes has %q, but it is new after %s, and %s has it", key, v, w.after, w.upTo)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(minVersionLeftOut)) {
		if !leftOut[key] {
			t.Errorf("%s: remove it from minVersionLeftOut: the dumps of %s do not show it as new", key,
				strings.Join(versions, ", "))
		}
	}
	if len(want) == 0 {
		t.Error("the dumps show no new attribute: the comparison does not work, or the table can go")
	}
}

// minorOf is the release a version belongs to: 7.26 of 7.26rc2 and of 7.26.1.
func minorOf(v string) string { return regexp.MustCompile(`^\d+\.\d+`).FindString(v) }

// versionAfter reports whether release a is newer than b.
func versionAfter(a, b string) bool { return a != b && sortVersions([]string{a, b})[1] == a }
