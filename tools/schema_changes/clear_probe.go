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
	"time"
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
	ways    []string // what cleared it
	value   string   // what was written before
	fresh   string   // what a new item has, "-" when it is not reported
	why     string   // why it could not be measured
	guarded bool     // nothing but the guard of the probe was in the way (guardRefusal)
	alone   bool     // there is no other argument, so the item would be the one before again
	untried bool     // the guard refused one of the ways
	failed  bool     // the router did not tell what the item has (notTold)
	taken   []string // where nothing cleared it: the ways that RouterOS took all the same, and what it has after each
	refused []string // and those that it refused
}

// notMeasured is the result of an item where an error ended the measurement.
func notMeasured(what string, err error) clearResult {
	return clearResult{why: what + routerMessage(err), guarded: ofGuard(err), failed: errors.As(err, new(notTold))}
}

// notTold is the error of a print or an export. Without them nobody knows what a write did, and
// that is no answer of RouterOS about the argument.
type notTold struct{ error }

func (e notTold) Unwrap() error { return e.error }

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

// errLeftAlone is for a menu where the probe may change no item. What it returns next to
// it says so of each argument, and nobody has to run it again for that.
var errLeftAlone = errors.New("no item that the probe may change")

// clearInto measures a menu into cleared, and returns what it could not measure, and
// whether it should have measured something: not where the probe may change no item, or
// where nothing but its guard keeps it from writing what the measurement of every argument
// takes. A setup that the guard refuses is a mistake of the setup, and counts.
func (p *prober) clearInto(ctx context.Context, path string, dump syntaxDump, cleared map[string]clearBehavior) (unprobed []string, tried bool) {
	if !clearsIn(path) {
		return []string{path + ": not measured what clears its arguments (the menu is behind a guard)"}, false
	}
	got, err := p.clearMenu(ctx, path, dump)
	if err != nil && !errors.Is(err, errLeftAlone) {
		got = leftAlone(path, dump, "", routerMessage(err))
		for arg, b := range got {
			b.guarded = ofGuard(err)
			b.failed = !b.guarded
			got[arg] = b
		}
		if len(got) == 0 {
			return []string{fmt.Sprintf("%s: not measured what clears its arguments (%v)", path, err)}, !ofGuard(err)
		}
	}
	for _, arg := range slices.Sorted(maps.Keys(got)) {
		tried = tried || !errors.Is(err, errLeftAlone) && !got[arg].guarded
		if cleared[path+" "+arg] = got[arg]; got[arg].Obs == clearUnknown {
			unprobed = append(unprobed, fmt.Sprintf("%s %s: not measured what clears it (%s)", path, arg, got[arg].Why))
		}
	}
	return unprobed, tried
}

// nothingMeasured is the error of a run that was asked for menus, and has not measured
// in one of those that it tried what clears an argument: the files look complete then,
// and say nothing. Of the existing menus some have only an argument that nobody can
// measure, so that it takes all of them.
func nothingMeasured(tried, without []string, existing bool) error {
	if len(without) == 0 || existing && len(without) < len(tried) {
		return nil
	}
	return fmt.Errorf("nothing was measured of what clears the arguments of %s; the reasons are above", strings.Join(without, ", "))
}

