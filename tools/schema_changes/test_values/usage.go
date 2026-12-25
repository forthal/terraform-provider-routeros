package main

import (
	"bytes"
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	ctyjson "github.com/zclconf/go-cty/cty/json"

	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// resourceUsage is what the tests do with one resource.
type resourceUsage struct {
	Name, Path string
	OldNames   []string // other names of the same resource
	Test       string   // common, own, "own, only refused", or none
	Functions  string   // plain item, plain settings, plain rule, or special
	Special    []string // what is not plain
	Needs      []string // field=resource whose name or ID a test gives the field
	Fields     []*fieldUsage
}

// fieldUsage is one argument that a configuration can set.
type fieldUsage struct {
	Name, Type string
	Arg        string // the argument of RouterOS
	Required   bool
	Deprecated bool
	Values     []string // different ones, in steps that have to work
	Failing    []string // those only in steps that expect an error
	Changed    bool     // one test gives it one value and then another
	Removed    bool     // one test has it, and leaves it out later
	Written    bool     // a test writes it without Terraform
}

var (
	reMetadata = regexp.MustCompile(`^___\S+___$`)
	rePlain    = regexp.MustCompile(`^Default(System)?(Create|Read|Update|Delete)\(resSchema\)$`)
	reRule     = regexp.MustCompile(`^DefaultUpdateSkipPlaceBefore\(resSchema\)$`)
)

// usage reads the resources from the provider, how they are made from its
// code, and what the tests set from the captured configurations.
func usage(root string, c captured) ([]*resourceUsage, error) {
	src, err := readSource(root)
	if err != nil {
		return nil, err
	}
	provider := routeros.Provider()
	byName, byPath := map[string]*resourceUsage{}, map[string][]*resourceUsage{}
	var all []*resourceUsage
	for _, name := range slices.Sorted(maps.Keys(provider.ResourcesMap)) {
		if _, old := src.oldNames[name]; old {
			continue
		}
		res := provider.ResourcesMap[name]
		u := &resourceUsage{Name: name, Path: res.Schema[routeros.MetaResourcePath].Default.(string)}
		u.Functions, u.Special = src.functions(src.constructors[name], res)
		if src.lifecycles[name] {
			u.Test = "common"
		}
		u.Fields = fieldsOf(res.Schema, "")
		arg := argOf(res.Schema, u.Path)
		for _, f := range u.Fields {
			f.Arg = arg(f.Name)
		}
		all = append(all, u)
		byName[name] = u
		byPath[u.Path] = append(byPath[u.Path], u)
	}
	for old, name := range src.oldNames {
		u := byName[name]
		if u == nil {
			return nil, fmt.Errorf("%s is the old name of %s, which does not exist", old, name)
		}
		u.OldNames = append(u.OldNames, old)
		byName[old] = u
	}

	for _, run := range c.Runs {
		if err := countRun(byName, run); err != nil {
			return nil, fmt.Errorf("%s: %w", run.Test, err)
		}
	}
	for _, w := range c.Writes {
		for _, u := range byPath[w.Path] {
			for _, f := range u.Fields {
				if f.Arg == strings.TrimPrefix(w.Field, "!") && w.Value != "" {
					f.Written = true
				}
			}
		}
	}
	for _, u := range all {
		slices.Sort(u.OldNames)
		slices.Sort(u.Needs)
		if u.Test == "" {
			u.Test = "none"
			if slices.ContainsFunc(u.Fields, func(f *fieldUsage) bool { return len(f.Values) > 0 }) {
				u.Test = "own"
			} else if slices.ContainsFunc(u.Fields, func(f *fieldUsage) bool { return len(f.Failing) > 0 }) {
				u.Test = "own, only refused"
			}
		}
	}
	return all, nil
}

// fieldsOf are the arguments of a schema; the ones of a block have its name in front.
func fieldsOf(s map[string]*schema.Schema, prefix string) (fields []*fieldUsage) {
	for _, name := range slices.Sorted(maps.Keys(s)) {
		attr := s[name]
		if reMetadata.MatchString(name) || !attr.Required && !attr.Optional {
			continue
		}
		if block, ok := attr.Elem.(*schema.Resource); ok {
			if inner := fieldsOf(block.Schema, prefix+name+"."); len(inner) > 0 {
				fields = append(fields, inner...)
				continue
			}
		}
		fields = append(fields, &fieldUsage{Name: prefix + name, Type: strings.TrimPrefix(attr.Type.String(), "Type"),
			Required: attr.Required, Deprecated: attr.Deprecated != ""})
	}
	return fields
}

// reRenamed is one "attribute:argument" of MetaTransformSet.
var reRenamed = regexp.MustCompile(`"([^"]+?)\s*:\s*([^"]+?)"`)

// argOf returns the argument of RouterOS for an attribute.
func argOf(s map[string]*schema.Schema, path string) func(attribute string) string {
	names := map[string]string{}
	if t, ok := s[routeros.MetaTransformSet]; ok {
		for _, m := range reRenamed.FindAllStringSubmatch(t.Default.(string), -1) {
			names[m[1]] = m[2]
		}
	}
	maps.Copy(names, routeros.AttributeDrift("7.25.3", path))
	return func(attribute string) string {
		if n, ok := names[attribute]; ok {
			attribute = n
		}
		return routeros.SnakeToKebab(attribute)
	}
}

// countRun adds what one test sets.
func countRun(resources map[string]*resourceUsage, run testRun) error {
	last := map[string]map[string]string{} // the values by the address of the resource, from the step before
	for i, step := range run.Steps {
		if step.Import && step.Config == "" || step.Config == "" {
			continue
		}
		file, diags := hclsyntax.ParseConfig([]byte(step.Config), run.Test, hcl.InitialPos)
		if diags.HasErrors() {
			if step.Fails {
				continue
			}
			return fmt.Errorf("step %d: %w", i+1, diags)
		}
		for _, block := range file.Body.(*hclsyntax.Body).Blocks {
			if block.Type != "resource" || len(block.Labels) != 2 {
				continue
			}
			u := resources[block.Labels[0]]
			if u == nil {
				continue // Of another provider, or one that does not exist: the step expects that.
			}
			values := map[string]string{}
			readBody(values, "", block.Body, step.Config)
			if !step.Fails {
				readNeeds(u, "", block.Body)
			}
			address := strings.Join(block.Labels, ".")
			for _, f := range u.Fields {
				v, set := values[f.Name]
				if step.Fails {
					if set && !slices.Contains(f.Failing, v) {
						f.Failing = append(f.Failing, v)
					}
					continue
				}
				before, was := last[address][f.Name]
				f.Changed = f.Changed || was && set && before != v
				f.Removed = f.Removed || was && !set
				if set && !slices.Contains(f.Values, v) {
					f.Values = append(f.Values, v)
				}
			}
			if !step.Fails {
				last[address] = values
			}
		}
	}
	return nil
}

// readBody reads the values of a block: what an expression without references
// is, and otherwise its text.
func readBody(values map[string]string, prefix string, body *hclsyntax.Body, src string) {
	for name, attr := range body.Attributes {
		r := attr.Expr.Range()
		text := src[r.Start.Byte:r.End.Byte]
		if v, diags := attr.Expr.Value(nil); !diags.HasErrors() && v.IsWhollyKnown() {
			if v.IsNull() {
				continue // As good as left out.
			}
			if b, err := ctyjson.Marshal(v, v.Type()); err == nil {
				text = string(b)
			}
		}
		values[prefix+name] = text
	}
	for _, block := range body.Blocks {
		readBody(values, prefix+block.Type+".", block.Body, src)
	}
}

// readNeeds notes the other resources that the fields of a block refer to.
func readNeeds(u *resourceUsage, prefix string, body *hclsyntax.Body) {
	for name, attr := range body.Attributes {
		for _, v := range attr.Expr.Variables() {
			if need := prefix + name + "=" + v.RootName(); strings.HasPrefix(v.RootName(), "routeros_") && !slices.Contains(u.Needs, need) {
				u.Needs = append(u.Needs, need)
			}
		}
	}
	for _, block := range body.Blocks {
		readNeeds(u, prefix+block.Type+".", block.Body)
	}
}

// source is what the code says about the resources.
type source struct {
	fset         *token.FileSet
	funcs        map[string]*ast.FuncDecl
	constructors map[string]string // resource name to the function that makes it
	oldNames     map[string]string
	lifecycles   map[string]bool
}

func readSource(root string) (*source, error) {
	s := &source{fset: token.NewFileSet(), funcs: map[string]*ast.FuncDecl{}, constructors: map[string]string{},
		oldNames: map[string]string{}, lifecycles: map[string]bool{}}
	files, err := filepath.Glob(filepath.Join(root, "routeros", "*.go"))
	if err != nil {
		return nil, err
	}
	str := func(e ast.Expr) string {
		if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			v, _ := strconv.Unquote(lit.Value)
			return v
		}
		return ""
	}
	for _, file := range files {
		f, err := parser.ParseFile(s.fset, file, nil, 0)
		if err != nil {
			return nil, err
		}
		test := strings.HasSuffix(file, "_test.go")
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && !test {
				s.funcs[fn.Name.Name] = fn
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.KeyValueExpr:
				if key, ok := n.Key.(*ast.Ident); ok && test && key.Name == "resource" && strings.HasSuffix(file, "_lifecycle_test.go") {
					s.lifecycles[str(n.Value)] = true
				}
				if call, ok := n.Value.(*ast.CallExpr); ok && filepath.Base(file) == "provider.go" {
					if fn, ok := call.Fun.(*ast.Ident); ok && strings.HasPrefix(str(n.Key), "routeros_") {
						s.constructors[str(n.Key)] = cmp.Or(s.constructors[str(n.Key)], fn.Name)
					}
				}
			case *ast.ValueSpec:
				if n.Names[0].Name != "oldResourceNames" {
					break
				}
				for _, e := range n.Values[0].(*ast.CompositeLit).Elts {
					kv := e.(*ast.KeyValueExpr)
					s.oldNames[str(kv.Key)] = str(kv.Value)
				}
			}
			return true
		})
	}
	if len(s.oldNames) == 0 || len(s.lifecycles) == 0 || len(s.constructors) == 0 {
		return nil, fmt.Errorf("no resources in %s", root)
	}
	return s, nil
}

