package main

import (
	"context"
	"errors"
	"io/fs"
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
	whyNoRestore = "RouterOS does not take the value it has a second time, so it could not be put back"
)

// noWayBack tells why the probe leaves an argument of an item alone that it did not add,
// or "", and what RouterOS says to the old value.
func (p *prober) noWayBack(ctx context.Context, t *probeTarget, arg string) (string, error) {
	switch old := t.values[arg]; {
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
