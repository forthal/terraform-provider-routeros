package main

import (
	"fmt"
	"io"
	"math"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// rosType is what the syntax dump says the value of an argument can be.
type rosType struct {
	Unknown bool       // the dump says nothing: no syntax, no completions
	Bool    bool       // yes or no, nothing else
	Ints    []intRange // whole numbers
	Hex     bool       // a range written in hexadecimal (0..FFFF)
	Decimal bool       // a decimal number (0..4294967.295)
	Time    bool       // a time interval
	Times   []string   // bounds of the time interval, as RouterOS writes them
	String  bool       // free text
	Other   bool       // addresses, names of other items, parts of a compound value
	Words   []string   // keywords: enum values, or words next to a number
	List    bool       // the syntax says so: X[,X*] or (max N times)
	// No syntax, only completions: other values may be taken too.
	Open bool
	Top  string // the definition of the argument's own symbol, for reports

	// The symbol of the syntax is the singular of the argument (Interface
	// for interfaces): the syntax describes one item of a list, maybe.
	Plural bool
	// The symbol of the syntax names something else than the argument
	// (UploadMaxLimit for max-limit, Min for signal-range): the syntax
	// describes only the first part of the value, or an item of a list.
	Part bool
}

type intRange struct {
	Min, Max int64
}

var (
	reIntRange = regexp.MustCompile(`^(-?[0-9A-Fa-f]+)\.\.(-?[0-9A-Fa-f]+)(\s+\(integer number\))?$`)
	reDecimal  = regexp.MustCompile(`\(decimal number\)`)
	reTime     = regexp.MustCompile(`^(?:(\S+)\.\.(\S+)\s+)?\(?time interval\)?$`)
	reWordAlts = regexp.MustCompile(`^[a-z0-9]([a-z0-9_/+-]|\.[a-z0-9])*(\s*\|\s*[a-z0-9]([a-z0-9_/+-]|\.[a-z0-9])*)*$`)
	reWord     = regexp.MustCompile(`^[a-z0-9]([a-z0-9_/+-]|\.[a-z0-9])*$`)
	reList     = regexp.MustCompile(`\[,\w+\*\]|\(max \d+ times\)`)
	reListOf   = regexp.MustCompile(`^(.*)\[,\w+\*\]$`)
	// A symbol, maybe negated or signed ([!]Protocol, [-]Num), maybe with a
	// unit (Num[C]).
	reSymbol = regexp.MustCompile(`^(\[[!-]\])?[A-Z][A-Za-z0-9]*(\[[A-Za-z]+\])?$`)
	reNumber = regexp.MustCompile(`^\d+$`)
)

// Names of items the test router has (testenv provisioning and defaults).
// The console completes them where an argument names another item; they are
// not keywords of the argument.
var routerObjects = map[string]bool{
	"lo": true, "ether1": true, "ether2": true, "ether3": true, "ether4": true, "bridge": true, "wg1": true,
	"list": true, "dhcp": true, "ssl": true, "main": true, "default": true, "default-encryption": true,
	"admin": true, "full": true, "read": true, "write": true,
}

// classify reads the value type of one argument. The syntax is a tree of
// symbols (nested gives the depth); a value counts on its own only when
// every symbol above it is a plain choice ("Num", "Address | Num",
// "[!]Protocol"). Below a compound symbol ("Address[/Prefix]",
// "Start[-End]") it is a part of a larger value.
func classify(arg string, a argSyntax) rosType {
	var t rosType
	if len(a.Syntax) > 0 && a.Syntax[0].Symbol != "" {
		sym, name := a.Syntax[0].Symbol, camel(arg)
		switch {
		case sym == name || strings.HasSuffix(name, sym):
		case sym+"s" == name || sym+"es" == name:
			t.Plural = true
		default:
			t.Part = true
		}
	}
	type level struct {
		alone bool   // the symbol is a value of its own, not part of one
		text  string // its definition
	}
	var levels []level
	empty := true
	for i, n := range a.Syntax {
		text := strings.TrimSpace(n.Text)
		alone := true
		if n.Nested > 0 && n.Nested <= len(levels) {
			p := levels[n.Nested-1]
			alone = p.alone && plainChoice(p.text)
		}
		levels = append(levels[:min(n.Nested, len(levels))], level{alone, text})
		if text == "" {
			continue
		}
		if t.Top == "" {
			t.Top = text
		}
		empty = false
		if reList.MatchString(text) {
			t.List = true
		}
		if m := reListOf.FindStringSubmatch(text); m != nil {
			text = m[1] // ip|ipv6[,AddPath*]: a list of ip and ipv6
		}
		switch {
		case !alone:
			if !plainChoice(text) {
				t.Other = true
			}
		case reIntRange.MatchString(text):
			m := reIntRange.FindStringSubmatch(text)
			base := 10
			if strings.ContainsAny(m[1]+m[2], "ABCDEFabcdef") {
				base = 16
				t.Hex = true
			}
			t.Ints = append(t.Ints, intRange{parseBound(m[1], base), parseBound(m[2], base)})
		case reDecimal.MatchString(text):
			t.Decimal = true
		case reTime.MatchString(text):
			t.Time = true
			if m := reTime.FindStringSubmatch(text); m[1] != "" {
				t.Times = append(t.Times, m[1], m[2])
			}
		case strings.HasPrefix(text, "string value") || text == "hexadecimal string value":
			t.String = true
		case n.Kind == "e" && n.Symbol == "":
			t.Other = true // a description ("filename"), not a value
		case n.Kind == "e" && reWord.MatchString(n.Symbol) && !strings.Contains(text, "address"):
			// An explained value: "dccp: datagram congestion control protocol".
			t.Words = append(t.Words, n.Symbol)
		case reWordAlts.MatchString(text):
			for _, w := range strings.Split(text, "|") {
				t.Words = append(t.Words, strings.TrimSpace(w))
			}
		case strings.HasSuffix(text, "..."):
			// Names of items or values, cut short; explained values follow.
			if !wordsExplained(a.Syntax, i) {
				t.Other = true
			}
		case plainChoice(text):
			// A choice of symbols defined below.
		default:
			t.Other = true
		}
	}
	keywords := a.Completion["arg"]
	if empty {
		// No syntax: the completions are all there is.
		for _, c := range a.Completion["none"] {
			if routerObjects[c] {
				t.Other = true
				continue
			}
			keywords = append(keywords, strings.Trim(c, `"`))
		}
		for style := range a.Completion {
			if style != "arg" && style != "none" {
				t.Other = true // obj-dynamic, dir: names of items or files
			}
		}
		t.Open = true
		if len(a.Completion) == 0 {
			t.Unknown = true
			return t
		}
		// Without syntax the completions may be words next to values the
		// syntax does not show ("auto", "unlimited"), names of other items
		// (logging actions), or the first part of a compound value
		// (ttl=equal:64): not a closed enum.
		t.Open = true
	}
	words := append(append([]string{}, t.Words...), keywords...)
	t.Words = nil
	for _, w := range words {
		if routerObjects[w] {
			t.Other = true // names other items: a reference, not an enum
			continue
		}
		if reNumber.MatchString(w) {
			n, _ := strconv.ParseInt(w, 10, 64)
			t.Ints = append(t.Ints, intRange{n, n}) // 1024|2048: numbers
		} else {
			t.Words = append(t.Words, w)
		}
	}
	t.Words = uniqueSorted(t.Words)
	if len(t.Words) == 2 && t.Words[0] == "no" && t.Words[1] == "yes" &&
		len(t.Ints) == 0 && !t.Time && !t.String && !t.Other && !t.Decimal {
		t.Bool = true
	}
	return t
}

// camel turns an argument name into the form of syntax symbols:
// input.add-path is InputAddPath.
func camel(arg string) string {
	var b strings.Builder
	for _, w := range strings.FieldsFunc(arg, func(r rune) bool { return r == '-' || r == '.' }) {
		b.WriteString(strings.ToUpper(w[:1]) + w[1:])
	}
	return b.String()
}

// parseBound reads a bound of a range; one beyond int64 (0..18446744073709551615)
// becomes the largest int64.
func parseBound(s string, base int) int64 {
	n, err := strconv.ParseInt(s, base, 64)
	if err != nil {
		if strings.HasPrefix(s, "-") {
			return math.MinInt64
		}
		return math.MaxInt64
	}
	return n
}

// wordsExplained is true when the values of a list cut short ("dccp | ddp |
// ...") are explained one by one below it.
func wordsExplained(nodes []syntaxNode, i int) bool {
	for _, c := range nodes[i+1:] {
		if c.Nested <= nodes[i].Nested {
			break
		}
		if c.Nested == nodes[i].Nested+1 && c.Kind == "e" && reWord.MatchString(c.Symbol) {
			return true
		}
	}
	return false
}

// plainChoice is true for a definition that only picks one of other
// symbols or values: "", "Num", "Address | Num", "[!]Protocol", "a | b",
// "ether1 | ether2 | ...". Anything else ("Address[/Prefix]", "Start-End")
// builds one value out of parts.
func plainChoice(text string) bool {
	for _, part := range strings.Split(text, "|") {
		part = strings.TrimSpace(part)
		if part != "" && part != "..." && !reSymbol.MatchString(part) && !reWord.MatchString(part) {
			return false
		}
	}
	return true
}

// isSymbolRef is true for a definition made only of other symbols.
func isSymbolRef(text string) bool {
	for _, part := range strings.Split(text, "|") {
		if !reSymbol.MatchString(strings.TrimSpace(part)) {
			return false
		}
	}
	return true
}

func uniqueSorted(s []string) []string {
	sort.Strings(s)
	out := s[:0]
	for i, v := range s {
		if v == "" || (i > 0 && v == s[i-1]) {
			continue
		}
		out = append(out, v)
	}
	return out
}

// closedEnum is true when the argument takes only keywords.
func (t rosType) closedEnum() bool {
	return len(t.Words) > 0 && !t.Bool && !t.Open && len(t.Ints) == 0 && !t.Time && !t.String && !t.Other &&
		!t.Decimal
}

// onlyInts is true when the argument takes only whole numbers.
func (t rosType) onlyInts() bool {
	return len(t.Ints) > 0 && len(t.Words) == 0 && !t.Open && !t.Time && !t.String && !t.Other && !t.Decimal
}

// typeProblem is a provider attribute whose type does not match RouterOS.
type typeProblem struct {
	Kind   string // see problemKinds
	Detail string
}

// problemKinds explains each kind of type problem, with the ADR-0003 group
// of its fix: (a) widening, minor release with a state upgrader; (b) a fix
// that keeps the type in the state, patch release; (c) breaking.
var problemKinds = map[string]string{
	"bool":       "RouterOS takes only yes and no; the attribute is not a bool (c)",
	"not-bool":   "the attribute is a bool, RouterOS takes other values too (a)",
	"int-words":  "the attribute is a number, RouterOS also takes words (a)",
	"int-time":   "the attribute is a number, RouterOS takes a time interval (a)",
	"int-other":  "the attribute is a number, RouterOS takes other values (a)",
	"list":       "RouterOS takes a list, the attribute is a single value (c)",
	"not-list":   "the attribute is a list, RouterOS takes one value (list probe) (c)",
	"time":       "RouterOS takes a time interval; the attribute does not compare times (TimeEqual) (b)",
	"rejects":    "the provider rejects values RouterOS takes (b)",
	"not-number": "RouterOS takes only numbers; the provider takes any text (b)",
	"enum":       "RouterOS takes only keywords; the provider takes any text (b)",
}

// typeProblems compares one attribute with the RouterOS argument.
func typeProblems(attr *schema.Schema, t rosType) []typeProblem {
	var out []typeProblem
	isList := attr.Type == schema.TypeList || attr.Type == schema.TypeSet
	if t.Unknown || t.Part || (t.Plural && !isList) {
		// The syntax may describe only a part of the value: the probe
		// (-list-probe) tells more.
		return nil
	}
	add := func(kind, detail string) { out = append(out, typeProblem{kind, detail}) }
	s := attr
	if isList {
		elem, ok := attr.Elem.(*schema.Schema)
		if !ok {
			return nil
		}
		s = elem
	} else if t.List {
		add("list", "")
	}
	switch s.Type {
	case schema.TypeBool:
		if !t.Bool {
			add("not-bool", "RouterOS: "+t.describe())
		}
		return out
	case schema.TypeInt:
		switch {
		case t.Time && len(t.Ints) == 0:
			add("int-time", "")
		case len(t.Ints) > 0 && len(t.Words) > 0:
			add("int-words", strings.Join(t.Words, ", "))
		case len(t.Ints) == 0 || t.Other || t.String || t.Decimal:
			add("int-other", "RouterOS: "+t.describe())
		}
	case schema.TypeString:
		if t.Bool {
			add("bool", "")
			return out
		}
		if t.Time && !timeSuppress(s) {
			add("time", "")
		}
		if t.onlyInts() && accepts(s, "not-a-number") {
			add("not-number", "")
		}
		if t.closedEnum() && accepts(s, "not-a-keyword") {
			add("enum", strings.Join(t.Words, ", "))
		}
	}
	if rejected := rejectedValues(s, t); len(rejected) > 0 {
		add("rejects", strings.Join(rejected, ", "))
	}
	return out
}

// probeProblems compares an attribute with what the list probe saw.
func probeProblems(attr *schema.Schema, obs listObservation, have []typeProblem) []typeProblem {
	isList := attr.Type == schema.TypeList || attr.Type == schema.TypeSet
	switch {
	case obs == obsList && !isList:
		for _, p := range have {
			if p.Kind == "list" {
				return nil
			}
		}
		return []typeProblem{{"list", "list probe"}}
	case obs == obsSingle && isList:
		return []typeProblem{{"not-list", ""}}
	}
	return nil
}

// samples are values RouterOS takes, to try on the provider's validation.
func (t rosType) samples() []string {
	var out []string
	for _, r := range t.Ints {
		for _, n := range []int64{r.Min, r.Max} {
			if t.Hex {
				// As wide as the largest value: 0x0000..0xffff.
				out = append(out, fmt.Sprintf("0x%0*x", len(strconv.FormatInt(r.Max, 16)), n))
			} else {
				out = append(out, strconv.FormatInt(n, 10))
			}
		}
	}
	out = append(out, t.Times...)
	for _, w := range t.Words {
		if !routerObjects[w] {
			out = append(out, w)
		}
	}
	return uniqueSorted(out)
}

// rejectedValues lists the samples the attribute's validation refuses.
func rejectedValues(s *schema.Schema, t rosType) []string {
	if s.ValidateFunc == nil && s.ValidateDiagFunc == nil {
		return nil
	}
	var out []string
	for _, v := range t.samples() {
		var value any = v
		if s.Type == schema.TypeInt {
			n, err := strconv.ParseInt(v, 0, 64)
			if err != nil || n > math.MaxInt || n < math.MinInt {
				continue // a word for a number: int-words
			}
			value = int(n)
		} else if s.Type != schema.TypeString {
			return nil
		}
		if !validates(s, value) {
			out = append(out, v)
		}
	}
	return out
}

// accepts is true when the attribute's validation takes a string value.
func accepts(s *schema.Schema, v string) bool {
	return validates(s, v)
}

func validates(s *schema.Schema, v any) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = true // a validation that cannot handle the value proves nothing
		}
	}()
	if s.ValidateFunc != nil {
		if _, errs := s.ValidateFunc(v, "attr"); len(errs) > 0 {
			return false
		}
	}
	if s.ValidateDiagFunc != nil {
		if d := s.ValidateDiagFunc(v, cty.GetAttrPath("attr")); d.HasError() {
			return false
		}
	}
	return true
}

