package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// summaryOf runs readLogs and printCheckSummary on the logs of shards.
func summaryOf(t *testing.T, logs ...string) string {
	dir := t.TempDir()
	for i, l := range logs {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("shard-%d.log", i+1)), []byte(l), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var r checkResult
	readLogs(&r, dir, false)
	var out bytes.Buffer
	_ = printCheckSummary(&out, []checkTarget{{version: "7.25.3"}}, []checkResult{r})
	return out.String()
}

// A failed test has its output below the FAIL line, also between that of
// parallel tests; tests and subtests that passed have none.
func TestSummaryHasReasons(t *testing.T) {
	got := summaryOf(t, `=== RUN   TestAccGood
    good_test.go:3: all is well
--- PASS: TestAccGood (0.10s)
=== RUN   TestAccBad
=== PAUSE TestAccBad
=== RUN   TestAccOther
=== PAUSE TestAccOther
=== CONT  TestAccBad
=== RUN   TestAccBad/fine
    bad_test.go:7: a subtest that passes
=== RUN   TestAccBad/broken
=== CONT  TestAccOther
    other_test.go:5: in between
=== NAME  TestAccBad/broken
    bad_test.go:9: Step 1/2 error: Error running apply: exit status 1

        Error: from RouterOS device: failure: already have such address
--- FAIL: TestAccBad (4.70s)
    --- PASS: TestAccBad/fine (0.10s)
    --- FAIL: TestAccBad/broken (4.60s)
--- PASS: TestAccOther (5.00s)
FAIL
`)
	want := `
--- FAIL: TestAccBad (4.70s)
  | === RUN   TestAccBad/broken
  |     bad_test.go:9: Step 1/2 error: Error running apply: exit status 1
  |         Error: from RouterOS device: failure: already have such address
  |     --- FAIL: TestAccBad/broken (4.60s)
`
	if !strings.HasSuffix(got, want) {
		t.Errorf("got:\n%s\nwant at its end:\n%s", got, want)
	}
	if !strings.Contains(got, "2 passed, 1 failed, 0 skipped") {
		t.Errorf("counts in:\n%s", got)
	}
}

func longTest(name string, lines int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "=== RUN   %s\n", name)
	for i := 1; i <= lines; i++ {
		fmt.Fprintf(&b, "    line %d of %s\n", i, name)
	}
	fmt.Fprintf(&b, "--- FAIL: %s (1.00s)\n", name)
	return b.String()
}

// Of a very long test the first and last lines are there; when many tests
// fail, the later ones only have their FAIL line.
func TestSummaryCutsReasons(t *testing.T) {
	got := summaryOf(t, longTest("TestAccLong", 1000)+"FAIL\n")
	if n := strings.Count(got, "of TestAccLong\n"); n != maxReasonLines {
		t.Errorf("%d lines, want %d", n, maxReasonLines)
	}
	for _, w := range []string{"line 1 of", "line 20 of", "... 960 lines cut, see shard-1.log ...", "line 981 of", "line 1000 of"} {
		if !strings.Contains(got, w) {
			t.Errorf("no %q in:\n%s", w, got)
		}
	}

	var logs []string
	for shard := range 2 {
		var b strings.Builder
		for i := range 20 {
			b.WriteString(longTest(fmt.Sprintf("TestAcc%d_%d", shard, i), 50))
		}
		logs = append(logs, b.String()+"FAIL\n")
	}
	got = summaryOf(t, logs...)
	if n := strings.Count(got, "  |     line "); n != maxReasonTotal {
		t.Errorf("%d lines in all, want %d", n, maxReasonTotal)
	}
	if n := strings.Count(got, "--- FAIL: "); n != 40 {
		t.Errorf("%d FAIL lines, want 40", n)
	}
	if n := strings.Count(got, "(50 lines not shown, the summary has enough: see shard-2.log)"); n != 20 {
		t.Errorf("%d notes for shard 2, want 20", n)
	}

	got = summaryOf(t, "=== RUN   TestAccWide\n    "+strings.Repeat("é", 5000)+"\n--- FAIL: TestAccWide (1.00s)\n")
	if n := strings.Count(got, "é"); n != maxReasonWidth-4 || !strings.Contains(got, "(line cut)") {
		t.Errorf("%d characters of a long line", n)
	}
}

