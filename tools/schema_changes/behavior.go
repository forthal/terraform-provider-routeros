package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// What the probe records of each RouterOS argument and menu, per release:
//
//   - lists/<version>.txt, one line per argument it wrote: the verdict (list,
//     single, both, unknown) and what else it saw, as key=value fields: the
//     JSON type in print .json (RouterOS 7.26+), the order and duplicates
//     RouterOS keeps of a list, the values written and read back, and
//     whether RouterOS hid or ignored a write;
//   - added/<version>.txt, one block per menu it could add an item to: the
//     arguments add requires, and the values RouterOS gives a new item that
//     nobody set (its defaults, and values it picks itself, such as the name
//     bridge1 or a MAC address).
//
// -check and -types read both offline, like the syntax dumps.
const addedDir = "tools/schema_changes/added"

// argBehavior is what the probe saw of one argument.
type argBehavior struct {
	Obs listObservation
	Why string // why there is no verdict (unknown), or no order= and dup=
	// JSON type of the value in print with .json, RouterOS 7.26 and later:
	// array, string, number, bool or null; "" when not read. An array is a
	// list even with one value or none.
	JSON string
	// Of a list: "b,a" written and read back (kept, sorted, other or
	// refused; ignored: kept, but a write that only reorders the values
	// changes nothing), and "a,a" (kept, dropped, refused or other).
	Order, Dup string
	DupErr     string   // RouterOS's answer to "a,a" when it refused it
	Values     []string // the sample values written, each alone
	Read       []string // what was read back after each; nil when as written
	Hidden     bool     // taken, but not shown when read back
	Ignored    bool     // taken, and read back as before
	// RouterOS refuses a change after the add; the verdict, if any, comes
	// from new items added with the values (atAdd).
	Fixed bool
	// After: other values, and what was read back (reads/), those only that the syntax offers.
	After []wroteRead
}

// verdict is the probe's verdict, or list where it has none and print
// .json shows an array (RouterOS 7.26+): the router answers either way.
func (b argBehavior) verdict() listObservation {
	if b.Obs == obsUnknown && b.JSON == "array" {
		return obsList
	}
	return b.Obs
}

// jsonDisagrees is true when print .json contradicts the probe's verdict:
// an array for one value, or no array for a list. A list RouterOS keeps as
// text (both) is a string in .json, which contradicts nothing.
func (b argBehavior) jsonDisagrees() bool {
	scalar := b.JSON == "string" || b.JSON == "number" || b.JSON == "bool"
	return b.Obs == obsList && scalar || b.Obs == obsSingle && b.JSON == "array"
}

// wroteRead is what RouterOS read back of each sample value.
func (b argBehavior) readBack() []string {
	if b.Read != nil {
		return b.Read
	}
	return b.Values
}

// normalised lists the sample values RouterOS read back in another form, as
// "written>read".
func (b argBehavior) normalised() []string {
	var out []string
	for i, r := range b.Read {
		if i < len(b.Values) && r != b.Values[i] {
			out = append(out, b.Values[i]+">"+r)
		}
	}
	return out
}

// Values in the files: a space, comma, hash or percent sign written as %20,
// %2C, %23 and %25, so that fields split on spaces and lists on commas.
var (
	dumpEscaper   = strings.NewReplacer("%", "%25", " ", "%20", ",", "%2C", "#", "%23", "\t", "%09", "\n", "%0A")
	dumpUnescaper = strings.NewReplacer("%25", "%", "%20", " ", "%2C", ",", "%23", "#", "%09", "\t", "%0A", "\n")
)

func escapeValues(v []string) string {
	out := make([]string, len(v))
	for i, s := range v {
		out[i] = dumpEscaper.Replace(s)
	}
	return strings.Join(out, ",")
}

func unescapeValues(s string) []string {
	out := strings.Split(s, ",")
	for i, v := range out {
		out[i] = dumpUnescaper.Replace(v)
	}
	return out
}

// line writes b as a line of lists/<version>.txt.
func (b argBehavior) line(key string) string {
	f := []string{key, string(b.Obs)}
	if b.JSON != "" {
		f = append(f, "json="+b.JSON)
	}
	if b.Order != "" {
		f = append(f, "order="+b.Order)
	}
	if b.Dup != "" {
		f = append(f, "dup="+b.Dup)
	}
	if b.DupErr != "" {
		f = append(f, "duperr="+dumpEscaper.Replace(b.DupErr))
	}
	if len(b.Values) > 0 {
		f = append(f, "values="+escapeValues(b.Values))
	}
	if b.Read != nil {
		f = append(f, "read="+escapeValues(b.Read))
	}
	if b.Hidden {
		f = append(f, "hidden")
	}
	if b.Ignored {
		f = append(f, "ignored")
	}
	if b.Fixed {
		f = append(f, "fixed")
	}
	line := strings.Join(f, " ")
	if b.Why != "" {
		line += " # " + strings.Join(strings.Fields(b.Why), " ")
	}
	return line
}

