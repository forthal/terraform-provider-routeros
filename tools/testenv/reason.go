package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

// The summary of check has the output of every failed test below its FAIL
// line, so that the reason is in the job log. These are its limits.
const (
	maxReasonLines = 40  // for each test: the first and the last half
	maxReasonTotal = 400 // for each RouterOS version
	maxReasonWidth = 400 // characters of a line
)

var (
	// What go test -v says about whose output follows.
	reTestFrame = regexp.MustCompile(`^=== (RUN|PAUSE|CONT|NAME)\s*(\S*)`)
	// The result of a test, or indented, of a subtest.
	reTestResult = regexp.MustCompile(`^(\s*)--- (PASS|FAIL|SKIP): (\S+) \(`)
	reCrash      = regexp.MustCompile(`^(panic|fatal error): `)
)

// testOutput sorts the lines of a go test -v log by test: parallel tests are
// mixed in it.
type testOutput struct {
	current string // test or subtest that prints
	lines   map[string][]outputLine
	quiet   map[string]bool // subtests that passed or were skipped
	crash   []string        // from a panic to the end
}

type outputLine struct{ test, text string }

func newTestOutput() *testOutput {
	return &testOutput{lines: map[string][]outputLine{}, quiet: map[string]bool{}}
}

// add takes the next line of the log.
func (o *testOutput) add(line string) {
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
	top, _, _ := strings.Cut(o.current, "/")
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

// withReason returns a FAIL line with its reason below it, cut to
// maxReasonLines and to what is left of maxReasonTotal. log is named where
// something was cut.
func (r *checkResult) withReason(failLine string, reason []string, log string) string {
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

var (
	reSecretEnv = regexp.MustCompile(`(?i)(PASSWORD|PASSPHRASE|TOKEN|SECRET|API_?KEY|PRIVATE_?KEY)$`)
	reAuth      = regexp.MustCompile(`((?i:\bauthorization"?\s*[:=]\s*\[?"?(?:(?:basic|bearer)\s+)?)|\b(?:Basic|Bearer)\s+)[A-Za-z0-9+/=_.~-]{6,}`)
	reUserinfo  = regexp.MustCompile(`(://[^/\s:@"]*:)[^/\s@"]+@`)
)

// maskSecrets returns a function that replaces credentials in log output with
// ***: the values of variables in env named like one (a password of the
// router, a token), Authorization headers, and passwords in URLs. Values that
// the test configurations set are in the repository and stay.
func maskSecrets(env []string) func(string) string {
	var pairs []string
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		// A shorter one would match everywhere; that of a router is still
		// one.
		if reSecretEnv.MatchString(k) && (len(v) >= 6 || v != "" && isRouterPassword(k)) {
			pairs = append(pairs, v, "***")
		}
	}
	values := strings.NewReplacer(pairs...)
	return func(s string) string {
		s = values.Replace(s)
		s = reAuth.ReplaceAllString(s, "${1}***")
		return reUserinfo.ReplaceAllString(s, "${1}***@")
	}
}

func isRouterPassword(name string) bool {
	return name == "ROS_PASSWORD" || name == "MIKROTIK_PASSWORD"
}

// maskLog is maskSecrets for the environment check runs its tests with.
func maskLog() func(string) string { return maskSecrets(os.Environ()) }