// timeSuppress is true when the attribute's DiffSuppressFunc compares time
// intervals (1m and 60s are the same): TimeEqual or TimeEqualU. They are
// function values, so they are told apart by their code.
func timeSuppress(s *schema.Schema) bool {
	if s.DiffSuppressFunc == nil {
		return false
	}
	p := reflect.ValueOf(s.DiffSuppressFunc).Pointer()
	return p == reflect.ValueOf(routeros.TimeEqual).Pointer() ||
		p == reflect.ValueOf(routeros.TimeEqualU(time.Second)).Pointer()
}

func (t rosType) describe() string {
	var parts []string
	if t.Bool {
		parts = append(parts, "yes/no")
	}
	for _, r := range t.Ints {
		parts = append(parts, fmt.Sprintf("%d..%d", r.Min, r.Max))
	}
	if t.Decimal {
		parts = append(parts, "decimal")
	}
	if t.Time {
		parts = append(parts, "time")
	}
	if t.String {
		parts = append(parts, "text")
	}
	if len(t.Words) > 0 && !t.Bool {
		w := t.Words
		if len(w) > 6 {
			w = append(w[:6:6], "...")
		}
		parts = append(parts, strings.Join(w, "|"))
	}
	if t.Other {
		parts = append(parts, "other: "+t.Top)
	}
	if t.List {
		parts = append(parts, "list")
	}
	return strings.Join(parts, ", ")
}

