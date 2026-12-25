package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The probe of what clears an argument: what an update has to send, when the
// value goes from the configuration, so that the item is again as if it never
// had one. It runs for the menus with an own part (resources/) and those of
// -menu. Two rules keep a measurement from proving only itself:
//
//   - An argument is measured on an item that was added without it, and with a
//     value that a new item does not have. So what counts as cleared is what
//     RouterOS gives, not what the probe sent. (The items of the probe are
//     disabled. For disabled itself it adds one that is not.)
//   - It is measured on two items or more that differ in their other arguments,
//     and only what clears it on all of them counts. A default can depend on
//     another argument: advertise of an IPv6 address on the prefix.
//
// In a menu with settings there is one item, which may have been changed before.
// There the export tells: it leaves out what has its default. The two items are
// the settings as they are, and with the others changed.

// clearWays are the ways to clear an argument, the best one first. unset and
// empty are "!argument" and an empty value, the others the value to send.
// clearOthers are for an argument that none of these clears.
var (
	clearWays   = []string{"unset", "empty", "none", "no", "0", "auto"}
	clearOthers = []string{"yes", "0.0.0.0", "::", "0.0.0.0/0", "::/0", "00:00:00:00:00:00", "0s", "all", "any"}
)

// clearItem is one of the items that an argument is measured on.
type clearItem struct {
	name string            // needed, other or full
	args map[string]string // of the add
	full bool              // then every other argument is set that RouterOS takes
}

// clearResult is what one item showed.
type clearResult struct {
	ways  []string // what cleared it
	value string   // what was written before
	fresh string   // what a new item has, "-" when it is not reported
	why   string   // why it could not be measured
}

// setupOf is what a menu needs before an item can be added: by its own part, or
// else by the tables of the probe, with the items to point at (extras) or without.
func (p *prober) setupOf(path string, extras bool) ownSetup {
	if s, ok := p.setups[path]; ok {
		return s
	}
	items := probeSetup[path].items
	if extras {
		items = slices.Concat(probeExtras[path], items)
	}
	out := ownSetup{Set: probeSetup[path].args}
	for _, it := range items {
		out.Needs = append(out.Needs, setupItem{Menu: it.path, Set: it.args})
	}
	return out
}

// clearsIn tells whether the probe tries in a menu what clears an argument.
func clearsIn(path string) bool {
	_, guarded := pathGuards[path]
	return !guarded && !freshSkip[path]
}

// clearInto measures a menu into cleared, and returns what it could not measure.
func (p *prober) clearInto(ctx context.Context, path string, dump syntaxDump, cleared map[string]clearBehavior) (unprobed []string) {
	var got map[string]clearBehavior
	err := errors.New("the menu is behind a guard")
	if clearsIn(path) {
		got, err = p.clearMenu(ctx, path, dump)
	}
	if err != nil {
		return []string{fmt.Sprintf("%s: not measured what clears its arguments (%v)", path, err)}
	}
	for _, arg := range slices.Sorted(maps.Keys(got)) {
		if cleared[path+" "+arg] = got[arg]; got[arg].Obs == clearUnknown {
			unprobed = append(unprobed, fmt.Sprintf("%s %s: not measured what clears it (%s)", path, arg, got[arg].Why))
		}
	}
	return unprobed
}

// nothingMeasured is the error of a run that was asked for these menus and has not
// measured in one of them what clears an argument: the files look complete then, and say
// nothing. Of the existing menus some have only an argument that nobody can measure, so
// that it takes all of them.
func nothingMeasured(menus, without []string, existing bool) error {
	tried := slices.DeleteFunc(slices.Clone(menus), func(path string) bool { return !clearsIn(path) })
	if len(without) == 0 || existing && len(without) < len(tried) {
		return nil
	}
	return fmt.Errorf("nothing was measured of what clears the arguments of %s; the reasons are above", strings.Join(without, ", "))
}

