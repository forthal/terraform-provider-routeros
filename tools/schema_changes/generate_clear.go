package main

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/terraform-routeros/terraform-provider-routeros/routeros"
)

// What an update sends to clear an attribute of a generated resource. The dumps
// say it where RouterOS offers an unset (menus/) and where the probe measured it
// (cleared/). The own part answers for the rest (removal). It goes into tables
// next to those of routeros/mikrotik_clearing_rules.go, which are for the
// resources by hand.

// clearRule is what clears an argument. The zero value: nothing is sent.
type clearRule struct {
	unset      bool // RouterOS offers it
	unsetSince string
	onRouter   bool   // RouterOS offers it, and no update sends it: required, replaced, or in a map
	way        string // unset, empty, or the value to send; next to unset, for the releases before unsetSince
	measured   bool   // the way, or that nothing clears it; or else the own part says so
	never      bool
	unmeasured bool    // the probe has tried, and the plan refuses the removal
	value      string  // of the measurement
	refill     string  // what RouterOS makes of an empty list, when that is no empty list
	newValue   *string // of a removal that no plan shows by itself: what a new item has, "-" for not reported
}

// meansNothing are the values that say there is none. That a removal brings one of them back is no news.
var meansNothing = []string{"", "empty", "unset", "0", "none", "no", "disabled", "::", "0.0.0.0"}

// removalKeeps is the sentence of the documentation about an attribute that a removal leaves on the router (keep).
const removalKeeps = " Removing the line changes nothing on the router."

// backTo is the sentence of the documentation about the value that a removal brings back, measured or from the own
// part. An update sends it, so nobody has to write it, and no plan shows it.
func (c clearRule) backTo(kind string) string {
	if slices.Contains(meansNothing, c.way) {
		return ""
	}
	v := c.way
	switch kind {
	case "Bool":
		v = "true"
	case "List", "Set":
		items := strings.Split(v, ",")
		for i, item := range items {
			if strings.ContainsFunc(item, func(r rune) bool { return r < '0' || r > '9' }) {
				items[i] = strconv.Quote(item)
			}
		}
		v = "[" + strings.Join(items, ", ") + "]"
	}
	return " Removing the line sets it back to `" + v + "`."
}

// hidesRemoval tells whether a comparison takes an attribute that is not in the configuration any more for no change:
// it is AlwaysPresentNotUserProvided, or calls it somewhere, as TimeEqual and HexEqual do. Such a removal does nothing.
// The functions of the provider are not all exported, so this follows their source and does not call them;
// TestRemovalSentence in routeros asks a plan for every attribute that has the sentence.
func (f *facts) hidesRemoval(comparison string) (bool, error) {
	if comparison == "" {
		return false, nil
	}
	e, err := parser.ParseExpr(comparison)
	if err != nil {
		return false, err
	}
	src, err := f.source()
	if err != nil {
		return false, err
	}
	hides, seen := false, map[string]bool{}
	var follow func(ast.Node) bool
	follow = func(n ast.Node) bool {
		if x, ok := n.(*ast.Ident); ok && !seen[x.Name] {
			seen[x.Name] = true
			hides = hides || x.Name == "AlwaysPresentNotUserProvided" || x.Name == "BlockAttributeNotUserProvided"
			if fn := src.functions[x.Name]; fn != nil && fn.Body != nil {
				ast.Inspect(fn.Body, follow)
			}
			if v := src.variables[x.Name]; v != nil {
				ast.Inspect(v, follow)
			}
		}
		return !hides
	}
	ast.Inspect(e, follow)
	return hides, nil
}

// clearedBy joins the measurements of the releases: the ways that cleared the
// argument on each of them.
func (f *facts) clearedBy(menu, arg string) clearBehavior {
	var out clearBehavior
	for _, v := range slices.Sorted(maps.Keys(f.cleared)) {
		b, ok := f.cleared[v][menu+" "+arg]
		switch {
		case !ok || b.Obs == clearUnknown:
			if out.Obs == "" && ok {
				out.Why = b.Why
			}
		case out.Obs == "":
			out = b
			out.Ways = slices.Clone(b.Ways)
		case out.Obs != b.Obs:
			return clearBehavior{Obs: clearDiffers, Why: fmt.Sprintf("%s on one release, %s on %s", out.Obs, b.Obs, v)}
		default:
			out.Ways = slices.DeleteFunc(out.Ways, func(w string) bool { return !slices.Contains(b.Ways, w) })
			if out.Obs == clearDone && len(out.Ways) == 0 {
				return clearBehavior{Obs: clearDiffers, Why: "no way clears it on every release"}
			}
		}
	}
	return out
}

