package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Menu dumps: which commands each menu of a RouterOS release has, the fields
// that only reading shows, and those that can be unset (-menu-dump). The syntax
// dumps have none of it: they join the arguments of add and set, so they do not
// even tell an item from a settings menu. It comes from the command tree
// (schema.go), where "get value-name=" and "unset value-name=" complete to the
// names of the fields.
const menusDir = "tools/schema_changes/menus"

// menuCommands are the commands that matter to a resource.
var menuCommands = []string{"add", "set", "remove", "unset", "move", "find"}

type menuInfo struct {
	Commands []string
	Read     []string // fields that get shows and neither add nor set takes
	Unset    []string
}

func (m menuInfo) has(command string) bool { return slices.Contains(m.Commands, command) }

// menuInfos reads every menu with an add or a set that takes arguments.
func menuInfos(s Schema) map[string]menuInfo {
	out := map[string]menuInfo{}
	var walk func(path string, dir map[string]any)
	completions := func(dir map[string]any, command string) []string {
		cmd, _ := dir[command].(map[string]any)
		arg, _ := cmd["value-name"].(map[string]any)
		values, _ := arg["_completion"].(map[string]any)
		var names []string
		for name := range values {
			// The completions also have labels ("Will message enabled") and the comma.
			if reWord.MatchString(name) && name != "about" {
				names = append(names, name)
			}
		}
		return uniqueSorted(names)
	}
	walk = func(path string, dir map[string]any) {
		if args, _ := s.args(path); len(args) > 0 {
			m := menuInfo{Unset: completions(dir, "unset")}
			for _, c := range menuCommands {
				if cmd, ok := dir[c].(map[string]any); ok && cmd["_type"] == "cmd" {
					m.Commands = append(m.Commands, c)
				}
			}
			m.Read = slices.DeleteFunc(completions(dir, "get"), func(f string) bool { return args[f] })
			out[path] = m
		}
		for name, child := range dir {
			if c, ok := child.(map[string]any); ok && (c["_type"] == "dir" || c["_type"] == "path") {
				walk(path+"/"+name, c)
			}
		}
	}
	for name, child := range s {
		if c, ok := child.(map[string]any); ok && (c["_type"] == "dir" || c["_type"] == "path") {
			walk("/"+name, c)
		}
	}
	return out
}

func menusText(version string, menus map[string]menuInfo) string {
	var bw strings.Builder
	fmt.Fprintf(&bw, "# The commands of each menu of RouterOS %s that add or set takes arguments in, the fields\n"+
		"# that only reading shows (read=) and those that can be unset (unset=), from its command tree\n"+
		"# (go run ./tools/schema_changes -menu-dump %s).\n", version, version)
	paths := make([]string, 0, len(menus))
	for p := range menus {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	for _, p := range paths {
		m := menus[p]
		line := []string{p, strings.Join(m.Commands, ",")}
		if len(m.Read) > 0 {
			line = append(line, "read="+strings.Join(m.Read, ","))
		}
		if len(m.Unset) > 0 {
			line = append(line, "unset="+strings.Join(m.Unset, ","))
		}
		bw.WriteString(strings.Join(line, " ") + "\n")
	}
	return bw.String()
}

func loadMenus(file string) (map[string]menuInfo, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	out := map[string]menuInfo{}
	for i, line := range strings.Split(string(b), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 2 {
			return nil, fmt.Errorf("%s:%d: want a menu and its commands", file, i+1)
		}
		m := menuInfo{Commands: strings.Split(f[1], ",")}
		for _, field := range f[2:] {
			name, values, _ := strings.Cut(field, "=")
			switch name {
			case "read":
				m.Read = strings.Split(values, ",")
			case "unset":
				m.Unset = strings.Split(values, ",")
			default:
				return nil, fmt.Errorf("%s:%d: unknown field %q", file, i+1, name)
			}
		}
		out[f[0]] = m
	}
	return out, nil
}

// menuDumpCmd writes the menus of a release from its command tree.
func menuDumpCmd(version string) error {
	s, err := load(version)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(menusDir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(menusDir, version+".txt"), []byte(menusText(version, menuInfos(s))), 0o644)
}