// typeFinding is a type problem of one attribute on some RouterOS versions.
type typeFinding struct {
	Path, Attr, Kind string
	Detail           map[string]string // version (or docsSource) to detail
	URL              string            // the manual's page, for a type from docs_types.txt
}

func (f typeFinding) key() string { return f.Path + " " + f.Attr + " " + f.Kind }

// checkTypes compares the type of every writable provider attribute with the
// syntax dumps.
func checkTypes(dumps map[string]syntaxDump, lists map[string]map[string]listObservation) []typeFinding {
	findings := map[string]*typeFinding{}
	versions := sortedVersions(dumps)
	for _, res := range routeros.Provider().ResourcesMap {
		p, ok := res.Schema[routeros.MetaResourcePath]
		if !ok {
			continue
		}
		path := p.Default.(string)
		if !strings.HasPrefix(path, "/") || path == "/path" {
			continue
		}
		for _, v := range versions {
			numeric := regexp.MustCompile(`^\d+(\.\d+)*`).FindString(v)
			for tf, mt := range providerArgs(res.Schema, routeros.AttributeDrift(numeric, path)) {
				a, ok := dumps[v].get(path, mt)
				if !ok {
					continue // not in this release, or hardware only: the name check covers it
				}
				attr := attrSchema(res.Schema, tf)
				problems := typeProblems(attr, classify(mt, a))
				problems = append(problems, probeProblems(attr, lists[v][path+" "+mt], problems)...)
				for _, pr := range problems {
					f := &typeFinding{Path: path, Attr: tf, Kind: pr.Kind, Detail: map[string]string{}}
					if prev, ok := findings[f.key()]; ok {
						f = prev
					}
					f.Detail[v] = pr.Detail
					findings[f.key()] = f
				}
			}
		}
	}
	out := make([]typeFinding, 0, len(findings))
	for _, f := range findings {
		out = append(out, *f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].key() < out[j].key() })
	return out
}

