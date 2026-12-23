package main

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// docsSource is the version key of findings whose type comes from the
// MikroTik manual, not from a router.
const docsSource = "docs"

// docsType is the type of an argument as the MikroTik manual gives it, for
// menus CHR does not have (switch chip, PoE, RouterBOARD settings): a
// weaker source than a router, used only where no syntax dump has the
// argument.
type docsType struct {
	Type    rosType
	Default string // "" when the manual gives none
	URL     string
}

// loadDocsTypes reads lines of "path argument type default url". The type
// is a choice of alternatives separated by |: yes and no alone (a bool),
// ranges of whole numbers (0..4095), time, decimal, string, other (an
// address, the name of another item), and keywords; list: before it makes
// it a list of them. A default of - means none.
func loadDocsTypes(path string) (map[string]docsType, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]docsType{}
	for i, line := range strings.Split(string(b), "\n") {
		line, _, _ = strings.Cut(line, "#")
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if len(f) != 5 || !strings.HasPrefix(f[4], "https://manual.mikrotik.com/") && !strings.HasPrefix(f[4], "https://help.mikrotik.com/") {
			return nil, fmt.Errorf("%s:%d: want \"path argument type default url\" with a manual.mikrotik.com url",
				path, i+1)
		}
		t, err := parseDocsType(f[2])
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %v", path, i+1, err)
		}
		d := docsType{Type: t, URL: f[4]}
		if f[3] != "-" {
			d.Default = f[3]
		}
		key := f[0] + " " + f[1]
		if _, dup := out[key]; dup {
			return nil, fmt.Errorf("%s:%d: %s twice", path, i+1, key)
		}
		out[key] = d
	}
	return out, nil
}

func parseDocsType(s string) (rosType, error) {
	var t rosType
	if rest, ok := strings.CutPrefix(s, "list:"); ok {
		t.List = true
		s = rest
	}
	t.Top = s
	for _, alt := range strings.Split(s, "|") {
		switch {
		case alt == "time":
			t.Time = true
		case alt == "decimal":
			t.Decimal = true
		case alt == "string":
			t.String = true
		case alt == "other":
			t.Other = true
		case reNumber.MatchString(alt): // a number among keywords, as classify reads it
			n, err := strconv.ParseInt(alt, 10, 64)
			if err != nil {
				return t, fmt.Errorf("number %q: %v", alt, err)
			}
			t.Ints = append(t.Ints, intRange{n, n})
		case reIntRange.MatchString(alt):
			m := reIntRange.FindStringSubmatch(alt)
			lo, err1 := strconv.ParseInt(m[1], 10, 64)
			hi, err2 := strconv.ParseInt(m[2], 10, 64)
			if err1 != nil || err2 != nil || lo > hi {
				return t, fmt.Errorf("range %q: want decimal min..max", alt)
			}
			t.Ints = append(t.Ints, intRange{lo, hi})
		case reWord.MatchString(alt):
			t.Words = append(t.Words, alt)
		default:
			return t, fmt.Errorf("type %q: want ranges, time, decimal, string, other or keywords, separated by |", alt)
		}
	}
	t.Words = uniqueSorted(t.Words)
	if len(t.Words) == 2 && t.Words[0] == "no" && t.Words[1] == "yes" && len(t.Ints) == 0 && !t.Time &&
		!t.String && !t.Other && !t.Decimal {
		t.Bool, t.Words = true, nil
	}
	return t, nil
}

