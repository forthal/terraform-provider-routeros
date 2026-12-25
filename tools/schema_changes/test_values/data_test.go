package main

import (
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/terraform-routeros/terraform-provider-routeros/routeros"

	"gopkg.in/yaml.v3"
)

type attribute struct {
	schema   *schema.Schema
	resource string
}

// attributes are the attributes of the provider by menu and argument.
func attributes() map[string]map[string]attribute {
	out := map[string]map[string]attribute{}
	provider := routeros.Provider()
	for _, name := range slices.Sorted(maps.Keys(provider.ResourcesMap)) {
		s := provider.ResourcesMap[name].Schema
		path := s[routeros.MetaResourcePath].Default.(string)
		if out[path] == nil {
			out[path] = map[string]attribute{}
		}
		arg := argOf(s, path)
		for attr, v := range s {
			if !reMetadata.MatchString(attr) {
				out[path][arg(attr)] = attribute{v, name}
			}
		}
	}
	return out
}

// accepts runs the check of the provider on a value of RouterOS.
func accepts(s *schema.Schema, value string) error {
	switch s.Type {
	case schema.TypeList, schema.TypeSet:
		elem, ok := s.Elem.(*schema.Schema)
		if !ok {
			return nil
		}
		for _, v := range strings.Split(value, ",") {
			if err := accepts(elem, v); err != nil {
				return err
			}
		}
		return nil
	case schema.TypeBool:
		if value != "yes" && value != "no" {
			return fmt.Errorf("%q is not yes or no", value)
		}
		return nil
	}
	var v any = value
	var err error
	switch s.Type {
	case schema.TypeInt:
		v, err = strconv.Atoi(value)
	case schema.TypeFloat:
		v, err = strconv.ParseFloat(value, 64)
	}
	if err != nil {
		return err
	}
	if s.ValidateFunc != nil {
		if _, errs := s.ValidateFunc(v, "value"); len(errs) > 0 {
			return errs[0]
		}
	}
	if s.ValidateDiagFunc != nil && s.Type == schema.TypeString {
		if diags := s.ValidateDiagFunc(v, cty.Path{}); diags.HasError() {
			return fmt.Errorf("%s: %s", diags[0].Summary, diags[0].Detail)
		}
	}
	return nil
}

// newItemDefaults are the values that a new item has, as measured.
func newItemDefaults(t *testing.T) map[string][]string {
	files, err := filepath.Glob("../added/*.txt")
	if err != nil || len(files) == 0 {
		t.Fatal("no measured defaults: ", err)
	}
	re := regexp.MustCompile(`(?m)^(\S+ \S+) (?:.* )?default=(\S*)`)
	out := map[string][]string{}
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			v, err := url.PathUnescape(m[2])
			if err != nil {
				t.Fatal(err)
			}
			out[m[1]] = append(out[m[1]], yesNo(v))
		}
	}
	return out
}

func yesNo(v string) string {
	return map[string]string{"true": "yes", "false": "no"}[v] + map[bool]string{true: v}[v != "true" && v != "false"]
}

// tooStrict are values that RouterOS takes, and that the provider refuses.
// A line goes away with the check that is wrong.
var tooStrict = map[string]string{
	"/interface/vxlan group": "takes the words IPv4 and IPv6 only, not an address",
}

