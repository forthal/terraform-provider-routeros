package main

import (
	"go/ast"
	"go/token"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A rule names what not to write and the helpers to use instead. It has to be
// right about the code it reports: one that reports correct code goes out.
type rule struct {
	name    string
	message string
	helpers []string // of the package routeros, named in the message
}

var (
	timeRegexp = &rule{"time-regexp", "a regular expression for a time: use ValidationTime, ValidationTimeOr(words...) " +
		"where the argument takes words too, or ValidationDurationBetween for a time between two limits",
		[]string{"ValidationTime", "ValidationTimeOr", "ValidationDurationBetween"}}
	macRegexp = &rule{"mac-regexp", "a regular expression for a MAC address: use validateMac, or ValidationMacAddress " +
		"for a matcher that takes \"!\"", []string{"validateMac", "ValidationMacAddress"}}
	numberRegexp = &rule{"number-regexp", "a regular expression for a number: use ValidationNumber(min, max, words...), " +
		"or ValidationWholeNumber where a unit (10k) is refused, and compare with HexEqual",
		[]string{"ValidationNumber", "ValidationWholeNumber", "HexEqual"}}
	macValidator = &rule{"mac-validator", "validation.IsMACAddress takes addresses of 8 and 20 bytes, which RouterOS " +
		"refuses: use validateMac, or ValidationMacAddress for a matcher that takes \"!\"",
		[]string{"validateMac", "ValidationMacAddress"}}
	portRange = &rule{"port-range", "validation.IntBetween(0, 65535): use Validation64k", []string{"Validation64k"}}
	secretLen = &rule{"secret-length", "the message of validation.StringLenBetween shows the secret: use " +
		"ValidationSecretLen(min, max)", []string{"ValidationSecretLen"}}
	notUserProvided = &rule{"not-user-provided", "a function that looks for a value left out of the configuration: use " +
		"NotUserProvidedOr(compare), or leftOutOrUnset(word) for a word that RouterOS does not show; TimeEqual, " +
		"BitsEqual, BytesEqual and HexEqual do it themselves",
		[]string{"NotUserProvidedOr", "leftOutOrUnset", "TimeEqual", "BitsEqual", "BytesEqual", "HexEqual"}}
	listElem = &rule{"list-elem", "the element of a list of strings: use ListElem(), ListElem(words...), " +
		"ListElemFunc(validate), TextListElem() for free text or SecretListElem(); they refuse an element that is empty, " +
		"has a comma or a space around it, which RouterOS would read back as another list",
		[]string{"ListElem", "ListElemFunc", "TextListElem", "SecretListElem"}}
	ownCompare = &rule{"own-compare", "", []string{"TimeEqual", "TimeValueEqual", "BitsEqual", "BytesEqual",
		"MacAddressEqual", "NotUserProvidedOr"}}
	sharedField = &rule{"shared-field", "", []string{"PropCommentRw", "PropDisabledRw", "PropEnabled", "PropName",
		"PropDynamicRo", "PropInvalidRo", "PropRunningRo", "PropInactiveRo", "PropMacAddressRw", "PropVlanIdRw"}}

	rules = []*rule{timeRegexp, macRegexp, numberRegexp, macValidator, portRange, secretLen, notUserProvided, listElem,
		ownCompare, sharedField}
)

// What a value is parsed with to compare it.
var parsers = map[string]string{
	"ParseDuration": "time", "ParseBitValues": "bits", "ParseByteValues": "bytes", "ParseMAC": "mac", "normalizeMac": "mac",
}

// ownCompareMessage names the helper that gives the same plan as a comparison
// of values of this kind, also for an attribute left out of the configuration.
func ownCompareMessage(kind string, leftOut bool) string {
	const keeps = ", which also keeps the router's value when the attribute is left out of the configuration"
	helper := ""
	switch {
	case kind == "bits":
		helper = "BitsEqual" + keeps
	case kind == "bytes":
		helper = "BytesEqual" + keeps
	case kind == "time" && leftOut:
		helper = "TimeEqual"
	case kind == "time":
		helper = "TimeValueEqual, which shows a change when the attribute is left out, as this does (a new attribute " +
			"takes TimeEqual, which keeps the router's value)"
	case leftOut:
		helper = "NotUserProvidedOr(MacAddressEqual)"
	default:
		helper = "MacAddressEqual"
	}
	return "a DiffSuppressFunc that does what a helper does: use " + helper
}

// regexpRule tells what a regular expression of a validator is for from the
// values it takes, not from how it is written. One that also takes a value
// that the helper refuses is not reported.
func regexpRule(re *regexp.Regexp) *rule {
	all := func(values ...string) bool {
		return !slices.ContainsFunc(values, func(v string) bool { return !re.MatchString(v) })
	}
	none := func(values ...string) bool { return !slices.ContainsFunc(values, re.MatchString) }
	switch {
	case !none(anyText...):
		return nil
	case all("10s", "1m30s") && none(notTimes...):
		return timeRegexp
	case all("02:00:00:00:00:01") && none(notMacs...):
		return macRegexp
	case all("7", "42") && none(notNumbers...):
		return numberRegexp
	}
	return nil
}

var (
	// Any text, or hexadecimal digits.
	anyText = []string{"hello", "ff", "zz", "10x"}
	// Ranges, pairs, a list, a negated and a negative time, a percentage and an
	// ID of RouterOS.
	notTimes = []string{"10s-1m", "10s..1m", "10s/10s", "10s:10s", "10s,10s", "!10s", "-10s", "10%", "*5"}
	// A part of an address, one with a mask, a list, an IP address, words and
	// an empty text: validateMac takes an address only.
	notMacs = []string{"02:00:00:00:00", "02:00:00:00:00:zz", "02:00:00:00:00:01/FF:FF:FF:FF:FF:FF",
		"02:00:00:00:00:01,02:00:00:00:00:02", "192.0.2.1", "auto", "none", "any", "*", ""}
	// A time, ranges, lists, a version, an address, pairs, a negative and a
	// negated number, a percentage and an ID of RouterOS.
	notNumbers = []string{"10s", "1-5", "5..10", "-5..5", "1,2", "1 2", "1.5", "192.0.2.1", "1/2", "1:2", "-5", "!5",
		"10%", "*5"}
)

// call checks a function call, wherever it is.
func (v visitor) call(n *ast.CallExpr) {
	switch selector(n.Fun) {
	case "validation.StringMatch":
		if len(n.Args) == 0 {
			return
		}
		if re := v.pkg.regexp(n.Args[0]); re != nil {
			if r := regexpRule(re); r != nil {
				v.report(n, r, "")
			}
		}
	case "validation.IntBetween":
		if len(n.Args) == 2 && number(n.Args[0]) == 0 && number(n.Args[1]) == math.MaxUint16 {
			v.report(n, portRange, "")
		}
	}
}

// function checks a function written into the field DiffSuppressFunc, also one
// inside of NotUserProvidedOr. In another function its parameters mean
// something else.
func (v visitor) function(value ast.Expr) {
	wrapped := false
	if c, ok := value.(*ast.CallExpr); ok && selector(c.Fun) == "NotUserProvidedOr" && len(c.Args) == 1 {
		value, wrapped = c.Args[0], true
	}
	f, ok := value.(*ast.FuncLit)
	if !ok {
		return
	}
	leftOut, kind := v.comparison(f)
	switch {
	case kind != "":
		v.report(f, ownCompare, ownCompareMessage(kind, leftOut || wrapped))
	case leftOut:
		v.report(f, notUserProvided, "")
	}
}

// comparison reads the body of a DiffSuppressFunc as "a || b || ...", one or
// more to a statement: leftOut tells that one of them is the attribute left out
// of the configuration, and kind which values the rest compares, when it does
// nothing else. A body it cannot read has neither.
func (v visitor) comparison(f *ast.FuncLit) (leftOut bool, kind string) {
	var rest []ast.Node
	certain := true // no statement before returned false
	or := func(e ast.Expr) {
		for _, o := range operands(e) {
			if v.leftOut(f, o) {
				leftOut = leftOut || certain
				if certain {
					continue
				}
			}
			rest = append(rest, o)
		}
	}
	for _, s := range f.Body.List {
		switch s := s.(type) {
		case *ast.AssignStmt, *ast.DeclStmt:
			rest = append(rest, s)
		case *ast.ReturnStmt:
			if len(s.Results) == 1 && source(s.Results[0]) != "false" {
				or(s.Results[0])
			}
		case *ast.IfStmt:
			result := ""
			if len(s.Body.List) == 1 && s.Else == nil && s.Init == nil {
				result = source(s.Body.List[0])
			}
			switch result {
			case "return true":
				or(s.Cond)
			case "return false":
				certain = false
				rest = append(rest, s)
			default:
				return leftOut, ""
			}
		default:
			return leftOut, ""
		}
	}
	return leftOut, compares(rest)
}

// compares is the kind of the values that the operands and statements compare
// with ==, or "" when they do anything else: call another function, look at
// the resource, or know a word or a number, also by a name.
func compares(rest []ast.Node) (kind string) {
	parsed := map[string]bool{} // the variables with a parsed value
	fromParser := func(e ast.Expr) (found bool) {
		ast.Inspect(e, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.Ident:
				found = found || parsed[n.Name]
			case *ast.CallExpr:
				found = found || parsers[called(n)] != ""
			}
			return !found
		})
		return found
	}
	equal := false
	for _, n := range rest {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if slices.ContainsFunc(n.Rhs, fromParser) {
				for _, name := range n.Lhs {
					parsed[source(name)] = true
				}
			}
		case *ast.IfStmt: // that returns false: for an error, or without a value
			for _, o := range operands(n.Cond) {
				b, ok := o.(*ast.BinaryExpr)
				if !ok || (b.Op != token.NEQ || source(b.Y) != "nil") && (b.Op != token.EQL || source(b.Y) != `""`) {
					return ""
				}
			}
		case ast.Expr:
			if source(n) == "old == new" {
				continue
			}
			// What is left of a || is one comparison, next to checks of an error.
			for _, o := range split(n, token.LAND) {
				b, ok := o.(*ast.BinaryExpr)
				if !ok || b.Op != token.EQL {
					return ""
				}
				if source(b.Y) == "nil" {
					continue
				}
				if !fromParser(b.X) || !fromParser(b.Y) {
					return ""
				}
				equal = true
			}
		}
	}
	plain := true
	for _, n := range rest {
		ast.Inspect(n, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				k := parsers[called(n)]
				switch {
				case k != "" && (kind == "" || kind == k):
					kind = k
					// TimeValueEqual reads a number without a unit as seconds.
					if k == "time" && len(n.Args) == 2 && source(n.Args[1]) != "time.Second" {
						plain = false
					}
				case !slices.Contains([]string{"String", "ToUpper", "ToLower"}, called(n)):
					plain = false
				}
			case *ast.BasicLit:
				plain = plain && text(n) == "" && n.Kind == token.STRING
			case *ast.BinaryExpr:
				plain = plain && slices.Contains([]token.Token{token.EQL, token.NEQ, token.LAND, token.LOR}, n.Op)
			case *ast.UnaryExpr, *ast.FuncLit, *ast.IndexExpr, *ast.SliceExpr:
				plain = false
			}
			return plain
		})
	}
	if !plain || !equal {
		return ""
	}
	return kind
}

