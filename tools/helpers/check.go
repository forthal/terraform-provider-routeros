package main

import (
	"bytes"
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A finding is a place where a rule matches. The line is left out of the list
// of known ones, so that a change above it does not matter.
type finding struct {
	rule, file, attribute string
	line                  int
	message               string
}

func (f finding) String() string {
	return fmt.Sprintf("%s/%s:%d: %s: %s (%s)", packageDir, f.file, f.line, f.attribute, f.message, f.rule)
}

// A problem is a wrong exception in the code.
type problem struct {
	file string
	line int
	text string
}

func (p problem) String() string {
	return fmt.Sprintf("%s/%s:%d: %s", packageDir, p.file, p.line, p.text)
}

// key is the problem without the line, which a change above it moves.
func (p problem) key() problem { return problem{file: p.file, text: p.text} }

// allowed is an exception in the code: //helpers:allow <rule> <reason>. At the
// end of a line it is for that line, on a line of its own for the next one.
type allowed struct {
	rule string
	line int // of the comment
	used bool
}

var (
	// The schemas of an older version of a resource never change.
	reOldSchema = regexp.MustCompile(`_v\d+\.go$`)
	reAllow     = regexp.MustCompile(`^//\s*helpers:allow\b\s*(\S*)\s*(.*)$`)
)

// pkg is what the checks need to know of the whole package.
type pkg struct {
	keys     map[string]string   // KeyName: "name"
	regexps  map[string]ast.Expr // reTime: the call of regexp.MustCompile
	findings []finding
	problems []problem
}

// readDir reads the Go files in dir, without the tests.
func readDir(dir string) (map[string][]byte, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for _, name := range names {
		if !isSource(name) {
			continue
		}
		if files[filepath.Base(name)], err = os.ReadFile(name); err != nil {
			return nil, err
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no Go files in %s", dir)
	}
	return files, nil
}

func isSource(name string) bool {
	return strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go")
}

// check checks the resources and data sources among files.
func check(files map[string][]byte) ([]finding, []problem, error) {
	p := &pkg{keys: map[string]string{}, regexps: map[string]ast.Expr{}}
	fset := token.NewFileSet()
	parsed := map[string]*ast.File{}
	for name, src := range files {
		f, err := parser.ParseFile(fset, name, src, parser.ParseComments)
		if err != nil {
			return nil, nil, err
		}
		parsed[name] = f
		p.declarations(f)
	}
	for name, f := range parsed {
		if !strings.HasPrefix(name, "resource_") && !strings.HasPrefix(name, "datasource_") || reOldSchema.MatchString(name) {
			continue
		}
		exceptions := p.exceptions(fset, name, files[name], f)
		for _, d := range f.Decls {
			ast.Walk(visitor{pkg: p, fset: fset, file: name, declaration: declared(d), exceptions: exceptions}, d)
		}
		for _, list := range exceptions {
			for _, a := range list {
				if !a.used {
					p.problems = append(p.problems, problem{name, a.line, "helpers:allow " + a.rule + " matches nothing here: remove it"})
				}
			}
		}
	}
	slices.SortFunc(p.findings, func(a, b finding) int {
		return cmp.Or(cmp.Compare(a.file, b.file), cmp.Compare(a.line, b.line), cmp.Compare(a.rule, b.rule))
	})
	slices.SortFunc(p.problems, func(a, b problem) int {
		return cmp.Or(cmp.Compare(a.file, b.file), cmp.Compare(a.line, b.line), cmp.Compare(a.text, b.text))
	})
	return p.findings, p.problems, nil
}

func (p *pkg) declarations(f *ast.File) {
	ast.Inspect(f, func(n ast.Node) bool {
		s, ok := n.(*ast.ValueSpec)
		if !ok || len(s.Names) != len(s.Values) {
			return true
		}
		for i, name := range s.Names {
			if l, ok := s.Values[i].(*ast.BasicLit); ok && strings.HasPrefix(name.Name, "Key") {
				p.keys[name.Name] = text(l)
			}
			if c, ok := s.Values[i].(*ast.CallExpr); ok && selector(c.Fun) == "regexp.MustCompile" {
				p.regexps[name.Name] = c
			}
		}
		return true
	})
}

// exceptions are the exceptions of a file by the line they are for.
func (p *pkg) exceptions(fset *token.FileSet, file string, src []byte, f *ast.File) map[int][]*allowed {
	res := map[int][]*allowed{}
	for _, group := range f.Comments {
		start := fset.Position(group.Pos())
		line := start.Line
		if before := src[start.Offset-(start.Column-1) : start.Offset]; len(bytes.TrimSpace(before)) == 0 {
			line = fset.Position(group.End()).Line + 1
		}
		for _, c := range group.List {
			m := reAllow.FindStringSubmatch(c.Text)
			if m == nil {
				continue
			}
			at := fset.Position(c.Pos()).Line
			known := slices.ContainsFunc(rules, func(r *rule) bool { return r.name == m[1] })
			if !known || m[2] == "" {
				p.problems = append(p.problems, problem{file, at, "write //helpers:allow <rule> <reason>, with a rule of " +
					"tools/helpers and the reason why its helper does not fit"})
				continue
			}
			res[line] = append(res[line], &allowed{rule: m[1], line: at})
		}
	}
	return res
}

// regexp is the regular expression of regexp.MustCompile("..."), or of a
// variable with one; nil when it is not a constant text.
func (p *pkg) regexp(e ast.Expr) *regexp.Regexp {
	if id, ok := e.(*ast.Ident); ok {
		e = p.regexps[id.Name]
	}
	c, ok := e.(*ast.CallExpr)
	if !ok || selector(c.Fun) != "regexp.MustCompile" || len(c.Args) != 1 {
		return nil
	}
	l, ok := c.Args[0].(*ast.BasicLit)
	if !ok {
		return nil
	}
	re, err := regexp.Compile(text(l))
	if err != nil {
		return nil
	}
	return re
}

// visitor walks a file and knows which attribute it is in.
type visitor struct {
	pkg         *pkg
	fset        *token.FileSet
	file        string
	declaration string // the function or variable around it
	path        string // the attribute, with the blocks around it: export.route_targets
	elem        bool   // inside of a block
	exceptions  map[int][]*allowed
}

func (v visitor) Visit(n ast.Node) ast.Visitor {
	switch n := n.(type) {
	case *ast.CallExpr:
		v.call(n)
	case *ast.SelectorExpr:
		if selector(n) == "validation.IsMACAddress" {
			v.report(n, macValidator, "")
		}
	case *ast.KeyValueExpr:
		if name := v.pkg.attributeName(n.Key); name != "" {
			v.path = strings.TrimPrefix(v.path+"."+name, ".")
			v.attribute(n, name)
			return v
		}
		switch selector(n.Key) {
		case "Elem":
			v.elem = true
		case "DiffSuppressFunc":
			v.function(n.Value)
		}
	}
	return v
}

func (v visitor) report(n ast.Node, r *rule, message string) {
	line := v.fset.Position(n.Pos()).Line
	for _, a := range v.exceptions[line] {
		if a.rule == r.name {
			a.used = true
			return
		}
	}
	if message == "" {
		message = r.message
	}
	attribute := v.path
	if attribute == "" {
		attribute = v.declaration
	}
	v.pkg.findings = append(v.pkg.findings, finding{r.name, v.file, attribute, line, message})
}

// attributeName is the name in "name": or KeyName:, or "".
func (p *pkg) attributeName(key ast.Expr) string {
	switch k := key.(type) {
	case *ast.BasicLit:
		if k.Kind == token.STRING {
			return text(k)
		}
	case *ast.Ident:
		return p.keys[k.Name]
	}
	return ""
}

func declared(d ast.Decl) string {
	switch d := d.(type) {
	case *ast.FuncDecl:
		return d.Name.Name
	case *ast.GenDecl:
		for _, s := range d.Specs {
			if s, ok := s.(*ast.ValueSpec); ok {
				return s.Names[0].Name
			}
		}
	}
	return "-"
}

// fields are the fields of schema.Schema{...}, with or without & and the type.
func fields(e ast.Expr) map[string]ast.Expr {
	if u, ok := e.(*ast.UnaryExpr); ok {
		e = u.X
	}
	c, ok := e.(*ast.CompositeLit)
	if !ok {
		return nil
	}
	res := map[string]ast.Expr{}
	for _, elt := range c.Elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			if id, ok := kv.Key.(*ast.Ident); ok {
				res[id.Name] = kv.Value
			}
		}
	}
	return res
}

func has(f map[string]ast.Expr, name string) bool {
	return f[name] != nil
}

// only tells that f has no other fields than names.
func only(f map[string]ast.Expr, names ...string) bool {
	for name := range f {
		if !slices.Contains(names, name) {
			return false
		}
	}
	return true
}

// selector is the text of name or package.name, or "".
func selector(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		if x := selector(e.X); x != "" {
			return x + "." + e.Sel.Name
		}
		return e.Sel.Name
	}
	return ""
}

func source(e ast.Node) string {
	if e == nil {
		return ""
	}
	var b bytes.Buffer
	if err := printer.Fprint(&b, token.NewFileSet(), e); err != nil {
		return ""
	}
	return b.String()
}

func text(l *ast.BasicLit) string {
	s, err := strconv.Unquote(l.Value)
	if err != nil {
		return ""
	}
	return s
}
