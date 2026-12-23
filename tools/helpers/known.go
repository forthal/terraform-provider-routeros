package main

import (
	"slices"
	"strings"
)

// known is a line of known.txt: a finding that was there before its rule.
type known struct {
	rule, file, attribute string
}

func (k known) String() string {
	return k.rule + " " + k.file + " " + k.attribute
}

func parseLine(line string) (k known, ok bool) {
	line, _, _ = strings.Cut(line, "#")
	f := strings.Fields(line)
	if len(f) == 0 {
		return known{}, false
	}
	f = append(f, "", "") // a wrong line matches nothing and is reported
	return known{f[0], f[1], f[2]}, true
}

func parseKnown(content string) (list []known) {
	for line := range strings.Lines(content) {
		if k, ok := parseLine(line); ok {
			list = append(list, k)
		}
	}
	return list
}

func (f finding) known() known { return known{f.rule, f.file, f.attribute} }

// compare gives the findings that are not in the list, and the lines of the
// list without a finding.
func compare(findings []finding, list []known) (fresh []finding, stale []known) {
	_, fresh, stale = match(findings, list, finding.known)
	return fresh, stale
}

// match splits list into the items with one in old and the others, and gives
// what is left of old. An item of old stands for one of list.
func match[T any, K comparable](list []T, old []K, key func(T) K) (found, others []T, left []K) {
	left = slices.Clone(old)
	for _, item := range list {
		if i := slices.Index(left, key(item)); i >= 0 {
			left = slices.Delete(left, i, i+1)
			found = append(found, item)
		} else {
			others = append(others, item)
		}
	}
	return found, others, left
}

// keys are the keys of list.
func keys[T, K any](list []T, key func(T) K) (res []K) {
	for _, item := range list {
		res = append(res, key(item))
	}
	return res
}

func same(k known) known { return k }

// added gives the lines of list that are neither in old nor one of the places
// that old misses. A line can move to another file only when its own is gone,
// that is, renamed: exists tells which files there are.
func added(old []known, missing []finding, list []known, exists func(file string) bool) []known {
	_, list, old = match(list, old, same)
	_, list, _ = match(list, keys(missing, finding.known), same)
	gone := slices.DeleteFunc(old, func(k known) bool { return exists(k.file) })
	anyFile := func(k known) known { return known{k.rule, "", k.attribute} }
	_, list, _ = match(list, keys(gone, anyFile), anyFile)
	return list
}

// rewrite is the content of the list without the lines stale and with the
// findings more, sorted in.
func rewrite(content string, stale []known, more []finding) string {
	stale = slices.Clone(stale)
	var comments, lines []string
	for line := range strings.Lines(content) {
		k, ok := parseLine(line)
		if !ok {
			comments = append(comments, line)
			continue
		}
		if i := slices.Index(stale, k); i >= 0 {
			stale = slices.Delete(stale, i, i+1)
			continue
		}
		lines = append(lines, line)
	}
	for _, f := range more {
		lines = append(lines, f.known().String()+"\n")
	}
	slices.Sort(lines)
	return strings.Join(append(comments, lines...), "")
}
