package main

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"

	"github.com/terraform-routeros/terraform-provider-routeros/tools/internal/restraml"
)

// newsBuilder makes the tasks of a report.
type newsBuilder struct {
	*newsReport
	was, is  *release
	ours     ourMenus
	notOurs  map[string]string
	measured probeFacts
	tasks    map[string]*newsTask // by kind and menu
	added    map[string][]string  // the new arguments, by menu
	between  map[string]Schema    // of the releases between the two, as since needs them
	err      error
}

// buildNews compares two releases and the provider. It runs in the root of the
// repository, as the other commands. only is a menu, or a menu and an argument.
func buildNews(oldRos, newRos *release, only string) (*newsReport, error) {
	menu, arg, _ := strings.Cut(strings.TrimSpace(only), " ")
	if only != "" && (!reMenu.MatchString(menu) || arg != "" && !reArgument.MatchString(arg)) {
		return nil, fmt.Errorf("-f: want \"/menu\" or \"/menu argument\", not %q", only)
	}
	b := &newsBuilder{was: oldRos, is: newRos, tasks: map[string]*newsTask{}, between: map[string]Schema{}, newsReport: &newsReport{
		Format: newsFormat, Only: only, Rules: newsRules, Values: newsValues{NotCompared: []string{}}, Complete: true, Tasks: []newsTask{}, Notes: []newsNote{}, Recipes: map[string]string{},
	}}
	var err error
	if b.ours, err = loadOurs(".", oldRos, newRos); err != nil {
		return nil, err
	}
	if b.measured, err = loadMeasurements("tools/schema_changes"); err != nil {
		return nil, err
	}
	if b.notOurs, err = loadNotOurs(notOursFile); err != nil {
		return nil, err
	}
	b.Old, b.New = describeRelease(oldRos), describeRelease(newRos)
	gone, added := b.compareNames()
	b.added = added
	changed := b.compareTypes(menu, arg)
	for _, menu := range uniqueSorted(slices.Concat(slices.Collect(maps.Keys(gone)), slices.Collect(maps.Keys(added)),
		slices.Collect(maps.Keys(changed)), slices.Collect(maps.Keys(b.was.menus)), slices.Collect(maps.Keys(b.is.menus)))) {
		b.menu(menu, gone[menu], added[menu], changed[menu])
	}
	if b.err != nil {
		return nil, b.err
	}
	b.stateOnly()
	b.completeness()
	b.finish(menu, arg)
	if only != "" && len(b.Tasks) == 0 && len(b.Notes) == 0 {
		b.Remarks = append(b.Remarks, "Nothing in this comparison is about "+code(only)+".")
	}
	return b.newsReport, nil
}

func describeRelease(r *release) newsRelease {
	out := newsRelease{Asked: r.asked, Version: r.version, Kind: kindOfRelease(r.version), Source: r.source()}
	out.Types = "the same schema: definitions, and the words that the console completes; where it has neither, the syntax dumps of the series"
	if r.dumped {
		out.Types = "the same dump"
	} else if r.dumps[r.from] != nil {
		out.Types = "the syntax dump of RouterOS " + r.from + ", then the schema"
	}
	return out
}

// compareNames returns the arguments that are gone and new, by menu.
func (b *newsBuilder) compareNames() (gone, added map[string][]string) {
	gone, added = map[string][]string{}, map[string][]string{}
	for _, line := range changedArguments(b.was.schema, b.is.schema, nil) {
		menu, arg, _ := strings.Cut(line[1:], ":")
		if menu == "/" || commandArgs[arg] {
			continue // the commands of the console itself; what is no setting
		}
		before, now := len(commandsOf(b.was.schema, menu, arg)) > 0, len(commandsOf(b.is.schema, menu, arg)) > 0
		if before == now {
			continue // an argument of reset, or only of one of add and set
		}
		if !reMenu.MatchString(menu) || !reArgument.MatchString(arg) {
			b.Unusual = append(b.Unusual, foreign(line, maxWord))
			continue
		}
		if now {
			added[menu] = append(added[menu], arg)
		} else {
			gone[menu] = append(gone[menu], arg)
		}
	}
	return gone, added
}