// measured tells whether there is a measurement among them.
func measured(cleared map[string]clearBehavior) bool {
	for _, b := range cleared {
		if b.Obs != clearUnknown {
			return true
		}
	}
	return false
}

// clearMenu measures the arguments of a menu, without those that add requires:
// nothing clears them.
func (p *prober) clearMenu(ctx context.Context, path string, dump syntaxDump) (map[string]clearBehavior, error) {
	rows, _, err := p.r.run(ctx, path+"/print")
	if err != nil {
		return nil, err
	}
	setup := p.setupOf(path, true)
	added := []string{}
	defer func() { p.cleanup(context.WithoutCancel(ctx), &probeTarget{setup: added}) }()
	for _, it := range setup.Needs {
		id, err := p.addItem(withSetup(ctx), probeItem{it.Menu, it.Set})
		if err != nil {
			return nil, fmt.Errorf("setup %s: %w", it.Menu, err)
		}
		added = append(added, it.Menu+" "+id)
	}
	if len(rows) == 1 && rows[0][".id"] == "" {
		if !safeToChange(rows[0]) {
			return nil, fmt.Errorf("%s names ether1 or is built in: left alone", path)
		}
		return p.clearSettings(ctx, path, dump, rows[0]), nil
	}

	least, err := p.addLeast(ctx, path, dump, setup.Set)
	if err != nil {
		return nil, err
	}
	p.remove(context.WithoutCancel(ctx), path, least.id)
	items := []clearItem{{name: "needed", args: least.args}}
	if other := p.otherArgs(ctx, path, dump, least, setup); !maps.Equal(other, least.args) {
		items = append(items, clearItem{name: "other", args: other})
	}
	items = append(items, clearItem{name: "full", args: least.args, full: true})

	out := map[string]clearBehavior{}
	for _, arg := range dump.args(path) {
		if ctx.Err() != nil {
			break
		}
		// A comment is cleared by an empty one in every menu, and a name never.
		if arg == "comment" || arg == "name" || slices.Contains(least.required, arg) || hardwareSkip(path, arg) || skipArg(path, arg) {
			continue
		}
		var names []string
		var results []clearResult
		for _, it := range items {
			names = append(names, it.name)
			results = append(results, p.clearOnItem(ctx, path, dump, it, arg))
		}
		out[arg] = clearVerdict(names, results)
	}
	log.Printf("%s: %d argument(s) cleared", path, len(out))
	return out, nil
}

// clearVerdict joins the items: a way counts when it cleared the argument on
// each item that could be measured, and these have to be two.
func clearVerdict(names []string, results []clearResult) clearBehavior {
	var b clearBehavior
	var whys []string
	cleared := 0
	for i, r := range results {
		if r.why != "" {
			whys = append(whys, names[i]+": "+r.why)
			continue
		}
		if b.Items == nil {
			b.Ways, b.Value = slices.Clone(r.ways), r.value
		}
		b.Items = append(b.Items, names[i])
		b.New = append(b.New, r.fresh)
		b.Ways = slices.DeleteFunc(b.Ways, func(w string) bool { return !slices.Contains(r.ways, w) })
		if len(r.ways) > 0 {
			cleared++
		}
	}
	switch {
	case len(b.Items) < 2:
		if len(whys) == 0 {
			whys = []string{"RouterOS took no other argument, so the items were the same"}
		}
		return clearBehavior{Obs: clearUnknown, Why: fmt.Sprintf("measured on %d item(s), and it takes two: %s",
			len(b.Items), strings.Join(whys, "; "))}
	case len(b.Ways) > 0:
		b.Obs = clearDone
	case cleared == 0:
		b.Obs = clearNever
	default:
		b.Obs = clearDiffers
		var each []string
		for j, r := range results {
			if r.why == "" {
				each = append(each, names[j]+" "+cmp.Or(strings.Join(r.ways, " or "), "nothing"))
			}
		}
		b.Why = "what clears it depends on the item: " + strings.Join(each, ", ")
	}
	return b
}

