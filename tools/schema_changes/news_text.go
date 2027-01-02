package main

import (
	"regexp"
	"strings"
	"text/template"
	"unicode"
)

// Names and texts of a release are foreign: they come from RouterOS, through a site
// that we do not run, and a reader of the report may be a program that follows
// instructions. So:
//
//   - a name goes into a title or a command only when it looks like one (reMenu,
//     reArgument): letters, digits, dots, slashes and dashes;
//   - every other text is cleaned and cut (foreign) when it comes in, and is between
//     backticks (code) in the Markdown, which nothing in it can end.

var (
	reMenu     = regexp.MustCompile(`^(/[a-z0-9][a-z0-9-]{0,40})+$`)
	reArgument = regexp.MustCompile(`^[a-z0-9][a-z0-9./-]{0,60}$`) // supported-rates-a/g, 802.3-sap
)

// foreign makes one short line of a text: without control characters, and without the
// invisible ones that change the order of letters or hide text.
func foreign(s string, most int) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r): // also U+202E, U+200B, and what is no UTF-8
			return -1
		case r == unicode.ReplacementChar:
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > most {
		s = string(r[:most]) + "..."
	}
	return s
}

// code puts a text between backticks. A backtick in it becomes an apostrophe.
func code(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(foreign(s, 2*maxDefinition), "`", "'"))
	if s == "" {
		return "(empty)"
	}
	return "`" + s + "`"
}

// codes is a list of names or words, each between backticks.
func codes(list []string) string {
	if len(list) == 0 {
		return "none"
	}
	out := make([]string, len(list))
	for i, w := range list {
		out[i] = code(w)
		if i == maxWords {
			return strings.Join(out[:i], ", ") + ", ..."
		}
	}
	return strings.Join(out, ", ")
}

// groupTitles are the headings of the notes.
var groupTitles = []struct{ Group, Title string }{
	{noteHave, "The provider has it already"},
	{noteDecided, "Left out before, with a reason: does the reason still hold?"},
	{noteNoEffect, "No effect on the provider"},
	{noteNotOurs, "Not ours: menus that the provider leaves out on purpose"},
	{noteState, "New menus that only show a state"},
}

// markdown writes the report for a person, or an LLM.
func (r *newsReport) markdown() (string, error) {
	t, err := template.New("report.md.tmpl").Funcs(template.FuncMap{
		"code": code, "words": codes,
		"groups": func() any { return groupTitles },
		"notes": func(group string) (out []newsNote) {
			for _, n := range r.Notes {
				if n.Group == group {
					out = append(out, n)
				}
			}
			return out
		},
		"order": func() []string { return recipeOrder },
		"inc":   func(i int) int { return i + 1 },
		"kind":  func(k string) (n int) { return r.count(k) },
	}).ParseFS(newsFiles, "news/report.md.tmpl")
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if err := t.Execute(&b, r); err != nil {
		return "", err
	}
	// The template leaves empty lines where a part is missing.
	return regexp.MustCompile(`\n{3,}`).ReplaceAllString(strings.TrimSpace(b.String()), "\n\n") + "\n", nil
}

// count is the number of tasks of a kind.
func (r *newsReport) count(kind string) (n int) {
	for _, t := range r.Tasks {
		if t.Kind == kind {
			n++
		}
	}
	return n
}