// compareTypes returns the arguments whose values are others, by menu of the provider, and counts those
// that no source can compare. The menu and the argument are those that the report is limited to, or "".
func (b *newsBuilder) compareTypes(onlyMenu, onlyArg string) map[string][]string {
	out := map[string][]string{}
	for _, menu := range slices.Sorted(maps.Keys(b.is.menus)) {
		if len(b.ours[menu]) == 0 || onlyMenu != "" && menu != onlyMenu {
			continue // nothing is sent there
		}
		args, _ := b.is.schema.args(menu)
		for _, arg := range slices.Sorted(maps.Keys(args)) {
			if commandArgs[arg] || !reMenu.MatchString(menu) || !reArgument.MatchString(arg) || len(commandsOf(b.was.schema, menu, arg)) == 0 ||
				onlyArg != "" && arg != onlyArg {
				continue
			}
			b.Values.Of++
			p, changed, comparable := typeChange(b.was, b.is, menu, arg)
			if !comparable {
				b.Values.NotCompared = append(b.Values.NotCompared, menu+" "+arg)
				continue
			}
			if changed {
				out[menu] = append(out[menu], arg)
			}
			if p.isDump != "" && strings.TrimSuffix(p.isDump, "-arm64") != b.is.version {
				b.Values.FromOlderDump++
				b.Values.OlderDump = strings.TrimSuffix(p.isDump, "-arm64")
			}
		}
	}
	return out
}

// menu sorts the changes of one menu into tasks and notes.
func (b *newsBuilder) menu(menu string, gone, added, changed []string) {
	info, isThere := b.is.menus[menu]
	before, wasThere := b.was.menus[menu]
	if !reMenu.MatchString(menu) {
		if isThere != wasThere {
			b.Unusual = append(b.Unusual, foreign(menu, maxWord))
		}
		return
	}
	ours := b.ours[menu]
	known := b.was.commands && b.is.commands && isThere && wasThere
	var commands string
	if known && !slices.Equal(before.Commands, info.Commands) {
		commands = fmt.Sprintf("its commands were %s, and are %s", codes(before.Commands), codes(info.Commands))
	}
	if len(ours) == 0 {
		b.menuWithoutResource(menu, wasThere, gone, added, commands)
		return
	}

	// What the provider sends comes first.
	if wasThere && !isThere {
		b.task(newsGone, menu).Title = "The menu " + code(menu) + " is gone"
	}
	for _, arg := range gone {
		b.gone(menu, arg)
	}
	for _, arg := range changed {
		b.changed(menu, arg)
	}
	if commands != "" {
		lost := slices.ContainsFunc(before.Commands, func(c string) bool { return !info.has(c) })
		makes := slices.ContainsFunc([]string{"add", "remove"}, func(c string) bool { return info.has(c) && !before.has(c) })
		if makes && !slices.ContainsFunc(ours, func(r ourResource) bool { return r.own == nil || r.own.Adopted.By != "" }) {
			b.note(noteHave, menu, commands, "the generator made "+codes(resourceNames(ours))+" for a release that adds items")
		} else if makes {
			t := b.task(newsCommand, menu)
			t.Decisions = append(t.Decisions, newsDecision{"Should " + codes(resourceNames(ours)) + " add and remove items now? " + upperFirst(commands) + ".",
				"No, until somebody has tried on a router what `add` makes and what `remove` takes away: until then the resource does what it did.",
				"It changes what a create and a destroy do in configurations that exist, which is a breaking change."})
		}
		if lost {
			t := b.task(newsGone, menu)
			t.Decisions = append(t.Decisions, newsDecision{"The menu lost a command: " + commands + ". What does the resource do now?",
				"Look at how the resource uses the command.", "The provider adds, changes and removes items with these commands."})
		} else if !makes {
			b.note(noteNoEffect, menu, commands, "the resource does not need the new command; look at `unset` and `move` when you work on the menu")
		}
	}
	for _, arg := range added {
		if have := ours.has(arg); have != "" {
			b.note(noteHave, menu, "new argument "+code(arg), have)
			continue
		}
		if why := ours.leftOut(arg); why != "" {
			b.note(noteDecided, menu, "new argument "+code(arg), why)
			continue
		}
		t := b.task(newsArgument, menu)
		t.Arguments = append(t.Arguments, b.argument(menu, arg, ours))
	}
	if known {
		for _, field := range info.Read {
			if slices.Contains(before.Read, field) || slices.Contains(gone, field) || len(before.Read) == 0 || !reArgument.MatchString(field) {
				continue
			}
			if have := ours.has(field); have != "" {
				b.note(noteHave, menu, "new read-only field "+code(field), have)
			} else if why := ours.leftOut(field); why != "" {
				b.note(noteDecided, menu, "new read-only field "+code(field), why)
			} else {
				t := b.task(newsReadOnly, menu)
				t.ReadOnly = append(t.ReadOnly, field)
			}
		}
		for _, field := range before.Read {
			if len(info.Read) > 0 && !slices.Contains(info.Read, field) && !slices.Contains(added, field) && reArgument.MatchString(field) {
				if have := ours.has(field); have != "" {
					b.note(noteNoEffect, menu, "read-only field "+code(field)+" is gone", have+"; it stays empty on this release")
				}
			}
		}
	}
}

