package main

import (
	"bytes"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

func TestKeywordsUpToDate(t *testing.T) {
	t.Chdir("../..")
	dumps, err := loadSyntaxDumps(syntaxDir)
	if err != nil {
		t.Fatal(err)
	}
	known, err := loadKnownTypes("tools/schema_changes/known_types.txt")
	if err != nil {
		t.Fatal(err)
	}
	want, err := keywordsSource(dumps, known)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(keywordsFile)
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("%s is not what the syntax dumps give (%v): go run ./tools/schema_changes -keywords", keywordsFile, err)
	}

	// Every keyword passes the check, in every release that has it.
	uses, _ := keywordUses(dumps)
	for _, u := range uses {
		for _, w := range u.words {
			for _, v := range []string{w, "!" + w, w + ":5"} {
				if err := u.accepts(v); err != nil && strings.Contains(err.Error(), routeros.AbbreviationMessage) {
					t.Errorf("%s %s refuses %q: %v", u.path, u.attr, v, err)
				}
			}
		}
	}
}

// The name of an item of the test router is a keyword elsewhere.
func TestIsTestItem(t *testing.T) {
	for arg, want := range map[string]bool{
		"address-pool dhcp": true, "next-pool dhcp": true, "remote-address dhcp": true, "multicast-helper dhcp": false,
		"configuration.multicast-helper dhcp": false, "service dhcp": false, "interface bridge": true, "mode bridge": false,
		"topics bridge": false, "interface ether1": true, "horizon none": false,
	} {
		arg, value, _ := strings.Cut(arg, " ")
		if got := isTestItem(arg, value); got != want {
			t.Errorf("isTestItem(%q, %q) = %v", arg, value, got)
		}
	}
}

// A number is the start of a word unless the attribute takes numbers, too.
func TestKeywordNumbers(t *testing.T) {
	node := func(text string) argSyntax {
		return argSyntax{Syntax: []syntaxNode{{Kind: "d", Symbol: "Horizon", Text: text}}, Completion: map[string][]string{"none": {"none", "9-kill"}}}
	}
	for name, tt := range map[string]struct {
		dumps   map[string]syntaxDump
		numbers bool
		words   string
	}{
		"only words":                 {map[string]syntaxDump{"7.25.3": {"/interface/bridge/port horizon": node("")}}, false, "9-kill|none"},
		"numbers in one release":     {map[string]syntaxDump{"7.25.3": {"/interface/bridge/port horizon": node("")}, "7.26": {"/interface/bridge/port horizon": node("0..10")}}, true, "9-kill|none"},
		"one number among the words": {map[string]syntaxDump{"7.25.3": {"/interface/bridge/port horizon": {Completion: map[string][]string{"none": {"0", "0-off", "9-kill"}}}}}, false, "0|0-off|9-kill"},
	} {
		uses, _ := keywordUses(tt.dumps)
		if len(uses) != 1 || uses[0].numbers != tt.numbers || strings.Join(uses[0].words, "|") != tt.words {
			t.Errorf("%s: %+v", name, uses)
		}
	}
	// The check of the schema tries digits, too.
	any := func(string) error { return nil }
	if open, _ := (keywordUse{words: []string{"9-kill"}, accepts: func(v string) error {
		if v == "9" {
			return nil
		}
		return errors.New("refused")
	}}).abbreviated(); len(open) != 1 {
		t.Error("9 for 9-kill is not found")
	}
	if open, _ := (keywordUse{words: []string{"802"}, numbers: true, accepts: any}).abbreviated(); len(open) != 0 {
		t.Errorf("a number is taken for an abbreviation of %q", open)
	}
}

// A new attribute whose validation takes the start of a keyword is found.
func TestAbbreviated(t *testing.T) {
	words := []string{"auto", "none", "none-static"}
	for name, tt := range map[string]struct {
		accepts       func(string) error
		open, covered string
	}{
		"any text": {func(string) error { return nil }, "auto,none,none-static", ""},
		"only the words": {func(v string) error {
			return validationError(&schema.Schema{ValidateFunc: validation.StringInSlice(words, false)}, v)
		}, "", ""},
		"the table": {func(v string) error {
			if _, full := (routeros.Keywords{Words: words}).Abbreviated(v); len(full) > 0 {
				return errors.New(routeros.AbbreviationMessage)
			}
			return nil
		}, "", "auto,none,none-static"},
		"one word missing": {func(v string) error {
			if strings.HasPrefix("auto", v) {
				return nil
			}
			return errors.New("refused")
		}, "auto", ""},
	} {
		open, covered := keywordUse{words: words, accepts: tt.accepts}.abbreviated()
		if o, c := strings.Join(open, ","), strings.Join(covered, ","); o != tt.open || c != tt.covered {
			t.Errorf("%s: open %q, covered %q, want %q and %q", name, o, c, tt.open, tt.covered)
		}
	}
}

func TestKeywordUses(t *testing.T) {
	dump := func(completion map[string][]string) syntaxDump {
		return syntaxDump{"/interface/bridge/port horizon": {Completion: completion}}
	}
	for name, tt := range map[string]struct {
		dumps map[string]syntaxDump
		want  []string // nil: not checked
	}{
		"the words of all releases": {map[string]syntaxDump{
			"7.25.3": dump(map[string][]string{"none": {"none"}}), "7.26": dump(map[string][]string{"none": {"none", "auto"}}),
		}, []string{"auto", "none"}},
		"default next to a keyword": {map[string]syntaxDump{
			"7.25.3": dump(map[string][]string{"none": {"default", "yes"}}),
		}, []string{"default", "yes"}},
		"names of interfaces in one release": {map[string]syntaxDump{
			"7.25.3": dump(map[string][]string{"none": {"none"}}), "7.26": dump(map[string][]string{"none": {"none", "ether1"}}),
		}, nil},
	} {
		var got []string
		uses, skipped := keywordUses(tt.dumps)
		if names := skipped["/interface/bridge/port horizon"]; (tt.want == nil) != slices.Equal(names, []string{"ether1"}) {
			t.Errorf("%s: left out for %q", name, names)
		}
		for _, u := range uses {
			if u.path == "/interface/bridge/port" && u.attr == "horizon" {
				got = u.words
			}
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, want %q", name, got, tt.want)
		}
	}
}