// shownSince is the first release that shows the argument on the item of the probe, where an older one took it and showed
// nothing. Before that release, nobody can see whether something clears it.
func (f *facts) shownSince(menu, arg string) string {
	older := false
	for _, v := range slices.Sorted(maps.Keys(f.cleared)) {
		b, ok := f.cleared[v][menu+" "+arg]
		switch {
		case ok && b.Obs == clearUnknown && strings.Contains(b.Why, "nothing shows it"):
			older = true
		case ok && b.Obs != clearUnknown && older:
			return minorOf(v)
		case ok && b.Obs != clearUnknown:
			return ""
		}
	}
	return ""
}

// offersUnset tells whether RouterOS offers to unset an argument, and the first
// release that does, where an older one has the argument and does not.
func (f *facts) offersUnset(menu, arg string) (since string, ok bool) {
	older := false
	for _, v := range sortedVersions(f.syntax) {
		m, dumped := f.menus[v][menu]
		if _, has := f.syntax[v].get(menu, arg); !has || !dumped {
			continue
		}
		if slices.Contains(m.Unset, arg) {
			if older {
				return minorOf(v), true
			}
			return "", true
		}
		older = true
	}
	return "", false
}

// presence tells whether an argument is a switch without a value: RouterOS took yes, showed the
// argument with nothing in it, and can unset it. The syntax says nothing about such a one.
func (f *facts) presence(menu, arg string) bool {
	t, _ := f.typeOf(menu, arg)
	since, offered := f.offersUnset(menu, arg)
	if !t.Unknown || !offered || since != "" {
		return false
	}
	asked := false
	for _, reads := range f.reads {
		shown, ok := reads[menu+" "+arg].shown["yes"]
		if ok && shown != "" {
			return false
		}
		asked = asked || ok
	}
	return asked
}

// onRouter is the rule of an argument that no update clears alone: RouterOS can unset it, and a
// read has to see that somebody did.
func (f *facts) onRouter(menu, arg string) clearRule {
	since, offered := f.offersUnset(menu, arg)
	if !offered {
		return clearRule{}
	}
	return clearRule{onRouter: true, unsetSince: since, value: f.clearedBy(menu, arg).Value}
}

