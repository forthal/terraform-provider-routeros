package main

import (
	"bufio"
	"cmp"
	"context"
	_ "embed"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The tests of check are split over the routers by the time each one took in
// CI (times.txt), so that all routers finish at about the same time. The times
// only decide where a test runs, never whether: the tests come from the test
// binary, and one that times.txt does not have counts as an average one.

//go:embed times.txt
var timesFile string

const timesPath = "tools/testenv/times.txt"

// smokeTest is the name of the smoke test in times.txt.
const smokeTest = "smoke"

// timesHeader is the start of times.txt.
const timesHeader = `# Seconds each acceptance test takes in CI, the average of the RouterOS
# versions: "go run ./tools/testenv check" splits the tests over its routers by
# them (split.go). A test that is missing here runs too, and counts as an
# average one. A line with a variable after the name counts instead of the one
# without when that variable is set.
#
# Written by "go run ./tools/testenv times", see TESTING.md, "make check".
`

// testTime is a line of times.txt: the time of a test, when env, the name of
// a variable, is empty or the variable is set.
type testTime struct {
	name, env string
	seconds   float64
}

func (t testTime) String() string {
	return strings.TrimSpace(fmt.Sprintf("%.1f %s %s", t.seconds, t.name, t.env))
}

// key is what a time is of: the test, and the variable.
func (t testTime) key() string { return strings.TrimSpace(t.name + " " + t.env) }

var reTestTime = regexp.MustCompile(`^(\d+(?:\.\d+)?) (\w+)(?: (\w+))?$`)

// parseTimes reads times.txt.
func parseTimes(text string) ([]testTime, error) {
	var times []testTime
	for i, line := range strings.Split(text, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m := reTestTime.FindStringSubmatch(line)
		if m == nil {
			return nil, fmt.Errorf("%s:%d: %q is not \"<seconds> <test> [<variable>]\"", timesPath, i+1, line)
		}
		s, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", timesPath, i+1, err)
		}
		times = append(times, testTime{m[2], m[3], s})
	}
	return times, nil
}

// currentTimes returns the time that counts for each test with these
// variables.
func currentTimes(times []testTime, getenv func(string) string) map[string]testTime {
	now := map[string]testTime{}
	for _, t := range times {
		if t.env == "" {
			if _, ok := now[t.name]; !ok {
				now[t.name] = t
			}
		} else if getenv(t.env) != "" {
			now[t.name] = t
		}
	}
	return now
}

// testPart is one of several runs of check that share the tests, each on
// routers of its own: PART=1/2 and PART=2/2.
type testPart struct{ n, of int }

func parsePart(s string) (testPart, error) {
	if s == "" {
		return testPart{1, 1}, nil
	}
	a, b, _ := strings.Cut(s, "/")
	n, err1 := strconv.Atoi(a)
	of, err2 := strconv.Atoi(b)
	if err1 != nil || err2 != nil || n < 1 || of < n {
		return testPart{}, fmt.Errorf("invalid PART %q (for example 1/2)", s)
	}
	return testPart{n, of}, nil
}

// testGroup is what one router runs.
type testGroup struct {
	tests   []string
	seconds float64 // that it should take, with the smoke test
}

// splitTests splits the tests into groups that take about the same time: the
// longest test first, each into the group with the least to do so far. It
// depends only on its arguments, so every part of a run comes to the same
// groups. The first group has the smoke test, too.
func splitTests(tests []string, times map[string]testTime, groups int, smoke bool) []testGroup {
	sum, known := 0.0, 0
	for _, name := range tests {
		if t, ok := times[name]; ok {
			sum += t.seconds
			known++
		}
	}
	average := 1.0
	if known > 0 && sum > 0 {
		average = sum / float64(known)
	}
	seconds := func(name string) float64 {
		if t, ok := times[name]; ok {
			return t.seconds
		}
		return average
	}
	sorted := slices.Clone(tests)
	slices.SortFunc(sorted, func(a, b string) int {
		return cmp.Or(cmp.Compare(seconds(b), seconds(a)), strings.Compare(a, b))
	})
	split := make([]testGroup, groups)
	if smoke {
		split[0].seconds = times[smokeTest].seconds
	}
	for _, name := range sorted {
		least := 0
		for i := range split {
			// Tests that take no time (skipped ones) go where the fewest are.
			if c := cmp.Compare(split[i].seconds, split[least].seconds); c < 0 ||
				c == 0 && len(split[i].tests) < len(split[least].tests) {
				least = i
			}
		}
		split[least].tests = append(split[least].tests, name)
		split[least].seconds += seconds(name)
	}
	return split
}

