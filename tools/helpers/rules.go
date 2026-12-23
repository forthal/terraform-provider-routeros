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
		"where the argument takes words too, or ValidationDurationBetween for a range",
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
		"ListElemFunc(validate), TextListElem() for free text or SecretListElem()",
		[]string{"ListElem", "ListElemFunc", "TextListElem", "SecretListElem"}}
	ownCompare   = &rule{"own-compare", "", []string{"TimeEqual", "BitsEqual", "BytesEqual", "MacAddressEqual"}}
	ownValidator = &rule{"own-validator", "", []string{"ValidationDurationBetween", "ValidationDurationAtLeast",
		"validateMac"}}
	sharedField = &rule{"shared-field", "", []string{"PropCommentRw", "PropDisabledRw", "PropEnabled", "PropName",
		"PropDynamicRo", "PropInvalidRo", "PropRunningRo", "PropInactiveRo", "PropMacAddressRw", "PropVlanIdRw"}}

	rules = []*rule{timeRegexp, macRegexp, numberRegexp, macValidator, portRange, secretLen, notUserProvided, listElem,
		ownCompare, ownValidator, sharedField}
)

// What a function written into a schema calls, and the helper that does the
// same.
var (
	comparisons = map[string]string{
		"ParseDuration": "TimeEqual", "ParseBitValues": "BitsEqual", "ParseByteValues": "BytesEqual",
		"ParseMAC": "MacAddressEqual", "normalizeMac": "MacAddressEqual",
	}
	validators = map[string]string{
		"ParseDuration": "ValidationDurationBetween or ValidationDurationAtLeast", "ParseMAC": "validateMac",
	}
)

// regexpRule tells what a regular expression of a validator is for from the
// values it takes, not from how it is written.
func regexpRule(re *regexp.Regexp) *rule {
	all := func(values ...string) bool {
		return !slices.ContainsFunc(values, func(v string) bool { return !re.MatchString(v) })
	}
	none := func(values ...string) bool { return !slices.ContainsFunc(values, re.MatchString) }
	switch {
	case !none("hello", "ff", "zz", "10x"):
		return nil // any text, or hexadecimal digits
	case all("10s", "1m30s"):
		return timeRegexp
	case all("02:00:00:00:00:01") && none("02:00:00:00:00", "02:00:00:00:00:zz"):
		return macRegexp
	// Not a range (1-5), a list, an address or a version.
	case all("7", "42") && none("10s", "1-5", "1,2", "1.5", "1/2", "192.0.2.1", "1:2"):
		return numberRegexp
	}
	return nil
}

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

// function checks a function written into the field of a schema, also as an
// argument of another function there.
func (v visitor) function(field string, value ast.Expr) {
	r, helpers := ownCompare, comparisons
	if field != "DiffSuppressFunc" {
		r, helpers = ownValidator, validators
	}
	ast.Inspect(value, func(n ast.Node) bool {
		f, ok := n.(*ast.FuncLit)
		if !ok {
			return true
		}
		leftOut, helper := false, ""
		ast.Inspect(f.Body, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				name := selector(c.Fun)
				name = name[strings.LastIndex(name, ".")+1:]
				leftOut = leftOut || name == "AlwaysPresentNotUserProvided" || v.readsOwnConfig(f, c)
				if h := helpers[name]; h != "" {
					helper = h
				}
			}
			return true
		})
		switch {
		case helper != "":
			v.report(f, r, "a "+field+" that does what a helper does: use "+helper)
		case leftOut && field == "DiffSuppressFunc":
			v.report(f, notUserProvided, "")
		}
		return false
	})
}

// readsOwnConfig tells that c is d.GetRawConfig().GetAttr(k) in f, or the same
// with the name of the attribute. A look at another attribute is no copy of a
// helper.
func (v visitor) readsOwnConfig(f *ast.FuncLit, c *ast.CallExpr) bool {
	s, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || s.Sel.Name != "GetAttr" || len(c.Args) != 1 || !strings.HasSuffix(source(s.X), ".GetRawConfig()") {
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
		v.report(n.Key, sharedField, "a common attribute written out: use "+helper)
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
	switch {
	case computed && (optional || required):
		return ""
	case computed:
		ro := map[string]string{"dynamic": "PropDynamicRo", "invalid": "PropInvalidRo", "running": "PropRunningRo",
			"inactive": "PropInactiveRo"}
		if kind == "schema.TypeBool" && !described {
			return ro[name]
		}
	case kind == "schema.TypeBool" && optional && name == "enabled":
		return "PropEnabled(description)"
	case kind == "schema.TypeBool" && optional && name == "disabled" && (!described || suppress == ""):
		return "PropDisabledRw"
	case kind == "schema.TypeString" && optional && name == "comment" && suppress == "" && validate == "":
		return "PropCommentRw"
	case kind == "schema.TypeString" && required && name == "name" && suppress == "" && validate == "":
		return "PropName(description)"
	case kind == "schema.TypeString" && (validate == "validation.IsMACAddress" || validate == "validateMac"):
		if required && (suppress == "MacAddressEqual" || suppress == "macEqual") {
			return "PropMacAddressRw(description, true)"
		}
		if optional && suppress == "NotUserProvidedOr(macEqual)" {
			return "PropMacAddressRw(description, false)"
		}
	case kind == "schema.TypeInt":
		if optional && kept && (name == "vlan_id" || validate == "validation.IntBetween(0, 4095)") {
			return "PropVlanIdRw(description, false)"
		}
		if required && suppress == "" && (name == "vlan_id" || validate == "validation.IntBetween(0, 4094)") {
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