// answersEnough tells whether a menu where nothing was measured of what clears an argument
// needs no other run for that: its settings have answered whether a write of one changes
// another, or it has one argument only, which was written and read. The measurement takes
// two items that differ in another argument, and there is none. A reason (by@?) is no answer.
// In any other menu it is enough that arguments were read, and that none of those is left:
// what is left took no value of the probe, so there was nothing to clear. An argument that
// took one, and was not measured all the same, is a fault of the measurement. So is one where
// the router did not tell what the item has: no other answer of the menu makes up for that.
func answersEnough(r probeResults) bool {
	for _, b := range r.cleared {
		if b.failed {
			return false
		}
	}
	read, left := false, false
	for key, a := range r.reads {
		if len(a.shown) > 0 {
			b, asked := r.cleared[key]
			read, left = true, left || asked && !b.guarded
		}
	}
	if read && !left {
		return true
	}
	for _, a := range r.reads {
		for by := range a.by {
			if by != byNot {
				return true
			}
		}
		if len(r.cleared) == 1 && len(r.reads) == 1 && len(a.shown) > 0 { // Not where add requires others.
			return true
		}
	}
	return false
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
	if m, ok := p.menus[path]; ok && !m.has("set") {
		return leftAlone(path, dump, "", whyNoSet), errLeftAlone
	}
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
			// A person has written the setup. What the guard refuses of it is a mistake
			// there, and no reason for a menu without a measurement: %v, so that ofGuard
			// does not find it.
			return nil, fmt.Errorf("setup %s: %v", it.Menu, routerMessage(err))
		}
		added = append(added, it.Menu+" "+id)
	}
	if len(rows) == 1 && rows[0][".id"] == "" {
		if !safeToChange(rows[0]) {
			return leftAlone(path, dump, "", "the menu names ether1 or is built in"), errLeftAlone
		}
		return p.clearSettings(ctx, path, dump, rows[0]), nil
	}

	if _, ok := p.items[path]; ok {
		return p.clearAdopted(ctx, path, dump, rows)
	}
	least, err := p.addLeast(ctx, path, dump, setup.Set)
	if routerSays(reNoCommand, err) {
		return p.clearAdopted(ctx, path, dump, rows)
	}
	if routerSays(reDeviceMode, err) {
		return leftAlone(path, dump, "", "the router takes no new item: "+routerMessage(err)), errLeftAlone
	}
	if err != nil {
		var refusal *guardRefusal
		if errors.As(err, &refusal) && least.fromSetup[refusal.arg] { // as above
			return nil, fmt.Errorf("setup: %v", err)
		}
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
	p.readOthers(ctx, path, dump, least.args)
	p.readNew(ctx, path, dump, least.args)
	log.Printf("%s: %d argument(s) cleared", path, len(out))
	return out, nil
}

// clearVerdict joins the items: a way counts when it cleared the argument on
// each item that could be measured, and these have to be two.
func clearVerdict(names []string, results []clearResult) clearBehavior {
	var b clearBehavior
	var whys []string
	cleared, guarded, others, untried, failed := 0, false, false, false, false
	for i, r := range results {
		if r.why != "" {
			failed = failed || r.failed
			whys = append(whys, names[i]+": "+r.why)
			guarded = guarded || r.guarded
			others = others || !r.guarded && !r.alone
			continue
		}
		untried = untried || r.untried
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
		return clearBehavior{Obs: clearUnknown, guarded: guarded && !others, failed: failed, Why: fmt.Sprintf(
			"measured on %d item(s), and it takes two: %s", len(b.Items), strings.Join(whys, "; "))}
	case len(b.Ways) > 0:
		b.Obs = clearDone
	case cleared == 0:
		b.Obs = clearNever
		// A new item does not report the argument, so what RouterOS took and reports can
		// be the default all the same: no answer that nothing clears it.
		for i, r := range results {
			if r.why == "" && r.fresh == "-" && len(r.taken) > 0 {
				return clearBehavior{Obs: clearUnknown, Why: fmt.Sprintf(
					"a new item does not report it, and with each value that RouterOS took it does, so nothing tells which one is the default: %s: %s",
					names[i], r.tried())}
			}
		}
		for _, r := range results {
			if r.why == "" {
				b.Why = r.tried()
				break
			}
		}
	default:
		b.Obs = clearDiffers
		var each []string
		for j, r := range results {
			if r.why == "" {
				each = append(each, names[j]+" "+cmp.Or(strings.Join(r.ways, " or "), "nothing"))
			}
		}
		b.Why = "what clears it depends on the item: " + strings.Join(each, ", ")
		if untried { // One of these may clear it on each item.
			return clearBehavior{Obs: clearUnknown, Why: b.Why + "; the probe does not write all that may clear it"}
		}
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
		return notMeasured("no item without it: ", err)
	}
	defer p.remove(context.WithoutCancel(ctx), path, id)
	t := &probeTarget{path: path, id: id, created: true}
	if it.full {
		if taken, why := p.setOthers(ctx, t, dump, arg, it.args); taken == 0 {
			return why
		}
	}
	return p.clearOn(ctx, t, dump, arg, nil)
}