// partGroups are the groups of one part: shards of all the groups.
func partGroups(groups []testGroup, p testPart) []testGroup {
	shards := len(groups) / p.of
	return groups[(p.n-1)*shards : p.n*shards]
}

// checkPlan is what one check runs on each version.
type checkPlan struct {
	part   testPart
	groups []testGroup // one for each router
	tests  int         // in groups
	smoke  bool        // the first router runs the smoke test, too
	chosen bool        // someone chose the tests with RUN: say which were skipped, and why
}

// planCheck splits the tests over the routers and takes the groups of PART.
// The smoke test runs with the whole suite, or with RUN when SMOKE=1, and only
// in the first part. A part without tests is an error. The RUN of make
// check-arm64 (SMOKE=1) and check-container (MUST_RUN=1), which are parts of a
// full run, is not a choice of tests.
func planCheck(tests []string, times map[string]testTime, shards int, getenv func(string) string) (checkPlan, error) {
	part, err := parsePart(getenv("PART"))
	if err != nil {
		return checkPlan{}, err
	}
	smoke := getenv("RUN") == "" || getenv("SMOKE") == "1"
	p := checkPlan{
		part:   part,
		groups: partGroups(splitTests(tests, times, shards*part.of, smoke), part),
		smoke:  smoke && part.n == 1,
		chosen: getenv("RUN") != "" && getenv("SMOKE") != "1" && getenv("MUST_RUN") != "1",
	}
	for _, g := range p.groups {
		p.tests += len(g.tests)
	}
	if p.tests == 0 {
		return checkPlan{}, fmt.Errorf("PART %d/%d has none of the %d tests", part.n, part.of, len(tests))
	}
	return p, nil
}

func buildTestBinary(ctx context.Context, root, dir string) (string, error) {
	testBin := filepath.Join(dir, "routeros.test")
	build := exec.CommandContext(ctx, "go", "test", "-c", "-o", testBin, "./routeros")
	build.Dir = root
	if b, err := build.CombinedOutput(); err != nil {
		return "", fmt.Errorf("go test -c: %v\n%s", err, b)
	}
	return testBin, nil
}

// buildTests builds the test binary in dir and returns it with the tests that
// match run.
func buildTests(ctx context.Context, root, dir, run string) (testBin string, tests []string, err error) {
	if testBin, err = buildTestBinary(ctx, root, dir); err != nil {
		return "", nil, err
	}
	if tests, err = listTests(ctx, root, testBin, run); err != nil {
		return "", nil, err
	}
	if len(tests) == 0 {
		return "", nil, fmt.Errorf("no acceptance test matches RUN=%q", run)
	}
	return testBin, tests, nil
}

