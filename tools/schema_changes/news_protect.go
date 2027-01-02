package main

import (
	"slices"
	"strings"

	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// What protects the router or its clients (ADR-0003, decision 8). A field that the new release does not have leaves a
// configuration that says more than the router does, and a new one is cleared when its line goes. Nobody notices either, so a
// person has to say what each such field protects. The tables of the provider know the old ones.

const protectiveFile = "routeros/provider_protective_attributes.go"

// The answers of protection, from the surest.
const (
	protectsYes   = iota // a table of the provider says so
	protectsMaybe        // the same name protects elsewhere, or sounds like it
	protectsAsk          // nothing says so, which is no answer
)

// protection tells what is known about an argument and the attributes that send it, and why.
func protection(menu, arg string, attributes []string) (answer int, why string) {
	for _, name := range attributes {
		if routeros.Protects(menu, name) {
			return protectsYes, code(name) + " is in `protectiveAttributes`, or a matcher of a rule in `noMatchers`"
		}
		if routeros.ProtectsOff(menu, name) {
			return protectsYes, "the `false` of " + code(name) + " protects (`protectiveFalses`)"
		}
	}
	never := func(string) bool { return false }
	for _, problem := range routeros.UndecidedProtection(menu, false, attributes, never) {
		name, rest, _ := strings.Cut(problem, " ") // "password protects in /a, /b: add it to ..."
		where, _, _ := strings.Cut(rest, ": add it")
		return protectsMaybe, code(name) + " " + where
	}
	if _, risky := riskyOf(menu)[snake(arg)]; risky {
		return protectsMaybe, "`tools/schema_changes/risky.go` has " + code(arg)
	}
	if soundsSecret(arg) || reMayLockOut.MatchString(arg) {
		return protectsMaybe, "the name sounds like it"
	}
	return protectsAsk, ""
}

// protectionGroup are the arguments of a task with the same answer.
type protectionGroup struct{ names, why []string }

func (b *newsBuilder) byProtection(t *newsTask, attributes func(newsArg) []string) (groups [protectsAsk + 1]protectionGroup) {
	for _, a := range t.Arguments {
		answer, why := protection(t.Menu, a.Name, attributes(a))
		g := &groups[answer]
		g.names = append(g.names, a.Name)
		if why != "" && !slices.Contains(g.why, why) {
			g.why = append(g.why, why)
		}
	}
	return groups
}

// goneProtection asks for each argument that is gone whether the router lets in more without it: then nobody may leave it out
// without a word. One that only has other values the router refuses by itself, so it is a question only where it protects.
func (b *newsBuilder) goneProtection(t *newsTask) {
	is := "RouterOS " + b.New.Version
	for _, gone := range []bool{true, false} {
		part := &newsTask{Menu: t.Menu, Arguments: slices.DeleteFunc(slices.Clone(t.Arguments), func(a newsArg) bool { return a.Gone != gone })}
		for answer, g := range b.byProtection(part, func(a newsArg) []string { return a.SentAs }) {
			if len(g.names) == 0 || !gone && answer == protectsAsk {
				continue
			}
			d := newsDecision{Question: "Does the router let in, let through or accept more without " + codes(g.names) + "?"}
			refuse := "the plan refuses a configuration that has it on " + is + ", and says why. The provider does not leave it out."
			if !gone {
				d.Question = "Does a conversion of " + codes(g.names) + " to the values of " + is + " protect less than before?"
				refuse = "no conversion to a weaker value: the plan refuses a value that " + is + " does not take."
			}
			switch answer {
			case protectsYes:
				d.Proposal, d.Why = "Yes: "+refuse, "The provider knows it: "+strings.Join(g.why, "; ")+"."
			case protectsMaybe:
				d.Proposal, d.Why = "Take it as yes until somebody has shown that it is not: "+refuse, "It may protect: "+strings.Join(g.why, "; ")+"."
			default:
				d.Proposal = "Look in the manual what it does. Yes: " + refuse + " No: the provider does not send it to " + is + ", and the description says so."
				d.Why = "No table of the provider and no name says that it protects, and that is no answer."
			}
			t.Decisions = append(t.Decisions, d)
		}
	}
}

// newProtection asks the same of each new argument that a removed line clears: it goes into a table, or a person says why not.
func (b *newsBuilder) newProtection(t *newsTask) {
	part := &newsTask{Menu: t.Menu, Arguments: slices.DeleteFunc(slices.Clone(t.Arguments), func(a newsArg) bool {
		return b.measured.neverCleared(t.Menu, a.Name)
	})}
	for answer, g := range b.byProtection(part, func(a newsArg) []string { return []string{a.Attribute} }) {
		if len(g.names) == 0 {
			continue
		}
		d := newsDecision{Question: "When the line of " + codes(g.names) + " is taken out, does the router let in, let through or accept more than before?"}
		const table = "`protectiveAttributes` (`protectiveFalses`, where its `false` protects) in `" + protectiveFile + "`"
		switch answer {
		case protectsYes:
			d.Proposal, d.Why = "Yes, as the tables in `"+protectiveFile+"` have it. Say so when one of them is no matcher: then it goes into `noMatchers`.",
				upperFirst(strings.Join(g.why, "; "))+"."
		case protectsMaybe:
			d.Proposal, d.Why = "Yes: into "+table+", until somebody has shown that it is not.", "It may protect: "+strings.Join(g.why, "; ")+"."
		default:
			d.Proposal = "Look in the manual what it does. Yes: into " + table + ". No: say why in the pull request."
			d.Why = "The first apply warns about a field of these tables that it clears. No test misses one in a resource by hand."
		}
		t.Decisions = append(t.Decisions, d)
	}
}