// clearRuleOf decides how an argument is cleared. ways are the answers of the own
// part. compare is a comparison that hides the removal, if there is one.
func (f *facts) clearRuleOf(menu, arg string, ways []string, compare string) (clearRule, error) {
	b := f.clearedBy(menu, arg)
	since, offered := f.offersUnset(menu, arg)
	contradicted := "" // the release whose unset does nothing
	for _, v := range slices.Sorted(maps.Keys(f.cleared)) {
		m := f.cleared[v][menu+" "+arg]
		if (m.Obs == clearDone || m.Obs == clearNever) && slices.Contains(f.menus[v][menu].Unset, arg) && !slices.Contains(m.Ways, "unset") {
			contradicted = v
		}
	}
	for _, way := range slices.Concat(ways, b.Ways) {
		if reNoItem.MatchString(way) {
			return clearRule{}, fmt.Errorf("removal: %s is a number that RouterOS gives, and no value: another router has another one", way)
		}
	}
	keep := slices.Contains(ways, "keep")
	list := strings.Join(ways, ", ")
	if len(ways) > 1 {
		return clearRule{}, fmt.Errorf("gap: removal: one of %s", list)
	}
	switch {
	case len(ways) == 1 && (ways[0] == "old" || ways[0] == "hidden"):
		return clearRule{}, nil // as before: nobody has measured it, or the plan does not show the removal
	case len(ways) == 1 && ways[0] == "depends" && offered:
		return clearRule{}, fmt.Errorf("removal: depends: RouterOS can unset it")
	case len(ways) == 1 && ways[0] == "depends":
		return clearRule{}, nil // neededWith or defaultBy has it: TestEveryRemovalHasARule
	case compare != "" && !keep:
		return clearRule{}, fmt.Errorf("gap: removal: keep, as %s hides that the value was removed; or an own comparison", compare)
	case keep && offered && compare == "":
		return clearRule{}, fmt.Errorf("removal: keep: RouterOS can unset it")
	case keep:
		return clearRule{}, nil
	case b.Obs == clearDone && len(ways) > 0:
		return clearRule{}, fmt.Errorf("removal: %s: the probe has measured it (%s): leave it out", list, strings.Join(b.Ways, ", "))
	case b.Obs == clearNever && len(ways) > 0:
		return clearRule{}, fmt.Errorf("removal: %s: the probe has measured that nothing clears it: leave it out", list)
	case contradicted != "":
		return clearRule{}, fmt.Errorf("RouterOS %s offers an unset that did not clear it, and the standard has nothing for that", contradicted)
	case offered && since == "" && b.Obs == "" && len(ways) == 0:
		why := cmp.Or(b.Why, noAnswer+" (make schema-probe NAME=probe MENU="+menu+")")
		return clearRule{}, fmt.Errorf("gap: removal: unset, if you know that it clears it: RouterOS offers an unset, and %s; an unset can do nothing", why)
	case offered && since == "" && len(ways) > 0 && (b.Obs != "" || ways[0] != "unset"):
		return clearRule{}, fmt.Errorf("removal: %s: RouterOS can unset it", list)
	case offered && since == "":
		return clearRule{unset: true, value: b.Value}, nil
	}
	rule := clearRule{unset: offered, unsetSince: since, value: b.Value}
	if offered { // for the releases before
		b.Ways = slices.DeleteFunc(b.Ways, func(w string) bool { return w == "unset" })
	}
	switch {
	case b.Obs == clearDone && len(b.Ways) > 0:
		rule.way, rule.measured = b.Ways[0], true
		if i := slices.IndexFunc(b.Ways, func(w string) bool { return slices.Contains(b.New, w) }); i > 0 && (rule.way == "0" || rule.way == "empty") {
			rule.way = b.Ways[i] // what RouterOS shows then: it reads 0 back as auto, and an empty port as its default
		}
		if i := slices.IndexFunc(b.New, func(v string) bool { return v != "" && v != "-" }); i >= 0 && slices.Contains(b.Ways, "empty") {
			rule.refill = b.New[i]
		}
	case b.Obs == clearNever:
		rule.never, rule.measured = true, true
	case len(ways) == 1 && ways[0] == "unknown":
		rule.unmeasured = true
	case len(ways) == 1 && ways[0] == "never":
		rule.never = true
	case len(ways) == 1:
		rule.way = ways[0]
	default:
		why := noAnswer + " (make schema-probe NAME=probe MENU=" + menu + ")"
		if b.Why != "" {
			why = b.Why
		}
		return clearRule{}, fmt.Errorf("gap: removal: what clears it (empty, none, no, ...), keep, or unknown after the probe has tried; "+
			"RouterOS cannot unset it on every release, and %s", why)
	}
	return rule, nil
}

// newItemValue is what a new item has for an argument, "-" where RouterOS does not report it. ok: every measurement
// agrees, and sending it, or an unset, brings it back. The provider plans it for an attribute whose removal it hides
// when the configuration had the attribute (routeros/provider_removed_lines.go).
func (f *facts) newItemValue(menu, arg string) (value string, ok bool) {
	for _, v := range slices.Sorted(maps.Keys(f.cleared)) {
		b, measured := f.cleared[v][menu+" "+arg]
		if !measured || b.Obs == clearUnknown {
			continue
		}
		if b.Obs != clearDone {
			return "", false
		}
		for _, now := range b.New {
			if ok && now != value || reNoItem.MatchString(now) { // *1 is another item on another router.
				return "", false
			}
			value, ok = now, true
		}
		way := value
		switch value {
		case "-":
			way = "unset"
		case "":
			way = "empty"
		case "true":
			way = "yes"
		case "false":
			way = "no"
		}
		if !slices.Contains(b.Ways, way) && !slices.Contains(b.Ways, value) {
			return "", false
		}
	}
	return value, ok
}