// cmdPlan prints which router of check runs each test, for every part, and
// starts none: "<part> <shard> <test>" lines, and the expected times to the
// log. Settings: SHARDS (default 4), PARTS (default 1), RUN, SMOKE.
func cmdPlan(ctx context.Context, out io.Writer) error {
	root, err := repoRoot()
	if err != nil {
		return err
	}
	number := func(name string, n int) (int, error) {
		if v := os.Getenv(name); v != "" {
			if n, err = strconv.Atoi(v); err != nil || n < 1 {
				return 0, fmt.Errorf("invalid %s %q", name, v)
			}
		}
		return n, nil
	}
	shards, err := number("SHARDS", 4)
	if err != nil {
		return err
	}
	parts, err := number("PARTS", 1)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "plan.")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	run := os.Getenv("RUN")
	_, tests, err := buildTests(ctx, root, dir, run)
	if err != nil {
		return err
	}
	times, err := parseTimes(timesFile)
	if err != nil {
		return err
	}
	now := currentTimes(times, os.Getenv)
	for n := 1; n <= parts; n++ {
		// As the check with this PART does it.
		plan, err := planCheck(tests, now, shards, func(name string) string {
			if name == "PART" {
				return fmt.Sprintf("%d/%d", n, parts)
			}
			return os.Getenv(name)
		})
		if err != nil {
			return err
		}
		for i, g := range plan.groups {
			with := ""
			if plan.smoke && i == 0 {
				with = " with the smoke test"
			}
			logf("part %d/%d shard %d: %d tests, about %.0f s%s", n, parts, i+1, len(g.tests), g.seconds, with)
			for _, name := range g.tests {
				_, _ = fmt.Fprintf(out, "%d/%d %d %s\n", n, parts, i+1, name)
			}
		}
	}
	for _, name := range withoutTime(tests, now) {
		logf("no time yet: %s", name)
	}
	return nil
}

// withoutTime returns the tests that times.txt does not have.
func withoutTime(tests []string, times map[string]testTime) []string {
	return slices.DeleteFunc(slices.Clone(tests), func(name string) bool {
		_, ok := times[name]
		return ok
	})
}

// loggedTime starts a line with a time in the output of check, where
// cmdTimes finds it.
const loggedTime = "test-time "

// printTimes prints how long each test took, a line of times.txt each, with
// the variable of the line that counted.
func printTimes(out io.Writer, times map[string]testTime, took map[string]float64) {
	for _, name := range slices.Sorted(maps.Keys(took)) {
		_, _ = fmt.Fprintf(out, "%s%s\n", loggedTime, testTime{name, times[name].env, took[name]})
	}
}

// cmdTimes brings times.txt up to date with the output of check, or the logs
// of several CI jobs, on in. A test gets the average of its times there. A
// test that is not there is gone, and so is its line. A test with a line for a
// variable keeps both, as a run has only one of the two times. The jobs of gh run view --log whose times
// are of other routers are left out: arm64 is emulated, and the container job
// runs the tests that the others skip. So are those of a run of selected tests
// (selected_testing.yml), which would remove the times of all other tests.
func cmdTimes(in io.Reader, path string) error {
	took := map[string][]float64{}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		// gh run view --log puts job, step and time in front.
		front, line, ok := strings.Cut(sc.Text(), loggedTime)
		if !ok {
			continue
		}
		if job, _, ok := strings.Cut(front, "\t"); ok && (strings.HasPrefix(job, "arm64 ") ||
			strings.HasSuffix(job, " container") || strings.HasPrefix(job, "Selected ")) {
			continue
		}
		t, err := parseTimes(strings.TrimSpace(line))
		if err != nil || len(t) != 1 {
			continue
		}
		took[t[0].key()] = append(took[t[0].key()], t[0].seconds)
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if len(took) == 0 {
		return fmt.Errorf("no %q lines in the input", strings.TrimSpace(loggedTime))
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	old, err := parseTimes(string(b))
	if err != nil {
		return err
	}
	withVariable := map[string]bool{}
	for _, t := range old {
		if t.env != "" {
			withVariable[t.name] = true
		}
	}
	lines := map[string]string{}
	for _, t := range old {
		if withVariable[t.name] {
			lines[t.key()] = t.String()
		}
	}
	for key, all := range took {
		sum := 0.0
		for _, s := range all {
			sum += s
		}
		lines[key] = fmt.Sprintf("%.1f %s", sum/float64(len(all)), key)
	}
	text := timesHeader
	for _, key := range slices.Sorted(maps.Keys(lines)) {
		text += lines[key] + "\n"
	}
	logf("%s: %d times", path, len(lines))
	return os.WriteFile(path, []byte(text), 0o644)
}
