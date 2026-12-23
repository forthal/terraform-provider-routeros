package main

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// Arguments of add/set that are not settings of the item.
var commandArgs = map[string]bool{
	"numbers": true, "copy-from": true, "place-before": true, "value-name": true,
}

var reTransform = regexp.MustCompile(`"([^"]+?)\s*:\s*([^"]+?)"`)

// checkResult lists, per resource path, what does not match.
type checkResult struct {
	missingPaths []string            // resource paths RouterOS does not have
	unknown      map[string][]string // provider attributes RouterOS does not take
	uncovered    map[string][]string // RouterOS arguments the provider has no attribute for
}

// check compares the writable attributes of every provider resource with
// the arguments RouterOS version takes at its path.
func check(ros Schema, version string) checkResult {
	r := checkResult{unknown: map[string][]string{}, uncovered: map[string][]string{}}
	numeric := regexp.MustCompile(`^\d+(\.\d+)*`).FindString(version)
	seen := map[string]bool{}
	for _, res := range routeros.Provider().ResourcesMap {
		p, ok := res.Schema[routeros.MetaResourcePath]
		if !ok {
			continue
		}
		path := p.Default.(string)
		if !strings.HasPrefix(path, "/") || path == "/path" {
			continue // not a RouterOS menu: routeros_wireguard_keys, routeros_move_items
		}
		args, ok := ros.args(path)
		if !ok {
			if !seen[path] {
				r.missingPaths = append(r.missingPaths, path)
			}
			seen[path] = true
			continue
		}
		names := providerArgs(res.Schema, routeros.AttributeDrift(numeric, path))
		known := map[string]bool{}
		for tf, mt := range names {
			known[mt] = true
			if !args[mt] {
				r.unknown[path] = appendUnique(r.unknown[path], tf)
			}
		}
		if seen[path] {
			// Several resources can share a path (e.g. a list and its
			// defaults); uncovered arguments are those none of them has.
			var still []string
			for _, a := range r.uncovered[path] {
				if !known[a] {
					still = append(still, a)
				}
			}
			r.uncovered[path] = still
			continue
		}
		seen[path] = true
		for a := range args {
			if !known[a] && !commandArgs[a] {
				r.uncovered[path] = append(r.uncovered[path], a)
			}
		}
	}
	return r
}

// providerArgs maps the writable attributes of a resource to the RouterOS
// arguments the provider sends for them.
func providerArgs(s map[string]*schema.Schema, drift map[string]string) map[string]string {
	transform := map[string]string{}
	if ts, ok := s[routeros.MetaTransformSet]; ok {
		for _, m := range reTransform.FindAllStringSubmatch(ts.Default.(string), -1) {
			transform[m[1]] = m[2]
		}
	}
	for k, v := range drift {
		transform[k] = v
	}
	skip := map[string]bool{}
	if sf, ok := s[routeros.MetaSkipFields]; ok {
		for _, m := range regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(sf.Default.(string), -1) {
			skip[m[1]] = true
		}
	}
	names := map[string]string{}
	for name, attr := range s {
		if strings.HasPrefix(name, "___") || skip[name] || attr.Deprecated != "" ||
			(attr.Computed && !attr.Optional && !attr.Required) {
			continue
		}
		mt := routeros.SnakeToKebab(name)
		if t, ok := transform[name]; ok {
			mt = routeros.SnakeToKebab(t)
		}
		// A block of one item is sent as block.attribute.
		if res, ok := attr.Elem.(*schema.Resource); ok && attr.Type == schema.TypeList {
			for sub, subAttr := range res.Schema {
				if subAttr.Deprecated != "" || (subAttr.Computed && !subAttr.Optional && !subAttr.Required) {
					continue
				}
				names[name+"."+sub] = routeros.SnakeToKebab(mt + "." + sub)
			}
			continue
		}
		names[name] = mt
	}
	return names
}

func appendUnique(list []string, s string) []string {
	for _, v := range list {
		if v == s {
			return list
		}
	}
	return append(list, s)
}

// report prints the mismatches and returns how many are neither known nor
// limited to some of the versions: a path or attribute no version has. With a
// release skipped (complete is false), a known mismatch that does not show may
// be one of that release, and is no problem.
func report(out io.Writer, versions []string, results []checkResult, known map[string]string,
	complete, uncovered, verbose bool) int {
	// Mismatch key ("/ip/address" or "/ip/address vrf") to the versions
	// that do not have it.
	missing := map[string][]string{}
	for i, r := range results {
		for _, p := range r.missingPaths {
			missing[p] = append(missing[p], versions[i])
		}
		for p, attrs := range r.unknown {
			for _, a := range attrs {
				missing[p+" "+a] = append(missing[p+" "+a], versions[i])
			}
		}
	}
	keys := make([]string, 0, len(missing))
	for k := range missing {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	problems := 0
	used := map[string]bool{}
	for _, k := range keys {
		in := missing[k]
		what := k + ": not in RouterOS " + strings.Join(in, ", ")
		knownKey := strings.Fields(k)[0] + " " + attrName(k)
		reason, isKnown := known[knownKey]
		if !isKnown && attrName(k) != "" {
			knownKey = strings.Fields(k)[0] + " *"
			reason, isKnown = known[knownKey]
		}
		if isKnown {
			used[knownKey] = true
		}
		switch {
		case len(in) < len(versions):
			if verbose {
				fmt.Fprintln(out, "  "+what)
			}
		case isKnown:
			if verbose {
				fmt.Fprintf(out, "  %s (known: %s)\n", what, reason)
			}
		default:
			fmt.Fprintln(out, what)
			problems++
		}
	}
	// An entry nothing matches any more was fixed: it must go.
	var stale []string
	for k := range known {
		if !used[k] {
			stale = append(stale, strings.TrimSpace(k))
		}
	}
	sort.Strings(stale)
	for _, k := range stale {
		if !complete {
			fmt.Fprintf(out, "%s: in known.txt, no mismatch in RouterOS %s; a release is missing, so keep the line for now\n", k,
				strings.Join(versions, ", "))
			continue
		}
		fmt.Fprintf(out, "%s: in known.txt but no longer a mismatch, remove the line\n", k)
		problems++
	}
	if uncovered {
		for i, r := range results {
			for _, p := range sortedKeys(r.uncovered) {
				if len(r.uncovered[p]) > 0 {
					sort.Strings(r.uncovered[p])
					fmt.Fprintf(out, "%s: RouterOS %s arguments without an attribute: %s\n", p, versions[i],
						strings.Join(r.uncovered[p], ", "))
				}
			}
		}
	}
	return problems
}

// attrName is the Terraform attribute of a mismatch key, or "" for a path.
func attrName(key string) string {
	f := strings.Fields(key)
	if len(f) < 2 {
		return ""
	}
	return f[1]
}

// loadKnown reads the known mismatches: lines of "path [attribute] # reason";
// attribute * stands for every attribute of the path.
func loadKnown(path string) (map[string]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	known := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		entry, reason, _ := strings.Cut(line, "#")
		f := strings.Fields(entry)
		switch len(f) {
		case 1:
			known[f[0]+" "] = strings.TrimSpace(reason)
		case 2:
			known[f[0]+" "+f[1]] = strings.TrimSpace(reason)
		}
	}
	return known, nil
}

func sortedKeys(m map[string][]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
