package main

import (
	"maps"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// existingMenus is what -menu existing stands for: the menus of the provider where
// a removal goes unseen, or nobody knows what it would send, and neither an unset
// of RouterOS nor a measurement of this release answers it yet. A plan can only
// show such a removal once the clearing value is known. A default that a new item
// shows is no answer: sent back, it can be refused, or mean something else.
const existingMenus = "existing"

// everyMenu is what -menu existing-again stands for: all menus of the provider, whatever
// cleared/ has of them. It is for a changed probe, whose verdicts can be others, and to
// see that the probe puts everything back. It still reads cleared/ for that (undoes).
const everyMenu = "existing-again"

// providerMenus are the menus that one of these names stands for on a release, and how
// many arguments the run is for.
func providerMenus(name string, resources map[string]*schema.Resource, dump syntaxDump, menus map[string]menuInfo,
	cleared map[string]clearBehavior) (paths []string, arguments int) {
	args := map[string][]string{}
	if name == everyMenu {
		for path := range freshPaths(dump) {
			args[path] = dump.args(path)
		}
	} else {
		args = unsourced(resources, dump, menus, cleared)
	}
	for _, path := range slices.Sorted(maps.Keys(args)) {
		if !skipPath(path) && !hardwareSkip(path, "") && !freshSkip[path] {
			paths, arguments = append(paths, path), arguments+len(args[path])
		}
	}
	return paths, arguments
}

// answered tells whether a measurement says what clears the argument, or that nothing
// does. An unknown is no answer: the next run, with better samples or another probe, can
// have one.
func answered(b clearBehavior) bool { return b.Obs != "" && b.Obs != clearUnknown }

// unsourced are those arguments, by menu.
func unsourced(resources map[string]*schema.Resource, dump syntaxDump, menus map[string]menuInfo, cleared map[string]clearBehavior) map[string][]string {
	args := map[string]string{} // "menu attribute"
	for key := range dump {
		menu, arg, _ := strings.Cut(key, " ")
		args[menu+" "+snake(arg)] = arg
	}
	out := map[string][]string{}
	for _, r := range resources {
		path, ok := r.Schema[routeros.MetaResourcePath]
		if !ok {
			continue
		}
		menu, _ := path.Default.(string)
		for name := range r.Schema {
			arg := args[menu+" "+name]
			if arg == "" || slices.Contains(menus[menu].Unset, arg) || answered(cleared[menu+" "+arg]) {
				continue
			}
			switch routeros.RemovalOf(r.Schema, name) {
			case "keep", "unknown":
				out[menu] = append(out[menu], arg)
			}
		}
	}
	for menu := range maps.Keys(out) {
		out[menu] = uniqueSorted(slices.Clone(out[menu]))
	}
	return out
}