// functions tells whether a resource has only the functions that most have,
// and what it has instead. The provider wraps the functions of every resource
// with a secret itself (keepHiddenSecrets), so that the code has to say it.
func (s *source) functions(constructor string, res *schema.Resource) (kind string, special []string) {
	fn := s.funcs[constructor]
	if fn == nil {
		return "special", []string{"no function " + constructor}
	}
	text := func(n ast.Node) string {
		var b bytes.Buffer
		_ = printer.Fprint(&b, s.fset, n)
		return strings.Join(strings.Fields(b.String()), " ")
	}
	settings, rule := false, false
	ast.Inspect(fn, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if name := text(call.Fun); name == "aroundCalls" || strings.HasPrefix(name, "upgradeStringsTo") {
				special = append(special, name)
			}
		}
		kv, ok := n.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		key, _ := kv.Key.(*ast.Ident)
		if key == nil {
			return true
		}
		switch key.Name {
		case "CreateContext", "ReadContext", "UpdateContext", "DeleteContext":
			switch v := text(kv.Value); {
			case rePlain.MatchString(v):
				settings = settings || strings.HasPrefix(v, "DefaultSystem")
			case reRule.MatchString(v):
				rule = true
			default:
				if _, ok := kv.Value.(*ast.FuncLit); ok {
					v = "own function"
				}
				special = append(special, strings.TrimSuffix(key.Name, "Context")+": "+v)
			}
		case "CustomizeDiff":
			special = append(special, "CustomizeDiff")
		case "Timeouts":
			special = append(special, "Timeouts")
		}
		return true
	})
	own := slices.ContainsFunc(special, func(v string) bool { return !strings.HasPrefix(v, "upgradeStringsTo") })
	if len(res.StateUpgraders) > 0 {
		special = append(special, "StateUpgraders")
	}
	slices.Sort(special)
	special = slices.Compact(special)
	switch {
	case own:
		return "special", special
	case rule:
		return "plain rule", special
	case settings:
		return "plain settings", special
	}
	return "plain item", special
}

