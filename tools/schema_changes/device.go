package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// Schemas read from real devices, for what no CHR has: switch chip, PoE,
// RouterBOARD settings. They hold the add and set arguments of the
// provider's paths only, and are merged into the schema of every version.
const devicesDir = "tools/schema_changes/devices"

// providerPaths lists the RouterOS menus of the provider's resources.
func providerPaths() []string {
	seen := map[string]bool{}
	var paths []string
	for _, res := range routeros.Provider().ResourcesMap {
		p, ok := res.Schema[routeros.MetaResourcePath]
		if !ok {
			continue
		}
		path := p.Default.(string)
		if !strings.HasPrefix(path, "/") || path == "/path" || seen[path] {
			continue
		}
		seen[path] = true
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

// deviceScript writes RouterOS commands, one line per batch of paths, that
// print the arguments of every command at the provider's paths as
// "A <path,cmd> <arg>", and "E <path>" for a path the device does not have.
// They only read: run them as a user with the read policy.
func deviceScript(out io.Writer, batch int) {
	paths := providerPaths()
	for i := 0; i < len(paths); i += batch {
		var quoted []string
		for _, p := range paths[i:min(i+batch, len(paths))] {
			quoted = append(quoted, `"`+strings.ReplaceAll(strings.Trim(p, "/"), "/", ",")+`"`)
		}
		fmt.Fprintf(out, `:foreach p in={%s} do={:do {:foreach c in=[/console/inspect as-value request=child path=$p] do={:if (($c->"node-type")="cmd") do={:local cp ($p.",".($c->"name")); :foreach a in=[/console/inspect as-value request=child path=$cp] do={:if (($a->"node-type")="arg") do={:put ("A ".$cp." ".($a->"name"))}}}}} on-error={:put ("E ".$p)}}`+"\n",
			strings.Join(quoted, ";"))
	}
}

// deviceImport turns the output of deviceScript into a schema: the add and
// set arguments per path, in the format of /console/inspect.
func deviceImport(in io.Reader) (Schema, error) {
	s := Schema{}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	n := 0
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) != 3 || fields[0] != "A" {
			continue
		}
		parts := strings.Split(fields[1], ",")
		cmd := parts[len(parts)-1]
		if cmd != "add" && cmd != "set" {
			continue
		}
		dir := map[string]any(s)
		for _, part := range parts {
			next, ok := dir[part].(map[string]any)
			if !ok {
				next = map[string]any{}
				dir[part] = next
			}
			dir = next
		}
		dir[fields[2]] = map[string]any{"_type": "arg"}
		n++
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, fmt.Errorf("no arguments in the input")
	}
	return s, nil
}

// loadDevices returns the schemas in devicesDir.
func loadDevices() ([]Schema, []string, error) {
	files, err := filepath.Glob(filepath.Join(devicesDir, "*.json"))
	if err != nil {
		return nil, nil, err
	}
	var schemas []Schema
	var names []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, nil, err
		}
		var s Schema
		if err := json.Unmarshal(b, &s); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", f, err)
		}
		schemas = append(schemas, s)
		names = append(names, strings.TrimSuffix(filepath.Base(f), ".json"))
	}
	return schemas, names, nil
}
