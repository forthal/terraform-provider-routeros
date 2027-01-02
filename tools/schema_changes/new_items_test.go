package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

func TestNewItems(t *testing.T) {
	for _, tt := range []struct{ line, value, err string }{
		{"/a 7.24.8=false 7.25.3=false", "false", ""},
		{"/a 7.24.8=true 7.26rc4=true", "true", ""},
		{"/a 7.24.8=-/false 7.25.3=false", "false", ""},
		{"/a 7.24.8=-/true", "true", ""},
		{"/a 7.24.8=-/false 7.25.3=-/", "", ""}, // No answer in the second one.
		{"/a 7.24.8=-/ 7.25.3=-/false", "", ""}, // Nor in the first one.
		{"/a 7.24.8=false 7.25.3=true", "", ""}, // The releases differ.
		{"/a", "", "want a menu"},
		{"a 7.24.8=false", "", "want a menu"},
		{"/a 7.24.8=no", "", `"7.24.8=no" is no answer`},
		{"/a 7.24.8=-", "", `"7.24.8=-" is no answer`},
		{"/a false", "", `"false" is no answer`},
		{"/a 7.24.8=false 7.24.8=true", "", "is the second answer"},
		{"/a 7.24.8=-/ 7.24.8=true", "", "is the second answer"},
		{"/a 7.24.8=false\n/a 7.25.3=false", "", ":3: the menu is there twice"},
	} {
		file := filepath.Join(t.TempDir(), "new_items.txt")
		if err := os.WriteFile(file, []byte("# A comment.\n"+tt.line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		items, err := loadNewItems(file)
		if tt.err != "" {
			if err == nil || !strings.Contains(err.Error(), tt.err) {
				t.Errorf("%q: %v, want %q", tt.line, err, tt.err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", tt.line, err)
			continue
		}
		if value, ok := items["/a"].disabled(); value != tt.value || ok != (tt.value != "") {
			t.Errorf("%q: %q, %v, want %q", tt.line, value, ok, tt.value)
		}
	}
	if _, err := loadNewItems(filepath.Join(t.TempDir(), "none.txt")); err == nil {
		t.Error("no error without a file: then no line would change anything")
	}
}

// Each menu of new_items.txt is that of a resource with disabled, and in order.
func TestNewItemsOfResources(t *testing.T) {
	items, err := loadNewItems("new_items.txt")
	if err != nil {
		t.Fatal(err)
	}
	has := map[string]bool{}
	for _, r := range routeros.Provider().ResourcesMap {
		if path, ok := r.Schema[routeros.MetaResourcePath]; ok && r.Schema["disabled"] != nil {
			has[path.Default.(string)] = true
		}
	}
	for menu := range items {
		if !has[menu] {
			t.Errorf("%s: no resource of this menu has disabled", menu)
		}
	}
	b, err := os.ReadFile("new_items.txt")
	if err != nil {
		t.Fatal(err)
	}
	var menus []string
	for line := range strings.Lines(string(b)) {
		if strings.HasPrefix(line, "/") {
			menus = append(menus, strings.Fields(line)[0])
		}
	}
	if !slices.IsSorted(menus) {
		t.Error("the menus are not in order")
	}
}

// The table of the provider has disabled for each measured menu, also without an own part, and not where that keeps it.
func TestNewItemsInTables(t *testing.T) {
	items := map[string]newItem{
		"/hand":  {"7.24.8": "false"},
		"/off":   {"7.24.8": "true"},
		"/quiet": {"7.24.8": ""},
		"/kept":  {"7.24.8": "false"},
	}
	kept := &generated{own: &ownPart{Resource: "routeros_kept", Menu: "/kept", Removal: map[string][]string{"keep": {"disabled"}}}}
	b, err := tables([]*generated{kept}, items)
	if err != nil {
		t.Fatal(err)
	}
	_, table, _ := strings.Cut(string(b), "var generatedNewValues = ")
	table, _, _ = strings.Cut(table, "\n}\n")
	if got, want := strings.Join(strings.Fields(table), " "), `map[string]map[string][]string{ "/hand": { "false": {"disabled"}, }, "/off": { "true": {"disabled"}, },`; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}