// menuWithoutResource is about a menu that the provider does not have.
func (b *newsBuilder) menuWithoutResource(menu string, wasThere bool, gone, added []string, commands string) {
	_, isThere := b.is.menus[menu]
	why := notOurs(b.notOurs, menu)
	var what []string
	switch {
	case !wasThere && isThere:
		what = []string{"new menu"}
	case wasThere && !isThere:
		b.note(noteNoEffect, menu, "the menu is gone", "the provider never had it")
		return
	default:
		if len(added) > 0 {
			what = append(what, "new arguments "+codes(added))
		}
		if len(gone) > 0 {
			what = append(what, "arguments that are gone: "+codes(gone))
		}
		if commands != "" {
			what = append(what, commands)
		}
	}
	switch {
	case len(what) == 0:
	case why != "":
		b.note(noteNotOurs, menu, strings.Join(what, "; "), why)
	default:
		kind := newsWithout
		if !wasThere {
			kind = newsMenu
		}
		t := b.task(kind, menu)
		args, _ := b.is.schema.args(menu)
		for _, arg := range slices.Sorted(maps.Keys(args)) {
			if commandArgs[arg] {
				continue
			}
			if !reArgument.MatchString(arg) {
				b.Unusual = append(b.Unusual, foreign(menu+" "+arg, maxWord))
				continue
			}
			t.Arguments = append(t.Arguments, b.argument(menu, arg, nil))
		}
		for _, field := range b.is.menus[menu].Read {
			if reArgument.MatchString(field) {
				t.ReadOnly = append(t.ReadOnly, field)
			}
		}
		if kind == newsWithout {
			t.Title = code(menu) + " has no resource, and no reason why: " + strings.Join(what, "; ")
		}
	}
}

