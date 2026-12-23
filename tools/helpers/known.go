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

// compare gives the findings that are not in the list, and the lines of the
// list without a finding. A line stands for one finding.
func compare(findings []finding, list []known) (fresh []finding, stale []known) {
	stale = slices.Clone(list)
	for _, f := range findings {
		if i := slices.Index(stale, known{f.rule, f.file, f.attribute}); i >= 0 {
			stale = slices.Delete(stale, i, i+1)
		} else {
			fresh = append(fresh, f)
		}
	}
	return fresh, stale
}

// added gives the lines of list that old does not have. The file does not
// count, so that it can be renamed.
func added(old, list []known) (res []known) {
	old = slices.Clone(old)
	for _, k := range list {
		i := slices.IndexFunc(old, func(o known) bool { return o.rule == k.rule && o.attribute == k.attribute })
		if i < 0 {
			res = append(res, k)
			continue
		}
		old = slices.Delete(old, i, i+1)
	}
	return res
}

// without is the content of the list without the lines stale.
func without(content string, stale []known) string {
	stale = slices.Clone(stale)
	var b strings.Builder
	for line := range strings.Lines(content) {
		if k, ok := parseLine(line); ok {
			if i := slices.Index(stale, k); i >= 0 {
				stale = slices.Delete(stale, i, i+1)
				continue
			}
		}
		b.WriteString(line)
	}
	return b.String()
}
