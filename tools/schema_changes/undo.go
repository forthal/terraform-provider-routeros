package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// What the probe can take back. It writes to items that were on the router before it
// (the settings of a menu, an interface), so it has to know before the first write that
// the argument can be put back. An old value it writes once more: that changes nothing,
// and RouterOS refuses it here and not after the measurement. An argument without a
// value needs a way to lose the new one, and most have none: unset does not know them,
// and an empty value is refused. That a write alone would tell, and then it is too late.
// So only those count that a dump or an earlier measurement names.

const (
	whyNoUndo = "it has no value on this item, which was there before the probe, and nothing says that RouterOS can take " +
		"one away again: neither an unset of the menu (menus/) nor a measurement (cleared/)"
	whyNotRead   = "print does not show it, and RouterOS does not say whether it has a value (get), so it could not be put back"
	whyMasked    = "RouterOS shows only a mask of its value, so it could not be put back"
	whyNoRestore = "RouterOS does not take the value it has a second time, so it could not be put back"
)

// noWayBack tells why the probe leaves an argument of an item alone that it did not add,
// or "", and what RouterOS says to the old value.
func (p *prober) noWayBack(ctx context.Context, t *probeTarget, arg string) (string, error) {
	switch old := t.values[arg]; {
	case !t.created && secretArg(t.path, arg):
		return whySecret, nil
	case !t.created && reMasked.MatchString(old):
		return whyMasked, nil
	case t.created, old == "" && p.undo[t.path+" "+arg]:
		return "", nil
	case old == "":
		return whyNoUndo, nil
	default:
		// The answer of RouterOS can have the value in it, which is of somebody's router.
		if err := p.set(ctx, t, arg, old); err != nil {
			return whyNoRestore, err
		}
		return "", nil
	}
}

// noWayBackUnseen is the same where no export tells what print leaves out: some arguments
// have a value that print does not show (frame-types of a bridge without vlan-filtering).
// So get is asked for it, and the target keeps the answer.
func (p *prober) noWayBackUnseen(ctx context.Context, t *probeTarget, arg string) (string, error) {
	if _, shown := t.values[arg]; !shown {
		v, err := p.notShown(ctx, t, arg)
		if !t.created && (err != nil || t.notRead[arg]) {
			return whyNotRead, nil
		}
		if v != "" {
			values := map[string]string{arg: v}
			maps.Copy(values, t.values)
			t.values = values
		}
	}
	return p.noWayBack(ctx, t, arg)
}

// notShown is the value of an argument that print leaves out, "" without one. An empty
// answer alone does not say that: the type does.
func (p *prober) notShown(ctx context.Context, t *probeTarget, arg string) (string, error) {
	v, err := p.get(ctx, t, arg)
	if err != nil || v == "nil" {
		return "", err
	}
	if v == "" {
		if ty, err := p.typeOf(ctx, t, arg); err != nil || ty == "" {
			return "", errors.Join(err, errors.New("no answer"))
		}
	}
	return strings.ReplaceAll(v, ";", ","), nil // an array: a;b
}

// wholeItem reads each argument of an item, also those that print does not show. notRead
// has the ones that RouterOS says nothing about. The clock moves without the probe.
func (p *prober) wholeItem(ctx context.Context, t *probeTarget, args []string) (values map[string]string, notRead map[string]bool, err error) {
	it, err := p.item(ctx, t)
	if err != nil {
		return nil, nil, err
	}
	values, notRead = map[string]string{}, map[string]bool{}
	for _, arg := range args {
		v, shown := it[arg]
		if !shown {
			if v, err = p.notShown(ctx, t, arg); err != nil {
				notRead[arg] = true
				continue
			}
		}
		values[arg] = v
	}
	return values, notRead, nil
}

