package main

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
)

// probeFacts are what the probes have about an argument, from the newest release that says something.
type probeFacts struct {
	lists   map[string]probeDump
	cleared map[string]map[string]clearBehavior
}

func loadMeasurements(dir string) (m probeFacts, err error) {
	if m.lists, err = loadProbeDumps(filepath.Join(dir, "lists"), filepath.Join(dir, "added")); err != nil {
		return m, err
	}
	m.cleared, err = loadClearedDumps(filepath.Join(dir, "cleared"))
	return m, err
}

// of says in words what the probes know, and whether that is all that an attribute needs: one
// value or a list, which does not matter for yes and no, and what clears it.
func (m probeFacts) of(menu, arg string, t rosType) (text string, all bool) {
	list, clearing := "", ""
	listKnown, clearKnown := false, false
	for _, v := range slices.Backward(sortVersions(slices.Collect(maps.Keys(m.lists)))) {
		if b, ok := m.lists[v].argOf(menu, arg); ok {
			listKnown = b.verdict() != obsUnknown
			list = fmt.Sprintf("`lists/%s.txt` says %s", v, code(foreign(string(b.verdict())+" "+b.Why, maxDefinition)))
			break
		}
	}
	for _, v := range slices.Backward(sortVersions(slices.Collect(maps.Keys(m.cleared)))) {
		if b, ok := m.cleared[v][menu+" "+arg]; ok {
			clearKnown = b.Obs != clearUnknown
			clearing = fmt.Sprintf("`cleared/%s.txt` says %s", v, code(foreign(string(b.Obs)+" "+b.Why, maxDefinition)))
			break
		}
	}
	all = clearKnown && (listKnown || t.Bool)
	switch {
	case list == "" && clearing == "":
		return "nobody has measured it", all
	case list == "" && t.Bool:
		return clearing, all
	case list == "":
		return clearing + "; nothing says whether it takes a list", all
	case clearing == "":
		return list + "; nothing says what clears it", all
	}
	return list + ", " + clearing, all
}

// neverCleared tells whether the newest verdict is that nothing clears an argument: then a removed line changes nothing.
func (m probeFacts) neverCleared(menu, arg string) bool {
	for _, v := range slices.Backward(sortVersions(slices.Collect(maps.Keys(m.cleared)))) {
		if b, ok := m.cleared[v][menu+" "+arg]; ok && b.Obs != clearUnknown {
			return b.Obs == clearNever
		}
	}
	return false
}