// gone is an argument of a menu of ours that the new release does not have.
func (b *newsBuilder) gone(menu, arg string) {
	var effects, sent []string
	for _, r := range b.ours[menu] {
		for _, name := range slices.Sorted(maps.Keys(r.sent)) {
			switch {
			case r.sent[name] == arg:
				sent = append(sent, name)
				effects = append(effects, fmt.Sprintf("`%s` of `%s` still sends it, and this release does not have it.", name, r.Name))
			case r.before[name] == arg:
				b.note(noteHave, menu, "argument "+code(arg)+" is gone", fmt.Sprintf("the provider sends `%s` of `%s` as %s on this release",
					name, r.Name, code(r.sent[name])))
				return
			}
		}
		if attr := r.schema[snake(arg)]; attr != nil && attr.Deprecated != "" {
			b.note(noteHave, menu, "argument "+code(arg)+" is gone", fmt.Sprintf("the attribute `%s` of `%s` is deprecated", snake(arg), r.Name))
			return
		}
	}
	if len(effects) == 0 {
		why := b.ours[menu].has(arg)
		if why == "" {
			why = b.ours[menu].leftOut(arg)
		}
		if why == "" {
			why = "the provider does not send it"
		}
		b.note(noteNoEffect, menu, "argument "+code(arg)+" is gone", why)
		return
	}
	_, was := b.was.typeOf(menu, arg)
	since, unsure := b.since(menu, arg, false)
	if unsure != "" {
		effects = append(effects, unsure)
	}
	t := b.task(newsGone, menu)
	t.Nearby = b.nearby(menu)
	t.Arguments = append(t.Arguments, newsArg{Name: arg, GoneSince: since, OnlyOn: b.onlyOn(b.was, menu, arg), Gone: true, SentAs: uniqueSorted(sent), Commands: commandsOf(b.was.schema, menu, arg),
		Type: newsType{Text: "gone", Source: b.is.source(), Certain: !b.is.dumped}, Was: &was, Effects: effects})
}

func (b *newsBuilder) onlyOn(r *release, menu, arg string) string {
	arch, err := r.onlyOn(menu, arg)
	b.err = errors.Join(b.err, err)
	return arch
}

// nearby lists what is new in a menu, in those below it and in the one above it.
func (b *newsBuilder) nearby(menu string) (out []string) {
	for _, m := range slices.Sorted(maps.Keys(b.added)) {
		if m == menu || strings.HasPrefix(m, menu+"/") || m == path.Dir(menu) {
			for _, arg := range b.added[m] {
				out = append(out, m+" "+arg)
			}
		}
	}
	return out
}

// changed is an argument of ours that takes other values.
func (b *newsBuilder) changed(menu, arg string) {
	p, _, _ := typeChange(b.was, b.is, menu, arg)
	was, is := p.was, p.is
	var lost, fresh []string
	for _, w := range was.Words {
		if !slices.Contains(is.Words, w) {
			lost = append(lost, w)
		}
	}
	for _, w := range is.Words {
		if !slices.Contains(was.Words, w) {
			fresh = append(fresh, w)
		}
	}
	what := "other values of " + code(arg) + ": " + b.difference(was, is, fresh, lost)
	var effects, sent []string
	for _, r := range b.ours[menu] {
		for _, name := range slices.Sorted(maps.Keys(r.sent)) {
			if r.sent[name] == arg {
				sent = append(sent, name)
				effects = append(effects, effectsOf(r, name, was, is, fresh, lost)...)
			}
		}
	}
	if len(effects) == 0 {
		why := b.ours[menu].has(arg)
		if why != "" {
			why += "; no check of it is wrong now"
		} else if why = b.ours[menu].leftOut(arg); why == "" {
			why = "the provider does not have it"
		}
		b.note(noteNoEffect, menu, what, why)
		return
	}
	before := newNewsType(was, p.wasSyntax, p.wasFrom, !was.Open && !was.Part)
	t := b.task(newsGone, menu)
	t.Arguments = append(t.Arguments, newsArg{Name: arg, SentAs: uniqueSorted(sent), Commands: commandsOf(b.is.schema, menu, arg), Was: &before,
		Type:    newNewsType(is, p.isSyntax, p.isFrom, !is.Open && !is.Part),
		Effects: append([]string{"RouterOS has " + b.difference(was, is, fresh, lost) + "."}, effects...)})
}

// difference says in words how the values of an argument changed.
func (b *newsBuilder) difference(was, is rosType, fresh, lost []string) string {
	var parts []string
	if len(fresh) > 0 {
		parts = append(parts, "new words "+codes(fresh))
	}
	if len(lost) > 0 {
		parts = append(parts, "no longer the words "+codes(lost))
	}
	was.Words, is.Words = nil, nil
	if describeAll(was) != describeAll(is) {
		form := func(t rosType) string {
			if t.Top != "" {
				return code(t.Top)
			}
			return typeText(t, argSyntax{})
		}
		if before, now := form(was), form(is); before != now {
			parts = append(parts, now+" in place of "+before)
		} else {
			parts = append(parts, "another form or range")
		}
	}
	return strings.Join(parts, "; ")
}