// asBefore reads an item that was there before the probe, and returns what compares it
// with that at the end. A write can be taken back and have changed the item all the same:
// RouterOS takes the old value and ignores it, or it has changed another argument, too.
// What differs is put back once more, and what still does goes into the report. An
// argument that RouterOS says nothing about is not compared, and listed. An item of the
// probe is removed anyway.
func (p *prober) asBefore(ctx context.Context, t *probeTarget, dump syntaxDump) (compare func(context.Context), err error) {
	if t.created {
		return func(context.Context) {}, nil
	}
	args := slices.DeleteFunc(dump.args(t.path), func(arg string) bool { return accessArgs[t.path+" "+arg] })
	before, notRead, err := p.wholeItem(ctx, t, args)
	if err != nil {
		return nil, err
	}
	shown := map[string]bool{} // print has them, so it tells whether they are as before
	for arg := range t.values {
		shown[arg] = true
	}
	t.notRead = notRead
	for _, arg := range slices.Sorted(maps.Keys(notRead)) {
		p.notCompared = append(p.notCompared, itemArg(t, arg))
	}
	reported := len(p.failedRestores)
	return func(ctx context.Context) {
		old := &probeTarget{path: t.path, id: t.id, values: before}
		var now map[string]string
		var lost map[string]bool
		differ := func() (left []string, err error) {
			if now, lost, err = p.wholeItem(ctx, old, args); err != nil {
				return nil, err
			}
			return slices.DeleteFunc(slices.Clone(args), func(arg string) bool {
				return notRead[arg] || !lost[arg] && sameAsBefore(t.path, arg, before[arg], now[arg])
			}), nil
		}
		refused := map[string]error{}
		left, err := differ()
		if err == nil && len(left) > 0 {
			// Only where the probe may write: the power of a port is reported alone.
			keys, errs := p.tryRestore(ctx, old, slices.DeleteFunc(slices.Clone(left), func(arg string) bool { return hardwareSkip(t.path, arg) }))
			for i, arg := range keys {
				refused[arg] = errs[i]
			}
			left, err = differ()
		}
		if err != nil {
			p.failedRestores = append(p.failedRestores, fmt.Sprintf("%s %s: not read after the probe, so nobody has compared it: %v", t.path, t.id, err))
			return
		}
		// The comparison knows better than each restore on its own, but for what print does
		// not show: there the export can have said more (putAllBack).
		p.failedRestores = append(p.failedRestores[:reported:reported], slices.DeleteFunc(p.failedRestores[reported:], func(line string) bool {
			return slices.ContainsFunc(args, func(arg string) bool {
				return !notRead[arg] && (shown[arg] || slices.Contains(left, arg)) && strings.HasPrefix(line, itemArg(old, arg)+": ")
			})
		})...)
		for _, arg := range left {
			why := refused[arg]
			switch {
			case lost[arg]:
				why = errNotReadAfter
			case secretArg(t.path, arg):
				why = changedSecret(before[arg], now[arg])
			case why == nil:
				why = errNotAsBefore
			}
			p.failedRestores = append(p.failedRestores, notPutBack(old, arg, why))
		}
	}, nil
}

var errNotReadAfter = errors.New("RouterOS said before the probe what it has, and does not any more")

var errNotAsBefore = errors.New("it is not as before the probe")

// undoes has the arguments that lose their value again: those the command unset of the
// menu knows, and those that an unset or an empty value cleared on each release that has
// a measurement of a new item without a value.
func undoes(menus map[string]menuInfo, cleared map[string]map[string]clearBehavior) map[string]bool {
	out := map[string]bool{}
	for path, m := range menus {
		for _, arg := range m.Unset {
			out[path+" "+arg] = true
		}
	}
	stays := map[string]bool{}
	for _, measured := range cleared {
		for key, b := range measured {
			none := func(v string) bool { return v == "-" || v == "" }
			if b.Obs != clearDone && b.Obs != clearNever || !slices.ContainsFunc(b.New, none) {
				continue
			}
			if slices.Contains(b.Ways, "unset") || slices.Contains(b.Ways, "empty") {
				out[key] = true
			} else {
				stays[key] = true
			}
		}
	}
	for key := range stays {
		delete(out, key)
	}
	return out
}

// menusOf reads the menus of the release of a router: an architecture or a board
// (7.25.3-arm64) has no dump of its own. A release without one has none.
func menusOf(version string) (map[string]menuInfo, error) {
	release, _, _ := strings.Cut(version, "-")
	menus, err := loadMenus(filepath.Join(menusDir, release+".txt"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return menus, err
}

// loadUndo reads what undoes returns, for the menus of a router.
func loadUndo(menus map[string]menuInfo) (map[string]bool, error) {
	cleared, err := loadClearedDumps(clearedDir)
	if err != nil {
		return nil, err
	}
	return undoes(menus, cleared), nil
}