// A timeout has no FAIL line for the test; the one check adds gets the panic.
func TestSummaryHasCrash(t *testing.T) {
	added := "--- FAIL: check-1: test binary exited with status 2 (timeout or crash)\n"
	got := summaryOf(t, `=== RUN   TestAccHangs
    hang_test.go:1: waiting
panic: test timed out after 20m0s
	running tests:
		TestAccHangs (19m0s)
`+added)
	if !strings.Contains(got, added+"  | panic: test timed out after 20m0s\n") || strings.Contains(got, "waiting") {
		t.Errorf("timeout:\n%s", got)
	}
	got = summaryOf(t, "=== RUN   TestAccExits\n    exit_test.go:1: the last words\n"+added)
	if !strings.Contains(got, added+"  |     exit_test.go:1: the last words\n") {
		t.Errorf("exit without a panic:\n%s", got)
	}
}

// The lines are read before they are masked: a short password of the router
// may be in a FAIL line, and in every other.
func TestSummaryCountsUnmaskedLines(t *testing.T) {
	for _, pw := range []string{"-", "F", "--- FAIL", "TestAccBad"} {
		t.Setenv("ROS_PASSWORD", pw)
		var r checkResult
		dir := t.TempDir()
		log := "=== RUN   TestAccBad\n    the reason\n--- FAIL: TestAccBad (1.00s)\nFAIL\n"
		if err := os.WriteFile(filepath.Join(dir, "shard-1.log"), []byte(log), 0o644); err != nil {
			t.Fatal(err)
		}
		readLogs(&r, dir, false)
		if r.fail != 1 || !r.failed() || len(r.failures) != 1 || !strings.Contains(r.failures[0], "the reason") {
			t.Errorf("password %q: %d failures: %q", pw, r.fail, r.failures)
		}
		if strings.Contains(strings.Join(r.failures, ""), pw) {
			t.Errorf("password %q in %q", pw, r.failures)
		}
	}
}

// Output without a newline at its end is on the line of the result.
func TestSummaryResultAfterOutput(t *testing.T) {
	got := summaryOf(t, `=== RUN   TestAccBad
no newline--- FAIL: TestAccBad (1.00s)
=== RUN   TestAccGood
none here--- PASS: TestAccGood (1.00s)
=== RUN   TestAccQuotes
    it said "--- FAIL: TestOther (1.00s)
--- PASS: TestAccQuotes (1.00s)
FAIL
`)
	if !strings.Contains(got, "2 passed, 1 failed") || !strings.Contains(got, "--- FAIL: TestAccBad (1.00s)\n  | no newline\n") {
		t.Error(got)
	}
}

// A log that cannot be read to its end may hide a failure.
func TestSummaryOfUnreadableLog(t *testing.T) {
	got := summaryOf(t, "=== RUN   TestAccBig\n"+strings.Repeat("x", 17<<20)+"\n--- FAIL: TestAccBig (1.00s)\nFAIL\n")
	if !strings.Contains(got, "1 failed") || !strings.Contains(got, "shard-1.log: bufio.Scanner: token too long") {
		t.Errorf("%.500s", got)
	}
}

// The logs of the console and the proxy are no test output, and those of an
// earlier run in the same directory are removed, but nothing else.
func TestShardLogs(t *testing.T) {
	dir := t.TempDir()
	logs := []string{"shard-1.log", "shard-12.log", "shard-1.start-2.up.log", "shard-1.start-1.console.log", "shard-1.start-1.proxy.log"}
	others := []string{"smoke.log", "shard-notes.log", "shard-1.txt", "my-shard-1.log"}
	for _, f := range append(append([]string{}, logs...), others...) {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("--- FAIL: TestOld (1.00s)\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var r checkResult
	readLogs(&r, dir, false)
	if r.fail != 2 {
		t.Errorf("%d failures, want those of the two shards", r.fail)
	}
	if err := removeShardLogs(dir); err != nil {
		t.Fatal(err)
	}
	for _, f := range logs {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			t.Errorf("%s is still there", f)
		}
	}
	for _, f := range others {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Error(err)
		}
	}
}
