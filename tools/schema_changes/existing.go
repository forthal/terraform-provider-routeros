package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The source of the resources written by hand, as far as the command for existing
// resources (own_part.go) needs it: the schema that runs tells what an attribute
// is, and only the source tells how it is written.

// sources are the Go files of the provider, without the tests.
type sources struct {
	fset      *token.FileSet
	text      map[string]string // by file
	imports   map[string][]string
	functions map[string]*ast.FuncDecl
	constants map[string]string   // KeyVrf: vrf
	variables map[string]ast.Expr // Validation64k: validation.IntBetween(0, math.MaxUint16)
	resources map[string]string   // resource: function, from provider.go
	order     []string            // the resources in the order of provider.go
}

// loadSources reads the package in dir, with files in the place of those that it has (overlayFiles).
func loadSources(dir string, overlay ...map[string]string) (*sources, error) {
	s := &sources{fset: token.NewFileSet(), text: map[string]string{}, imports: map[string][]string{}, functions: map[string]*ast.FuncDecl{},
		constants: map[string]string{}, variables: map[string]ast.Expr{}, resources: map[string]string{}}
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		s.text[file] = string(b)
	}
	for _, files := range overlay {
		for file, text := range files {
			if filepath.Dir(file) == filepath.Clean(dir) {
				s.text[file] = text
			}
		}
	}
	for _, file := range slices.Sorted(maps.Keys(s.text)) {
		if strings.HasSuffix(file, "_test.go") || s.text[file] == "" {
			continue
		}
		parsed, err := parser.ParseFile(s.fset, file, s.text[file], parser.ParseComments)
		if err != nil {
			return nil, err
		}
		for _, i := range parsed.Imports {
			path, _ := strconv.Unquote(i.Path.Value)
			s.imports[file] = append(s.imports[file], path)
		}
		for _, d := range parsed.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					s.functions[d.Name.Name] = d
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					v, ok := spec.(*ast.ValueSpec)
					if !ok || len(v.Values) != len(v.Names) {
						continue
					}
					for i, name := range v.Names {
						if d.Tok == token.VAR {
							s.variables[name.Name] = v.Values[i]
							continue
						}
						if l, ok := v.Values[i].(*ast.BasicLit); ok && l.Kind == token.STRING {
							s.constants[name.Name], _ = strconv.Unquote(l.Value)
						}
					}
				}
			}
		}
	}
	if s.functions["Provider"] == nil {
		return nil, fmt.Errorf("no function Provider in %s", dir)
	}
	ast.Inspect(s.functions["Provider"], func(n ast.Node) bool {
		kv, ok := n.(*ast.KeyValueExpr)
		if !ok || s.source(kv.Key, nil) != "ResourcesMap" {
			return true
		}
		if list, ok := kv.Value.(*ast.CompositeLit); ok {
			for _, e := range list.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					name, _ := strconv.Unquote(s.source(kv.Key, nil))
					function := kv.Value
					if call, ok := function.(*ast.CallExpr); ok { // also with arguments: ResourceMoveItems(func…)
						function = call.Fun
					}
					s.resources[name] = s.source(function, nil)
					s.order = append(s.order, name)
				}
			}
		}
		return false
	})
	return s, nil
}

// source is the text of a node, with the local variables replaced by what they are.
func (s *sources) source(n ast.Node, locals map[string]string) string {
	from, to := s.fset.Position(n.Pos()), s.fset.Position(n.End())
	text := s.text[from.Filename][from.Offset:to.Offset]
	if len(locals) == 0 {
		return text
	}
	type place struct {
		at, end int
		with    string
	}
	var places []place
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr: // x.read is not the variable read
			ast.Inspect(n.X, func(ast.Node) bool { return true })
		case *ast.Ident:
			at := s.fset.Position(n.Pos()).Offset - from.Offset
			selected := at > 0 && text[at-1] == '.'
			if with, ok := locals[n.Name]; ok && !selected {
				places = append(places, place{at, at + len(n.Name), with})
			}
		}
		return true
	})
	for _, p := range slices.Backward(places) {
		text = text[:p.at] + p.with + text[p.end:]
	}
	return text
}

