package routeros

import (
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// The provider takes only the full words of RouterOS (ADR-0005). RouterOS
// completes the start of a word (no for none), also after a "!" and before a
// ":" (eq:64 for equal:64), and reads the full word back, so every plan would
// show a change.
//
// keywordTable has the words of the attributes that no other validation keeps
// from taking an abbreviation. It is generated from the syntax dumps of the
// supported releases (go run ./tools/schema_changes -keywords), and make
// schema-check fails for an attribute that takes one. Only the start of a word
// is refused, and no other value: the router says what is wrong with those, and
// a word that only a newer release has still passes.

// keywordSet is the words some attributes take, separated by "|".
type keywordSet struct {
	words      string
	numbers    bool     // see Keywords.Numbers
	attributes []string // "path attribute", with block.attribute and map.key
}

// Keywords is the words an attribute takes.
type Keywords struct {
	Words []string
	// Numbers is for words that start with a digit, of an attribute that takes
	// numbers, too: 80 is a number there, and no abbreviation of 802.2. Without
	// it a number is an abbreviation like any other (9 for 9-SIGKILL).
	Numbers bool
}

// AbbreviationMessage is in the message for an abbreviated word.
const AbbreviationMessage = "is an abbreviation"

// Abbreviated returns the words that v, or one value of the list v, is the
// start of, and that value. There are none for a full word and for any other
// value.
func (k Keywords) Abbreviated(v string) (value string, full []string) {
	if slices.Contains(k.Words, v) {
		return "", nil
	}
	if strings.Contains(v, ",") && !slices.ContainsFunc(k.Words, func(w string) bool { return strings.Contains(w, ",") }) {
		for _, item := range strings.Split(v, ",") {
			if value, full = k.Abbreviated(strings.TrimSpace(item)); len(full) > 0 {
				return value, full
			}
		}
		return "", nil
	}
	value = strings.TrimPrefix(v, "!")
	full = k.wordsFrom(value)
	if head, _, ok := strings.Cut(value, ":"); ok && len(full) == 0 {
		value, full = head, k.wordsFrom(head)
	}
	return value, full
}

func (k Keywords) wordsFrom(start string) (full []string) {
	if start == "" || slices.Contains(k.Words, start) {
		return nil
	}
	if _, ok := parseWholeNumber(start); k.Numbers && (ok || strings.EqualFold(start, "0x")) {
		return nil
	}
	for _, w := range k.Words {
		if strings.HasPrefix(w, start) {
			full = append(full, w)
		}
	}
	return full
}

// abbreviationError is the error for the value v of the attribute k, or nil.
func abbreviationError(keywords Keywords, v, k string) error {
	words := keywords.Words
	value, full := keywords.Abbreviated(v)
	if len(full) == 0 {
		return nil
	}
	const many = 20
	if len(words) <= many {
		return fmt.Errorf("%s: %q %s of %s, and the provider takes only full words: %s", k, value, AbbreviationMessage,
			quotedWords(full), quotedWords(words))
	}
	if len(full) > many {
		full = append(slices.Clone(full[:many]), "...")
	}
	return fmt.Errorf("%s: %q %s, and the provider takes only full words. The ones that start with it: %s", k, value,
		AbbreviationMessage, quotedWords(full))
}

func quotedWords(words []string) string {
	quoted := make([]string, len(words))
	for i, w := range words {
		quoted[i] = fmt.Sprintf("%q", w)
		if w == "..." {
			quoted[i] = w
		}
	}
	return strings.Join(quoted, ", ")
}

// addKeywordChecks has the attributes of keywordTable refuse an abbreviation,
// after the validation they have.
func addKeywordChecks(resources map[string]*schema.Resource) {
	attributes := map[string]map[string]Keywords{} // path: attribute: words
	for _, set := range keywordTable {
		words := Keywords{strings.Split(set.words, "|"), set.numbers}
		for _, a := range set.attributes {
			path, attr, _ := strings.Cut(a, " ")
			if attributes[path] == nil {
				attributes[path] = map[string]Keywords{}
			}
			attributes[path][attr] = words
		}
	}
	for _, r := range resources {
		path, ok := r.Schema[MetaResourcePath]
		if !ok {
			continue
		}
		byAttribute := map[string]map[string]Keywords{} // attribute: key, or "": words
		for name, words := range attributes[path.Default.(string)] {
			attr, key, _ := strings.Cut(name, ".")
			if byAttribute[attr] == nil {
				byAttribute[attr] = map[string]Keywords{}
			}
			byAttribute[attr][key] = words
		}
		for name, words := range byAttribute {
			if attr, ok := r.Schema[name]; ok { // else of another resource of the same path
				r.Schema[name] = withKeywords(attr, name, words)
			}
		}
	}
}

// withKeywords returns a copy of an attribute that refuses an abbreviation of
// words: those of "" for the attribute itself or the elements of a list, and
// those of a name for the attribute of a block or the key of a map. It is a
// copy because some resources share the schema of an attribute.
func withKeywords(attr *schema.Schema, name string, words map[string]Keywords) *schema.Schema {
	res := *attr
	switch elem := attr.Elem.(type) {
	case *schema.Resource:
		block := *elem
		block.Schema = make(map[string]*schema.Schema, len(elem.Schema))
		for sub, s := range elem.Schema {
			if w, ok := words[sub]; ok {
				s = withKeywords(s, sub, map[string]Keywords{"": w})
			}
			block.Schema[sub] = s
		}
		res.Elem = &block
		return &res
	case *schema.Schema:
		if attr.Type != schema.TypeMap {
			res.Elem = withKeywords(elem, name, words)
			return &res
		}
	}

	if attr.Type == schema.TypeMap {
		res.ValidateDiagFunc = func(i interface{}, path cty.Path) diag.Diagnostics {
			var diags diag.Diagnostics
			if attr.ValidateDiagFunc != nil {
				diags = attr.ValidateDiagFunc(i, path)
			}
			m, _ := i.(map[string]interface{})
			for key, w := range words {
				v, ok := m[key].(string)
				if !ok {
					continue
				}
				if err := abbreviationError(w, v, name+"."+key); err != nil {
					diags = append(diags, diag.Diagnostic{Severity: diag.Error, Summary: err.Error(),
						AttributePath: append(slices.Clone(path), cty.IndexStep{Key: cty.StringVal(key)})})
				}
			}
			return diags
		}
		return &res
	}

	check := func(i interface{}, k string) error {
		v, ok := i.(string)
		if !ok {
			return nil
		}
		return abbreviationError(words[""], v, k)
	}
	if attr.ValidateDiagFunc != nil {
		res.ValidateDiagFunc = func(i interface{}, path cty.Path) diag.Diagnostics {
			diags := attr.ValidateDiagFunc(i, path)
			if diags.HasError() {
				return diags
			}
			if err := check(i, name); err != nil {
				diags = append(diags, diag.Diagnostic{Severity: diag.Error, Summary: err.Error(), AttributePath: path})
			}
			return diags
		}
		return &res
	}
	res.ValidateFunc = func(i interface{}, k string) (warnings []string, errs []error) {
		if attr.ValidateFunc != nil {
			warnings, errs = attr.ValidateFunc(i, k)
		}
		if len(errs) == 0 {
			if err := check(i, k); err != nil {
				errs = append(errs, err)
			}
		}
		return warnings, errs
	}
	return &res
}
