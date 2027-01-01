package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The part of the comparison that a schema that runs cannot answer: a function in
// it is only a pointer. Samples show whether two validations take the same values,
// but only for these values, so the comparison looks at how the functions are
// written, too. A shared attribute and a shared validation stand for their text.

// functionFields are the fields that hold a function, by their name in the
// comparison: Validation is one of two in the schema.
var functionFields = map[string]string{
	"ValidateFunc": "Validation", "ValidateDiagFunc": "Validation", "DiffSuppressFunc": "DiffSuppressFunc",
	"StateFunc": "StateFunc", "DefaultFunc": "DefaultFunc", "Set": "Set", "Elem": "Elem",
}

// sourceText is in the name of a field that is compared as it is written.
const sourceText = ".source"

// functionTexts are the functions of each attribute of a resource, and those of
// the resource itself (""), as they are written.
func (s *sources) functionTexts(h *handmade) map[string]schemaFields {
	out := map[string]schemaFields{"": {}}
	for name, src := range h.lifted { // next to the functions of the package, as in the generated resource
		if s.functions[name] != nil {
			continue
		}
		file := "lifted/" + name
		s.text[file] = "package routeros\n" + src
		if parsed, err := parser.ParseFile(s.fset, file, s.text[file], 0); err == nil {
			s.functions[name], _ = parsed.Decls[0].(*ast.FuncDecl)
		}
	}
	for name, text := range h.resource {
		if name != "Description" && name != "Schema" {
			out[""][name+sourceText] = s.canonical(text)
		}
	}
	for name, fields := range h.fields {
		out[name] = s.textsOf(fields)
	}
	for name, whole := range h.whole {
		fields, ok := s.sharedFields(oneLine(whole))
		if !ok {
			out[name] = schemaFields{"Schema" + sourceText: s.canonical(whole)}
			continue
		}
		out[name] = s.textsOf(fields)
	}
	return out
}

func (s *sources) textsOf(fields map[string]string) schemaFields {
	out := schemaFields{}
	for name, text := range fields {
		as, ok := functionFields[name]
		if !ok || strings.Contains(text, "schema.Resource{") { // the attributes of a block are next to it
			continue
		}
		out[as+sourceText] = s.canonical(text)
	}
	return out
}

// sharedFields are the fields of an attribute that is written once for all
// resources: PropVrfRw, or PropName("…").
func (s *sources) sharedFields(whole string) (map[string]string, bool) {
	name, _, call := strings.Cut(whole, "(")
	e := s.variables[name]
	if f := s.functions[name]; call && f != nil && len(f.Body.List) == 1 {
		if r, ok := f.Body.List[0].(*ast.ReturnStmt); ok && len(r.Results) == 1 {
			e = r.Results[0]
		}
	} else if call {
		return nil, false
	}
	if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.AND {
		e = u.X
	}
	l, ok := e.(*ast.CompositeLit)
	if !ok || l.Type == nil || s.source(l.Type, nil) != "schema.Schema" {
		return nil, false
	}
	fields := map[string]string{}
	for _, e := range l.Elts {
		kv, ok := e.(*ast.KeyValueExpr)
		if !ok {
			return nil, false
		}
		text := s.source(kv.Value, nil)
		if call { // with what it takes from the call
			text += s.given(name, whole, kv.Value)
		}
		fields[s.source(kv.Key, nil)] = text
	}
	return fields, true
}

// fieldsIn are the fields of the first schema that an expression leads to, as they are written there: also in a function of
// several lines, where sharedFields cannot tell what comes out.
func (s *sources) fieldsIn(expression string) map[string]string {
	e, err := parser.ParseExpr(expression)
	if err != nil {
		return nil
	}
	fields, seen := map[string]string{}, map[string]bool{}
	var follow func(ast.Node) bool
	follow = func(n ast.Node) bool {
		if len(fields) > 0 {
			return false
		}
		switch x := n.(type) {
		case *ast.CompositeLit:
			if x.Type == nil || s.source(x.Type, nil) != "schema.Schema" {
				return true
			}
			for _, e := range x.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					fields[s.source(kv.Key, nil)] = s.source(kv.Value, nil)
				}
			}
			return false
		case *ast.Ident:
			if seen[x.Name] {
				return true
			}
			seen[x.Name] = true
			if f := s.functions[x.Name]; f != nil && f.Body != nil {
				ast.Inspect(f.Body, follow)
			}
			if v := s.variables[x.Name]; v != nil {
				ast.Inspect(v, follow)
			}
		}
		return true
	}
	ast.Inspect(e, follow)
	return fields
}