// attrSchema returns the schema of an attribute, or of block.attribute.
func attrSchema(s map[string]*schema.Schema, name string) *schema.Schema {
	block, sub, ok := strings.Cut(name, ".")
	if !ok {
		return s[name]
	}
	return s[block].Elem.(*schema.Resource).Schema[sub]
}

func sortedVersions(dumps map[string]syntaxDump) []string {
	var v []string
	for k := range dumps {
		v = append(v, k)
	}
	sort.Strings(v)
	return v
}

// reportTypes prints the type findings that known does not list and the
// entries of known that match nothing, and returns how many there are.
// known maps "path attribute kind" to the reason.
func reportTypes(out io.Writer, findings []typeFinding, known map[string]string, verbose bool) int {
	problems := 0
	used := map[string]bool{}
	for _, f := range findings {
		var details []string
		for _, v := range sortedVersionKeys(f.Detail) {
			if d := f.Detail[v]; d != "" {
				details = append(details, v+": "+d)
			} else {
				details = append(details, v)
			}
		}
		line := fmt.Sprintf("%s %s: %s [%s]", f.Path, f.Attr, problemKinds[f.Kind], strings.Join(details, "; "))
		if f.URL != "" {
			line += " " + f.URL
		}
		if reason, ok := known[f.key()]; ok {
			used[f.key()] = true
			if verbose {
				fmt.Fprintf(out, "  %s (known: %s)\n", line, reason)
			}
			continue
		}
		fmt.Fprintln(out, line)
		problems++
	}
	var stale []string
	for k := range known {
		if !used[k] {
			stale = append(stale, k)
		}
	}
	sort.Strings(stale)
	for _, k := range stale {
		fmt.Fprintf(out, "%s: in known_types.txt but no longer a type problem, remove the line\n", k)
		problems++
	}
	return problems
}