// effectsOf is what other values do to an attribute: the problems of its type that the old
// release did not have, and words that only the old release has and the provider takes. Where its
// check has the new words, too, somebody has been there.
func effectsOf(r ourResource, name string, was, is rosType, fresh, lost []string) []string {
	attr := attrSchema(r.schema, name)
	var out []string
	before := typeProblems(attr, was)
	for _, p := range typeProblems(attr, is) {
		if slices.Contains(before, p) {
			continue
		}
		text := fmt.Sprintf("`%s` of `%s`: %s", name, r.Name, problemKinds[p.Kind])
		if p.Detail != "" {
			text += ": " + code(p.Detail)
		}
		out = append(out, text+".")
	}
	s := attr
	if elem, ok := attr.Elem.(*schema.Schema); ok {
		s = elem
	}
	knowsNew := len(fresh) > 0 && !slices.ContainsFunc(fresh, func(w string) bool { return !accepts(s, w) })
	if s.Type == schema.TypeString && !accepts(s, "not-a-keyword") && !knowsNew {
		if still := slices.DeleteFunc(slices.Clone(lost), func(w string) bool { return !accepts(s, w) }); len(still) > 0 {
			out = append(out, fmt.Sprintf("`%s` of `%s` still takes %s, which this release does not list any more.", name, r.Name, codes(still)))
		}
	}
	return out
}

// has and leftOut ask every resource of a menu.
func (rs ourResources) has(arg string) string {
	return rs.first(func(r ourResource) string { return r.has(arg) })
}

func (rs ourResources) leftOut(arg string) string {
	return rs.first(func(r ourResource) string { return r.leftOut(arg) })
}

func (rs ourResources) first(ask func(ourResource) string) string {
	for _, r := range rs {
		if s := ask(r); s != "" {
			return s
		}
	}
	return ""
}

// argument describes a new argument, and proposes its attribute.
func (b *newsBuilder) argument(menu, arg string, ours ourResources) newsArg {
	t, text := b.is.typeOf(menu, arg)
	a := newsArg{Name: arg, Commands: commandsOf(b.is.schema, menu, arg), Type: text,
		Unset: slices.Contains(b.is.menus[menu].Unset, arg), Attribute: snake(arg), GoType: goTypeOf(t, text.Certain)}
	a.OnlyOn = b.onlyOn(b.is, menu, arg)
	a.Probe, a.Measured = b.measured.of(menu, arg, t)
	if len(ours) > 0 {
		a.Attribute = ours[0].attributeFor(arg)
		var unsure string
		if a.MinVersion, unsure = b.since(menu, arg, true); unsure != "" {
			a.Effects = append(a.Effects, unsure)
		}
		for _, below := range slices.Sorted(maps.Keys(b.is.menus)) {
			if why := notOurs(b.notOurs, below); why != "" && strings.HasPrefix(below, menu+"/") && len(commandsOf(b.is.schema, below, arg)) > 0 {
				a.Effects = append(a.Effects, "The menu "+code(below)+" has it, too, and is left out. "+why+".")
			}
		}
	}
	return a
}

// since is the first release that has a new argument, or without has the first that lacks one that is gone, and what
// makes that unsure. It is 7.26 also for a release candidate of it. The releases between the two are asked, so that what came with 7.25.2 does not get 7.25.
func (b *newsBuilder) since(menu, arg string, has bool) (version, unsure string) {
	series := minorOf(b.is.version)
	if rePreRelease.MatchString(b.is.version) || b.is.version == series {
		return series, ""
	}
	var unknown []string
	for _, v := range slices.Backward(restraml.Before(b.is.version)) {
		if minorOf(v) != series || !versionAfter(v, b.was.version) {
			continue
		}
		s, ok := b.between[v]
		if !ok {
			var err error
			if s, err = load(v); err != nil && !errors.Is(err, errNotPublished) {
				b.err = errors.Join(b.err, err)
			}
			b.between[v] = s // nil where it is not published
		}
		if s == nil {
			unknown = append(unknown, v)
			continue
		}
		if (len(commandsOf(s, menu, arg)) > 0) == has {
			version = v
			break
		}
		unknown = nil // it changed later than in this one
	}
	if version == "" {
		version = b.is.version
	}
	if len(unknown) > 0 {
		unsure = map[bool]string{true: "It came with RouterOS ", false: "It went with RouterOS "}[has] + version + " or before that: " + codes(unknown) + " has no published schema. The release notes of MikroTik may say it."
	}
	return version, unsure
}

