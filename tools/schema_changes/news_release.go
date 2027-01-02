package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// release is what is known about a RouterOS release.
type release struct {
	asked, version string
	from           string // the version whose schema this is: another one where that stands in
	schema         Schema
	dumped         bool // the schema is made of a syntax dump: it has neither commands nor types
	menus          map[string]menuInfo
	commands       bool // menus has the commands and the read-only fields
	dumps          map[string]syntaxDump
	trees          []Schema // the schema of each architecture, once onlyOn has asked
}

// onlyOn returns the architecture that alone has an argument, or "".
func (r *release) onlyOn(menu, arg string) (string, error) {
	if r.dumped {
		return "", nil
	}
	for i := len(r.trees); i < len(inspectTrees); i++ {
		s, err := loadTree(r.from, i)
		if err != nil {
			return "", err
		}
		r.trees = append(r.trees, s)
	}
	var has []string
	for i, tree := range r.trees {
		if len(commandsOf(tree, menu, arg)) > 0 {
			has = append(has, inspectTrees[i].Arch)
		}
	}
	if len(has) != 1 {
		return "", nil
	}
	return has[0], nil
}

// loadRelease loads the published schema of a release, or what stands in for it.
func loadRelease(asked, version string) (*release, error) {
	s, from, err := loadOrStandIn(version, syntaxDir)
	if err != nil {
		return nil, err
	}
	dumps, err := loadSyntaxDumps(syntaxDir)
	if err != nil {
		return nil, err
	}
	r := &release{asked: asked, version: version, from: from, schema: s, dumps: dumps}
	r.menus = menuInfos(s)
	r.commands = len(r.menus) > 0
	if !r.commands { // a syntax dump has the arguments only
		r.dumped = true
		r.menus, err = loadMenus(filepath.Join(menusDir, from+".txt"))
		r.commands = err == nil
		if os.IsNotExist(err) {
			err = nil
		}
		if err != nil {
			return nil, err
		}
		if r.menus == nil {
			r.menus = map[string]menuInfo{}
		}
		for key := range dumps[from] {
			menu, _, _ := strings.Cut(key, " ")
			if _, ok := r.menus[menu]; !ok {
				r.menus[menu] = menuInfo{}
			}
		}
	}
	return r, nil
}

// source says where the menus and arguments come from.
func (r *release) source() string {
	what := "the published schema"
	if r.dumped {
		what = "the syntax dump"
	}
	s := fmt.Sprintf("%s of RouterOS %s", what, r.from)
	if r.from != r.version {
		s += fmt.Sprintf(", as there is none of %s", r.version)
	}
	return s
}

// syntaxFrom is the syntax of an argument as one source has it. With published it is
// the published schema, else the syntax dump of the release.
func (r *release) syntaxFrom(published bool, menu, arg string) argSyntax {
	if published {
		return publishedSyntax(r.schema, menu, arg)
	}
	for _, v := range []string{r.from, r.from + "-arm64"} {
		if a, ok := r.dumps[v].get(menu, arg); ok {
			return a
		}
	}
	return argSyntax{}
}

// typeOf is the best that is known about the values of an argument: what the syntax
// dump of this release says, the published definition, the newest dump of the series,
// the words that the console completes.
func (r *release) typeOf(menu, arg string) (rosType, newsType) {
	a := r.syntaxFrom(false, menu, arg)
	if t := classify(arg, a); !t.Unknown {
		return t, newNewsType(t, a, "syntax dump of RouterOS "+r.from, !t.Open && !t.Part)
	}
	published := r.syntaxFrom(!r.dumped, menu, arg)
	t := classify(arg, published)
	if !t.Unknown && !t.Open {
		source := "published definition, RouterOS " + r.from
		// The published schema lacks the symbol, which is what tells a part from the whole value.
		if v, symbol := r.partOf(menu, arg); v != "" {
			t.Part = true
			source += "; the syntax dump of RouterOS " + v + " calls it " + code(foreign(symbol, maxWord))
		}
		return t, newNewsType(t, published, source, !t.Part)
	}
	for _, v := range slices.Backward(sortedVersions(r.dumps)) {
		if minorOf(v) != minorOf(r.from) || versionAfter(v, r.from) {
			continue
		}
		a, _ := r.dumps[v].get(menu, arg)
		if t := classify(arg, a); !t.Unknown && !t.Open {
			return t, newNewsType(t, a, "syntax dump of RouterOS "+v, !t.Part)
		}
	}
	if t.Bool { // yes and no, and never another value: so it was for every argument with a definition in 7.25.3 and 7.26rc2
		return t, newNewsType(t, published, "what the console completes, RouterOS "+r.from, true)
	}
	if !t.Unknown {
		return t, newNewsType(t, published, "only what the console completes: RouterOS may take other values, too", false)
	}
	return t, newsType{Text: "not known", Source: "no source has it: a probe or a router has to tell"}
}