func sortedVersionKeys(m map[string]string) []string {
	var k []string
	for v := range m {
		k = append(k, v)
	}
	sort.Strings(k)
	return k
}

// loadKnownTypes reads lines of "path attribute kind # reason".
func loadKnownTypes(path string) (map[string]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	known := map[string]string{}
	for i, line := range strings.Split(string(b), "\n") {
		entry, reason, _ := strings.Cut(line, "#")
		f := strings.Fields(entry)
		if len(f) == 0 {
			continue
		}
		if len(f) != 3 || problemKinds[f[2]] == "" {
			return nil, fmt.Errorf("%s:%d: want \"path attribute kind # reason\" with a kind of %s", path, i+1,
				strings.Join(sortedKinds(), ", "))
		}
		if strings.TrimSpace(reason) == "" {
			return nil, fmt.Errorf("%s:%d: no reason after #", path, i+1)
		}
		known[strings.Join(f, " ")] = strings.TrimSpace(reason)
	}
	return known, nil
}

func sortedKinds() []string {
	var k []string
	for kind := range problemKinds {
		k = append(k, kind)
	}
	sort.Strings(k)
	return k
}

// group is the ADR-0003 group of a kind: a, b or c.
func group(kind string) string {
	d := problemKinds[kind]
	return d[len(d)-2 : len(d)-1]
}