// notMeasuredOn is a release that has the argument and no line about what clears it, not even that the probe could not tell.
func (f *facts) notMeasuredOn(menu, arg string) string {
	for _, v := range slices.Sorted(maps.Keys(f.cleared)) {
		if _, measured := f.cleared[v][menu+" "+arg]; measured {
			continue
		}
		for dump := range f.syntax { // Maybe of another release candidate.
			if minorOf(dump) == minorOf(v) && !strings.Contains(dump, "-") && slices.Contains(f.argsOf(dump, menu), arg) {
				return v
			}
		}
	}
	return ""
}

// ownSteps are the attributes that ADR-0003, decision 8, treats apart: a removed line of these turns something on or off.
// What a removed disabled of an item goes to is in new_items.txt, for the resources by hand, too (tables).
// A text with one of the names is none: enabled of the connection tracking goes back to auto as any other.
var ownSteps = []string{"disabled", "enabled", "log"}

// resets sets the rule of the attributes of a resource whose removal no plan shows by itself, where the probe
// has measured what a new item has. keep in the own part leaves one as it is.
func (f *facts) resets(own *ownPart, attributes []genAttribute) error {
	for i := range attributes {
		a := &attributes[i]
		v, ok := f.newItemValue(own.Menu, a.arg)
		missing := ""
		if routeros.Protects(own.Menu, a.name) || routeros.ProtectsOff(own.Menu, a.name) {
			missing = f.notMeasuredOn(own.Menu, a.arg)
		}
		if !ok && missing == "" {
			continue
		}
		_, helper, shared := strings.Cut(a.helper, ": ")
		of := map[string]string{}
		if shared { // PropMtuRw() is Computed inside.
			src, err := f.source()
			if err != nil {
				return err
			}
			if of = src.fieldsIn(helper); len(of) == 0 {
				return fmt.Errorf("%s: %s: nobody can read what %s is", own.Resource, a.name, helper)
			}
		}
		value := func(name string) string {
			if j := slices.IndexFunc(a.fields, func(f field) bool { return f.name == name }); j >= 0 {
				return a.fields[j].value
			}
			return of[name]
		}
		unclear := ""
		is := func(name string) bool {
			v := value(name)
			if v != "" && v != "true" && v != "false" {
				unclear = name
			}
			return v == "true"
		}
		if !a.settable() || a.required() || slices.Contains(ownSteps, a.name) && value("Type") != "schema.TypeString" || slices.Contains(own.Removal["keep"], a.name) ||
			value("Default") != "" || is("ForceNew") {
			continue
		}
		if unclear != "" {
			return fmt.Errorf("%s: %s: nobody can read whether %s is %s", own.Resource, a.name, helper, unclear)
		}
		compare := value("DiffSuppressFunc")
		if shared {
			compare = helper // It can be anywhere in there.
		}
		hides := false
		if compare != "" {
			var err error
			if hides, err = f.hidesRemoval(compare); err != nil {
				return fmt.Errorf("%s: %s: %w", own.Resource, a.name, err)
			}
		}
		if missing != "" && (hides || is("Computed")) {
			return fmt.Errorf("%s: gap: %s protects, and nobody has measured on RouterOS %s what a new item has (make schema-probe NAME=probe MENU=%s); "+
				"or keep in removal", own.Resource, a.name, missing, own.Menu)
		}
		if computed := is("Computed"); !ok || !hides && !computed || computed && v == "-" { // The SDK removes no Computed one.
			continue
		}
		if v == "-" {
			rule, err := f.clearRuleOf(own.Menu, a.arg, nil, "")
			if err != nil {
				return fmt.Errorf("%s: %s: %w", own.Resource, a.name, err)
			}
			a.clear = rule
		}
		a.clear.newValue = &v
	}
	return nil
}

