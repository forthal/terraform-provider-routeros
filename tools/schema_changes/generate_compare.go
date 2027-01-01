package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// The comparison of a generated resource with the one in routeros/. The
// generated files are compiled into the provider with go build -overlay, which
// takes a file from another place: nothing in routeros/ changes. So what is
// compared is the schema Terraform would get, after everything Provider() does
// with it.

// schemaFields are the fields of an attribute as text, by name. A function is
// the name of the helper, or what it does with sample values, and next to that how
// it is written (compare_source.go).
type schemaFields map[string]string

// describeResource has the attributes of a resource, and "" for the resource.
func describeResource(r *schema.Resource, samples []string) map[string]schemaFields {
	out := map[string]schemaFields{"": {
		"SchemaVersion": fmt.Sprint(r.SchemaVersion), "StateUpgraders": fmt.Sprint(len(r.StateUpgraders)),
		"CreateContext": funcName(r.CreateContext), "ReadContext": funcName(r.ReadContext),
		"UpdateContext": funcName(r.UpdateContext), "DeleteContext": funcName(r.DeleteContext),
		"CustomizeDiff": funcName(r.CustomizeDiff), "Description": r.Description, "DeprecationMessage": r.DeprecationMessage,
	}}
	if r.Importer != nil {
		out[""]["Importer"] = funcName(r.Importer.StateContext)
	}
	for name, s := range r.Schema {
		out[name] = describeSchema(s, samples)
		if block, ok := s.Elem.(*schema.Resource); ok {
			for inside, fields := range describeResource(block, samples) {
				if inside == "" {
					continue
				}
				out[name+"."+inside] = fields
				if r.Schema[routeros.MetaResourcePath] != nil {
					path, _ := r.Schema[routeros.MetaResourcePath].Default.(string)
					fields["Since"] = routeros.MinVersionAttributes()[path][name+"."+inside]
				}
			}
		}
		if strings.HasPrefix(name, "___") {
			// The order of the names in it means nothing.
			words := strings.Split(strings.ReplaceAll(out[name]["Default"], ": ", ":"), ",")
			slices.Sort(words)
			out[name]["Default"] = strings.Join(words, ",")
		} else if r.Schema[routeros.MetaResourcePath] != nil {
			out[name]["Removal"] = routeros.RemovalOf(r.Schema, name)
			path, _ := r.Schema[routeros.MetaResourcePath].Default.(string)
			out[name]["Since"] = routeros.MinVersionAttributes()[path][name]
		}
	}
	return out
}

// described are the fields that describeSchema has a line for. Any other one is compared
// as it is, so that no difference stays unseen.
var described = []string{"Type", "Description", "Deprecated", "Required", "Optional", "Computed", "ForceNew", "Sensitive",
	"DiffSuppressOnRefresh", "ValidateFunc", "ValidateDiagFunc", "Default", "MinItems", "MaxItems", "ConflictsWith", "ExactlyOneOf",
	"AtLeastOneOf", "RequiredWith", "ConfigMode", "DiffSuppressFunc", "StateFunc", "Elem"}

func describeSchema(s *schema.Schema, samples []string) schemaFields {
	f := schemaFields{"Type": strings.TrimPrefix(s.Type.String(), "Type"), "Description": strings.TrimSpace(s.Description), "Deprecated": s.Deprecated}
	for name, v := range map[string]bool{"Required": s.Required, "Optional": s.Optional, "Computed": s.Computed,
		"ForceNew": s.ForceNew, "Sensitive": s.Sensitive, "DiffSuppressOnRefresh": s.DiffSuppressOnRefresh,
		"Validated": s.ValidateFunc != nil || s.ValidateDiagFunc != nil} {
		if v {
			f[name] = "true"
		}
	}
	if s.Default != nil {
		if f["Default"] = fmt.Sprint(s.Default); s.Default == "" {
			f["Default"] = `""`
		}
	}
	if s.MinItems+s.MaxItems > 0 {
		f["Items"] = fmt.Sprintf("%d..%d", s.MinItems, s.MaxItems)
	}
	for name, v := range map[string][]string{"ConflictsWith": s.ConflictsWith, "ExactlyOneOf": s.ExactlyOneOf,
		"AtLeastOneOf": s.AtLeastOneOf, "RequiredWith": s.RequiredWith} {
		if len(v) > 0 {
			f[name] = strings.Join(v, ",")
		}
	}
	if s.ConfigMode != schema.SchemaConfigModeAuto {
		f["ConfigMode"] = fmt.Sprint(s.ConfigMode)
	}
	f["DiffSuppressFunc"] = funcName(s.DiffSuppressFunc)
	f["StateFunc"] = funcName(s.StateFunc)
	if s.ValidateFunc != nil || s.ValidateDiagFunc != nil {
		var takes []string
		for _, v := range samples {
			var value any = v
			if s.Type == schema.TypeInt {
				var n int
				if _, err := fmt.Sscanf(v, "%d", &n); err != nil || fmt.Sprint(n) != v {
					continue
				}
				value = n
			}
			if validates(s, value) {
				takes = append(takes, v)
			}
		}
		f["Validation"] = strings.Join(takes, " ")
	}
	switch e := s.Elem.(type) {
	case *schema.Schema:
		for name, v := range describeSchema(e, samples) {
			if v != "" {
				f["Elem."+name] = v
			}
		}
	case *schema.Resource:
		f["Elem"] = "a block" // its attributes are next to it (describeResource)
	}
	// Every other field, also one that a later SDK has.
	all := reflect.ValueOf(*s)
	for i := range all.NumField() {
		if name, v := all.Type().Field(i).Name, all.Field(i); !v.IsZero() && !slices.Contains(described, name) {
			f[name] = fmt.Sprint(v)
			if v.Kind() == reflect.Func {
				f[name] = "a function"
			}
		}
	}
	maps.DeleteFunc(f, func(_, v string) bool { return v == "" })
	return f
}