// clearOn writes a value to an argument that never had one, and tries each way to
// clear it. export is of an item that was there before the probe: there an argument is
// cleared when the export leaves it out, and else when it reads as before.
func (p *prober) clearOn(ctx context.Context, t *probeTarget, dump syntaxDump, arg string, export func() (string, error)) clearResult {
	a, _ := dump.get(t.path, arg)
	line, _ := samplesFor(p.samples, t.path, arg)
	with := map[string]string{}
	for _, kv := range line.with {
		with[kv[0]] = kv[1]
	}
	if _, ok := with[arg]; ok {
		return clearResult{why: "its sample needs a value of its own first, so the item is not one without it"}
	}
	if len(with) > 0 {
		if export != nil { // It stops at a value that could not be put back.
			if _, err := export(); err != nil {
				return clearResult{why: err.Error(), failed: errors.As(err, new(notTold))}
			}
		}
		if err := p.setAll(ctx, t, with); err != nil {
			return notMeasured("what it needs first is refused: ", err)
		}
	}
	read := func() (string, bool, bool, error) {
		it, err := p.item(ctx, t)
		if err != nil {
			return "", false, false, notTold{err}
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
		return clearResult{why: err.Error(), failed: errors.As(err, new(notTold))}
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
	if why := p.ofRouter(ctx, t.path, arg, start); why != "" {
		return clearResult{why: why}
	}
	var why []string
	guarded, other := false, false // what was in the way
	values := p.clearValues(t.path, arg, a)
	if export == nil { // clearFound does it for an item that is measured twice
		defer func() { _ = p.readRest(ctx, t, arg, values) }() // after the measurement, which it could change
	}
	for _, v := range values {
		if yesNo(start) == v && !changed {
			why = append(why, v+" is what a new item has")
			continue
		}
		if err := p.set(ctx, t, arg, v); err != nil {
			why = append(why, strings.Join(strings.Fields(refusedWhy(v, err)), " "))
			guarded, other = guarded || ofGuard(err), other || !ofGuard(err)
			continue
		}
		now, shown, exported, err := read()
		if err != nil {
			return clearResult{why: err.Error(), failed: errors.As(err, new(notTold))}
		}
		p.saw(t.path, arg, v, now, shown)
		if cleared(now, exported) {
			why, other = append(why, v+" written, and nothing shows it"), true
			continue
		}
		r.value = v
		break
	}
	if r.value == "" {
		if len(why) == 0 {
			why = []string{"no sample value"}
		}
		return clearResult{why: strings.Join(why, ", "), guarded: guarded && !other}
	}

	var others []string
	var notSent error // the last way that the probe does not write
	refused := false  // RouterOS refused one, or it did not clear the argument
	try := func(way string) (bool, error) {
		if err := p.set(ctx, t, arg, r.value); err != nil {
			return false, fmt.Errorf("%s, written a second time: %w", r.value, err)
		}
		before, _, _, err := read()
		if err != nil {
			return false, err
		}
		// Twice: an empty value can leave a new item with the only pool there is.
		for range 2 {
			if err := p.clearBy(ctx, t, arg, way); err != nil {
				if lostConnection(err) {
					return false, err
				}
				if ofGuard(err) {
					notSent = err
				} else {
					refused, r.refused = true, append(r.refused, way)
				}
				return false, nil
			}
			now, shown, exported, err := read()
			if err != nil {
				return false, err
			}
			if way != "unset" && way != "empty" && (!shown || yesNo(now) != yesNo(way)) {
				p.saw(t.path, arg, way, now, shown)
			}
			if !cleared(now, exported) {
				refused = true
				if yesNo(now) != yesNo(before) {
					r.taken = append(r.taken, way+" ("+readBack(arg, now, shown)+")")
				}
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
	number := reNoItem.MatchString(start)
	if v := yesNo(start); shown && v != "" && !changed && !number && !slices.Contains(ways, v) {
		ways = append(ways, v)
	}
	others = slices.Concat(clearOthers, typ.Words, fewNumbers(typ.Ints))
	if reSecretArg.MatchString(arg) {
		ways, others = []string{"unset", "empty"}, nil // A word would be the secret.
	}
	for _, list := range [][]string{ways, others} {
		for _, way := range list {
			if way == r.value || slices.Contains(r.ways, way) {
				continue
			}
			ok, err := try(way)
			if err != nil {
				return notMeasured("", err)
			}
			if ok {
				r.ways = append(r.ways, way)
			}
		}
		if len(r.ways) > 0 {
			break
		}
	}
	if len(r.ways) == 0 && notSent != nil {
		r := notMeasured("nothing cleared it of what the probe writes, and it did not try all: ", notSent)
		r.guarded = !refused
		return r
	}
	if len(r.ways) == 0 && number {
		return clearResult{why: "a new item has " + start + ", a number that RouterOS gives, and nothing else cleared it"}
	}
	if len(r.ways) == 0 && changed {
		return clearResult{why: "it was changed before the probe, so its default is not known, and nothing else cleared it"}
	}
	r.untried = notSent != nil
	if reSecretArg.MatchString(arg) && r.fresh != "-" && r.fresh != "" {
		r.fresh = "redacted"
	}
	return r
}

// tried says what became of the ways that did not clear an argument.
func (r clearResult) tried() string {
	var out []string
	if len(r.taken) > 0 {
		few := r.taken[:min(4, len(r.taken))]
		if more := len(r.taken) - len(few); more > 0 {
			few = append(slices.Clone(few), fmt.Sprintf("and %d more", more))
		}
		out = append(out, "taken "+strings.Join(few, ", "))
	}
	if len(r.refused) > 0 {
		out = append(out, "refused "+strings.Join(r.refused, ", "))
	}
	return strings.Join(out, "; ")
}

// readBack is what an argument has, for the reason of a result.
func readBack(arg, now string, shown bool) string {
	switch {
	case !shown:
		return "then not reported"
	case reSecretArg.MatchString(arg) && now != "":
		return "then another value"
	}
	return "then " + strconv.Quote(now)
}

// fewNumbers are all the numbers of a range that has only a few, as 1..8 of a priority:
// the default is one of them.
func fewNumbers(ranges []intRange) []string {
	var out []string
	for _, r := range ranges {
		if r.Max-r.Min >= 16 {
			continue
		}
		for n := r.Min; n <= r.Max; n++ {
			out = append(out, strconv.FormatInt(n, 10))
		}
	}
	return out
}

var reClock = regexp.MustCompile(`^(?:\d{4}-\d\d-\d\d|\d\d:\d\d:\d\d)$`)

// isNow tells whether a value is the date of the router, or its time up to an hour ago.
func (p *prober) isNow(ctx context.Context, v string) bool {
	if !reClock.MatchString(v) {
		return false
	}
	rows, _, err := p.r.run(ctx, "/system/clock/print")
	if err != nil || len(rows) != 1 {
		return false
	}
	if v == rows[0]["date"] {
		return true
	}
	now, err1 := time.Parse(time.TimeOnly, rows[0]["time"])
	at, err2 := time.Parse(time.TimeOnly, v)
	if err1 != nil || err2 != nil {
		return false
	}
	ago := (now.Sub(at) + 24*time.Hour) % (24 * time.Hour) // also over midnight
	return ago < time.Hour
}

// routerValues are arguments that a new item has from the router at hand, and nothing in
// the value tells: on another router it would be wrong.
var routerValues = map[string]string{
	"/ip/settings ipv4-high-fragment-thresh": "measured with one size of memory only, and the value is an amount of memory",
	"/ip/settings max-neighbor-entries":      byMemory,
	"/ip/traffic-flow cache-entries":         byMemory,
	"/ipv6/settings max-neighbor-entries":    byMemory,
	"/ipv6/settings min-neighbor-entries":    "measured with one size of memory only, and RouterOS picks max-neighbor-entries by that (manual)",
	"/routing/bgp/connection as":             "a new connection has it from its instance",
	"/system/scheduler policy":               "it can be from the user that the probe logs in as, and no other one was tried",
	"/system/script owner":                   "it is the user that adds the script",
	"/system/script policy":                  "it can be from the user that the probe logs in as, and no other one was tried",
}

const byMemory = "RouterOS picks it by the memory of the router (manual)"

// ofRouter tells why the value of a new item is none for every router, or "".
func (p *prober) ofRouter(ctx context.Context, path, arg, v string) string {
	if why := routerValues[path+" "+arg]; why != "" {
		return "its value on a new item is of this router: " + why
	}
	if p.isNow(ctx, v) {
		return "a new item has the date or the time at which it was added, so no value is the one of a new item"
	}
	if v == "" || path == "/system/identity" {
		return ""
	}
	name, err := p.identity(ctx)
	if err != nil {
		log.Printf("%s %s: not compared with the name of the router: %v", path, arg, err)
	} else if name == v {
		return "its value on a new item is of this router: it is the name of the router, so nothing tells whether another one has it, too"
	}
	return ""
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
// to a value it does not have. It returns how many RouterOS took, and the result where
// it took none.
func (p *prober) setOthers(ctx context.Context, t *probeTarget, dump syntaxDump, arg string, given map[string]string) (int, clearResult) {
	it, err := p.item(ctx, t)
	if err != nil {
		return 0, notMeasured("", err)
	}
	taken, refused := 0, false
	var notSent error
	for _, other := range dump.args(t.path) {
		if _, ok := given[other]; ok || other == arg || other == "comment" || other == "name" || hardwareSkip(t.path, other) ||
			skipArg(t.path, other) {
			continue
		}
		a, _ := dump.get(t.path, other)
		for _, v := range p.clearValues(t.path, other, a) {
			if v != yesNo(it[other]) {
				if err := p.set(ctx, t, other, v); err == nil {
					taken++
				} else if ofGuard(err) {
					notSent = err
					continue
				} else {
					refused = true
				}
				break
			}
		}
	}
	switch {
	case refused:
		return taken, clearResult{why: "RouterOS took none of the other arguments"}
	case notSent != nil:
		return taken, notMeasured("no other argument took a value: ", notSent)
	}
	return taken, clearResult{why: "no other argument has a value to try", alone: true}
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

const (
	whyHidden  = "print does not show the value it has, so it could not be put back"
	whyNoSet   = "the menu has no set, so every change needs a new item, and nothing clears an argument"
	whyNoSight = "print does not show it, and no export has shown a setting, so it may have a value that could not be put back"
)

// reNoCommand is what RouterOS says to an add in a menu that has none.
var reNoCommand = regexp.MustCompile(`no such command`)

// reDeviceMode is what it says where only a person at the router can allow the command.
// /app says it in its own words.
var reDeviceMode = regexp.MustCompile(`not allowed by device-mode|device-mode needs to be enabled`)

// clearSettings measures the arguments of a menu with settings, and puts all
// of them back.
func (p *prober) clearSettings(ctx context.Context, path string, dump syntaxDump, before map[string]string) map[string]clearBehavior {
	return p.clearFound(ctx, path, dump, "", []*foundItem{{t: &probeTarget{path: path}, before: before}})
}

// clearAdopted measures a menu whose items the router makes: on two of them that the
// own part allows (careful for the attribute that says which one it is), or on the one
// there is.
func (p *prober) clearAdopted(ctx context.Context, path string, dump syntaxDump, rows []map[string]string) (map[string]clearBehavior, error) {
	if ownItemPaths[path] {
		return leftAlone(path, dump, "", "the probe changes only an item of its own here, and could not add one"), errLeftAlone
	}
	allowed, ok := p.items[path]
	var items []*foundItem
	for _, row := range rows {
		if !ok || !slices.Contains(allowed.only, row[allowed.arg]) || !safeToChange(row) || len(items) == 2 {
			continue
		}
		it := &foundItem{t: &probeTarget{path: path, id: row[".id"]}, before: row}
		for _, other := range rows {
			if name := other[allowed.arg]; name != "" && name != row[allowed.arg] {
				it.others = append(it.others, name)
			}
		}
		items = append(items, it)
	}
	if len(items) > 0 {
		return p.clearFound(ctx, path, dump, allowed.arg, items), nil
	}
	why := "the menu has no add, and no own part says which of its items the probe may change (adopted, and careful for that attribute)"
	if ok && len(allowed.only) > 0 {
		why = fmt.Sprintf("the menu has no add, and the router has no item with %s=%s that the probe may change",
			allowed.arg, strings.Join(allowed.only, " or "))
	}
	return leftAlone(path, dump, allowed.arg, why), errLeftAlone
}

// leftAlone gives each argument of a menu the reason why nobody has measured it.
func leftAlone(path string, dump syntaxDump, key, why string) map[string]clearBehavior {
	out := map[string]clearBehavior{}
	for _, arg := range clearArgs(path, dump, key) {
		out[arg] = clearBehavior{Obs: clearUnknown, Why: why}
	}
	return out
}

// clearArgs are the arguments to measure on an item that is there; key says which one it
// is, and nobody writes it.
func clearArgs(path string, dump syntaxDump, key string) []string {
	return slices.DeleteFunc(dump.args(path), func(arg string) bool {
		return arg == "comment" || arg == "name" || arg == key || hardwareSkip(path, arg) || skipArg(path, arg)
	})
}

// foundItem is an item that was there before the probe, or the settings of a menu.
//
// What print does not show had no value, or has one that could not be put back: only an
// export tells, and one that comes empty by mistake does not. So none of these is
// written before an export has shown a setting, and each export is asked again, as long
// as nothing was written to the argument.
type foundItem struct {
	t        *probeTarget
	before   map[string]string
	others   []string // what says which one it is, of the other items of the menu
	args     []string
	notShown []string          // of these, those that print does not show
	works    bool              // an export has shown a setting
	hidden   map[string]bool   // the arguments with a value that only an export shows
	written  map[string]bool   // those of notShown that the probe may have written
	stuck    map[string]string // why the probe could not put them back (noWayBack)
}

// clearFound measures the arguments on items that are there, and puts all of them back.
func (p *prober) clearFound(ctx context.Context, path string, dump syntaxDump, key string, items []*foundItem) map[string]clearBehavior {
	out := map[string]clearBehavior{}
	args := clearArgs(path, dump, key)
	for _, it := range items {
		it.t.values = maps.Clone(it.before)
		it.args, it.hidden, it.written = args, map[string]bool{}, map[string]bool{}
		it.notShown = slices.DeleteFunc(slices.Clone(args), func(arg string) bool { _, shown := it.before[arg]; return shown })
		if _, err := p.export(ctx, it); err != nil {
			for _, arg := range args {
				out[arg] = clearBehavior{Obs: clearUnknown, failed: true, Why: "the router gives no export of the menu: " + routerMessage(err)}
			}
			return out
		}
	}
	for _, it := range items {
		compare, err := p.asBefore(ctx, it.t, dump)
		if err != nil {
			for _, arg := range args {
				out[arg] = clearBehavior{Obs: clearUnknown, failed: true, Why: "the item was not read before the probe: " + routerMessage(err)}
			}
			return out
		}
		defer compare(context.WithoutCancel(ctx)) // after putAllBack
		defer p.putAllBack(context.WithoutCancel(ctx), it)
		it.stuck = map[string]string{}
		for _, arg := range args {
			if it.t.notRead[arg] { // Nobody could tell whether it is as before.
				it.stuck[arg] = whyNotRead
			} else if why, _ := p.noWayBack(ctx, it.t, arg); why != "" {
				it.stuck[arg] = why
			}
		}
	}
	// Those that print shows first: they tell whether an export shows what is set.
	args = slices.Clone(args)
	slices.SortStableFunc(args, func(a, b string) int {
		_, one := items[0].before[a]
		_, two := items[0].before[b]
		switch {
		case one == two:
			return 0
		case one:
			return -1
		}
		return 1
	})
	for _, arg := range args {
		if ctx.Err() != nil {
			break
		}
		if why := items[0].blocked(arg); why != "" {
			out[arg] = clearBehavior{Obs: clearUnknown, Why: why}
			p.readFailed(path, arg, why)
			continue
		}
		names := []string{"as found"}
		results := []clearResult{p.clearFoundOn(ctx, items[0], dump, arg, false)}
		if results[0].why == "" {
			names = append(names, "others changed")
			results = append(results, p.clearFoundOn(ctx, items[0], dump, arg, true))
			if *hardware == "" { // On a router that somebody uses, no more writes than needed.
				a, _ := dump.get(path, arg)
				_ = p.readRest(ctx, items[0].t, arg, p.clearValues(path, arg, a))
			}
		}
		p.putBack(context.WithoutCancel(ctx), items[0])
		if key != "" && results[0].why == "" {
			names = append(names, "another item")
			if len(items) > 1 {
				results = append(results, p.clearFoundOn(ctx, items[1], dump, arg, false))
				p.putBack(context.WithoutCancel(ctx), items[1])
			} else {
				results = append(results, clearResult{why: "the router has no second one that careful for " + key + " allows"})
			}
		}
		out[arg] = clearVerdict(names, results)
	}
	log.Printf("%s: %d argument(s) cleared", path, len(out))
	return out
}

// clearFoundOn measures an argument on the item as it is, or first gives the other
// arguments other values.
func (p *prober) clearFoundOn(ctx context.Context, it *foundItem, dump syntaxDump, arg string, others bool) clearResult {
	if others {
		leave := map[string]string{} // Also those that nothing puts back, such as the key.
		for _, other := range dump.args(it.t.path) {
			if it.hidden[other] || it.stuck[other] != "" || !slices.Contains(it.args, other) {
				leave[other] = ""
			}
		}
		for _, other := range it.notShown {
			if other != arg && !it.hidden[other] && it.stuck[other] == "" {
				it.written[other] = true
			}
		}
		if taken, why := p.setOthers(ctx, it.t, dump, arg, leave); taken == 0 {
			return why
		}
	}
	// What the probe writes: the argument, and what it needs first.
	writes := []string{arg}
	line, _ := samplesFor(p.samples, it.t.path, arg)
	for _, kv := range line.with {
		writes = append(writes, strings.TrimPrefix(kv[0], "!"))
	}
	return p.clearOn(ctx, it.t, dump, arg, func() (string, error) {
		text, err := p.export(ctx, it) // The first one is before clearOn writes anything.
		if err != nil {
			return "", notTold{err}
		}
		for _, w := range writes {
			if why := it.blocked(w); why != "" {
				return "", fmt.Errorf("%s: %s", w, why)
			}
		}
		for _, w := range writes {
			if slices.Contains(it.notShown, w) {
				it.written[w] = true
			}
		}
		return text, nil
	})
}

// blocked tells why the probe leaves an argument alone, or "".
func (it *foundItem) blocked(arg string) string {
	switch {
	case !slices.Contains(it.args, arg):
		return "the probe does not put it back"
	case it.hidden[arg]:
		return whyHidden
	case it.stuck[arg] != "":
		return it.stuck[arg]
	case slices.Contains(it.notShown, arg) && !it.written[arg] && !it.works:
		return whyNoSight
	}
	return ""
}

var (
	// reSetting is an argument with a value: the menu and a set alone show nothing.
	reSetting = regexp.MustCompile(`(^|\s)[a-z][\w.-]*=`)
	// reWhich is what a line has first: which item it is of.
	reWhich = regexp.MustCompile(`^set (?:\[ ?find ([^\]]*)\]|("[^"]*"|[^\s=]+)(?:\s|$))`)
	rePair  = regexp.MustCompile(`([a-z][\w.-]*)=("[^"]*"|\S+)`)
)

// export is what the export of the menu has of the item. A line that does not say of
// which item it is counts, too: the probe then rather leaves an argument alone.
func (p *prober) export(ctx context.Context, it *foundItem) (string, error) {
	_, done, err := p.r.run(ctx, "/execute", "=script="+it.t.path+"/export show-sensitive", "=as-string=")
	if err != nil {
		return "", err
	}
	text, err := exported(done["ret"])
	if err != nil {
		return "", err
	}
	if text == "" {
		log.Printf("%s: the export has no setting: %s", it.t.path, withoutSettings(done["ret"]))
	}
	var lines []string
	for line := range strings.Lines(strings.ReplaceAll(text, "\\\n", " ")) {
		of := true
		if m := reWhich.FindStringSubmatch(line); m != nil && it.t.id != "" {
			of = !slices.Contains(it.others, strings.Trim(m[2], `"`))
			for _, kv := range rePair.FindAllStringSubmatch(m[1], -1) {
				if has, ok := it.before[kv[1]]; ok && yesNo(has) != yesNo(strings.Trim(kv[2], `"`)) {
					of = false
				}
			}
		}
		it.works = it.works || reSetting.MatchString(line)
		if of {
			lines = append(lines, line)
		}
	}
	text = strings.Join(lines, "\n")
	for _, arg := range it.notShown {
		if !it.written[arg] && exports(text, arg) {
			it.hidden[arg] = true
		}
	}
	return text, nil
}

// different are the arguments that are not as before the probe.
func (p *prober) different(ctx context.Context, it *foundItem) []string {
	text, exportErr := "", error(nil)
	if len(it.written) > 0 { // Print may not show what the probe wrote there.
		text, exportErr = p.export(ctx, it)
	}
	return slices.DeleteFunc(slices.Clone(it.args), func(arg string) bool {
		if it.written[arg] && (exportErr != nil || exports(text, arg)) {
			return false
		}
		now, err := p.value(ctx, it.t, arg)
		return err == nil && now == it.before[arg]
	})
}

func (p *prober) putBack(ctx context.Context, it *foundItem) {
	p.restoreAll(ctx, it.t, p.different(ctx, it))
}

// putAllBack is the last one: what is still not as before goes into the report. It only
// adds to the list, as asBefore knows by its length which lines are of this item.
func (p *prober) putAllBack(ctx context.Context, it *foundItem) {
	p.putBack(ctx, it)
	for _, arg := range p.different(ctx, it) {
		by := restoreCommand(it.t.path, it.t.id, map[string]string{arg: it.before[arg]})
		if it.before[arg] == "" {
			by = clearCommand(it.t.path, it.t.id, arg)
		}
		p.failedRestores = append(p.failedRestores, fmt.Sprintf("%s: not as before; by hand: %s", itemArg(it.t, arg), by))
	}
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
