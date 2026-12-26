package main

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// What RouterOS does with the item that another one uses, when it is removed: refuse it,
// or leave the other one with the name, with a number that names nothing (*8), or with
// another value. A destroy of a resource that only takes over an item of the router
// leaves such a reference behind, and Terraform then removes what it names.

// reference is an argument with an item of the setup that it names.
type reference struct {
	arg, value string
	need       int // of the setup
}

// references finds the arguments of a menu that name an item of the setup: one of its
// values is what the argument is given in the setup, or a sample of it.
func (p *prober) references(path string, dump syntaxDump, setup ownSetup) []reference {
	var out []reference
	for _, arg := range dump.args(path) {
		if arg == "name" || arg == "comment" || arg == "disabled" || hardwareSkip(path, arg) || skipArg(path, arg) || p.leaveAlone[path+" "+arg] != "" {
			continue
		}
		a, _ := dump.get(path, arg)
		values := p.sampleValues(path, arg, a)
		if given := uniqueSorted([]string{setup.Set[arg], setup.Other[arg]}); len(given) > 0 {
			values = given
		}
		for i, it := range setup.Needs {
			if v := namedBy(it, values); v != "" && it.Menu != path {
				out = append(out, reference{arg, v, i})
				break
			}
		}
	}
	return out
}

// namedBy is the value of an item that is among others, "" without one. Yes and no name
// no item.
func namedBy(it setupItem, values []string) string {
	for _, k := range slices.Sorted(maps.Keys(it.Set)) {
		if v := it.Set[k]; !slices.Contains([]string{"yes", "no", ""}, v) && slices.Contains(values, v) {
			return v
		}
	}
	return ""
}

// inUse asks, for each argument that names an item which the probe can add, what becomes
// of it when that item is removed. A field that can cut off the router stays alone.
func (p *prober) inUse(ctx context.Context, path string, dump syntaxDump) {
	if m, ok := p.menus[path]; !clearsIn(path) || ok && !m.has("set") {
		return
	}
	setup := p.setupOf(path, true)
	for _, ref := range p.references(path, dump, setup) {
		if ctx.Err() != nil {
			return
		}
		why := ""
		if risky, ok := riskyOf(path)[snake(ref.arg)]; ok {
			why = "the probe does not write it: " + risky.Why
		} else if slices.ContainsFunc(setup.Needs[ref.need+1:], func(it setupItem) bool { return namedBy(it, []string{ref.value}) != "" }) {
			why = "another item of the setup needs " + ref.value + ", too"
		} else {
			why = p.removeUsed(ctx, path, dump, setup, ref)
		}
		if why != "" {
			p.readFailed(path, ref.arg, noUseOf+why)
		}
	}
}

// removeUsed adds the items of the setup, uses one, removes it, and reads the argument. It
// returns why it could not.
func (p *prober) removeUsed(ctx context.Context, path string, dump syntaxDump, setup ownSetup, ref reference) string {
	clean := context.WithoutCancel(ctx)
	var added []string
	defer func() {
		p.cleanup(clean, &probeTarget{setup: slices.DeleteFunc(added, func(s string) bool { return s == "" })})
	}()
	for _, it := range setup.Needs {
		id, err := p.addItem(withSetup(ctx), probeItem{it.Menu, it.Set})
		if err != nil {
			return "setup " + it.Menu + ": " + routerMessage(err)
		}
		added = append(added, it.Menu+" "+id)
	}
	t, done, err := p.user(ctx, path, dump, setup, ref)
	if err != nil {
		return routerMessage(err)
	}
	defer func() { done(clean) }()
	it, err := p.item(ctx, t)
	if err != nil {
		return routerMessage(err)
	}
	if it[ref.arg] != ref.value {
		return fmt.Sprintf("%s written, and RouterOS shows %q", ref.value, it[ref.arg])
	}
	menu, id, _ := strings.Cut(added[ref.need], " ")
	answer := p.answersOf(path, ref.arg)
	if _, _, err := p.r.run(ctx, menu+"/remove", "=.id="+id); err != nil {
		if lostConnection(err) || ofGuard(err) {
			return routerMessage(err)
		}
		answer.gone[menu] = goneNo
		return ""
	}
	added[ref.need] = "" // It is gone.
	pause(ctx)           // RouterOS can take a moment to tell the item that uses it.
	q := []string{path + "/print"}
	if t.id != "" {
		q = append(q, "?.id="+t.id)
	}
	rows, _, err := p.r.run(ctx, q...)
	switch {
	case err != nil:
		return routerMessage(err)
	case len(rows) == 0:
		answer.gone[menu] = goneItem
		t.id = "" // Nobody has to remove it.
		return ""
	}
	now, shown := rows[0][ref.arg]
	switch {
	case !shown:
		now = readAbsent
	case now == ref.value:
		now = goneName
	case reNoItem.MatchString(now): // Another router has another number.
		now = goneNumber
	}
	answer.gone[menu] = now
	return ""
}

// user is an item with the argument: one of the probe, or where RouterOS makes the items,
// one that was there, or the settings of the menu. done takes it back.
func (p *prober) user(ctx context.Context, path string, dump syntaxDump, setup ownSetup, ref reference) (*probeTarget, func(context.Context), error) {
	rows, _, err := p.r.run(ctx, path+"/print")
	if err != nil {
		return nil, nil, err
	}
	settings := len(rows) == 1 && rows[0][".id"] == ""
	_, adopted := p.items[path]
	if !settings && !adopted {
		least, err := p.addLeast(ctx, path, dump, setup.Set)
		if err == nil {
			p.remove(context.WithoutCancel(ctx), path, least.id)
			args := maps.Clone(least.args)
			line, _ := samplesFor(p.samples, path, ref.arg)
			for _, kv := range line.with {
				args[kv[0]] = kv[1]
			}
			args[ref.arg] = ref.value
			t := &probeTarget{path: path, created: true}
			if t.id, err = p.addItem(ctx, probeItem{path, args}); err != nil {
				return nil, nil, err
			}
			return t, func(ctx context.Context) {
				if t.id != "" {
					p.remove(ctx, path, t.id)
				}
			}, nil
		}
		return nil, nil, err
	}
	if *hardware != "" {
		return nil, nil, fmt.Errorf("only on a virtual router: the probe would write to an item that it did not add")
	}
	i := slices.IndexFunc(rows, func(row map[string]string) bool {
		return safeToChange(row) && (settings || slices.Contains(p.items[path].only, row[p.items[path].arg]))
	})
	if i < 0 {
		return nil, nil, fmt.Errorf("no item of %s that the probe may change", path)
	}
	t := &probeTarget{path: path, id: rows[i][".id"], values: maps.Clone(rows[i])}
	if t.values[ref.arg] == "" { // Nothing says how to put that back.
		return nil, nil, fmt.Errorf("print shows no value of it, so the probe could not put one back")
	}
	compare, err := p.asBefore(ctx, t, dump)
	if err != nil {
		return nil, nil, err
	}
	if why, _ := p.noWayBack(ctx, t, ref.arg); why != "" {
		return nil, nil, fmt.Errorf("%s", why)
	}
	done := func(ctx context.Context) {
		p.restore(ctx, t, ref.arg)
		compare(ctx)
	}
	if err := p.set(ctx, t, ref.arg, ref.value); err != nil {
		done(context.WithoutCancel(ctx))
		return nil, nil, err
	}
	return t, done, nil
}
