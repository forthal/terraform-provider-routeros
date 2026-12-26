package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Nothing that is careful reaches a generated test: neither what the own part calls
// so nor the risky fields, and no item that is enabled takes in every interface. It is
// checked on what the test gets in the end, for each step, so that it does not matter
// where a value is from: the syntax, samples.txt, test.values, apart, from, spelled or
// before_import.

// stepValues are the values that attributes have in the steps of a test, in Go.
type stepValues map[string][]string

func (s stepValues) add(plan map[string]testPair) stepValues {
	for name, p := range plan {
		s[name] = slices.Clone(p.values[:])
	}
	return s
}

// disabled tells whether the item is disabled in every one of the steps. One where
// the attribute is left out has it enabled, and only a fixed one is in every step.
func (s stepValues) disabled() bool {
	return len(s["disabled"]) > 0 && !slices.ContainsFunc(s["disabled"], func(v string) bool { return v != "true" })
}

// safeSteps refuses the values that are not safe in these steps, and an enabled item
// where that is not safe.
func (o *ownPart) safeSteps(where string, steps stepValues) error {
	if rule, ok := o.safe()["disabled"]; ok && !rule.allows("no", false) && len(steps["disabled"]) == 0 {
		return errors.Join(o.safeValues(where, steps),
			fmt.Errorf("%s: %s: careful does not allow an item that is enabled, and nothing disables it: %s", o.Resource, where, rule.Why))
	}
	return o.safeValues(where, steps)
}

func (o *ownPart) safeValues(where string, steps stepValues) error {
	rules, disabled := o.safe(), steps.disabled()
	var errs []error
	fail := func(name, format string, a ...any) {
		errs = append(errs, fmt.Errorf("%s: %s: %s: "+format, append([]any{o.Resource, where, name}, a...)...))
	}
	for _, name := range slices.Sorted(maps.Keys(steps)) {
		for _, text := range steps[name] {
			values, err := writtenValues(name, text)
			if err != nil {
				if rulesOf(rules, name) || !disabled && strings.Contains(o.argOf(name), "interface") {
					fail(name, "%w", err)
				}
				continue
			}
			for _, v := range values {
				if !disabled && takesEveryInterface(o.argOf(v.name), v.value) {
					fail(name, "%s is only for an item that every step has disabled: %s", v.value, whyNotEvery)
				}
				rule, ok := rules[v.name]
				if !ok {
					rule, ok = rules[name]
				}
				if ok && !rule.allows(v.value, disabled) {
					state := ""
					if !disabled && rule.allows(v.value, true) {
						state = " while the item is enabled"
					}
					fail(name, "careful does not allow %s%s: %s", v.value, state, rule.Why)
				}
			}
		}
	}
	slices.SortFunc(errs, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	return errors.Join(slices.CompactFunc(errs, func(a, b error) bool { return a.Error() == b.Error() })...)
}

// rulesOf tells whether an attribute, or a field of it, is careful.
func rulesOf(rules map[string]ownCareful, name string) bool {
	for rule := range rules {
		if rule == name || strings.HasPrefix(rule, name+".") {
			return true
		}
	}
	return false
}

type written struct{ name, value string }

// reReference is an attribute of another resource, and nothing else: whoever reads
// the test sees where the value is from, and is of it.
var reReference = regexp.MustCompile(`^[a-z]\w*\.\w+(\[\d+\])?(\.\w+(\[\d+\])?)+$`)

// writtenValues are the values in a text in Go, as goValue writes them: each of a
// list, and each field of a block. An error is for one that nobody can check here.
func writtenValues(name, text string) ([]written, error) {
	e, err := parser.ParseExpr(text)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", text, err)
	}
	var walk func(name string, e ast.Expr) ([]written, error)
	literal := func(e ast.Expr) (string, bool) {
		b, ok := e.(*ast.BasicLit)
		if !ok {
			return "", false
		}
		if b.Kind == token.STRING {
			s, err := strconv.Unquote(b.Value)
			return s, err == nil
		}
		return b.Value, true
	}
	walk = func(name string, e ast.Expr) ([]written, error) {
		if v, ok := literal(e); ok {
			return []written{{name, v}}, nil
		}
		switch e := e.(type) {
		case *ast.Ident: // true, false
			return []written{{name, e.Name}}, nil
		case *ast.UnaryExpr:
			if v, ok := literal(e.X); ok && e.Op == token.SUB {
				return []written{{name, "-" + v}}, nil
			}
		case *ast.CompositeLit:
			kind := ""
			if id, ok := e.Type.(*ast.Ident); ok {
				kind = id.Name
			}
			if kind == "lookup" {
				return nil, errors.New("careful takes no lookup: nobody knows here what the function finds on the router")
			}
			var out []written
			if kind == "ref" && len(e.Elts) == 2 {
				from, _ := literal(e.Elts[0])
				is, _ := literal(e.Elts[1])
				for _, part := range strings.Split(strings.Trim(from, "[]"), ",") {
					if part = strings.TrimSpace(part); !reReference.MatchString(part) {
						return nil, fmt.Errorf("careful takes a ref only to an attribute of another resource, not %s", part)
					}
				}
				for _, v := range strings.Split(is, ",") {
					out = append(out, written{name, v})
				}
				return out, nil
			}
			for _, elt := range e.Elts {
				at := name
				if kv, ok := elt.(*ast.KeyValueExpr); ok {
					key, _ := literal(kv.Key)
					at, elt = name+"."+key, kv.Value
				}
				values, err := walk(at, elt)
				if err != nil {
					return nil, err
				}
				out = append(out, values...)
			}
			return out, nil
		}
		return nil, fmt.Errorf("careful: no value that can be checked: %s", text)
	}
	return walk(name, e)
}