// sampleItem is an item that add takes: with the first sample of what it needs,
// or what the setup of the own part has.
func (f *facts) sampleItem(own *ownPart, info menuInfo) (map[string]string, error) {
	if !info.has("add") {
		return nil, nil
	}
	item := maps.Clone(own.Setup.Set)
	if item == nil {
		item = map[string]string{}
	}
	fresh, _ := f.added(own.Menu)
	names := slices.Concat(fresh.Required, fresh.Filled)
	for _, name := range own.Required {
		for arg := range f.arguments(own.Menu) {
			if snake(arg) == name {
				names = append(names, arg)
			}
		}
	}
	for _, arg := range names {
		if item[arg] != "" {
			continue
		}
		v := f.sample(own.Menu, arg)
		if c, ok := own.safe()[snake(arg)]; ok && len(c.Only) > 0 {
			v = c.Only[0]
		}
		if v == "" {
			return nil, fmt.Errorf("gap: setup.set: a value of %s for an item of the tests", arg)
		}
		item[arg] = v
	}
	if _, ok := f.arguments(own.Menu)["disabled"]; ok {
		item["disabled"] = "yes"
	}
	for _, arg := range slices.Sorted(maps.Keys(item)) {
		if c, ok := own.safe()[snake(arg)]; ok && !c.allows(item[arg], item["disabled"] == "yes") {
			return nil, fmt.Errorf("setup.set: careful does not allow %s=%s: %s", arg, item[arg], c.Why)
		}
		if item["disabled"] != "yes" && takesEveryInterface(arg, item[arg]) {
			return nil, fmt.Errorf("gap: setup.set: another value of %s than %s: %s", arg, item[arg], whyNotEvery)
		}
	}
	return item, nil
}

// sample is one value of an argument, "" without.
func (f *facts) sample(menu, arg string) string {
	if line, ok := samplesFor(f.samples, menu, arg); ok {
		return line.values[0]
	}
	_, syntax := f.typeOf(menu, arg)
	if t := classify(arg, syntax); t.Bool {
		return "yes"
	} else if v := sampleValues(arg, syntax); len(v) > 0 {
		return v[0]
	}
	return ""
}

// clearLine is a line of the tables for the tests on a router: "field=value",
// and what has to be set with it. "" is for a field that nobody writes.
func (f *facts) clearLine(own *ownPart, a genAttribute) (string, error) {
	menu, v := own.Menu, a.clear.value
	_, disabled := f.arguments(menu)["disabled"] // sampleItem has it then
	rules := own.safe()
	if c, ok := rules[a.name]; ok && (v == "" || !c.allows(v, disabled)) {
		i := slices.IndexFunc(c.Only, func(v string) bool { return v != "" })
		if i < 0 {
			return "", nil // Nobody writes it.
		}
		v = c.Only[i]
	}
	if v == "" {
		v = f.sample(menu, a.arg)
	}
	// An item that the probe had added, when the menu had no own part (probeExtras): the
	// test has those of the setup.
	if strings.HasPrefix(v, "t012-") {
		was := v
		if v = cmp.Or(own.Setup.Other[a.arg], own.Setup.Set[a.arg]); v == "" {
			return "", fmt.Errorf("gap: %s: a value in setup.other, for the test of what clears it: %s is an item of the probe", a.name, was)
		}
	}
	if v == "" {
		return "", fmt.Errorf("gap: %s: a line in samples.txt, for the test of what clears it", a.name)
	}
	if !disabled && takesEveryInterface(a.arg, v) {
		return "", fmt.Errorf("gap: %s: a line in samples.txt with another value than %s: %s", a.name, v, whyNotEvery)
	}
	escape := func(v string) string { return strings.ReplaceAll(v, " ", "%20") }
	line := a.arg + "=" + escape(v)
	for _, arg := range slices.Sorted(maps.Keys(own.Test.NextTo[a.name])) {
		value := own.Test.NextTo[a.name][arg]
		if c, ok := rules[snake(arg)]; ok && !c.allows(value, disabled) {
			return "", fmt.Errorf("test.next_to: %s: careful does not allow %s=%s: %s", a.name, arg, value, c.Why)
		}
		line += " " + arg + "=" + escape(value)
	}
	if s, ok := samplesFor(f.samples, menu, a.arg); ok {
		for _, kv := range s.with {
			if c, ok := rules[snake(kv[0])]; ok && !c.allows(kv[1], disabled) {
				return "", fmt.Errorf("%s: samples.txt has it with %s=%s, which careful does not allow: %s", a.name, kv[0], kv[1], c.Why)
			}
			if !disabled && takesEveryInterface(kv[0], kv[1]) {
				return "", fmt.Errorf("%s: samples.txt has it with %s=%s: %s", a.name, kv[0], kv[1], whyNotEvery)
			}
			line += " " + kv[0] + "=" + escape(kv[1])
		}
	}
	return line, nil
}