var (
	orderValues = []string{"kept", "sorted", "ignored", "other", "refused"}
	dupValues   = []string{"kept", "dropped", "refused", "other"}
	jsonValues  = []string{"array", "string", "number", "bool", "null"}
)

// parseBehavior reads a line of lists/<version>.txt: "path argument verdict
// [field...] [# why]".
func parseBehavior(line string) (string, argBehavior, error) {
	line, why, _ := strings.Cut(line, " # ")
	fl := strings.Fields(line)
	if len(fl) < 3 || !slices.Contains([]listObservation{obsList, obsSingle, obsBoth, obsUnknown},
		listObservation(fl[2])) {
		return "", argBehavior{}, errors.New("want \"path argument list|single|both|unknown [field...] [# why]\"")
	}
	b := argBehavior{Obs: listObservation(fl[2]), Why: why}
	for _, f := range fl[3:] {
		k, v, hasValue := strings.Cut(f, "=")
		ok := true
		switch {
		case k == "hidden" && !hasValue:
			b.Hidden = true
		case k == "ignored" && !hasValue:
			b.Ignored = true
		case k == "fixed" && !hasValue:
			b.Fixed = true
		case k == "json":
			b.JSON, ok = v, slices.Contains(jsonValues, v)
		case k == "order":
			b.Order, ok = v, slices.Contains(orderValues, v)
		case k == "dup":
			b.Dup, ok = v, slices.Contains(dupValues, v)
		case k == "duperr" && v != "":
			b.DupErr = dumpUnescaper.Replace(v)
		case k == "values" && v != "":
			b.Values = unescapeValues(v)
		case k == "read" && hasValue:
			b.Read = unescapeValues(v)
		default:
			ok = false
		}
		if !ok {
			return "", argBehavior{}, fmt.Errorf("bad field %q", f)
		}
	}
	if b.Read != nil && len(b.Read) != len(b.Values) {
		return "", argBehavior{}, errors.New("read= has not one value for each of values=")
	}
	return fl[0] + " " + fl[1], b, nil
}

// menuFresh is what add requires of a menu and what a new item gets.
type menuFresh struct {
	Added bool   // an item could be added
	Why   string // why not
	// Arguments add refused to go without ("missing =name=", "X required").
	Required []string
	// Arguments filled for another reason ("name or regexp required", a
	// sample value RouterOS refused): needed here, not proven required.
	Filled []string
	// Two items were added (with other values for the required arguments),
	// so a value that differs between them is one RouterOS picked.
	Compared bool
	Values   map[string]freshValue // argument to the value of the first item
	// Late: arguments that do not take a value from an item that is new, and take it a
	// moment later, with the menu of that item (auth-key: /system/ntp/key).
	Late map[string]string
}

// freshValue is the value a new item has of an argument nobody set.
type freshValue struct {
	Value  string
	Picked bool   // differs between two new items, or is the date or time of the add: RouterOS picked it
	JSON   string // its JSON type in print .json (7.26+)
}

// writeAdded writes added/<version>.txt: per menu a line "path *
// required=a,b [filled=c] [compared]" (or "path * unknown # why"), then
// "path argument default=v|picked=v [json=type]" for each value.
func writeAdded(file, version string, menus map[string]menuFresh) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# What add requires in each menu of RouterOS %s, and the values a new item gets\n", version)
	b.WriteString("# that nobody set, as the probe saw them on a test router (go run ./tools/schema_changes\n")
	b.WriteString("# -list-probe). \"path * required=...\": arguments add refuses to go without; filled=:\n")
	b.WriteString("# set for another reason; compared: two items added, so picked= is a value that\n")
	b.WriteString("# differs between them (RouterOS picks it), default= one that does not; late=: refused\n")
	b.WriteString("# with the value of an item of that menu that is new, and taken a moment later.\n")
	for _, path := range slices.Sorted(maps.Keys(menus)) {
		m := menus[path]
		if !m.Added {
			fmt.Fprintf(&b, "%s * unknown # %s\n", path, strings.Join(strings.Fields(m.Why), " "))
			continue
		}
		line := fmt.Sprintf("%s * required=%s", path, strings.Join(m.Required, ","))
		if len(m.Filled) > 0 {
			line += " filled=" + strings.Join(m.Filled, ",")
		}
		if m.Compared {
			line += " compared"
		}
		for _, arg := range slices.Sorted(maps.Keys(m.Late)) {
			line += " late=" + arg + "@" + m.Late[arg]
		}
		b.WriteString(line + "\n")
		for _, arg := range slices.Sorted(maps.Keys(m.Values)) {
			v := m.Values[arg]
			kind, value := "default", v.Value
			if v.Picked {
				kind = "picked"
				if reSecretArg.MatchString(arg) {
					value = "redacted" // a key RouterOS made for a throwaway item: that it picks one is what counts
				}
			}
			line := fmt.Sprintf("%s %s %s=%s", path, arg, kind, escapeValues([]string{value}))
			if v.JSON != "" {
				line += " json=" + v.JSON
			}
			b.WriteString(redactMAC(line) + "\n")
		}
	}
	return os.WriteFile(file, []byte(b.String()), 0o644)
}