// clearOnItem adds an item without the argument, measures it, and removes the
// item again.
func (p *prober) clearOnItem(ctx context.Context, path string, dump syntaxDump, it clearItem, arg string) clearResult {
	args := maps.Clone(it.args)
	delete(args, arg)
	id, err := p.addItem(ctx, probeItem{path, args})
	if err != nil {
		return clearResult{why: "no item without it: " + routerMessage(err)}
	}
	defer p.remove(context.WithoutCancel(ctx), path, id)
	t := &probeTarget{path: path, id: id, created: true}
	if it.full && p.setOthers(ctx, t, dump, arg, it.args) == 0 {
		return clearResult{why: "RouterOS took none of the other arguments"}
	}
	return p.clearOn(ctx, t, dump, arg, nil)
}

// clearOn writes a value to an argument that never had one, and tries each way to
// clear it. export is of a menu with settings: there an argument is cleared when
// the export leaves it out, and else when it reads as before.
func (p *prober) clearOn(ctx context.Context, t *probeTarget, dump syntaxDump, arg string, export func() (string, error)) clearResult {
	a, _ := dump.get(t.path, arg)
	line, _ := samplesFor(p.samples, t.path, arg)
	with := map[string]string{}
	for _, kv := range line.with {
		with[kv[0]] = kv[1]
	}
	if len(with) > 0 {
		if err := p.setAll(ctx, t, with); err != nil {
			return clearResult{why: "what it needs first is refused: " + routerMessage(err)}
		}
	}
	read := func() (string, bool, bool, error) {
		it, err := p.item(ctx, t)
		if err != nil {
			return "", false, false, err
		}
		v, shown := it[arg]
		exported := false
		if export != nil {
			text, err := export()
			if err != nil {
				return "", false, false, err
			}
			exported = exports(text, arg)
		}
		return v, shown, exported, nil
	}

	// A value that a new item does not have.
	r := clearResult{fresh: "-"}
	start, shown, changed, err := read()
	if err != nil {
		return clearResult{why: err.Error()}
	}
	cleared := func(now string, exported bool) bool {
		if export != nil {
			return !exported
		}
		return now == start
	}
	if shown && !changed {
		r.fresh = start
	}
	var why []string
	for _, v := range p.clearValues(t.path, arg, a) {
		if yesNo(start) == v && !changed {
			why = append(why, v+" is what a new item has")
			continue
		}
		if err := p.set(ctx, t, arg, v); err != nil {
			why = append(why, v+" refused: "+routerMessage(err))
			continue
		}
		now, _, exported, err := read()
		if err != nil {
			return clearResult{why: err.Error()}
		}
		if cleared(now, exported) {
			why = append(why, v+" written, and nothing shows it")
			continue
		}
		r.value = v
		break
	}
	if r.value == "" {
		if len(why) == 0 {
			why = []string{"no sample value"}
		}
		return clearResult{why: strings.Join(why, ", ")}
	}

	try := func(way string) (bool, error) {
		if err := p.set(ctx, t, arg, r.value); err != nil {
			return false, fmt.Errorf("%s refused the second time: %s", r.value, routerMessage(err))
		}
		// Twice: an empty value can leave a new item with the only pool there is.
		for range 2 {
			if err := p.clearBy(ctx, t, arg, way); err != nil {
				if lostConnection(err) {
					return false, err
				}
				return false, nil
			}
			now, shown, exported, err := read()
			if err != nil {
				return false, err
			}
			if !cleared(now, exported) {
				return false, nil
			}
			if export != nil && shown {
				r.fresh = now
			}
		}
		return true, nil
	}
	typ := classify(arg, a)
	ways := slices.Clone(clearWays)
	if typ.Names || typ.Other {
		// The name of another item: RouterOS completes an empty value to the
		// only one there is, and the router of the probe can have two.
		ways = []string{"unset", "none", "empty", "no", "0", "auto"}
	}
	if v := yesNo(start); shown && v != "" && !changed && !slices.Contains(ways, v) {
		ways = append(ways, v)
	}
	for _, list := range [][]string{ways, slices.Concat(clearOthers, typ.Words)} {
		for _, way := range list {
			if way == r.value || slices.Contains(r.ways, way) {
				continue
			}
			ok, err := try(way)
			if err != nil {
				return clearResult{why: err.Error()}
			}
			if ok {
				r.ways = append(r.ways, way)
			}
		}
		if len(r.ways) > 0 {
			break
		}
	}
	if len(r.ways) == 0 && changed {
		return clearResult{why: "it was changed before the probe, so its default is not known, and nothing else cleared it"}
	}
	if reSecretArg.MatchString(arg) && r.fresh != "-" && r.fresh != "" {
		r.fresh = "redacted"
	}
	return r
}

