package main

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

// The tests of the provider that need no router. CI splits them over several
// jobs (PART), by the time they take, as check does with the acceptance tests.
// Most of that time are the tests that run Terraform against a fake router, one
// for each resource with the common test.

//go:embed unit_times.txt
var unitTimesFile string

const unitTimesPath = "tools/testenv/unit_times.txt"

// unitTimesHeader is the start of unit_times.txt.
const unitTimesHeader = `# Seconds that a test adds to a job of the unit tests in CI: "go run
# ./tools/testenv unit" splits the tests over its parts by them (unit.go). A test
# that shares the CPUs with others counts with its share. Only those of half a
# second and more are here. All others run too, and count as short ones, so that the
# tests of new resources are spread over the parts evenly.
#
# Written by "go run ./tools/testenv unit-times", see TESTING.md, "make check".
`

const (
	unitTime     = "unit-time " // starts a line with a time in the output
	unitListed   = 0.5          // seconds from which a test is in unit_times.txt
	unitUnlisted = 0.1          // what another one counts
	// Less than the job in CI has, so that the output says which test hangs.
	unitTimeout = 15 * time.Minute
)

// reUnitTest is what go test runs without -bench.
var reUnitTest = regexp.MustCompile(`^(Test|Example|Fuzz)\w*$`)

// cmdUnit runs the tests that need no router, or those of PART.
func cmdUnit(ctx context.Context, out io.Writer) error {
	part, err := parsePart(os.Getenv("PART"))
	if err != nil {
		return err
	}
	times, err := parseTimes(unitTimesFile)
	if err != nil {
		return err
	}
	root, err := repoRoot()
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "unit.")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	testBin, err := buildTestBinary(ctx, root, dir)
	if err != nil {
		return err
	}
	all, err := listMatching(ctx, root, testBin, ".", reUnitTest)
	if err != nil {
		return err
	}
	group := unitGroup(all, currentTimes(times, os.Getenv), part)
	if len(group.tests) == 0 {
		return fmt.Errorf("PART %d/%d has none of the %d tests", part.n, part.of, len(all))
	}
	_, _ = fmt.Fprintf(out, "Unit tests: %d (part %d/%d of %d), about %.0f s in CI\n", len(group.tests), part.n, part.of, len(all), group.seconds)

	// test2json tells which output is of which test.
	cmd := exec.CommandContext(ctx, "go", "tool", "test2json", "-t", testBin, "-test.v=test2json",
		"-test.timeout="+unitTimeout.String(), "-test.run=^("+strings.Join(quoteTests(group.tests), "|")+")$")
	cmd.Dir = filepath.Join(root, "routeros")
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "TF_ACC=") })
	cmd.Stderr = os.Stderr
	// On an interrupt the binary ends, too: it gets the signal of the terminal.
	cmd.WaitDelay = 10 * time.Second
	events, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	start := time.Now()
	if err := cmd.Start(); err != nil {
		return err
	}
	r, readErr := readUnit(events, out, runtime.GOMAXPROCS(0))
	err = errors.Join(readErr, cmd.Wait())
	if os.Getenv("GITHUB_ACTIONS") == "true" {
		_, _ = fmt.Fprintln(out, "::group::Time of each test")
		for _, name := range slices.Sorted(maps.Keys(r.took)) {
			_, _ = fmt.Fprintf(out, "%s%s\n", unitTime, testTime{name: name, seconds: r.took[name]})
		}
		_, _ = fmt.Fprintln(out, "::endgroup::")
	}
	_, _ = fmt.Fprintf(out, "%d passed, %d failed, %d skipped in %.0f s\n", r.count["pass"], r.count["fail"], r.count["skip"], time.Since(start).Seconds())
	return errors.Join(err, r.check(group.tests))
}

// unitGroup are the tests of one part.
func unitGroup(tests []string, times map[string]testTime, part testPart) testGroup {
	known := map[string]testTime{}
	for _, name := range tests {
		known[name] = testTime{name: name, seconds: unitUnlisted}
		if t, ok := times[name]; ok {
			known[name] = t
		}
	}
	return splitTests(tests, known, part.of, false)[part.n-1]
}