// called is the name of the function that c calls, without its package.
func called(c *ast.CallExpr) string {
	name := selector(c.Fun)
	return name[strings.LastIndex(name, ".")+1:]
}

// operands are a, b and c of a || b || c.
func operands(e ast.Expr) []ast.Expr { return split(e, token.LOR) }

func split(e ast.Expr, op token.Token) []ast.Expr {
	switch b := e.(type) {
	case *ast.ParenExpr:
		return split(b.X, op)
	case *ast.BinaryExpr:
		if b.Op == op {
			return append(split(b.X, op), split(b.Y, op)...)
		}
	}
	return []ast.Expr{e}
}

// leftOut tells that e is true for an attribute left out of the configuration:
// AlwaysPresentNotUserProvided(k, old, new, d), or a look at the configuration
// for the attribute, also behind old != "" &&.
func (v visitor) leftOut(f *ast.FuncLit, e ast.Expr) bool {
	if b, ok := e.(*ast.BinaryExpr); ok && b.Op == token.LAND && source(b.X) == `old != ""` {
		e = b.Y
	}
	c, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	if selector(c.Fun) == "AlwaysPresentNotUserProvided" {
		return true
	}
	if s, ok := c.Fun.(*ast.SelectorExpr); ok && s.Sel.Name == "IsNull" {
		return v.readsOwnConfig(f, s.X)
	}
	return false
}