// handmade is a resource as its function has it.
type handmade struct {
	function string
	docs     string
	resource map[string]string            // the fields of schema.Resource
	fields   map[string]map[string]string // by attribute (export.filter_chain, too), where it is a literal
	whole    map[string]string            // by attribute, where it is an expression
	meta     []field
	wrap     string            // with _ in the place of the resource
	lifted   map[string]string // the functions inside, as functions of the package
	stops    []string          // what only a person can take apart
	imports  []string          // of the file
}

var reDocs = regexp.MustCompile(`https://(?:help|wiki)\.mikrotik\.com/[^\s"\x60)>]+`)

// liftedTypes are the types of the fields that can have a function in them.
var liftedTypes = map[string]string{
	"ValidateFunc": "schema.SchemaValidateFunc", "ValidateDiagFunc": "schema.SchemaValidateDiagFunc",
	"DiffSuppressFunc": "schema.SchemaDiffSuppressFunc", "StateFunc": "schema.SchemaStateFunc",
	"CustomizeDiff": "schema.CustomizeDiffFunc", "StateUpgraders": "[]schema.StateUpgrader",
	"CreateContext": "schema.CreateContextFunc", "ReadContext": "schema.ReadContextFunc",
	"UpdateContext": "schema.UpdateContextFunc", "DeleteContext": "schema.DeleteContextFunc",
	"Importer": "*schema.ResourceImporter", "Schema": "*schema.Schema",
}