// typesMarkdown writes the type findings as Markdown tables, by ADR-0003
// group, kind and path. A type from the manual links to its page; versions
// are named when not every dump has the finding. Known findings whose reason starts with "ok:" were
// checked and are not problems; they get a table of their own.
func typesMarkdown(out io.Writer, findings []typeFinding, known map[string]string, versions []string) {
	titles := map[string]string{
		"a":  "(a) Widening: minor release with a state upgrader",
		"b":  "(b) Fix without a type change in the state: patch release",
		"c":  "(c) Breaking: waits for a decision",
		"ok": "Checked, not a problem",
	}
	type row struct{ kind, path string }
	for _, g := range []string{"a", "b", "c", "ok"} {
		attrs := map[row][]string{}
		var rows []row
		count := 0
		for _, f := range findings {
			reason := known[f.key()]
			isOK := strings.HasPrefix(reason, "ok:")
			if (g == "ok") != isOK || (!isOK && group(f.Kind) != g) {
				continue
			}
			count++
			r := row{f.Kind, f.Path}
			if _, ok := attrs[r]; !ok {
				rows = append(rows, r)
			}
			a := "`" + f.Attr + "`"
			if d := f.Detail[sortedVersionKeys(f.Detail)[len(f.Detail)-1]]; d != "" && f.Kind != "enum" {
				if len(d) > 60 {
					d = d[:57] + "..."
				}
				a += " (" + d + ")"
			}
			switch {
			case f.URL != "":
				a += " [docs](" + f.URL + ")"
			case len(f.Detail) < len(versions):
				a += " [" + strings.Join(sortedVersionKeys(f.Detail), ", ") + "]"
			}
			if isOK {
				a += ": " + strings.TrimSpace(strings.TrimPrefix(reason, "ok:"))
			}
			attrs[r] = append(attrs[r], strings.ReplaceAll(a, "|", "\\|"))
		}
		fmt.Fprintf(out, "\n#### %s: %d\n\n", titles[g], count)
		if count == 0 {
			continue
		}
		sort.Slice(rows, func(i, j int) bool {
			if rows[i].kind != rows[j].kind {
				return rows[i].kind < rows[j].kind
			}
			return rows[i].path < rows[j].path
		})
		fmt.Fprintln(out, "| Kind | Path | Attributes |")
		fmt.Fprintln(out, "|---|---|---|")
		for _, r := range rows {
			fmt.Fprintf(out, "| %s | `%s` | %s |\n", r.kind, r.path, strings.Join(attrs[r], ", "))
		}
	}
	fmt.Fprintln(out, "\nKinds:")
	for _, kind := range sortedKinds() {
		fmt.Fprintf(out, "- `%s`: %s\n", kind, problemKinds[kind])
	}
}