// removalOther marks a value of removal that the syntax does not offer.
const removalOther = "value "

// removalWords are the words of removal that are no values.
var removalWords = []string{"depends", "empty", "hidden", "keep", "never", "old", "unknown", "unset"}

// checkRemoval refuses a word that says nothing, and a value that the syntax does not
// offer: a typo would be sent to the router as the value.
func (f *facts) checkRemoval(menu, arg, way string) error {
	if slices.Contains(removalWords, way) {
		return nil
	}
	v, other := strings.CutPrefix(way, removalOther)
	offered := f.offersValue(menu, arg, v)
	switch {
	case strings.TrimSpace(v) == "":
		return errors.New("removal: a value is missing")
	case other && (offered || slices.Contains(removalWords, v)):
		return fmt.Errorf("removal: %s: only %s", way, v)
	case !other && !offered:
		return fmt.Errorf("removal: %s: no such word, and the syntax does not offer the value; if RouterOS takes it: %q", v, removalOther+v)
	}
	return nil
}

// offersValue tells whether the syntax of a release has the value: a word, a number
// in the range, an address or a time.
func (f *facts) offersValue(menu, arg, v string) bool {
	number, isNumber := strconv.ParseInt(v, 10, 64)
	address, isAddress := netip.ParseAddr(v)
	for _, dump := range f.syntax {
		a, ok := dump.get(menu, arg)
		if !ok {
			continue
		}
		t, text := classify(arg, a), syntaxText(a)
		switch {
		case t.Bool && (v == "yes" || v == "no"),
			slices.Contains(t.Words, v),
			t.Time && regexp.MustCompile(`^(\d+(ms|[wdhms]))+$`).MatchString(v),
			isNumber == nil && slices.ContainsFunc(t.Ints, func(r intRange) bool { return r.Min <= number && number <= r.Max }),
			isAddress == nil && address.Is4() && strings.Contains(text, "A.B.C.D"),
			isAddress == nil && address.Is6() && strings.Contains(text, "IPv6"):
			return true
		}
	}
	return false
}