func TestData(t *testing.T) {
	d, err := loadData("data")
	if err != nil {
		t.Fatal(err)
	}
	attrs, defaults := attributes(), newItemDefaults(t)
	known := func(where, path, arg string) (attribute, bool) {
		a, ok := attrs[path][arg]
		if !ok {
			t.Errorf("%s: the provider has no %s %s", where, path, arg)
		}
		return a, ok
	}
	setup, names := map[string]int{}, map[string]string{}
	for _, i := range d.Setup {
		if name := i.Args["name"]; slices.Contains([]string{"/interface/bridge", "/interface/list", "/interface/vxlan", "/ip/vrf"}, i.Path) {
			if first := names[name]; first != "" {
				t.Errorf("%s: %s is the name in %s, too: interfaces, VRFs and interface lists have one set of names in RouterOS", i.Where, name, first)
			}
			names[name] = i.Where
		}
		if i.Path == i.For {
			setup[i.For]++
		}
	}
	for menu, n := range setup {
		if n != 2 {
			t.Errorf("setup.txt: %d items of %s, want a and b", n, menu)
		}
	}
	needs := func(where string, menus []string) {
		for _, n := range menus {
			if setup[n] == 0 {
				t.Errorf("%s: setup.txt has no items of %s", where, n)
			}
		}
	}

	seen := map[string]string{}
	for _, v := range slices.Concat(d.Values, d.None) {
		key := v.Path + " " + v.Arg
		if first := seen[key]; first != "" {
			t.Errorf("%s: %s is in %s, too", v.Where, key, first)
		}
		seen[key] = v.Where
		known(v.Where, v.Path, v.Arg)
	}
	for _, v := range d.Values {
		a, ok := attrs[v.Path][v.Arg]
		if !ok {
			continue
		}
		fixed := strings.HasPrefix(v.Source, "fixed: ")
		switch {
		case len(v.Values) == 1 && fixed:
		case len(v.Values) != 2 || fixed:
			t.Errorf("%s: %d values: want two, or one with the source \"fixed: why\"", v.Where, len(v.Values))
			continue
		case v.Values[0] == v.Values[1]:
			t.Errorf("%s: twice the same value", v.Where)
		}
		for _, value := range v.Values {
			if err := accepts(a.schema, value); err != nil {
				t.Errorf("%s: %s refuses %s=%s: %v", v.Where, a.resource, v.Arg, value, err)
			}
			if reNamed.MatchString(value) && len(v.Needs) == 0 {
				t.Errorf("%s: %s is an item, without needs=", v.Where, value)
			}
		}
		// The last value is the one that is removed: if the router has it
		// anyway, nobody sees whether the removal works.
		if last := v.Values[len(v.Values)-1]; !fixed && slices.Equal(defaults[v.Path+" "+v.Arg], []string{last}) {
			t.Errorf("%s: %s is the default of a new item: write it first", v.Where, last)
		}
		needs(v.Where, v.Needs)
		for _, w := range v.With {
			arg, value, _ := strings.Cut(strings.TrimPrefix(w, "!"), "=")
			if a, ok := known(v.Where, v.Path, arg); ok && value != "" && tooStrict[v.Path+" "+arg] == "" {
				if err := accepts(a.schema, value); err != nil {
					t.Errorf("%s: %s refuses with=%s: %v", v.Where, a.resource, w, err)
				}
			}
		}
	}

	items := map[string][]itemLine{}
	for _, i := range slices.Concat(d.Items, d.Setup) {
		needs(i.Where, i.Needs)
		for arg, value := range i.Args {
			if attrs[i.Path] == nil && i.For != "" {
				continue // The provider does not have every menu of setup.txt.
			}
			if a, ok := known(i.Where, i.Path, arg); ok && value != "" {
				if err := accepts(a.schema, value); err != nil {
					t.Errorf("%s: %s refuses %s=%s: %v", i.Where, a.resource, arg, value, err)
				}
			}
		}
		if i.For == "" {
			items[i.Path] = append(items[i.Path], i)
		}
	}
	for path, two := range items {
		if len(two) != 2 {
			t.Errorf("items.txt: %d items of %s, want 2", len(two), path)
			continue
		}
		a, b := maps.Clone(two[0].Args), maps.Clone(two[1].Args)
		delete(a, "name")
		delete(b, "name")
		if maps.Equal(a, b) && len(attrs[path]) > 6 {
			t.Errorf("%s: the two items of %s differ in nothing but the name", two[0].Where, path)
		}
	}
	for _, v := range d.Values {
		two := items[v.Path]
		if len(two) != 2 || len(v.Values) != 2 {
			continue
		}
		for _, value := range v.Values {
			if two[0].Args[v.Arg] == value && two[1].Args[v.Arg] == value {
				t.Errorf("%s: both items have %s=%s already", v.Where, v.Arg, value)
			}
		}
	}
}

// The items that others point at are written, too, and an own part refuses there what
// careful does not allow.
func TestSetupIsCareful(t *testing.T) {
	d, err := loadData("data")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join("data", "careful.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var careful map[string]map[string]carefulRule
	if err := yaml.Unmarshal(b, &careful); err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, i := range slices.Concat(d.Items, d.Setup) {
		for arg, value := range i.Args {
			rule, ok := careful[i.Path][strings.ReplaceAll(arg, "-", "_")]
			if !ok {
				continue
			}
			for _, v := range strings.Split(value, ",") {
				checked++
				if !slices.Contains(rule.Only, v) && (i.Args["disabled"] != "yes" || !slices.Contains(rule.Disabled, v)) {
					t.Errorf("%s: careful does not allow %s=%s in %s", i.Where, arg, v, i.Path)
				}
			}
		}
	}
	if checked == 0 {
		t.Error("nothing was checked")
	}
}