// goTypeOf proposes the type of an attribute by the rules of AGENTS.md.
func goTypeOf(t rosType, certain bool) string {
	var out string
	switch {
	case t.Unknown:
		return "not known: measure it first"
	case t.Bool:
		out = "TypeBool"
	case t.onlyInts():
		out = "TypeInt, with the range as the check"
	case t.Time && len(t.Words) == 0 && len(t.Ints) == 0:
		out = "TypeString for a time, with ValidationTime and TimeEqual"
	case t.closedEnum():
		out = "TypeString, with validation.StringInSlice of the words"
	default:
		out = "TypeString"
	}
	if t.List {
		out = "a list or a set: " + out + " for each element"
	}
	if !certain {
		out += " (not certain: measure it first)"
	}
	return out
}

// task returns the task of a kind for a menu, and makes it the first time.
func (b *newsBuilder) task(kind, menu string) *newsTask {
	id := kind + " " + menu
	if b.tasks[id] == nil {
		t := &newsTask{ID: id, Kind: kind, Menu: menu, Decisions: []newsDecision{}}
		info := b.is.menus[menu]
		t.Commands = info.Commands
		if len(info.Commands) > 0 {
			t.Is = kindOfMenu(info)
		}
		for _, r := range b.ours[menu] {
			t.Resources = append(t.Resources, r.newsResource)
		}
		b.tasks[id] = t
	}
	return b.tasks[id]
}

// kindOfMenu says what a resource of the menu is.
func kindOfMenu(m menuInfo) string {
	switch {
	case m.has("add") && m.has("move"):
		return "items, in an order that can mean something"
	case m.has("add"):
		return "items"
	case m.has("find"):
		return "items that the router makes: a resource takes over one of them"
	}
	return "settings: there is one of it"
}

func (b *newsBuilder) note(group, menu, what, why string) {
	b.Notes = append(b.Notes, newsNote{group, menu, what, why})
}

// stateOnly notes the new menus that only show something.
func (b *newsBuilder) stateOnly() {
	if b.was.dumped || b.is.dumped {
		return
	}
	shows := func(dir map[string]any) bool {
		for _, c := range []string{"get", "print"} {
			if cmd, _ := dir[c].(map[string]any); cmd["_type"] == "cmd" {
				return true
			}
		}
		return false
	}
	var walk func(menu string, dir map[string]any)
	walk = func(menu string, dir map[string]any) {
		_, settable := b.is.menus[menu]
		if menu != "" && !settable && shows(dir) && !shows(b.was.schema.node(menu)) && reMenu.MatchString(menu) {
			b.note(noteState, menu, "new menu without `add` and `set`", "no resource: nothing to configure. The generator makes no data source of such a menu either")
		}
		for _, name := range slices.Sorted(maps.Keys(dir)) {
			if c, ok := dir[name].(map[string]any); ok && (c["_type"] == "dir" || c["_type"] == "path") {
				walk(menu+"/"+name, c)
			}
		}
	}
	walk("", b.is.schema)
}