// checkDocsTypes compares the attributes no syntax dump has with the
// manual's types. It also returns the lines of docsTypes that are of no
// use: a dump has the argument (the router wins), or no attribute takes it.
func checkDocsTypes(dumps map[string]syntaxDump, docs map[string]docsType) (findings []typeFinding, unused []string) {
	used, seen := map[string]bool{}, map[string]bool{}
	newest := newestRelease(dumps)
	for _, res := range routeros.Provider().ResourcesMap {
		p, ok := res.Schema[routeros.MetaResourcePath]
		if !ok {
			continue
		}
		path := p.Default.(string)
		for tf, mt := range providerArgs(res.Schema, routeros.AttributeDrift(newest, path)) {
			key := path + " " + mt
			d, ok := docs[key]
			if !ok {
				continue
			}
			used[key] = true
			if inAnyDump(dumps, path, mt) {
				continue
			}
			for _, pr := range typeProblems(attrSchema(res.Schema, tf), d.Type) {
				f := typeFinding{Path: path, Attr: tf, Kind: pr.Kind, Detail: map[string]string{docsSource: pr.Detail},
					URL: d.URL}
				if !seen[f.key()] { // two resources of one menu (switch VLANs of CRS1xx and CRS3xx)
					seen[f.key()] = true
					findings = append(findings, f)
				}
			}
		}
	}
	for key := range docs {
		path, arg, _ := strings.Cut(key, " ")
		switch {
		case !used[key]:
			unused = append(unused, key+": in docs_types.txt but no provider attribute takes it, remove the line")
		case inAnyDump(dumps, path, arg):
			unused = append(unused, key+": in docs_types.txt but a syntax dump has it (the router wins), remove the line")
		}
	}
	sort.Strings(unused)
	return findings, unused
}

// allTypeFindings returns the findings of the syntax dumps, the list probe
// and the manual, and the lines of the manual's types that are of no use.
func allTypeFindings(dumps map[string]syntaxDump, lists map[string]probeDump,
	docs map[string]docsType, manual map[string]manualVerdict) ([]typeFinding, []string) {
	findings := checkTypes(dumps, lists, manual)
	fromDocs, unused := checkDocsTypes(dumps, docs)
	unused = append(unused, unusedManual(lists, manual)...)
	findings = append(findings, fromDocs...)
	findings = append(findings, abbreviationFindings(dumps)...)
	sort.Slice(findings, func(i, j int) bool { return findings[i].key() < findings[j].key() })
	return findings, unused
}

// newestRelease is the numeric version of the newest dump: the manual
// describes the current RouterOS, so its names are those of the newest.
func newestRelease(dumps map[string]syntaxDump) string {
	v := sortedVersions(dumps)
	if len(v) == 0 {
		return ""
	}
	return reNumeric.FindString(v[len(v)-1])
}

func inAnyDump(dumps map[string]syntaxDump, path, arg string) bool {
	for _, d := range dumps {
		if _, ok := d.get(path, arg); ok {
			return true
		}
	}
	return false
}

// docsDefaults writes the attributes whose Default differs from the
// manual's default, for ADR-0003 rule 8. They do not fail the check: the
// manual is often behind RouterOS.
func docsDefaults(out io.Writer, dumps map[string]syntaxDump, docs map[string]docsType) {
	var rows []string
	newest := newestRelease(dumps)
	for _, res := range routeros.Provider().ResourcesMap {
		p, ok := res.Schema[routeros.MetaResourcePath]
		if !ok {
			continue
		}
		path := p.Default.(string)
		for tf, mt := range providerArgs(res.Schema, routeros.AttributeDrift(newest, path)) {
			d, ok := docs[path+" "+mt]
			if !ok || d.Default == "" {
				continue
			}
			attr := attrSchema(res.Schema, tf)
			if attr.Default == nil || sameDefault(attr, d.Default) {
				continue
			}
			rows = append(rows, fmt.Sprintf("| `%s` | `%s` | `%v` | `%s` | [docs](%s) |", path, tf, attr.Default,
				d.Default, d.URL))
		}
	}
	if len(rows) == 0 {
		return
	}
	sort.Strings(rows)
	fmt.Fprintf(out, "\n#### Defaults different from the manual: %d\n\n", len(rows))
	fmt.Fprintln(out, "| Path | Attribute | Provider | Manual | Source |")
	fmt.Fprintln(out, "|---|---|---|---|---|")
	for _, r := range rows {
		fmt.Fprintln(out, r)
	}
}

func sameDefault(attr *schema.Schema, manual string) (same bool) {
	got := fmt.Sprint(attr.Default)
	switch attr.Type {
	case schema.TypeBool:
		return (got == "true") == (manual == "yes" || manual == "true")
	case schema.TypeString:
		if timeSuppress(attr) {
			// TimeEqual looks at the configuration first, which there is
			// none of here: compare the text then.
			defer func() {
				if recover() != nil {
					same = strings.EqualFold(got, manual)
				}
			}()
			return attr.DiffSuppressFunc("", got, manual, nil)
		}
	}
	return strings.EqualFold(got, manual)
}