// yesNo is a value as it is written: RouterOS reads yes back as true.
func yesNo(v string) string {
	switch v {
	case "true":
		return "yes"
	case "false":
		return "no"
	}
	return v
}

// clearBy sends what an update of the provider sends.
func (p *prober) clearBy(ctx context.Context, t *probeTarget, arg, way string) error {
	word := "=" + arg + "=" + way
	switch way {
	case "unset":
		word = "=!" + arg + "="
	case "empty":
		word = "=" + arg + "="
	}
	_, _, err := p.r.run(ctx, append(append([]string{t.path + "/set"}, t.idArgs()...), word)...)
	return err
}

// setAll sets arguments together; !arg is unset.
func (p *prober) setAll(ctx context.Context, t *probeTarget, args map[string]string) error {
	_, _, err := p.r.run(ctx, append(append([]string{t.path + "/set"}, t.idArgs()...), sentence("", args)[1:]...)...)
	return err
}

// setOthers sets every argument but arg and those that the item was added with
// to a value it does not have, and returns how many RouterOS took.
func (p *prober) setOthers(ctx context.Context, t *probeTarget, dump syntaxDump, arg string, given map[string]string) int {
	it, err := p.item(ctx, t)
	if err != nil {
		return 0
	}
	taken := 0
	for _, other := range dump.args(t.path) {
		if _, ok := given[other]; ok || other == arg || other == "comment" || other == "name" || hardwareSkip(t.path, other) ||
			skipArg(t.path, other) {
			continue
		}
		a, _ := dump.get(t.path, other)
		for _, v := range p.clearValues(t.path, other, a) {
			if v != yesNo(it[other]) {
				if p.set(ctx, t, other, v) == nil {
					taken++
				}
				break
			}
		}
	}
	return taken
}

// clearValues are the values to try: both of yes and no, and the samples.
func (p *prober) clearValues(path, arg string, a argSyntax) []string {
	if t := classify(arg, a); t.Bool {
		return []string{"yes", "no"}
	} else if t.Time && !t.Part {
		if line, ok := samplesFor(p.samples, path, arg); ok {
			return line.values
		}
		return []string{"10s", "20s"}
	}
	return p.sampleValues(path, arg, a)
}

// otherArgs are arguments for a second item: those of the first with other
// values, as far from the first as the syntax allows, or those of the setup. One
// that RouterOS refuses keeps its value.
func (p *prober) otherArgs(ctx context.Context, path string, dump syntaxDump, least leastItem, setup ownSetup) map[string]string {
	out := maps.Clone(least.args)
	try := func(k, v string) bool {
		if v == "" || v == least.args[k] {
			return false
		}
		args := maps.Clone(out)
		args[k] = v
		id, err := p.addItem(ctx, probeItem{path, args})
		if err != nil {
			return false
		}
		p.remove(context.WithoutCancel(ctx), path, id)
		out = args
		return true
	}
	for _, k := range slices.Sorted(maps.Keys(setup.Other)) {
		try(k, setup.Other[k])
	}
	for _, k := range slices.Sorted(maps.Keys(least.args)) {
		if _, ok := setup.Other[k]; ok || k == "disabled" || setup.Set[k] != "" {
			continue
		}
		a, _ := dump.get(path, k)
		if s := p.sampleValues(path, k, a); !try(k, p.farValue(path, k, a)) && len(s) > 1 {
			try(k, s[1])
		}
	}
	return out
}