// partOf returns the newest dump of the series in which the definition is only that of a part of the
// value, and the symbol there: Byte0 of an ESI.
func (r *release) partOf(menu, arg string) (version, symbol string) {
	for _, v := range slices.Backward(sortedVersions(r.dumps)) {
		if minorOf(v) != minorOf(r.from) || versionAfter(v, r.from) {
			continue
		}
		if a, ok := r.dumps[v].get(menu, arg); ok && len(a.Syntax) > 0 {
			if classify(arg, a).Part {
				return v, a.Syntax[0].Symbol
			}
			return "", ""
		}
	}
	return "", ""
}

// Foreign text has these limits: the longest definition and word that are of use.
const (
	maxDefinition = 300
	maxWord       = 60
	maxWords      = 40
)

func newNewsType(t rosType, a argSyntax, source string, certain bool) newsType {
	text := typeText(t, a)
	out := newsType{Text: text, Source: source, Certain: certain}
	if !t.Bool {
		for i, w := range t.Words {
			if i == maxWords {
				out.Words = append(out.Words, fmt.Sprintf("... and %d more", len(t.Words)-maxWords))
				break
			}
			out.Words = append(out.Words, foreign(w, maxWord))
		}
	}
	if len(a.Syntax) > 0 {
		out.Definition = foreign(a.Syntax[0].Text, maxDefinition)
	}
	return out
}

// typeText says in words what a value can be, without the words of RouterOS.
func typeText(t rosType, a argSyntax) string {
	if t.Bool {
		return "yes/no"
	}
	var parts []string
	for _, r := range t.Ints {
		if r.Min == r.Max {
			parts = append(parts, strconv.FormatInt(r.Min, 10))
		} else {
			parts = append(parts, fmt.Sprintf("%d..%d", r.Min, r.Max))
		}
	}
	add := func(is bool, text string) {
		if is {
			parts = append(parts, text)
		}
	}
	add(t.Decimal, "a decimal number")
	add(t.Time, "a time")
	hex := len(a.Syntax) > 0 && strings.HasPrefix(a.Syntax[0].Text, "hexadecimal string")
	add(t.String || hex, map[bool]string{true: "hexadecimal text", false: "text"}[hex])
	add(t.Names, "the name of an item")
	add(t.Other && !t.Names && !hex, "a value with parts, an address or a name")
	add(len(t.Words) > 0, "words")
	text := strings.Join(parts, ", ")
	if t.List {
		text = "a list: " + text
	}
	if t.Part {
		text += " (this is only the first part of the value)"
	}
	return text
}

// typePair is an argument on two releases, as one kind of source has it.
type typePair struct {
	was, is             rosType
	wasSyntax, isSyntax argSyntax
	wasFrom, isFrom     string // the source of each, in words
	isDump              string // the version of the dump of the new one, if it is from a dump
}

func newTypePair(arg string, was, is argSyntax, wasFrom, isFrom string) typePair {
	return typePair{classify(arg, was), classify(arg, is), was, is, wasFrom, isFrom, ""}
}

// comparable is false where one of the two says nothing, or less than the other: a
// completion that the console did not give in time is no change of RouterOS.
func (p typePair) comparable() bool {
	return !p.was.Unknown && !p.is.Unknown && p.was.Open == p.is.Open
}

// typeChange compares the type of an argument on two releases, each time in the same kind of
// source: the published schemas, and where they cannot tell, the syntax dumps of the two
// series. One dump for both says nothing about a change. comparable is false when no source can tell.
func typeChange(oldRos, newRos *release, menu, arg string) (p typePair, changed, comparable bool) {
	if !oldRos.dumped && !newRos.dumped {
		p = newTypePair(arg, publishedSyntax(oldRos.schema, menu, arg), publishedSyntax(newRos.schema, menu, arg), oldRos.source(), newRos.source())
	}
	if oldRos.dumped || newRos.dumped || !p.comparable() {
		was, wasFrom := oldRos.newestDump(menu, arg)
		is, isFrom := newRos.newestDump(menu, arg)
		if wasFrom == "" || isFrom == "" || wasFrom == isFrom {
			return p, false, false
		}
		p = newTypePair(arg, was, is, "the syntax dump of RouterOS "+wasFrom, "the syntax dump of RouterOS "+isFrom)
		p.isDump = isFrom
		if !p.comparable() {
			return p, false, false
		}
	}
	// The items and the hardware of the router that the schema was read from are no words.
	if p.was.Names && p.is.Names {
		p.was.Words, p.is.Words = nil, nil
	}
	return p, describeAll(p.was) != describeAll(p.is), true
}

// newestDump returns what the newest dump of the series has about an argument, not of a later
// release, and the version of the dump, or "". The dumps of real routers are left out: no two are of
// the same hardware, and their words are about that.
func (r *release) newestDump(menu, arg string) (argSyntax, string) {
	for _, v := range slices.Backward(sortedVersions(r.dumps)) {
		if minorOf(v) != minorOf(r.from) || versionAfter(strings.TrimSuffix(v, "-arm64"), r.from) || hardwareRelease(v) {
			continue
		}
		if a, ok := r.dumps[v].get(menu, arg); ok && !classify(arg, a).Unknown {
			return a, v
		}
	}
	return argSyntax{}, ""
}

// describeAll is describe with every word.
func describeAll(t rosType) string {
	words := strings.Join(t.Words, "|")
	t.Words = nil
	return t.describe() + " " + words + " " + strings.Join(t.Times, "..")
}