// readsOwnConfig tells that e is d.GetRawConfig().GetAttr(k) in f, or the same
// with the name of the attribute. A look at another attribute is no copy of a
// helper.
func (v visitor) readsOwnConfig(f *ast.FuncLit, e ast.Expr) bool {
	c, ok := e.(*ast.CallExpr)
	if !ok || len(c.Args) != 1 {
		return false
	}
	s, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || s.Sel.Name != "GetAttr" || !strings.HasSuffix(source(s.X), ".GetRawConfig()") {
		return false
	}
	switch arg := c.Args[0].(type) {
	case *ast.Ident:
		params := f.Type.Params.List
		return len(params) > 0 && len(params[0].Names) > 0 && params[0].Names[0].Name == arg.Name
	case *ast.BasicLit:
		return text(arg) == v.path[strings.LastIndex(v.path, ".")+1:]
	}
	return false
}

// attribute checks the schema of one attribute.
func (v visitor) attribute(n *ast.KeyValueExpr, name string) {
	f := fields(n.Value)
	kind := selector(f["Type"])
	if kind == "" {
		return
	}
	writable := has(f, "Optional") || has(f, "Required")
	if (kind == "schema.TypeList" || kind == "schema.TypeSet") && writable {
		elem := fields(f["Elem"])
		// ListElemFunc takes a ValidateFunc only.
		if selector(elem["Type"]) == "schema.TypeString" && only(elem, "Type", "ValidateFunc") {
			v.report(f["Elem"], listElem, "")
		}
	}
	if has(f, "Sensitive") && strings.HasPrefix(source(f["ValidateFunc"]), "validation.StringLenBetween(") {
		v.report(f["ValidateFunc"], secretLen, "")
	}
	// The fields of a data source and of a block are written out everywhere.
	if v.elem || strings.HasPrefix(v.file, "datasource_") {
		return
	}
	if helper := sharedFieldFor(name, kind, f); helper != "" {
		message := "a common attribute written out: use " + helper
		if (name == "disabled" || name == "enabled") && !has(f, "DiffSuppressFunc") {
			message += ". It changes the plan: left out, the attribute keeps the router's value (ADR-0003, decision 8), so " +
				"removing it from a configuration plans nothing"
		}
		v.report(n.Key, sharedField, message)
	}
}

