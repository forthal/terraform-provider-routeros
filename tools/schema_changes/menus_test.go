package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestMenuInfos(t *testing.T) {
	arg := func(names ...string) map[string]any {
		values := map[string]any{}
		for _, n := range names {
			values[n] = map[string]any{}
		}
		return map[string]any{"_type": "arg", "_completion": values}
	}
	cmd := func(args map[string]any) map[string]any {
		out := map[string]any{"_type": "cmd"}
		for k, v := range args {
			out[k] = v
		}
		return out
	}
	s := Schema{"ip": map[string]any{"_type": "dir", "pool": map[string]any{
		"_type":  "dir",
		"add":    cmd(map[string]any{"name": arg(), "ranges": arg()}),
		"set":    cmd(map[string]any{"numbers": arg(), "name": arg(), "ranges": arg()}),
		"get":    cmd(map[string]any{"value-name": arg("name", "ranges", "used")}),
		"unset":  cmd(map[string]any{"value-name": arg("ranges")}),
		"print":  cmd(nil),
		"remove": cmd(nil),
	}, "state": map[string]any{"_type": "dir", "print": cmd(nil)}}}
	want := map[string]menuInfo{"/ip/pool": {
		Commands: []string{"add", "set", "remove", "unset"}, Read: []string{"used"}, Unset: []string{"ranges"},
	}}
	got := menuInfos(s)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}

	file := filepath.Join(t.TempDir(), "1.txt")
	if err := os.WriteFile(file, []byte(menusText("1", got)), 0o600); err != nil {
		t.Fatal(err)
	}
	if read, err := loadMenus(file); err != nil || !reflect.DeepEqual(read, want) {
		t.Errorf("read back %+v, %v", read, err)
	}
}

// Every release with a syntax dump of a CHR has its menus.
func TestMenusComplete(t *testing.T) {
	f := testFacts(t)
	for version := range f.syntax {
		if !strings.Contains(version, "-") && f.menus[version] == nil { // not another device or architecture
			t.Errorf("menus/%s.txt is missing: go run ./tools/schema_changes -menu-dump %[1]s", version)
		}
	}
}
