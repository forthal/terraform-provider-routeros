package main

import (
	"fmt"
	"go/ast"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// ourMenus is what the provider has, by menu.
type ourMenus map[string]ourResources

type ourResources []ourResource

type ourResource struct {
	newsResource
	own    *ownPart // of a generated resource
	schema map[string]*schema.Schema
	// sent are the attributes that are sent, and the argument of each on the new
	// release; before is the same for the old one.
	sent, before map[string]string
}

// loadOurs reads the schemas of the provider, and where each resource is written. root is
// the folder of the repository.
func loadOurs(root string, oldRos, newRos *release) (ourMenus, error) {
	src, err := loadSources(filepath.Join(root, "routeros"))
	if err != nil {
		return nil, err
	}
	functions := maps.Clone(src.resources)
	if list, ok := src.variables["generatedResources"].(*ast.CompositeLit); ok {
		for _, e := range list.Elts {
			if kv, ok := e.(*ast.KeyValueExpr); ok {
				name, _ := strconv.Unquote(src.source(kv.Key, nil))
				functions[name] = src.source(kv.Value, nil)
			}
		}
	}
	// A resource can have a second name, and only one of them has the own part.
	names := map[string][]string{}
	resources := routeros.Provider().ResourcesMap
	for _, name := range slices.Sorted(maps.Keys(resources)) {
		names[functions[name]] = append(names[functions[name]], name)
	}
	out := ourMenus{}
	for _, name := range slices.Sorted(maps.Keys(resources)) {
		s := resources[name].Schema
		p, ok := s[routeros.MetaResourcePath]
		if !ok {
			continue
		}
		menu, _ := p.Default.(string)
		if !strings.HasPrefix(menu, "/") || menu == "/path" {
			continue // not a menu: routeros_wireguard_keys, routeros_move_items
		}
		f := src.functions[functions[name]]
		if f == nil {
			return nil, fmt.Errorf("no function of %s in routeros/", name)
		}
		same := names[functions[name]]
		if first := slices.IndexFunc(same, func(n string) bool {
			return fileExists(filepath.Join(root, resourcesDir, n+".yaml")) || n == resourceName(menu)
		}); name != same[max(first, 0)] {
			continue
		}
		r := ourResource{newsResource: newsResource{Name: name, Also: slices.DeleteFunc(slices.Clone(same), func(n string) bool { return n == name }),
			File: path.Join("routeros", filepath.Base(src.fset.Position(f.Pos()).Filename))}, schema: s,
			before: providerArgs(s, routeros.AttributeDrift(reNumeric.FindString(oldRos.version), menu)),
			sent:   providerArgs(s, routeros.AttributeDrift(reNumeric.FindString(newRos.version), menu))}
		part := path.Join(resourcesDir, name+".yaml")
		b, err := os.ReadFile(filepath.Join(root, part))
		if err == nil {
			r.OwnPart = part
			if r.own, err = readOwnPart(name+".yaml", b); err != nil {
				return nil, err
			}
		} else if !os.IsNotExist(err) {
			return nil, err
		}
		out[menu] = append(out[menu], r)
	}
	return out, nil
}

// has tells how the resource has an argument or a read-only field, in words, or "".
func (r ourResource) has(arg string) string {
	for _, name := range slices.Sorted(maps.Keys(r.sent)) {
		if r.sent[name] == arg || r.before[name] == arg || routeros.SnakeToKebab(name) == arg {
			return fmt.Sprintf("attribute `%s` of `%s`", name, r.Name)
		}
		if key, ok := strings.CutPrefix(arg, r.sent[name]+"."); ok && attrSchema(r.schema, name).Type == schema.TypeMap {
			return fmt.Sprintf("`%s` of `%s` is a map that takes any key, so also `%s`", name, r.Name, key)
		}
	}
	name := snake(arg)
	if attr := r.schema[name]; attr != nil {
		switch {
		case attr.Deprecated != "":
			return fmt.Sprintf("deprecated attribute `%s` of `%s`", name, r.Name)
		case attr.Computed && !attr.Optional && !attr.Required:
			return fmt.Sprintf("read-only attribute `%s` of `%s`", name, r.Name)
		}
		return fmt.Sprintf("attribute `%s` of `%s`", name, r.Name)
	}
	return ""
}

// leftOut is the reason why the resource does not have an argument, or "".
func (r ourResource) leftOut(arg string) string {
	if r.own != nil {
		for _, reasons := range []map[string]string{r.own.LeftOut, r.own.Skipped} {
			if why := reasons[snake(arg)]; why != "" {
				return strings.Join(strings.Fields(why), " ")
			}
		}
	}
	// MetaSkipFields has names in quotes.
	if sf, ok := r.schema[routeros.MetaSkipFields]; ok {
		if skipped, _ := sf.Default.(string); strings.Contains(skipped, strconv.Quote(snake(arg))) {
			return "the read skips it (`MetaSkipFields`)"
		}
	}
	return ""
}

// attributeFor is the name of a new attribute: in a block, if the resource has one for the
// first part of the name.
func (r ourResource) attributeFor(arg string) string {
	if block, rest, ok := strings.Cut(arg, "."); ok {
		if attr := r.schema[snake(block)]; attr != nil {
			if _, ok := attr.Elem.(*schema.Resource); ok {
				return snake(block) + "." + snake(rest)
			}
		}
	}
	return snake(arg)
}

// notOursFile lists the menus that the provider leaves out on purpose.
const notOursFile = "tools/schema_changes/news/not_ours.txt"

// The classes of not_ours.txt.
var notOursClasses = map[string]string{
	"state":     "RouterOS makes it, it is no configuration",
	"hardware":  "it does something only with hardware that few have",
	"asked":     "only when a user asks for it",
	"postponed": "wanted, and something is in the way",
}

// loadNotOurs reads lines of "menu # class: reason". A menu ending in /* is also
// every menu below it.
func loadNotOurs(file string) (map[string]string, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for i, line := range strings.Split(string(b), "\n") {
		if line = strings.TrimSpace(line); line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		menu, reason, _ := strings.Cut(line, "#")
		menu, reason = strings.TrimSpace(menu), strings.TrimSpace(reason)
		class, why, _ := strings.Cut(reason, ":")
		if !reMenu.MatchString(strings.TrimSuffix(menu, "/*")) || notOursClasses[class] == "" || strings.TrimSpace(why) == "" {
			return nil, fmt.Errorf("%s:%d: want \"/menu # class: reason\", the class state, hardware, asked or postponed", file, i+1)
		}
		if out[menu] != "" {
			return nil, fmt.Errorf("%s:%d: %s is there twice", file, i+1, menu)
		}
		out[menu] = reason
	}
	return out, nil
}

// notOurs is the reason for a menu, or "".
func notOurs(list map[string]string, menu string) string {
	if why := list[menu]; why != "" {
		return why
	}
	for up := menu; up != "/"; up = path.Dir(up) {
		if why := list[up+"/*"]; why != "" {
			return why
		}
	}
	return ""
}