// sharedFieldFor is the helper that gives the same attribute as the fields f,
// or "". An attribute that differs on purpose (a Default, ForceNew, a
// description of its own where the helper has none to pass) has none.
func sharedFieldFor(name, kind string, f map[string]ast.Expr) string {
	if !only(f, "Type", "Optional", "Required", "Computed", "Description", "ValidateFunc", "DiffSuppressFunc") {
		return ""
	}
	optional, required, computed := has(f, "Optional"), has(f, "Required"), has(f, "Computed")
	described, validate, suppress := has(f, "Description"), source(f["ValidateFunc"]), source(f["DiffSuppressFunc"])
	kept := suppress == "AlwaysPresentNotUserProvided"
	yesNo := kind == "schema.TypeBool" && (suppress == "" || kept)
	switch {
	case computed && (optional || required):
		return ""
	case computed:
		ro := map[string]string{"dynamic": "PropDynamicRo", "invalid": "PropInvalidRo", "running": "PropRunningRo",
			"inactive": "PropInactiveRo"}
		if kind == "schema.TypeBool" && !described {
			return ro[name]
		}
	case yesNo && optional && name == "enabled":
		return "PropEnabled(description)"
	case yesNo && optional && name == "disabled" && (!described || !kept):
		return "PropDisabledRw"
	case kind == "schema.TypeString" && optional && name == "comment" && suppress == "" && validate == "":
		return "PropCommentRw"
	case kind == "schema.TypeString" && required && name == "name" && suppress == "" && validate == "":
		return "PropName(description)"
	case kind == "schema.TypeString" && (validate == "validation.IsMACAddress" || validate == "validateMac"):
		if required && (suppress == "MacAddressEqual" || suppress == "macEqual") {
			return "PropMacAddressRw(description, true)"
		}
		if optional && (suppress == "NotUserProvidedOr(MacAddressEqual)" || suppress == "NotUserProvidedOr(macEqual)") {
			return "PropMacAddressRw(description, false)"
		}
	case kind == "schema.TypeInt":
		// Only the same range: many VLAN IDs start at 1 or end elsewhere.
		if optional && kept && validate == "validation.IntBetween(0, 4095)" {
			return "PropVlanIdRw(description, false)"
		}
		if required && suppress == "" && validate == "validation.IntBetween(0, 4094)" {
			return "PropVlanIdRw(description, true)"
		}
	}
	return ""
}

// number is the value of a whole number or of math.MaxUint16, or -1.
func number(e ast.Expr) int64 {
	if selector(e) == "math.MaxUint16" {
		return math.MaxUint16
	}
	if l, ok := e.(*ast.BasicLit); ok && l.Kind == token.INT {
		if n, err := strconv.ParseInt(l.Value, 0, 64); err == nil {
			return n
		}
	}
	return -1
}