// farSamples are values of another kind than those of probeSamples: a single
// address and not a network, a private one and not a global.
var farSamples = []struct {
	match *regexp.Regexp
	value string
}{
	{regexp.MustCompile(`MAC address|AB\[:`), "06:00:00:00:01:FE"},
	{regexp.MustCompile(`IPv6 prefix|IPv6/0\.\.128|Ipv6Prefix`), "fd00:db8::1/128"},
	{regexp.MustCompile(`A\.B\.C\.D/M|IPv4/0\.\.32|Address/Mask|Address\[/Prefix\]|Prefix`), "198.51.100.1/32"},
	{regexp.MustCompile(`IPv6 address`), "fd00:db8::1"},
	{regexp.MustCompile(`A\.B\.C\.D|IPv4 address|IP address`), "198.51.100.1"},
	{regexp.MustCompile(`time interval`), "1d"},
}

// farValue is a value as far from the first sample as the syntax allows, "" where
// it does not say.
func (p *prober) farValue(path, arg string, a argSyntax) string {
	if _, ok := samplesFor(p.samples, path, arg); ok {
		return "" // The syntax does not say what it takes.
	}
	t := classify(arg, a)
	for _, w := range slices.Backward(t.Words) {
		if !routerObjects[w] {
			return w
		}
	}
	if len(t.Ints) > 0 {
		if _, hi := bounds(t.Ints); hi <= math.MaxInt32 {
			return strconv.FormatInt(hi, 10)
		}
		return ""
	}
	text := syntaxText(a)
	for _, s := range farSamples {
		if s.match.MatchString(text) {
			return s.value
		}
	}
	return ""
}

const whyHidden = "print does not show the value it has, so it could not be put back"

