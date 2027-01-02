package main

import (
	"slices"
)

// publishedSyntax is what a published schema says about the value of an argument, in the form of a
// syntax dump, so that classify reads both. The tree of x86 has the definition (desc), the one of
// arm64 also what the console completes. It has neither for about a quarter of the arguments, and a
// definition only where it is a single line.
func publishedSyntax(s Schema, menu, arg string) argSyntax {
	dir := s.node(menu)
	for _, cmd := range []string{"set", "add"} { // as in a syntax dump: add only for what set does not take
		c, _ := dir[cmd].(map[string]any)
		a, ok := c[arg].(map[string]any)
		if !ok {
			continue
		}
		out := argSyntax{Cmd: cmd}
		if desc, _ := a["desc"].(string); desc != "" {
			out.Syntax = []syntaxNode{{Kind: "d", Text: desc}}
		}
		completion, _ := a["_completion"].(map[string]any)
		for word, v := range completion {
			c, _ := v.(map[string]any)
			style, _ := c["style"].(string)
			if style == "" || style == "syntax-meta" {
				continue
			}
			if out.Completion == nil {
				out.Completion = map[string][]string{}
			}
			out.Completion[style] = append(out.Completion[style], word)
		}
		for _, words := range out.Completion {
			slices.Sort(words)
		}
		return redactMACs(out)
	}
	return argSyntax{}
}

// commandsOf are the commands of a menu that take an argument.
func commandsOf(s Schema, menu, arg string) []string {
	var out []string
	dir := s.node(menu)
	for _, cmd := range []string{"add", "set"} {
		c, _ := dir[cmd].(map[string]any)
		if a, _ := c[arg].(map[string]any); a["_type"] == "arg" {
			out = append(out, cmd)
		}
	}
	return out
}
