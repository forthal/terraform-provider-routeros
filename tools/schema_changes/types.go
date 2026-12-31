package main

import (
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-version"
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
	Names   bool       // names of other items of the router, seen in the syntax or the completions
	// The names that Names is about, as far as the dump shows them.
	ItemNames []string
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

// Items testenv adds to the test router (interfaces, the interface list
// list, the certificate ssl), and the interfaces of the real
// test routers of -hardware (ether5, wlan1, lte1): the console shows their
// names, also in the syntax, but they are never keywords.
var routerInterfaces = map[string]bool{
	"lo": true, "ether1": true, "ether2": true, "ether3": true, "ether4": true, "bridge": true, "wg1": true,
	"list": true, "ssl": true,
	"ether5": true, "wlan1": true, "wlan2": true, "wifi1": true, "wifi2": true, "lte1": true, "lte2": true,
}

// isTestItem is true for a value of arg that is the name of an item of a test
// router. The pool dhcp is one only where a pool is named (address-pool,
// next-pool, the address of a lease): elsewhere dhcp is a keyword
// (multicast-helper, the redistribute of a routing protocol). bridge is a
// keyword where a mode or the topics of a log are.
func isTestItem(arg, value string) bool {
	switch value {
	case "dhcp":
		return strings.HasSuffix(arg, "pool") || strings.HasSuffix(arg, "address")
	case "bridge":
		return arg != "mode" && arg != "topics"
	}
	return routerInterfaces[value]
}

// Names of items every router has (default profiles, groups, tables,
// DHCP options, CPUs). The console shows them where an argument names
// another item, also in the syntax ("default | default-encryption" for a PPP
// profile), but some are keywords too (default of /ip/ipsec/profile ppk).
// In the syntax they stay values RouterOS takes, but make the set open:
// other items can be named. In completions of names (style none) they are
// names only.
var routerObjects = map[string]bool{
	"main": true, "local": true, "default": true, "default-encryption": true, "default-anonymous": true,
	"admin": true, "full": true, "read": true, "write": true, "clientid": true, "clientid_duid": true,
	"hostname": true, "cpu0": true, "cpu1": true,
}

// reNumeric is the numeric part of a version (7.26 of 7.26rc2).
var reNumeric = regexp.MustCompile(`^\d+(\.\d+)*`)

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
		case strings.HasSuffix(sym, name) || !plainChoice(strings.TrimSpace(a.Syntax[0].Text)):
			// UploadMaxLimit for max-limit (upload/download), or a compound
			// definition: the syntax describes the first part of the value.
			t.Part = true
		default:
			// Interface for interfaces, Generator for trap-generators: one
			// value, maybe one item of a list.
			t.Plural = true
		}
	}
	type level struct {
		alone bool   // the symbol is a value of its own, not part of one
		text  string // its definition
	}
	var levels []level
	empty, truncated := true, false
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
			// Values cut short ("802.2 | arp | ... | ..."), or names of
			// items: the words shown are values RouterOS takes, but not all
			// of them; the completions hold the rest.
			t.Open, truncated = true, true
			for _, w := range strings.Split(strings.TrimSuffix(text, "..."), "|") {
				if w = strings.TrimSpace(w); reWord.MatchString(w) {
					t.Words = append(t.Words, w)
				}
			}
			if !wordsExplained(a.Syntax, i) && len(t.Words) == 0 {
				t.Other = true
			}
		case plainChoice(text):
			// A choice of symbols defined below.
		default:
			t.Other = true
		}
	}
	keywords := a.Completion["arg"]
	if empty || truncated {
		// No syntax, or a list cut short: the completions show the rest.
		for _, c := range a.Completion["none"] {
			if test := isTestItem(arg, c); routerObjects[c] || test {
				if test {
					t.Names = true
					t.ItemNames = append(t.ItemNames, c)
				}
				t.Other = true // a name of another item
				continue
			}
			keywords = append(keywords, strings.Trim(c, `"`))
		}
		for style := range a.Completion {
			if style != "arg" && style != "none" {
				t.Names = true
				t.ItemNames = append(t.ItemNames, a.Completion[style]...)
				t.Other = true // obj-dynamic, dir: names of items or files
			}
		}
	}
	if empty {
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
		if isTestItem(arg, w) {
			t.Names = true
			t.ItemNames = append(t.ItemNames, w)
			t.Other = true // names an interface: a reference, not an enum
			continue
		}
		if routerObjects[w] {
			t.Open = true // other items of the kind can be named too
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

// uniqueSorted sorts s and drops empty and repeated values.
func uniqueSorted(s []string) []string {
	slices.Sort(s)
	return slices.DeleteFunc(slices.Compact(s), func(v string) bool { return v == "" })
}

// timeRange is the shortest and the longest time, where the syntax has a range that is
// one: 0s..7101w3d6h28m15s is every time that RouterOS can hold.
func (t rosType) timeRange() (lo, hi time.Duration, ok bool) {
	if len(t.Times) != 2 || len(t.Words) > 0 {
		return 0, 0, false
	}
	lo, err1 := routeros.ParseDuration(t.Times[0], time.Second)
	hi, err2 := routeros.ParseDuration(t.Times[1], time.Second)
	if err1 != nil || err2 != nil || lo == 0 && hi >= math.MaxUint32*time.Second {
		return 0, 0, false
	}
	return lo, hi, true
}

// timeValidation is the check of the range, "" without one. Whole seconds that an int of a
// 32-bit system holds are numbers there, and others are as RouterOS writes them.
func (t rosType) timeValidation() string {
	lo, hi, ok := t.timeRange()
	switch {
	case !ok:
		return ""
	case lo%time.Second == 0 && hi%time.Second == 0 && hi <= math.MaxInt32*time.Second:
		return fmt.Sprintf("ValidationDurationBetween(%d, %d)", lo/time.Second, hi/time.Second)
	}
	return fmt.Sprintf("ValidationTimeBetween(%q, %q)", t.Times[0], t.Times[1])
}

// timesWithin are two times that the syntax allows: these, or else its ends.
func (t rosType) timesWithin(times ...string) []string {
	lo, hi, ok := t.timeRange()
	if !ok {
		return times
	}
	for _, v := range times {
		if d, err := routeros.ParseDuration(v, time.Second); err != nil || d < lo || d > hi {
			return t.Times
		}
	}
	return times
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

// openWords are the words of an argument without syntax: they can be all that it takes, or a part. With numbers those
// count as words, too (the version 4 or 5 of /ip/socks).
func (t rosType) openWords(numbers bool) []string {
	if !t.Open || t.Bool || t.Names || t.Other {
		return nil
	}
	words := slices.Clone(t.Words)
	for _, i := range t.Ints {
		if numbers && i.Min == i.Max {
			words = append(words, strconv.FormatInt(i.Min, 10))
		}
	}
	return uniqueSorted(words)
}

// numberRanges are the ranges of numbers that the argument takes, "" without one.
func (t rosType) numberRanges() string {
	var out []string
	for _, i := range t.Ints {
		if i.Min != i.Max {
			out = append(out, fmt.Sprintf("%d..%d", i.Min, i.Max))
		}
	}
	return strings.Join(uniqueSorted(out), " and ")
}

// asksList is true when the syntax leaves open whether the argument takes one
// value or several.
func (t rosType) asksList() bool {
	return !t.List && !t.Bool && (t.Part || !t.Time && (t.Other || t.Plural))
}

// typeProblem is a provider attribute whose type does not match RouterOS.
type typeProblem struct {
	Kind   string // see problemKinds
	Detail string
}

// problemKinds explains each kind of type problem, with the ADR-0003 group
// of its fix: (a) widening, minor release with a state upgrader; (b) a fix
// that keeps the type in the state, patch release; (c) a change existing
// configurations cannot survive: a minor release, with a state upgrader
// where the type in the state changes, and release notes that say what to
// change in the configuration (it does not wait for a 3.0).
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
	"abbreviation": "the provider takes the start of a keyword, which RouterOS completes, so every plan shows a change: " +
		"go run ./tools/schema_changes -keywords (b)",
	// From what the probe saw when it wrote the argument or added an item.
	"set-order": "a set, but RouterOS keeps the order given (list probe): a list if the order means " +
		"something, which known_types.txt says (c)",
	"list-sorted": "a list, but RouterOS sorts the values or drops duplicates (list probe): " +
		"another order shows a change (c)",
	"normalised": "RouterOS reads back another form of the value written (list probe), " +
		"and no DiffSuppressFunc takes it for the same (b)",
	// Breaking: a configuration that leaves an optional attribute out (an
	// imported item, a value RouterOS fills) fails to plan once it is
	// required.
	"required":     "RouterOS requires the argument to add an item; the attribute is optional (c)",
	"not-required": "the attribute is required; RouterOS adds an item without it (b)",
	"not-computed": "RouterOS picks a value of its own for a new item; the attribute is not Computed (b)",
	"fixed": "RouterOS refuses or ignores a change after the add, or gives the item another id (list probe); the " +
		"attribute has no ForceNew, so a change fails to apply, applies and shows again on every plan, or loses " +
		"the item, instead of replacing it (b)",
	// Not a type problem but a gap: the line says why the probe cannot tell
	// yet (todo:, never ok:).
	"not-probed": "only the list probe can tell a list from one value, and it has no verdict (?)",
}

// typeProblems compares one attribute with the RouterOS argument.
func typeProblems(attr *schema.Schema, t rosType) []typeProblem {
	var out []typeProblem
	isList := attr.Type == schema.TypeList || attr.Type == schema.TypeSet
	if t.Unknown || t.Part {
		// The syntax describes only a part of the value.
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
		case t.Time:
			add("int-time", "") // also next to numbers: 10 and 10s mean other things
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
	out = append(out, t.Words...)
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
// intervals: 60s and 60, which RouterOS reads as seconds, are no change of 1m in
// the configuration, and 60s is one of 2m and of 30s. It is run rather than
// compared with TimeEqual, as some attributes compare times in a way of their
// own (TimeValueEqual). TimeLeftEqual hides every longer time, so an attribute
// that uses it needs a line in known_types.txt that says that RouterOS counts
// the time down.
func timeSuppress(s *schema.Schema) bool {
	if s.DiffSuppressFunc == nil {
		return false
	}
	res := &schema.Resource{Schema: map[string]*schema.Schema{"attr": s}}
	return diffSuppressed(res, "attr", s, "1m", "60s") && diffSuppressed(res, "attr", s, "1m", "60") &&
		!diffSuppressed(res, "attr", s, "2m", "60s") && !diffSuppressed(res, "attr", s, "30s", "60s")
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
func checkTypes(dumps map[string]syntaxDump, lists map[string]probeDump, manual map[string]manualVerdict) []typeFinding {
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
			numeric := reNumeric.FindString(v)
			for tf, mt := range providerArgs(res.Schema, routeros.AttributeDrift(numeric, path)) {
				a, ok := dumps[v].get(path, mt)
				if !ok {
					continue // not in this release, or hardware only: the name check covers it
				}
				attr := attrSchema(res.Schema, tf)
				t := classify(mt, a)
				problems := typeProblems(attr, t)
				pd, hasProbe := lists[v]
				b, probed := pd.argOf(path, mt)
				obs := b.verdict()
				fromManual := false
				if m, ok := manual[path+" "+tf]; ok && obs == obsUnknown {
					obs, fromManual = m.Obs, true
				}
				problems = append(problems, probeProblems(attr, obs, problems)...)
				problems = append(problems, behaviorProblems(res, tf, attr, b)...)
				problems = append(problems, addProblems(res, tf, mt, attr, pd.Menus[path])...)
				if hasProbe && needsProbe(attr, t) && (!probed || obs == obsUnknown) && !fromManual &&
					!hardwareVerdict(lists, path, mt) && !chrVerdict(lists, dumps, v, path, mt) && !newMenuVerdict(lists, dumps, v, path, mt) {
					detail := "not probed"
					if probed {
						detail = "no verdict"
					}
					problems = append(problems, typeProblem{"not-probed", detail})
				}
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

// hardwareRelease tells a release of a real test router (7.25.3-hapac3, of
// -hardware) from a CHR's (7.25.3, 7.25.3-arm64).
func hardwareRelease(v string) bool {
	_, suffix, ok := strings.Cut(v, "-")
	return ok && suffix != "arm64"
}

// hardwareVerdict tells whether the probe of a real test router has a
// verdict for the argument: a menu a CHR cannot add an item to (wireless,
// LTE, the switch chip) is then settled for every release, as its findings
// come with the hardware release.
func hardwareVerdict(lists map[string]probeDump, path, arg string) bool {
	for v, pd := range lists {
		if b, ok := pd.argOf(path, arg); ok && hardwareRelease(v) && b.verdict() != obsUnknown {
			return true
		}
	}
	return false
}

// chrVerdict tells whether, for a release of a real test router, the probe
// of a CHR of the same version has a verdict for the argument, whose syntax
// is the same on both: a menu the router could not add an item to (a
// container without its setup) is then settled there too, as the probe of
// the CHR is the one that covers it. Where the syntax differs, the
// argument may be another one on the router, which the CHR's verdict does
// not settle.
func chrVerdict(lists map[string]probeDump, dumps map[string]syntaxDump, v, path, arg string) bool {
	if !hardwareRelease(v) {
		return false
	}
	mine, ok := dumps[v].get(path, arg)
	if !ok {
		return false
	}
	base, _, _ := strings.Cut(v, "-")
	for _, chr := range []string{base, base + "-arm64"} {
		theirs, ok := dumps[chr].get(path, arg)
		if !ok || theirs.Cmd != mine.Cmd || !reflect.DeepEqual(theirs.Syntax, mine.Syntax) {
			continue
		}
		if b, ok := lists[chr].argOf(path, arg); ok && b.verdict() != obsUnknown {
			return true
		}
	}
	return false
}

// newMenuVerdict tells whether, for a release whose probe never saw the menu, that of
// another release has a verdict for the argument, whose syntax is the same on both. The
// workflow "Menu probe" measures a new menu on the three channels of the day only.
func newMenuVerdict(lists map[string]probeDump, dumps map[string]syntaxDump, v, path, arg string) bool {
	if _, ok := lists[v].Menus[path]; ok {
		return false
	}
	for key := range lists[v].Args {
		if menu, _, _ := strings.Cut(key, " "); menu == path {
			return false
		}
	}
	mine, ok := dumps[v].get(path, arg)
	if !ok {
		return false
	}
	for other, pd := range lists {
		theirs, ok := dumps[other].get(path, arg)
		if !ok || theirs.Cmd != mine.Cmd || !reflect.DeepEqual(theirs.Syntax, mine.Syntax) {
			continue
		}
		if b, ok := pd.argOf(path, arg); ok && b.verdict() != obsUnknown {
			return true
		}
	}
	return false
}

// manualVerdictsFile holds verdicts from the MikroTik manual for arguments
// no test router can probe (manual_verdicts.txt): not a probe's verdict.
const manualVerdictsFile = "tools/schema_changes/manual_verdicts.txt"

// manualVerdict is one line of manual_verdicts.txt.
type manualVerdict struct {
	Obs    listObservation
	Reason string // "manual: <url> ...", the page and section it rests on
}

// loadManualVerdicts reads lines of "path attribute list|single # manual:
// https://manual.mikrotik.com/... why", keyed by "path attribute".
func loadManualVerdicts(file string) (map[string]manualVerdict, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	out := map[string]manualVerdict{}
	for n, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		body, reason, _ := strings.Cut(line, "#")
		reason = strings.TrimSpace(reason)
		f := strings.Fields(body)
		bad := func(why string) error { return fmt.Errorf("%s:%d: %s", file, n+1, why) }
		if len(f) != 3 || (f[2] != string(obsList) && f[2] != string(obsSingle)) {
			return nil, bad(`want "path attribute list|single # manual: <url> ..."`)
		}
		if !strings.HasPrefix(reason, "manual: https://manual.mikrotik.com/") {
			return nil, bad("the reason starts with manual: and the manual's page (https://manual.mikrotik.com/...)")
		}
		key := f[0] + " " + f[1]
		if _, dup := out[key]; dup {
			return nil, bad(key + " twice")
		}
		out[key] = manualVerdict{listObservation(f[2]), reason}
	}
	return out, nil
}

// unusedManual lists the lines of manual_verdicts.txt of no use: an
// attribute no provider resource has, or one a probe has a verdict of (the
// router wins).
func unusedManual(lists map[string]probeDump, manual map[string]manualVerdict) []string {
	var out []string
	for _, key := range slices.Sorted(maps.Keys(manual)) {
		path, tf, _ := strings.Cut(key, " ")
		arg, ok := providerArg(path, tf)
		if !ok {
			out = append(out, key+": in manual_verdicts.txt but no provider attribute, remove the line")
			continue
		}
		for _, v := range slices.Sorted(maps.Keys(lists)) {
			if b, ok := lists[v].argOf(path, arg); ok && b.verdict() != obsUnknown {
				out = append(out, key+": in manual_verdicts.txt but the probe of "+v+" has a verdict (the router wins), remove the line")
				break
			}
		}
	}
	return out
}

// providerArg returns the RouterOS argument of a provider attribute.
func providerArg(path, tf string) (string, bool) {
	for _, res := range routeros.Provider().ResourcesMap {
		p, ok := res.Schema[routeros.MetaResourcePath]
		if !ok || p.Default.(string) != path {
			continue
		}
		for name, mt := range providerArgs(res.Schema, nil) {
			if name == tf {
				return mt, true
			}
		}
	}
	return "", false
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
	return sortVersions(slices.Collect(maps.Keys(dumps)))
}

// rePreRelease is the beta or rc of a version.
var rePreRelease = regexp.MustCompile(`(beta|rc)(\d+)$`)

// sortVersions sorts RouterOS versions as versions (7.9 before 7.10, 7.26rc9
// before 7.26rc10 before 7.26), an architecture (7.25.3-arm64) after its version, and
// anything else (docs) last.
func sortVersions(v []string) []string {
	parse := func(s string) *version.Version {
		n, _, _ := strings.Cut(s, "-")
		// 7.26-rc.10: only a part that is a number is compared as one.
		p, err := version.NewVersion(rePreRelease.ReplaceAllString(n, "-$1.$2"))
		if err != nil {
			return nil
		}
		return p
	}
	slices.SortFunc(v, func(a, b string) int {
		pa, pb := parse(a), parse(b)
		switch {
		case pa == nil && pb == nil:
			return strings.Compare(a, b)
		case pa == nil:
			return 1
		case pb == nil:
			return -1
		}
		if c := pa.Compare(pb); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	return v
}

// versionAfter is true when a is a later version than b.
func versionAfter(a, b string) bool { return a != b && sortVersions([]string{a, b})[1] == a }

// knownType is a line of known_types.txt: why the finding stays, and for
// kinds with values (rejects, enum) the values it was accepted with.
type knownType struct {
	Reason string
	Values []string
}

// valueKinds are the kinds whose line lists the values: a change of them
// (the validation refuses one more value, RouterOS has a new keyword) is a
// new finding.
var valueKinds = map[string]bool{"rejects": true, "enum": true, "abbreviation": true}

// values are the values of a finding of a valueKinds kind, of all versions.
func (f typeFinding) values() []string {
	var out []string
	for _, d := range f.Detail {
		for _, v := range strings.Split(d, ", ") {
			out = append(out, v)
		}
	}
	return uniqueSorted(out)
}

// reportTypes prints the type findings that known does not list and the
// entries of known that match nothing, and returns how many there are.
// known maps "path attribute kind" to its line.
func reportTypes(out io.Writer, findings []typeFinding, known map[string]knownType, verbose bool) int {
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
		k, ok := known[f.key()]
		if ok {
			used[f.key()] = true
		}
		if ok && valueKinds[f.Kind] && !slices.Equal(k.Values, f.values()) {
			fmt.Fprintf(out, "%s; known_types.txt lists %s, now %s: fix the provider, or the line\n", line,
				knownValues(k.Values), knownValues(f.values()))
			problems++
			continue
		}
		if ok {
			if verbose {
				fmt.Fprintf(out, "  %s (known: %s)\n", line, k.Reason)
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

// knownValues writes values as known_types.txt does: separated by commas,
// a space as %20 (xx xx xx xx xx xx of radius-mac-format) and a comma as %2C
// (ro,noexec of a container mount).
var (
	valueEscaper   = strings.NewReplacer(" ", "%20", ",", "%2C")
	valueUnescaper = strings.NewReplacer("%20", " ", "%2C", ",")
)

func knownValues(values []string) string {
	var out []string
	for _, v := range values {
		out = append(out, valueEscaper.Replace(v))
	}
	return strings.Join(out, ",")
}

func sortedVersionKeys(m map[string]string) []string {
	return sortVersions(slices.Collect(maps.Keys(m)))
}

// reReason is the start of a reason: the ADR-0003 group of the kind, or
// ok: for a finding that was looked at and is not a problem.
var reReason = regexp.MustCompile(`^(\(([abc])\) |ok: |todo: )`)

// loadKnownTypes reads lines of "path attribute kind # reason", with
// kind=v1,v2 for the kinds that list values.
func loadKnownTypes(path string) (map[string]knownType, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	known := map[string]knownType{}
	for i, line := range strings.Split(string(b), "\n") {
		entry, reason, _ := strings.Cut(line, "#")
		f := strings.Fields(entry)
		if len(f) == 0 {
			continue
		}
		where := fmt.Sprintf("%s:%d", path, i+1)
		if len(f) != 3 {
			return nil, fmt.Errorf("%s: want \"path attribute kind # reason\"", where)
		}
		kind, values, hasValues := strings.Cut(f[2], "=")
		if problemKinds[kind] == "" {
			return nil, fmt.Errorf("%s: kind %q is not one of %s", where, kind, strings.Join(sortedKinds(), ", "))
		}
		if hasValues != valueKinds[kind] {
			return nil, fmt.Errorf("%s: a line of rejects, enum or abbreviation lists the values (kind=v1,v2), no other does", where)
		}
		reason = strings.TrimSpace(reason)
		m := reReason.FindStringSubmatch(reason)
		start := "(" + group(kind) + ") "
		if group(kind) == "?" {
			start = "todo: " // not-probed: why the probe cannot tell yet
		}
		switch {
		case group(kind) == "?" && (m == nil || m[1] != start):
			// A gap is never fine: the probe has yet to tell.
			return nil, fmt.Errorf("%s: the reason starts with %q for %s", where, start, kind)
		case m == nil || (m[1] != "ok: " && m[1] != start):
			return nil, fmt.Errorf("%s: the reason starts with %q for %s, or \"ok: \" for a finding that is not a problem",
				where, start, kind)
		}
		k := knownType{Reason: reason}
		if hasValues {
			for _, v := range strings.Split(values, ",") {
				k.Values = append(k.Values, valueUnescaper.Replace(v))
			}
			k.Values = uniqueSorted(k.Values)
		}
		known[f[0]+" "+f[1]+" "+kind] = k
	}
	return known, nil
}

func sortedKinds() []string {
	return slices.Sorted(maps.Keys(problemKinds))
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
func typesMarkdown(out io.Writer, findings []typeFinding, known map[string]knownType, versions []string) {
	titles := map[string]string{
		"a":  "(a) Widening: minor release with a state upgrader",
		"b":  "(b) Fix without a type change in the state: patch release",
		"c":  "(c) Configuration change: minor release, a state upgrader where the state type changes, release notes say what to change",
		"?":  "Not probed: only the list probe can tell a list from one value",
		"ok": "Checked, not a problem",
	}
	type row struct{ kind, path string }
	for _, g := range []string{"a", "b", "c", "?", "ok"} {
		attrs := map[row][]string{}
		var rows []row
		count := 0
		for _, f := range findings {
			reason := known[f.key()].Reason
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
