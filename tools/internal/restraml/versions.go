package restraml

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// MaxPreRelease is the highest beta and rc number to ask for when the last one
// of a series is not known (7.26, whose last rc may be rc4). No series of
// 7.20 to 7.26 had more than 8.
const MaxPreRelease = 10

// maxPatch is the highest patch release to ask for in an earlier series (7.24.8).
const maxPatch = 15

var reVersion = regexp.MustCompile(`^(7\.(\d+))(?:\.(\d+)|(rc|beta)(\d+))?$`)

// IsVersion tells whether v is a version of RouterOS 7: 7.26, 7.25.3, 7.26rc4.
func IsVersion(v string) bool { return reVersion.MatchString(v) }

// Earlier lists the versions of the same series that can be before version,
// newest first: of 7.26rc4 rc3 to rc1, then the betas; of 7.26.1 first 7.26.
// Whether there was such a release only the server knows.
func Earlier(version string) []string {
	m := reVersion.FindStringSubmatch(version)
	if m == nil {
		return nil
	}
	series, patch, kind := m[1], m[3], m[4]
	var out []string
	down := func(prefix string, from int) {
		for n := from; n > 0; n-- {
			out = append(out, prefix+strconv.Itoa(n))
		}
	}
	number := func(s string) int { n, _ := strconv.Atoi(s); return n }
	rc, beta := MaxPreRelease, MaxPreRelease
	switch {
	case patch != "":
		down(series+".", number(patch)-1)
		out = append(out, series)
	case kind == "rc":
		rc = number(m[5]) - 1
	case kind == "beta":
		rc, beta = 0, number(m[5])-1
	}
	down(series+"rc", rc)
	down(series+"beta", beta)
	return out
}

// Before lists the releases that can be before version, newest first: for a release
// candidate or a beta those of its series, for a release the earlier ones of the series,
// without candidates; then the releases of the two series before it.
func Before(version string) []string {
	m := reVersion.FindStringSubmatch(version)
	if m == nil {
		return nil
	}
	out := Earlier(version)
	if m[4] == "" {
		out = slices.DeleteFunc(out, func(v string) bool { return strings.Contains(v, "rc") || strings.Contains(v, "beta") })
	}
	n, _ := strconv.Atoi(m[2])
	for series := n - 1; series >= max(n-2, 0); series-- {
		for patch := maxPatch; patch > 0; patch-- {
			out = append(out, fmt.Sprintf("7.%d.%d", series, patch))
		}
		out = append(out, fmt.Sprintf("7.%d", series))
	}
	return out
}