// completeness says what could not be compared.
func (b *newsBuilder) completeness() {
	miss := func(format string, a ...any) {
		b.Complete = false
		b.Missing = append(b.Missing, fmt.Sprintf(format, a...))
	}
	for _, r := range []*release{b.was, b.is} {
		if r.from != r.version {
			miss("RouterOS %s has no published schema yet: %s stands in for it. What is only in %s is not in this report.",
				r.version, r.from, r.version)
		} else if r.dumped {
			miss("RouterOS %s has no published schema yet: its syntax dump stands in for it, which has no menus that only show something.", r.version)
		}
		if !r.commands {
			miss("The commands and the read-only fields of RouterOS %s are not known.", r.version)
		}
	}
	if b.was.from == b.is.from {
		miss("Both releases are compared with the schema of RouterOS %s, so no task below means nothing at all.", b.is.from)
	}
	if n := len(b.Values.NotCompared); n > 0 {
		miss("The values of %d of the %d arguments that both releases have in menus of the provider could not be compared, as no source has them for "+
			"both: %s. A change of their values is not in this report.", n, b.Values.Of, codes(b.Values.NotCompared))
	}
	if b.Values.OlderDump != "" {
		miss("The values of %d arguments were compared with the syntax dump of RouterOS %s, as the published schema does not have them: a change "+
			"between that release and %s is not in this report.", b.Values.FromOlderDump, b.Values.OlderDump, b.is.version)
	}
}

// finish limits the report to what was asked for, puts it in order and adds to each task what to do.
func (b *newsBuilder) finish(menu, arg string) {
	for _, kind := range newsKinds {
		for _, id := range slices.Sorted(maps.Keys(b.tasks)) {
			t := b.tasks[id]
			if t.Kind != kind || menu != "" && t.Menu != menu {
				continue
			}
			if arg != "" {
				t.Arguments = slices.DeleteFunc(t.Arguments, func(a newsArg) bool { return a.Name != arg })
				t.ReadOnly = slices.DeleteFunc(t.ReadOnly, func(f string) bool { return f != arg })
				if len(t.Arguments)+len(t.ReadOnly) == 0 {
					continue
				}
			}
			b.whatToDo(t)
			b.Tasks = append(b.Tasks, *t)
		}
	}
	about := regexp.MustCompile("`" + regexp.QuoteMeta(arg) + "`")
	b.Notes = slices.DeleteFunc(b.Notes, func(n newsNote) bool {
		return menu != "" && n.Menu != menu || arg != "" && !about.MatchString(n.What)
	})
	slices.SortStableFunc(b.Notes, func(x, y newsNote) int { return strings.Compare(x.Menu+" "+x.What, y.Menu+" "+y.What) })
	b.Unusual = uniqueSorted(b.Unusual)
}

// resourceName proposes the name of a resource for a menu.
func resourceName(menu string) string {
	return "routeros_" + snake(strings.ReplaceAll(strings.Trim(menu, "/"), "/", "_"))
}

// docsOf is where the documentation of a resource is.
func docsOf(resource string) string {
	return path.Join("docs/resources", strings.TrimPrefix(resource, "routeros_")+".md")
}

// reWiderSecret is wider than reSecretName: for a guess, one question too many costs less
// than a secret in a plan. A header of HTTP often has a token, and a loid or a registration-id is what a
// device says to get into the network of a provider.
var reWiderSecret = regexp.MustCompile(`pass|secret|key|token|cred|pem|psk|otp|private|cookie|auth-data|community|hash|header|loid|registration-id`)

func soundsSecret(name string) bool {
	return reSecretName.MatchString(snake(name)) || reWiderSecret.MatchString(name)
}

// secretGuess asks whether an argument is a secret, where its name sounds like one.
func secretGuess(a newsArg, t rosType) (newsDecision, bool) {
	if !soundsSecret(a.Name) {
		return newsDecision{}, false
	}
	d := newsDecision{Question: "Is " + code(a.Name) + " a secret?", Proposal: "Yes: `Sensitive`, until somebody has shown that it is none.",
		Why: "Its name sounds like one. A secret that is not marked is in every plan and log."}
	if t.Bool || t.onlyInts() || t.closedEnum() || t.Time && !t.String {
		d.Proposal = "No, and say so where a test asks (`not_secrets` or `notSecret`)."
		d.Why = "Its name sounds like one, but its values do not: " + a.Type.Text + "."
	}
	return d, true
}