// given are the arguments of a call that an expression in the function uses.
func (s *sources) given(function, call string, e ast.Expr) string {
	parsed, err := parser.ParseExpr(call)
	if err != nil {
		return " of " + call
	}
	arguments := map[string]string{}
	for i, p := range s.functions[function].Type.Params.List {
		for _, n := range p.Names {
			last := i + 1
			if _, several := p.Type.(*ast.Ellipsis); several {
				last = len(parsed.(*ast.CallExpr).Args)
			}
			for _, a := range parsed.(*ast.CallExpr).Args[min(i, last):last] {
				if arguments[n.Name] != "" {
					arguments[n.Name] += ", "
				}
				arguments[n.Name] += call[a.Pos()-1 : a.End()-1]
			}
		}
	}
	used := map[string]bool{}
	ast.Inspect(e, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && arguments[id.Name] != "" {
			used[id.Name] = true
		}
		return true
	})
	out := ""
	for _, name := range slices.Sorted(maps.Keys(used)) {
		out += " " + name + ": " + arguments[name]
	}
	return out
}

var (
	reTextList  = regexp.MustCompile(`"(?:[^"\\]|\\.)*"(?:, "(?:[^"\\]|\\.)*")+`)
	reTextInGo  = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)
	reToDiag    = regexp.MustCompile(`^validation\.ToDiagFunc\((.*)\)$`)
	reFirstWord = regexp.MustCompile(`^\w+$`)
)

// canonical is an expression in one form: words in a list in alphabetical order,
// as they mean the same in any, and a shared validation as what it is.
func (s *sources) canonical(text string) string {
	text = oneLine(text)
	for range 4 {
		if m := reToDiag.FindStringSubmatch(text); m != nil {
			text = m[1]
		}
		e := s.variables[text]
		if !reFirstWord.MatchString(text) || e == nil {
			break
		}
		if _, ok := e.(*ast.CallExpr); !ok { // a function of its own: its name says which
			break
		}
		text = oneLine(s.source(e, nil))
	}
	text = strings.Join(strings.Fields(text), " ") // a function in it, too: gofmt puts it elsewhere
	return reTextList.ReplaceAllStringFunc(text, func(list string) string {
		words := uniqueSorted(reTextInGo.FindAllString(list, -1))
		return strings.Join(words, ", ")
	})
}

// wordsOf are the texts in the validations of a resource, as samples.
func (h *handmade) wordsOf() []string {
	var out []string
	for _, fields := range h.fields {
		for name, text := range fields {
			if functionFields[name] != "Validation" && name != "Elem" {
				continue
			}
			for _, quoted := range reTextInGo.FindAllString(text, -1) {
				if word, err := strconv.Unquote(quoted); err == nil {
					out = append(out, word)
				}
			}
			for _, n := range regexp.MustCompile(`\b\d+\b`).FindAllString(text, -1) {
				if n, err := strconv.Atoi(n); err == nil {
					for _, n := range []int{n - 1, n, n + 1} {
						out = append(out, strconv.Itoa(n))
					}
				}
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// functionTextsOf are the texts of the resources by hand, and of the generated ones
// in files. It adds the words of the validations by hand to the samples.
func functionTextsOf(dir string, files map[string]string, all []*generated, samples map[string][]string) (map[string][2]map[string]schemaFields, error) {
	byHand, err := loadSources(dir)
	if err != nil {
		return nil, err
	}
	made, err := loadSources(dir, files)
	if err != nil {
		return nil, err
	}
	out := map[string][2]map[string]schemaFields{}
	for _, g := range all {
		name := g.own.Resource
		var texts [2]map[string]schemaFields
		for i, s := range []*sources{byHand, made} {
			if i == 0 && s.functions[g.own.function()] == nil {
				continue // a new resource
			}
			h, err := s.handmade(g.own.function())
			if err != nil {
				return nil, err
			}
			if i == 0 {
				samples[name] = uniqueSorted(append(samples[name], h.wordsOf()...))
			}
			texts[i] = s.functionTexts(h)
		}
		out[name] = texts
	}
	return out, nil
}

// withTexts are the fields of the schema with those of the source.
func withTexts(fields, texts schemaFields) schemaFields {
	out := maps.Clone(fields)
	maps.Copy(out, texts)
	return out
}