// helperNames are the functions that are variables: their name in the binary
// (init.func7) changes with the code around them.
var helperNames = map[uintptr]string{}

func init() {
	for name, f := range map[string]any{
		"TimeEqual": routeros.TimeEqual, "TimeValueEqual": routeros.TimeValueEqual, "HexEqual": routeros.HexEqual,
		"BitsEqual": routeros.BitsEqual, "BytesEqual": routeros.BytesEqual, "MacAddressEqual": routeros.MacAddressEqual,
		"AlwaysPresentNotUserProvided": routeros.AlwaysPresentNotUserProvided,
	} {
		helperNames[reflect.ValueOf(f).Pointer()] = name
	}
}

func funcName(f any) string {
	v := reflect.ValueOf(f)
	if !v.IsValid() || v.IsNil() {
		return ""
	}
	if name := helperNames[v.Pointer()]; name != "" {
		return name
	}
	name := runtime.FuncForPC(v.Pointer()).Name()
	return regexp.MustCompile(`(\.func\d+)+$`).ReplaceAllString(name[strings.LastIndex(name, "/")+1:], "")
}

// schemaOfCmd prints the resources of this build of the provider. The sample
// values for the validations come from stdin.
func schemaOfCmd(resources string) error {
	var samples map[string][]string
	if err := json.NewDecoder(os.Stdin).Decode(&samples); err != nil {
		return err
	}
	out := map[string]map[string]schemaFields{}
	provider := routeros.Provider()
	for _, name := range strings.Split(resources, ",") {
		if r := provider.ResourcesMap[name]; r != nil {
			out[name] = describeResource(r, samples[name])
		}
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}

// validationSamples are values that show what a validation takes: the words
// and the ends of the ranges of the menu, the numbers next to them, and
// values of other kinds.
func (f *facts) validationSamples(menu string) []string {
	out := []string{"", "x", "a,b", "0", "1", "-1", "5s", "1m30s", "192.0.2.1", "2001:db8::1", "02:00:00:00:00:01", "yes", "none",
		"192.0.2.1/24", "192.0.2.0/24", "2001:db8::/64", "192.0.2.1-192.0.2.9", "02:00:00:00:00:01/FF:FF:FF:FF:FF:FF",
		"!x", "!1", "!192.0.2.1", "!192.0.2.0/24", "!02:00:00:00:00:01", "1-5", "1,5-9", "1.5", "0x1f", "100%"}
	for arg := range f.arguments(menu) {
		t, _ := f.typeOf(menu, arg)
		out = append(out, t.samples()...)
		for _, r := range t.Ints {
			for _, n := range []int64{r.Min - 1, r.Max + 1} {
				out = append(out, fmt.Sprint(n))
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// overlayFiles are the files that put a generated resource into the provider
// at root, in the place of the one written by hand: its function and its test
// data get another name, which nothing uses.
func (f *facts) overlayFiles(root string, all []*generated, tests bool) (map[string]string, error) {
	out := map[string]string{}
	read := func(path string) (string, error) {
		if s, ok := out[path]; ok {
			return s, nil
		}
		b, err := os.ReadFile(path)
		return string(b), err
	}
	files, err := filepath.Glob(filepath.Join(root, "routeros", "*.go"))
	if err != nil {
		return nil, err
	}
	replace := func(old, new string) error {
		for _, file := range files {
			s, err := read(file)
			if err != nil {
				return err
			}
			if strings.Contains(s, "\n"+old) {
				out[file] = strings.Replace(s, "\n"+old, "\n"+new, 1)
				return nil
			}
		}
		return nil
	}
	written, err := f.outputs(root, all, tests)
	if err != nil {
		return nil, err
	}
	generatedBefore := map[string]bool{}
	for path, src := range written {
		name := filepath.Base(path)
		if filepath.Dir(path) != "routeros" || strings.HasSuffix(name, "_test.go") && !tests {
			continue
		}
		// One that the generator wrote before is replaced as a file.
		if old, err := os.ReadFile(filepath.Join(root, path)); err == nil && strings.HasPrefix(string(old), generatedMark) {
			generatedBefore[name] = true
		} else {
			name = "zz_generated_" + name
		}
		out[filepath.Join(root, "routeros", name)] = src
	}
	for _, g := range all {
		if generatedBefore["resource_"+strings.TrimPrefix(g.own.Resource, "routeros_")+".go"] {
			continue
		}
		if err := replace("func "+g.own.function()+"(", "func byHand"+g.own.function()+"("); err != nil {
			return nil, err
		}
		if err := replace("var "+g.own.lifecycleName()+" ", "var byHand"+g.own.lifecycleName()+" "); err != nil {
			return nil, err
		}
		test := "TestAcc" + strings.TrimPrefix(g.own.lifecycleName(), "lifecycle") + "Test_basic("
		if err := replace("func "+test, "func byHand"+test); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// overlayCommand runs go with files in the place of those of the repository. One
// without a text is not there.
func overlayCommand(root, dir string, files map[string]string, stdin io.Reader, args ...string) ([]byte, error) {
	replace := map[string]string{}
	for i, path := range slices.Sorted(maps.Keys(files)) {
		if files[path] == "" {
			replace[path] = ""
			continue
		}
		tmp := filepath.Join(dir, fmt.Sprintf("%d_%s", i, filepath.Base(path)))
		if err := os.WriteFile(tmp, []byte(files[path]), 0o644); err != nil {
			return nil, err
		}
		replace[path] = tmp
	}
	b, err := json.Marshal(map[string]any{"Replace": replace})
	if err != nil {
		return nil, err
	}
	overlay := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(overlay, b, 0o644); err != nil {
		return nil, err
	}
	cmd := exec.Command("go", append([]string{args[0], "-overlay", overlay}, args[1:]...)...)
	cmd.Dir, cmd.Stdin = root, stdin
	cmd.Env = append(os.Environ(), "TF_ACC=") // never on a router
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("go %s: %w\n%s", args[0], err, stderr.String())
	}
	return out, nil
}

// difference is one field that a generated resource has otherwise.
type difference struct{ resource, attribute, field, byHand, generated string }

func (d difference) String() string {
	return fmt.Sprintf("%s %s %s: %q by hand, %q generated", d.resource, d.attribute, d.field, d.byHand, d.generated)
}

// compareGenerated compares the generated resources with those in routeros/.
// own are Go files of the own part, by name.
func (f *facts) compareGenerated(root, dir string, all []*generated, own map[string]string) ([]difference, error) {
	files, err := f.overlayFiles(root, all, false)
	if err != nil {
		return nil, err
	}
	for name, src := range own {
		files[filepath.Join(root, "routeros", "zz_"+name)] = src
	}
	samples := map[string][]string{}
	var names []string
	for _, g := range all {
		names = append(names, g.own.Resource)
		samples[g.own.Resource] = f.validationSamples(g.own.Menu)
	}
	// How the functions are written, on both sides.
	texts, err := functionTextsOf(filepath.Join(root, "routeros"), files, all, samples)
	if err != nil {
		return nil, err
	}
	in, err := json.Marshal(samples)
	if err != nil {
		return nil, err
	}
	b, err := overlayCommand(root, dir, files, bytes.NewReader(in), "run", "./tools/schema_changes", "-schema-of", strings.Join(names, ","))
	if err != nil {
		return nil, err
	}
	var generated map[string]map[string]schemaFields
	if err := json.Unmarshal(b, &generated); err != nil {
		return nil, err
	}
	var out []difference
	provider := routeros.Provider()
	for _, name := range names {
		if generated[name] == nil {
			return nil, fmt.Errorf("the provider with the generated files has no %s", name)
		}
		byHand := map[string]schemaFields{}
		if r := provider.ResourcesMap[name]; r != nil {
			byHand = describeResource(r, samples[name])
		}
		attributes := map[string]bool{}
		for a := range byHand {
			attributes[a] = true
		}
		for a := range generated[name] {
			attributes[a] = true
		}
		for _, a := range slices.Sorted(maps.Keys(attributes)) {
			old, new := byHand[a], generated[name][a]
			if len(old) > 0 && len(new) > 0 {
				old, new = withTexts(old, texts[name][0][a]), withTexts(new, texts[name][1][a])
			}
			fields := map[string]bool{}
			for k := range old {
				fields[k] = true
			}
			for k := range new {
				fields[k] = true
			}
			for _, k := range slices.Sorted(maps.Keys(fields)) {
				if old[k] != new[k] {
					out = append(out, difference{name, a, k, old[k], new[k]})
				}
			}
		}
	}
	return out, nil
}