// clearSettings measures the arguments of a menu with settings, and puts all
// of them back.
func (p *prober) clearSettings(ctx context.Context, path string, dump syntaxDump, before map[string]string) map[string]clearBehavior {
	cleanCtx := context.WithoutCancel(ctx)
	t := &probeTarget{path: path, values: maps.Clone(before)}
	args := slices.DeleteFunc(dump.args(path), func(arg string) bool {
		return arg == "comment" || arg == "name" || hardwareSkip(path, arg) || skipArg(path, arg)
	})
	// What print does not show had no value, or has one that could not be put back: only
	// an export tells, and one that comes empty by mistake does not. So none of these is
	// written before an export has shown a setting, and each export is asked again, as
	// long as nothing was written to the argument.
	works := false // An export has shown a setting.
	hidden, written := map[string]bool{}, map[string]bool{}
	notShown := slices.DeleteFunc(slices.Clone(args), func(arg string) bool { _, shown := before[arg]; return shown })
	export := func(ctx context.Context) (string, error) {
		_, done, err := p.r.run(ctx, "/execute", "=script="+path+"/export show-sensitive", "=as-string=")
		if err != nil {
			return "", err
		}
		text, err := exported(done["ret"])
		if text == "" {
			log.Printf("%s: the export has no setting: %s", path, withoutSettings(done["ret"]))
		}
		works = works || text != ""
		for _, arg := range notShown {
			if !written[arg] && exports(text, arg) {
				hidden[arg] = true
			}
		}
		return text, err
	}
	out := map[string]clearBehavior{}
	_, err := export(ctx)
	if err != nil {
		why := "the router gives no export of the menu: " + routerMessage(err)
		for _, arg := range dump.args(path) {
			out[arg] = clearBehavior{Obs: clearUnknown, Why: why}
		}
		return out
	}
	// Those that print shows first: they tell whether an export shows what is set.
	slices.SortStableFunc(args, func(a, b string) int {
		_, one := before[a]
		_, two := before[b]
		switch {
		case one == two:
			return 0
		case one:
			return -1
		}
		return 1
	})
	different := func() []string {
		text := ""
		exportErr := error(nil)
		if len(written) > 0 { // Print may not show what the probe wrote there.
			text, exportErr = export(cleanCtx)
		}
		return slices.DeleteFunc(slices.Clone(args), func(arg string) bool {
			if written[arg] && (exportErr != nil || exports(text, arg)) {
				return false
			}
			now, err := p.value(cleanCtx, t, arg)
			return err == nil && now == before[arg]
		})
	}
	putBack := func() { p.restoreAll(cleanCtx, t, different()) }
	defer func() {
		putBack()
		p.failedRestores = uniqueSorted(p.failedRestores)
		for _, arg := range different() {
			by := restoreCommand(path, "", map[string]string{arg: before[arg]})
			if before[arg] == "" {
				by = unsetCommand(path, "", arg)
			}
			p.failedRestores = append(p.failedRestores, fmt.Sprintf("%s %s: not as before; by hand: %s", path, arg, by))
		}
	}()
	for _, arg := range args {
		if ctx.Err() != nil {
			break
		}
		_, shown := before[arg]
		if hidden[arg] {
			out[arg] = clearBehavior{Obs: clearUnknown, Why: whyHidden}
			continue
		}
		if !shown && !works {
			out[arg] = clearBehavior{Obs: clearUnknown, Why: "print does not show it, and no export has shown a setting, so it may have a value that could not be put back"}
			continue
		}
		again := func() (string, error) {
			text, err := export(ctx) // The first one is before clearOn writes anything.
			if err == nil && hidden[arg] {
				return "", errors.New(whyHidden)
			}
			if err == nil && !shown {
				written[arg] = true
			}
			return text, err
		}
		results := []clearResult{p.clearOn(ctx, t, dump, arg, again)}
		if results[0].why == "" {
			leave := map[string]string{}
			for _, other := range notShown {
				if hidden[other] {
					leave[other] = ""
				} else {
					written[other] = true
				}
			}
			second := clearResult{why: "RouterOS took none of the other arguments"}
			if p.setOthers(ctx, t, dump, arg, leave) > 0 {
				second = p.clearOn(ctx, t, dump, arg, again)
			}
			results = append(results, second)
		}
		putBack()
		out[arg] = clearVerdict([]string{"as found", "others changed"}[:len(results)], results)
	}
	log.Printf("%s: %d setting(s) cleared", path, len(out))
	return out
}

// withoutSettings is an answer for the log: its comments without what they say of the
// router (the software ID), and how many other lines there are, which can have a secret.
func withoutSettings(text string) string {
	var comments []string
	others := 0
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if key, _, ok := strings.Cut(line, "="); ok && strings.HasPrefix(line, "#") {
			line = key + "="
		}
		if strings.HasPrefix(line, "#") {
			comments = append(comments, line)
		} else if line != "" {
			others++
		}
	}
	return fmt.Sprintf("%d bytes, comments %q, %d other line(s)", len(text), comments, others)
}

// exported is an export without its comments: "" for a menu where every setting is the
// default. Then only the header is there (date, release, software ID). An error of the
// command comes as text, too, and one of the export as a comment ("#error exporting").
func exported(text string) (string, error) {
	var lines []string
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if comment, ok := strings.CutPrefix(line, "#"); ok {
			if strings.HasPrefix(strings.TrimSpace(comment), "error") {
				return "", errors.New(line)
			}
		} else if line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		return "", nil
	}
	if !strings.HasPrefix(lines[0], "/") {
		if strings.Contains(lines[0], "=") { // It may be a secret.
			return "", errors.New("it does not begin with the menu")
		}
		return "", errors.New(lines[0])
	}
	return strings.Join(lines, "\n"), nil
}

// exports tells whether an export has a value for an argument.
func exports(text, arg string) bool {
	return regexp.MustCompile(`(^|\s)` + regexp.QuoteMeta(arg) + `=`).MatchString(text)
}