// unitResult is what the test binary said.
type unitResult struct {
	result map[string]string  // of each test: pass, fail or skip
	took   map[string]float64 // seconds that it adds to the run
	count  map[string]int     // tests by result
}

// check returns an error for a test that failed or has no result.
func (r unitResult) check(tests []string) error {
	var failed, lost []string
	for _, name := range tests {
		switch r.result[name] {
		case "":
			lost = append(lost, name)
		case "fail":
			failed = append(failed, name)
		}
	}
	var errs []error
	if len(failed) > 0 {
		errs = append(errs, fmt.Errorf("unit tests failed: %s", strings.Join(failed, ", ")))
	}
	if len(lost) > 0 {
		errs = append(errs, fmt.Errorf("%d of %d unit tests have no result: %s", len(lost), len(tests), strings.Join(firstOf(lost, 5), ", ")))
	}
	return errors.Join(errs...)
}

// readUnit reads the events of test2json, and prints the output of the tests that
// failed, and what is of no test. parallel is how many tests run at the same time.
func readUnit(events io.Reader, out io.Writer, parallel int) (unitResult, error) {
	r := unitResult{result: map[string]string{}, took: map[string]float64{}, count: map[string]int{}}
	output, shared := map[string]*bytes.Buffer{}, map[string]bool{}
	sc := bufio.NewScanner(events)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var e struct {
			Action, Test, Output string
			Elapsed              float64
		}
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			_, _ = fmt.Fprintf(out, "%s\n", sc.Bytes()) // not of test2json
			continue
		}
		test, _, isSub := strings.Cut(e.Test, "/")
		switch e.Action {
		case "output":
			// Of no test: a panic, or a run out of time.
			if test == "" {
				if e.Output != "PASS\n" && e.Output != "FAIL\n" {
					_, _ = io.WriteString(out, e.Output)
				}
				continue
			}
			if output[test] == nil {
				output[test] = &bytes.Buffer{}
			}
			output[test].WriteString(e.Output)
		case "pause":
			shared[e.Test] = true
		case "pass", "fail", "skip":
			if test == "" {
				continue
			}
			// The time of a test does not have that of its parallel subtests.
			if shared[e.Test] {
				r.took[test] += e.Elapsed / float64(parallel)
			} else if !isSub {
				r.took[test] += e.Elapsed
			}
			if isSub {
				continue
			}
			r.result[test] = e.Action
			r.count[e.Action]++
			if e.Action == "fail" && output[test] != nil {
				_, _ = out.Write(output[test].Bytes())
			}
			delete(output, test)
		}
	}
	// A test that was running when the binary ended has no result.
	for _, name := range slices.Sorted(maps.Keys(output)) {
		_, _ = out.Write(output[name].Bytes())
	}
	return r, sc.Err()
}

// cmdUnitTimes brings unit_times.txt up to date with the logs of the jobs of the
// unit tests on in: all parts of one run, or of several.
func cmdUnitTimes(in io.Reader, path string) error {
	took := map[string][]float64{}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		_, line, ok := strings.Cut(sc.Text(), unitTime)
		if !ok {
			continue
		}
		if t, err := parseTimes(strings.TrimSpace(line)); err == nil && len(t) == 1 {
			took[t[0].name] = append(took[t[0].name], t[0].seconds)
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if len(took) == 0 {
		return fmt.Errorf("no %q lines in the input", strings.TrimSpace(unitTime))
	}
	text := unitTimesHeader
	for _, name := range slices.Sorted(maps.Keys(took)) {
		sum := 0.0
		for _, s := range took[name] {
			sum += s
		}
		if t := (testTime{name: name, seconds: sum / float64(len(took[name]))}); t.seconds >= unitListed {
			text += t.String() + "\n"
		}
	}
	return os.WriteFile(path, []byte(text), 0o644)
}