func writeFields(w io.Writer, all []*resourceUsage) {
	_, _ = fmt.Fprintln(w, "resource\tpath\ttest\tfunctions\tfield\ttype\trequired\tdeprecated\tvalues\tchanged\tremoved\twritten\tfailing\texamples")
	for _, u := range all {
		for _, f := range u.Fields {
			examples := strings.Join(f.Values[:min(len(f.Values), 4)], " | ")
			_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%v\t%v\t%d\t%v\t%v\t%v\t%d\t%s\n", u.Name, u.Path, u.Test, u.Functions, f.Name, f.Type,
				f.Required, f.Deprecated, len(f.Values), f.Changed, f.Removed, f.Written, len(f.Failing), strings.Join(strings.Fields(examples), " "))
		}
	}
}

// writeResources writes a table in Markdown.
func writeResources(w io.Writer, all []*resourceUsage) {
	_, _ = fmt.Fprintln(w, "| Resource | Menu | Test | Functions | Not plain | Fields | Never set | One value |")
	_, _ = fmt.Fprintln(w, "|---|---|---|---|---|---|---|---|")
	for _, u := range all {
		var never, one []string
		n := 0
		for _, f := range u.Fields {
			if f.Deprecated {
				continue
			}
			n++
			switch len(f.Values) {
			case 0:
				never = append(never, "`"+f.Name+"`")
			case 1:
				one = append(one, "`"+f.Name+"`")
			}
		}
		count := func(names []string) string {
			if len(names) == 0 {
				return "–"
			}
			return fmt.Sprintf("%d: %s", len(names), strings.Join(names, ", "))
		}
		_, _ = fmt.Fprintf(w, "| `%s` | `%s` | %s | %s | %s | %d | %s | %s |\n", strings.TrimPrefix(u.Name, "routeros_"), u.Path, u.Test,
			u.Functions, strings.ReplaceAll(strings.Join(u.Special, "; "), "|", "\\|"), n, count(never), count(one))
	}
}

// writeNeeds writes what other resources the tests of each one use.
func writeNeeds(w io.Writer, all []*resourceUsage) {
	_, _ = fmt.Fprintln(w, "resource\tfield\tneeds")
	for _, u := range all {
		for _, n := range u.Needs {
			field, resource, _ := strings.Cut(n, "=")
			_, _ = fmt.Fprintf(w, "%s\t%s\t%s\n", u.Name, field, resource)
		}
	}
}
