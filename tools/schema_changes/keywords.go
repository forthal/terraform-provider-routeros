package main

import (
	"bytes"
	"fmt"
	"go/format"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// RouterOS completes the start of a keyword (no for none) and reads the full
// word back, so an attribute that takes an abbreviation shows a change in every
// plan (ADR-0005). -keywords writes the words of each attribute that no other
// validation covers from the syntax dumps into keywordsFile, where the provider
// takes them from. A name of another item (an interface, a list) is no keyword:
// the provider cannot tell a short name from an abbreviation. Where the dump
// shows such names, the attribute is left out; where it does not,
// known_types.txt says so (abbreviation=words).
const keywordsFile = "routeros/provider_keywords_table.go"

// keywordUse is an attribute with the keywords of all dumps.
type keywordUse struct {
	path, attr string
	numbers    bool                // it takes numbers, too, which are no start of a word such as 802.2
	words      []string            // all of them, also full words that need no check
	versions   map[string][]string // word: the dumps that have it
	accepts    func(string) error  // what the validation says of a value
}

// keywordUses returns the attributes that take text and for which a dump has
// keywords, block.attribute and map.key too.
//
// skipped is the attributes with keywords that are left out, as a dump shows the
// names of items next to the keywords, and those names.
func keywordUses(dumps map[string]syntaxDump) (used []keywordUse, skipped map[string][]string) {
	uses := map[string]*keywordUse{}
	names := map[string][]string{}
	numbers := map[string]bool{} // attributes that take numbers in one of the dumps, maybe one without words
	for _, res := range routeros.Provider().ResourcesMap {
		p, ok := res.Schema[routeros.MetaResourcePath]
		if !ok {
			continue
		}
		path := p.Default.(string)
		for _, v := range sortedVersions(dumps) {
			add := func(attr, arg string, accepts func(string) error) {
				a, ok := dumps[v].get(path, arg)
				if !ok {
					return
				}
				t, key := classify(arg, a), path+" "+attr
				if t.Names {
					names[key] = uniqueSorted(append(names[key], t.ItemNames...))
				}
				numbers[key] = numbers[key] || t.Time || t.Decimal ||
					slices.ContainsFunc(t.Ints, func(r intRange) bool { return r.Min < r.Max })
				words := t.Words
				for _, r := range t.Ints {
					// A number that is one of the values, as 0 next to 0-off.
					n := strconv.FormatInt(r.Min, 10)
					if r.Min == r.Max && slices.ContainsFunc(t.Words, func(w string) bool { return strings.HasPrefix(w, n) }) {
						words = append(slices.Clone(words), n)
					}
				}
				for _, c := range a.Completion["none"] {
					// classify takes default for the name of an item here, but next
					// to other keywords it is one of them.
					if routerObjects[c] && len(words) > 0 && !slices.Contains(words, c) {
						words = append(slices.Clone(words), c)
					}
				}
				if len(words) == 0 {
					return
				}
				u := uses[key]
				if u == nil {
					u = &keywordUse{path: path, attr: attr, versions: map[string][]string{}, accepts: accepts}
					uses[key] = u
				}
				for _, w := range words {
					if !slices.Contains(u.versions[w], v) {
						u.versions[w] = append(u.versions[w], v)
					}
				}
			}
			for tf, arg := range providerArgs(res.Schema, routeros.AttributeDrift(reNumeric.FindString(v), path)) {
				attr := attrSchema(res.Schema, tf)
				if attr.Type == schema.TypeMap {
					for _, sub := range dumps[v].args(path) {
						if key, ok := strings.CutPrefix(sub, arg+"."); ok {
							key = routeros.KebabToSnake(key)
							add(tf+"."+key, sub, func(s string) error {
								return validationError(attr, map[string]any{key: s})
							})
						}
					}
					continue
				}
				if elem, ok := attr.Elem.(*schema.Schema); ok {
					attr = elem
				}
				if attr.Type == schema.TypeString {
					add(tf, arg, func(s string) error { return validationError(attr, s) })
				}
			}
		}
	}
	skipped = map[string][]string{}
	for _, key := range slices.Sorted(maps.Keys(uses)) {
		if n, ok := names[key]; ok {
			skipped[key] = n
			continue
		}
		u := uses[key]
		u.words = slices.Sorted(maps.Keys(u.versions))
		// Only where a number can be the start of a word.
		u.numbers = numbers[key] && slices.ContainsFunc(u.words, func(w string) bool { return w[0] >= '0' && w[0] <= '9' })
		used = append(used, *u)
	}
	return used, skipped
}

// validationError is what the validation of an attribute says of a value.
func validationError(s *schema.Schema, v any) error {
	if s.ValidateFunc != nil {
		if _, errs := s.ValidateFunc(v, "attr"); len(errs) > 0 {
			return errs[0]
		}
	}
	if s.ValidateDiagFunc != nil {
		for _, d := range s.ValidateDiagFunc(v, cty.GetAttrPath("attr")) {
			return fmt.Errorf("%s %s", d.Summary, d.Detail)
		}
	}
	return nil
}

// abbreviated returns the words of which the attribute takes an abbreviation
// (open), and those of which only the table of the provider refuses one
// (covered).
func (u keywordUse) abbreviated() (open, covered []string) {
	for _, w := range u.words {
		isOpen, isCovered := false, false
		for i := range w {
			if _, full := (routeros.Keywords{Words: u.words, Numbers: u.numbers}).Abbreviated(w[:i]); i == 0 || len(full) == 0 {
				continue
			}
			err := u.accepts(w[:i])
			isOpen = isOpen || err == nil
			isCovered = isCovered || err != nil && strings.Contains(err.Error(), routeros.AbbreviationMessage)
		}
		if isOpen {
			open = append(open, w)
		}
		if isCovered {
			covered = append(covered, w)
		}
	}
	return open, covered
}

// abbreviationFindings lists the attributes that take an abbreviation.
func abbreviationFindings(dumps map[string]syntaxDump) []typeFinding {
	var out []typeFinding
	uses, _ := keywordUses(dumps)
	for _, u := range uses {
		open, _ := u.abbreviated()
		if len(open) == 0 {
			continue
		}
		detail := map[string][]string{}
		for _, w := range open {
			for _, v := range u.versions[w] {
				detail[v] = append(detail[v], w)
			}
		}
		f := typeFinding{Path: u.path, Attr: u.attr, Kind: "abbreviation", Detail: map[string]string{}}
		for v, words := range detail {
			f.Detail[v] = strings.Join(words, ", ")
		}
		out = append(out, f)
	}
	return out
}

// keywordsSource is the table of the provider: the attributes that need a check
// besides their validation, without those of known. Attributes with the same
// words share a line.
func keywordsSource(dumps map[string]syntaxDump, known map[string]knownType) ([]byte, error) {
	type set struct {
		words   string
		numbers bool
	}
	attributes := map[set][]string{}
	uses, _ := keywordUses(dumps)
	for _, u := range uses {
		if _, ok := known[u.path+" "+u.attr+" abbreviation"]; ok {
			continue
		}
		if open, covered := u.abbreviated(); len(open)+len(covered) > 0 {
			s := set{strings.Join(u.words, "|"), u.numbers}
			attributes[s] = append(attributes[s], u.path+" "+u.attr)
		}
	}
	var b bytes.Buffer
	fmt.Fprint(&b, "// Code generated by go run ./tools/schema_changes -keywords; DO NOT EDIT.\n\npackage routeros\n\n"+
		"var keywordTable = []keywordSet{\n")
	for _, s := range slices.SortedFunc(maps.Keys(attributes), func(a, b set) int {
		return strings.Compare(attributes[a][0], attributes[b][0])
	}) {
		var lines []string
		for rest := s.words; rest != ""; {
			n := len(rest)
			if n > 100 {
				n = strings.LastIndex(rest[:100], "|") + 1
			}
			lines = append(lines, fmt.Sprintf("%q", rest[:n]))
			rest = rest[n:]
		}
		fmt.Fprintf(&b, "{%s, %t, []string{\n", strings.Join(lines, "+\n"), s.numbers)
		for _, a := range attributes[s] {
			fmt.Fprintf(&b, "%q,\n", a)
		}
		fmt.Fprint(&b, "}},\n")
	}
	fmt.Fprint(&b, "}\n")
	return format.Source(b.Bytes())
}

func keywordsCmd() error {
	dumps, err := loadSyntaxDumps(syntaxDir)
	if err != nil {
		return err
	}
	known, err := loadKnownTypes(*knownTypes)
	if err != nil {
		return err
	}
	src, err := keywordsSource(dumps, known)
	if err != nil {
		return err
	}
	_, skipped := keywordUses(dumps)
	fmt.Printf("%d attributes left out, as the dumps show the names of items next to the keywords:\n", len(skipped))
	for _, a := range slices.Sorted(maps.Keys(skipped)) {
		fmt.Printf("  %s: %s\n", a, strings.Join(skipped[a], ", "))
	}
	return os.WriteFile(keywordsFile, src, 0o644)
}
