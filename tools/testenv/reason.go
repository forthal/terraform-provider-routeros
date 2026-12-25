package main

import (
	"fmt"
	"regexp"
	"strings"
)

// The summary of check has the output of every failed test below its FAIL
// line, so that the reason is in the job log. These are its limits.
const (
	maxReasonLines = 900  // for each test: the first and the last half
	maxReasonTotal = 2000 // for each RouterOS version
	maxReasonWidth = 400  // characters of a line
)

var (
	// What go test -v says about whose output follows.
	reTestFrame = regexp.MustCompile(`^=== (RUN|PAUSE|CONT|NAME)\s*(\S*)`)
	// The result of a test, or indented, of a subtest.
	reTestResult = regexp.MustCompile(`^(\s*)--- (PASS|FAIL|SKIP): (\S+) \((?:(\d+\.\d+)s\))?`)
	// The same after output without a newline at its end.
	reLateResult = regexp.MustCompile(`^.+(--- (?:PASS|FAIL|SKIP): (\S+) \(\d+\.\d+s\))$`)
	reCrash      = regexp.MustCompile(`^(panic|fatal error): `)
)

// testOutput sorts the lines of a go test -v log by test: parallel tests are
// mixed in it.
type testOutput struct {
	current string          // test or subtest that prints
	missing map[string]bool // tests without a result yet
	lines   map[string][]outputLine
	quiet   map[string]bool   // subtests that passed or were skipped
	last    map[string]string // last line of each subtest: of a skipped one, why
	crash   []string          // from a panic to the end
}

type outputLine struct{ test, text string }

// newTestOutput takes the tests that had to run.
func newTestOutput(tests []string) *testOutput {
	missing := map[string]bool{}
	for _, t := range tests {
		missing[t] = true
	}
	return &testOutput{missing: missing, lines: map[string][]outputLine{}, quiet: map[string]bool{}, last: map[string]string{}}
}

// add takes the next line of the log, and returns it without output that a
// test, any of the parallel ones, left before the result without a newline.
func (o *testOutput) add(line string) string {
	if m := reLateResult.FindStringSubmatch(line); m != nil && o.missing[m[2]] {
		o.addLine(strings.TrimSuffix(line, m[1]))
		line = m[1]
	}
	o.addLine(line)
	return line
}

func (o *testOutput) addLine(line string) {
	if m := reTestFrame.FindStringSubmatch(line); m != nil {
		o.current = m[2]
		if m[1] == "RUN" && strings.Contains(m[2], "/") {
			o.keep(line)
		}
		return
	}
	if m := reTestResult.FindStringSubmatch(line); m != nil {
		if m[1] == "" {
			o.current = m[3]
			delete(o.missing, m[3])
			if m[2] != "FAIL" {
				delete(o.lines, m[3])
			}
			return
		}
		if m[2] != "FAIL" {
			o.quiet[m[3]] = true
			return
		}
	}
	if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "--- ") || line == "FAIL" || line == "PASS" {
		return
	}
	if o.crash != nil || reCrash.MatchString(line) {
		o.crash = append(o.crash, line)
	}
	o.keep(line)
}

func (o *testOutput) keep(line string) {
	top, _, sub := strings.Cut(o.current, "/")
	if sub {
		o.last[o.current] = line
	}
	o.lines[top] = append(o.lines[top], outputLine{o.current, line})
}

// reason returns what the test of a FAIL line printed, without its subtests
// that did not fail. A FAIL line of check itself, for a test binary that
// ended early, gets the panic, or else what the last test printed.
func (o *testOutput) reason(failLine string) []string {
	name, _, _ := strings.Cut(o.current, "/")
	if m := reTestResult.FindStringSubmatch(failLine); m != nil {
		name = m[3]
	} else if o.crash != nil {
		return o.crash
	}
	var text []string
	for _, l := range o.lines[name] {
		if !o.quiet[l.test] {
			text = append(text, l.text)
		}
	}
	return text
}

// withReason returns a FAIL line with its reason below it, masked and cut to
// maxReasonLines and to what is left of maxReasonTotal. log is named where
// something was cut.
func (r *checkResult) withReason(mask *masker, failLine string, reason []string, log string) string {
	failLine, reason = mask.text(failLine), mask.lines(reason)
	if len(reason) == 0 {
		return failLine
	}
	// Room for a whole reason or none: a few lines of one do not help.
	if r.reasonLines+min(len(reason), maxReasonLines) > maxReasonTotal {
		return fmt.Sprintf("%s\n  | (%d lines not shown, the summary has enough: see %s)", failLine, len(reason), log)
	}
	if cut := len(reason) - maxReasonLines; cut > 0 {
		half := maxReasonLines / 2
		reason = append(append(append([]string{}, reason[:half]...),
			fmt.Sprintf("... %d lines cut, see %s ...", cut, log)), reason[len(reason)-half:]...)
	}
	r.reasonLines += min(len(reason), maxReasonLines)
	var b strings.Builder
	b.WriteString(failLine)
	for _, l := range reason {
		if c := []rune(l); len(c) > maxReasonWidth {
			l = string(c[:maxReasonWidth]) + " ... (line cut)"
		}
		// The prefix also keeps Actions from reading "::command::" lines.
		b.WriteString("\n  | " + l)
	}
	return b.String()
}