// reSecretArg is an argument whose value is a secret (private-key of
// WireGuard, a password, a pre-shared key): the added files keep none.
var reSecretArg = regexp.MustCompile(`(^|-)(private-key|secret|password|passphrase|preshared-key|psk)$`)

// loadAdded reads added/<version>.txt.
func loadAdded(file string) (map[string]menuFresh, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]menuFresh{}
	sc := bufio.NewScanner(f)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		bad := func(why string) error { return fmt.Errorf("%s:%d: %s: %q", file, n, why, line) }
		line, why, _ := strings.Cut(line, " # ")
		fl := strings.Fields(line)
		if len(fl) < 3 {
			return nil, bad("too few fields")
		}
		path, arg := fl[0], fl[1]
		m := out[path]
		if arg == "*" {
			if fl[2] == "unknown" && len(fl) == 3 {
				out[path] = menuFresh{Why: why}
				continue
			}
			m = menuFresh{Added: true, Values: map[string]freshValue{}}
			for _, f := range fl[2:] {
				k, v, _ := strings.Cut(f, "=")
				switch k {
				case "required":
					m.Required = splitNonEmpty(v)
				case "filled":
					m.Filled = splitNonEmpty(v)
				case "compared":
					m.Compared = true
				case "late":
					arg, menu, ok := strings.Cut(v, "@")
					if !ok || !strings.HasPrefix(menu, "/") {
						return nil, bad("bad field " + f)
					}
					if m.Late == nil {
						m.Late = map[string]string{}
					}
					m.Late[arg] = menu
				default:
					return nil, bad("bad field " + f)
				}
			}
			out[path] = m
			continue
		}
		if !m.Added {
			return nil, bad("a value before its menu line")
		}
		var v freshValue
		for i, f := range fl[2:] {
			k, val, _ := strings.Cut(f, "=")
			switch {
			case i == 0 && (k == "default" || k == "picked"):
				v.Value, v.Picked = unescapeValues(val)[0], k == "picked"
			case i > 0 && k == "json" && slices.Contains(jsonValues, val):
				v.JSON = val
			default:
				return nil, bad("bad field " + f)
			}
		}
		m.Values[arg] = v
	}
	return out, sc.Err()
}

func splitNonEmpty(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}

// probeDump is what the probe recorded of one release.
type probeDump struct {
	Args  map[string]argBehavior // "path argument"
	Menus map[string]menuFresh   // path; nil without added/<version>.txt
}

// loadProbeDumps reads every lists/<version>.txt, and added/<version>.txt
// where there is one.
func loadProbeDumps(lists, added string) (map[string]probeDump, error) {
	files, err := filepath.Glob(filepath.Join(lists, "*.txt"))
	if err != nil {
		return nil, err
	}
	out := map[string]probeDump{}
	for _, f := range files {
		v := strings.TrimSuffix(filepath.Base(f), ".txt")
		args, err := loadArgBehaviors(f)
		if err != nil {
			return nil, err
		}
		d := probeDump{Args: args}
		d.Menus, err = loadAdded(filepath.Join(added, v+".txt"))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		out[v] = d
	}
	return out, nil
}

// jsonType is the JSON type of a value of print .json.
func jsonType(v any) string {
	switch v.(type) {
	case []any:
		return "array"
	case string:
		return "string"
	case float64, json.Number:
		return "number"
	case bool:
		return "bool"
	case nil:
		return "null"
	}
	return ""
}

// parseJSONItems reads the .json attribute of a print reply: one object
// (a menu without items) or an array of them.
func parseJSONItems(raw string) ([]map[string]any, error) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "{") {
		raw = "[" + raw + "]"
	}
	var items []map[string]any
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, fmt.Errorf(".json: %w", err)
	}
	return items, nil
}