// reMayLockOut are names of arguments that can cut a connection, open a way in, or restart a router.
var reMayLockOut = regexp.MustCompile(`(^|[.-])(disabled|enabled?|action|allow|allowed|deny|drop|reject|filter|filtering|trusted|interfaces?|master|vrf|` +
	`reset|reboot|restart|shutdown|erase|format|upgrade|update|install|boot|watchdog|policy|protected|server|authentication|check-certificate|` +
	`require|verify|address|addresses)([.-]|$)`)

// lockOut asks about an argument that is known to lock somebody out. Names that only sound like
// one are one question for the whole task (decisions).
func lockOut(menu string, a newsArg) (newsDecision, bool) {
	q := "Can a value of " + code(a.Name) + " lock somebody out, open the router, or restart it?"
	if c, ok := riskyOf(menu)[snake(a.Name)]; ok {
		d := newsDecision{q, "Yes: tests and probes write no value of it.", "`tools/schema_changes/risky.go` has it: " + c.Why + "."}
		if len(c.Only) > 0 {
			d.Proposal = "Yes: tests and probes write only " + codes(c.Only) + "."
		}
		return d, true
	}
	return newsDecision{}, false
}

func (b *newsBuilder) typeOf(menu, arg string) rosType {
	t, _ := b.is.typeOf(menu, arg)
	return t
}

// decisions are what a person has to say yes to.
func (b *newsBuilder) decisions(t *newsTask) {
	switch t.Kind {
	case newsMenu, newsWithout:
		t.Decisions = append(t.Decisions, newsDecision{"Should the provider have " + code(t.Menu) + "?",
			"Yes, as `" + t.Resources[0].Name + "`.", "Otherwise it gets a line with the reason in `" + notOursFile + "`. The name is public: it cannot change before a major release."})
	case newsGone:
		t.Decisions = append(t.Decisions, newsDecision{"What happens to configurations that use it?",
			"They keep working on every supported release that takes it; an attribute goes only after one release as deprecated.",
			"A change of a name or a type that users have to follow is a breaking change, which waits for a major release."})
	}
	if t.Kind == newsGone {
		b.goneProtection(t)
		return
	}
	if t.Kind == newsCommand {
		return
	}
	if secrets := slices.DeleteFunc(slices.Clone(t.ReadOnly), func(f string) bool { return !soundsSecret(f) }); len(secrets) > 0 {
		t.Decisions = append(t.Decisions, newsDecision{"Are the read-only fields " + codes(secrets) + " secrets?",
			"Yes: `Sensitive`, or no attribute at all, until somebody has shown that they are none.", "Their names sound like one."})
	}
	if t.Kind == newsArgument {
		var names []string
		for _, a := range t.Arguments {
			names = append(names, a.Attribute)
		}
		t.Decisions = append(t.Decisions, newsDecision{"Are the names and types right?", "The names " + codes(names) + ", with the types above.",
			"They are public: neither can change before a major release."})
		b.newProtection(t)
	}
	var maybe []string
	for _, a := range t.Arguments {
		if d, ok := secretGuess(a, b.typeOf(t.Menu, a.Name)); ok {
			t.Decisions = append(t.Decisions, d)
		}
		if d, ok := lockOut(t.Menu, a); ok {
			t.Decisions = append(t.Decisions, d)
		} else if reMayLockOut.MatchString(a.Name) {
			maybe = append(maybe, a.Name)
		}
	}
	if len(maybe) > 0 {
		t.Decisions = append(t.Decisions, newsDecision{"Can a value of one of these lock somebody out, open the router, or restart it: " + codes(maybe) + "?",
			"Take it as yes until you know: only harmless values in the tests, and a line in `careful` of an own part.",
			"Only the names say so: they are like those of arguments that do."})
	}
}

func resourceNames(ours ourResources) (names []string) {
	for _, r := range ours {
		names = append(names, r.Name)
	}
	return names
}

func upperFirst(s string) string { return strings.ToUpper(s[:1]) + s[1:] }