// handmade reads the function of a resource. A form that it does not know is one
// of stops: the own part is then without it, and does not prove anything.
func (s *sources) handmade(function string) (*handmade, error) {
	d := s.functions[function]
	if d == nil {
		return nil, fmt.Errorf("no function %s", function)
	}
	h := &handmade{function: function, resource: map[string]string{}, fields: map[string]map[string]string{},
		whole: map[string]string{}, lifted: map[string]string{}}
	stop := func(format string, a ...any) { h.stops = append(h.stops, fmt.Sprintf(format, a...)) }
	file := s.fset.Position(d.Pos()).Filename
	h.imports = s.imports[file]
	h.docs = reDocs.FindString(s.source(d, nil))
	if d.Doc != nil {
		if url := reDocs.FindString(d.Doc.Text()); url != "" {
			h.docs = url
		}
	}
	if h.docs == "" {
		h.docs = reDocs.FindString(s.text[file])
	}

	prefix := strings.ToLower(function[:1]) + function[1:]
	locals := map[string]string{}
	// lift makes a function of the package of an expression with a function in it.
	lift := func(name, fieldName, text string) string {
		typ := liftedTypes[fieldName]
		if typ == "" {
			stop("a function inside %s", fieldName)
			return text
		}
		argument := ""
		if regexp.MustCompile(`\bresSchema\b`).MatchString(text) {
			argument = "resSchema"
		}
		h.lifted[name] = fmt.Sprintf("func %s(%s) %s {\nreturn %s\n}\n", name,
			strings.TrimSpace(argument+" "+map[bool]string{true: "map[string]*schema.Schema"}[argument != ""]), typ, text)
		return name + "(" + argument + ")"
	}
	expression := func(name, fieldName string, e ast.Expr) string {
		text := s.source(e, locals)
		inside := false
		ast.Inspect(e, func(n ast.Node) bool {
			_, function := n.(*ast.FuncLit)
			inside = inside || function
			return !inside
		})
		if inside || fieldName == "StateUpgraders" {
			return lift(name+fieldName, fieldName, text)
		}
		return text
	}
	var attributes func(block string, m *ast.CompositeLit)
	literal := func(e ast.Expr) *ast.CompositeLit { // of an attribute: {…}, or &schema.Schema{…}
		if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.AND {
			e = u.X
		}
		l, _ := e.(*ast.CompositeLit)
		return l
	}
	attribute := func(name string, l *ast.CompositeLit) {
		h.fields[name] = map[string]string{}
		for _, e := range l.Elts {
			kv := e.(*ast.KeyValueExpr)
			f := s.source(kv.Key, nil)
			h.fields[name][f] = expression(prefix+camel(strings.NewReplacer("_", "-", ".", "-").Replace(name)), f, kv.Value)
			if r := literal(kv.Value); f == "Elem" && r != nil && r.Type != nil && s.source(r.Type, nil) == "schema.Resource" {
				for _, e := range r.Elts {
					if kv, ok := e.(*ast.KeyValueExpr); ok && s.source(kv.Key, nil) == "Schema" {
						if m, ok := kv.Value.(*ast.CompositeLit); ok {
							attributes(name+".", m)
						}
					}
				}
			}
		}
	}
	attributes = func(block string, m *ast.CompositeLit) {
		for _, e := range m.Elts {
			kv := e.(*ast.KeyValueExpr)
			key := s.source(kv.Key, nil)
			if strings.HasPrefix(key, "Meta") {
				h.meta = append(h.meta, field{key, s.source(kv.Value, locals)})
				continue
			}
			name, err := strconv.Unquote(key)
			if err != nil {
				name = s.constants[key]
			}
			if l := literal(kv.Value); l != nil {
				attribute(block+name, l)
			} else {
				h.whole[block+name] = expression(prefix+camel(strings.ReplaceAll(block+name, "_", "-")), "Schema", kv.Value)
			}
		}
	}

	for _, statement := range d.Body.List {
		switch st := statement.(type) {
		case *ast.AssignStmt:
			left := s.source(st.Lhs[0], nil)
			m, isLiteral := st.Rhs[0].(*ast.CompositeLit)
			_, isFunction := st.Rhs[0].(*ast.FuncLit)
			switch {
			case len(st.Lhs) != 1:
				stop("a statement next to the schema")
			case isLiteral && left == "resSchema":
				attributes("", m)
			case strings.HasPrefix(left, "resSchema[Meta"):
				h.meta = append(h.meta, field{strings.TrimSuffix(strings.TrimPrefix(left, "resSchema["), "]"), s.source(st.Rhs[0], locals)})
			case st.Tok != token.DEFINE:
				stop("a statement next to the schema")
			case isFunction: // for several fields
				name := prefix + strings.ToUpper(left[:1]) + left[1:]
				typ, text := s.source(st.Rhs[0].(*ast.FuncLit).Type, nil), s.source(st.Rhs[0], locals)
				h.lifted[name] = fmt.Sprintf("func %s(resSchema map[string]*schema.Schema) %s {\nreturn %s\n}\n", name, typ, text)
				locals[left] = name + "(resSchema)"
				if !regexp.MustCompile(`\bresSchema\b`).MatchString(text) {
					h.lifted[name] = "func " + name + strings.TrimPrefix(text, "func") + "\n"
					locals[left] = name
				}
			default:
				locals[left] = s.source(st.Rhs[0], locals)
			}
		case *ast.ReturnStmt:
			e := st.Results[0]
			before, after := "", ""
			for {
				call, ok := e.(*ast.CallExpr)
				if !ok || len(call.Args) == 0 {
					break
				}
				before += s.source(call.Fun, nil) + "("
				rest := ""
				for _, a := range call.Args[1:] {
					rest += ", " + strings.Join(strings.Fields(s.source(a, locals)), " ")
				}
				after = rest + ")" + after
				e = call.Args[0]
			}
			l := literal(e)
			if l == nil {
				stop("the resource is not written in the return")
				continue
			}
			if before != "" {
				h.wrap = before + "_" + after
			}
			for _, e := range l.Elts {
				kv := e.(*ast.KeyValueExpr)
				f := s.source(kv.Key, nil)
				h.resource[f] = expression(prefix, f, kv.Value)
			}
			if h.resource["Schema"] != "resSchema" {
				stop("the schema is not in resSchema")
			}
		case *ast.DeclStmt: // var x = value
			spec, ok := st.Decl.(*ast.GenDecl).Specs[0].(*ast.ValueSpec)
			if !ok || len(spec.Names) != 1 || len(spec.Values) != 1 {
				stop("a statement next to the schema")
				continue
			}
			locals[spec.Names[0].Name] = s.source(spec.Values[0], locals)
		default:
			stop("a statement next to the schema")
		}
	}
	return h, nil
}
