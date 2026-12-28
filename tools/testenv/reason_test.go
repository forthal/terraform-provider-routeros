package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// readShards reads the logs of shards that ran the tests started in them, and
// failed unless the log ends with PASS.
func readShards(dir string, logs []string) (r checkResult) {
	for i, l := range logs {
		run := shardRun{name: fmt.Sprintf("check-%d", i+1)}
		for _, m := range regexp.MustCompile(`(?m)^=== RUN   ([^/\n]+)$`).FindAllStringSubmatch(l, -1) {
			run.tests = append(run.tests, m[1])
		}
		if !strings.HasSuffix(l, "PASS\n") {
			run.exit = "test binary failed (exit status 1)"
		}
		readShard(&r, dir, fmt.Sprintf("shard-%d", i+1), run, false)
	}
	readNotices(&r, dir)
	return r
}

// summaryOf returns what check prints for the logs of shards.
func summaryOf(t *testing.T, logs ...string) string {
	dir := t.TempDir()
	for i, l := range logs {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("shard-%d.log", i+1)), []byte(l), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := readShards(dir, logs)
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

	got = summaryOf(t, "=== RUN   TestAccWide\n    "+strings.Repeat("é", 5000)+"\n--- FAIL: TestAccWide (1.00s)\nFAIL\n")
	if n := strings.Count(got, "é"); n != maxReasonWidth-4 || !strings.Contains(got, "(line cut)") {
		t.Errorf("%d characters of a long line", n)
	}
}

// Tests that reach the time limit are named, without the stacks. One that hangs
// has a long time, and the tests after it had none.
func TestSummaryOfTimeLimit(t *testing.T) {
	dir := t.TempDir()
	log := `=== RUN   TestAccDone
--- PASS: TestAccDone (1.00s)
=== RUN   TestAccLate
=== RUN   TestAccLate/REST
    late_test.go:1: waiting
panic: test timed out after 20m0s
	running tests:
		TestAccLate (2s)
		TestAccLate/REST (1s)

goroutine 957904 [running]:
testing.(*M).startAlarm.func1()
	/go/src/testing/testing.go:2961 +0x34a
		TestAccNotRunning (3s)
`
	if err := os.WriteFile(filepath.Join(dir, "shard-1.log"), []byte(log), 0o644); err != nil {
		t.Fatal(err)
	}
	tests := []string{"TestAccDone", "TestAccLate"}
	for i := range 6 {
		tests = append(tests, fmt.Sprintf("TestAccNever%d", i))
	}
	r := checkResult{}
	readShard(&r, dir, "shard-1", shardRun{name: "check-1", tests: tests, exit: "test binary failed (exit status 2)"}, false)
	want := `--- FAIL: check-1: the tests reached the time limit of 20m0s (TESTACC_TIMEOUT); 7 of 8 have no result
  | running: TestAccLate (2s)
  | running: TestAccLate/REST (1s)
  | no time left for: TestAccNever0, TestAccNever1, TestAccNever2, TestAccNever3, TestAccNever4
  | no time left for: TestAccNever5
  | the stacks are in shard-1.log`
	if got := strings.Join(r.failures, "\n"); got != want || r.fail != 1 || r.pass != 1 || !r.failed() {
		t.Errorf("%d failed, %d passed:\n%s\nwant:\n%s", r.fail, r.pass, got, want)
	}
}

// The limit is found wherever its line is in the log, and only counts when tests
// have no result.
func TestSummaryFindsTimeLimit(t *testing.T) {
	const (
		start = "=== RUN   TestAccLate\n"
		limit = "panic: test timed out after 20m0s\n\trunning tests:\n\t\tTestAccLate (2s)\n\ngoroutine 1 [running]:\n"
		said  = "--- FAIL: check-1: the tests reached the time limit of 20m0s (TESTACC_TIMEOUT); 1 of 1 have no result"
		named = "\n  | running: TestAccLate (2s)\n  | the stacks are in shard-1.log\n"
	)
	for name, tc := range map[string]struct{ log, want string }{
		"after output without a newline": {start + "waiting" + limit, said + named},
		"after a line like a crash":      {start + "panic: says the router\n" + limit, said + named},
		"after a line like the limit":    {start + "panic: test timed out after 1s\nand on\n" + limit, said + named},
		"with stacks that are too long":  {start + limit + strings.Repeat("x", 17<<20) + "\n", said + "; shard-1.log: bufio.Scanner: token too long" + named},
		"after the last result": {start + "--- PASS: TestAccLate (1.00s)\npanic: test timed out after 20m0s\n",
			"--- FAIL: check-1: test binary failed (exit status 1) before the end of the tests\n  | panic: test timed out after 20m0s\n"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := summaryOf(t, tc.log); !strings.HasSuffix(got, "\n"+tc.want) || !strings.Contains(got, " 1 failed") {
				t.Errorf("got:\n%s\nwant at its end:\n%s", got, tc.want)
			}
		})
	}
}

// A crash has no FAIL line for the test; the one check adds gets the panic.
func TestSummaryHasCrash(t *testing.T) {
	added := func(test string) string {
		return "--- FAIL: check-1: test binary failed (exit status 1) before the end of the tests; 1 of 1 tests have no result: " + test + "\n"
	}
	got := summaryOf(t, `=== RUN   TestAccPanics
    panic_test.go:1: waiting
panic: runtime error: index out of range
goroutine 1 [running]:
`)
	if !strings.Contains(got, added("TestAccPanics")+"  | panic: runtime error: index out of range\n  | goroutine 1 [running]:\n") || strings.Contains(got, "waiting") {
		t.Errorf("a panic:\n%s", got)
	}
	got = summaryOf(t, "=== RUN   TestAccExits\n    exit_test.go:1: the last words\n")
	if !strings.Contains(got, added("TestAccExits")+"  |     exit_test.go:1: the last words\n") {
		t.Errorf("exit without a panic:\n%s", got)
	}
}

// The lines are read before they are masked: a short password of the router
// may be in a FAIL line, and in every other.
func TestSummaryCountsUnmaskedLines(t *testing.T) {
	for _, pw := range []string{"-", "F", "--- FAIL", "TestAccBad"} {
		t.Setenv("ROS_PASSWORD", pw)
		dir := t.TempDir()
		log := "=== RUN   TestAccBad\n    the reason\n--- FAIL: TestAccBad (1.00s)\nFAIL\n"
		if err := os.WriteFile(filepath.Join(dir, "shard-1.log"), []byte(log), 0o644); err != nil {
			t.Fatal(err)
		}
		r := readShards(dir, []string{log})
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

// With parallel tests that is output of any test that still runs.
func TestSummaryResultAfterParallelOutput(t *testing.T) {
	got := summaryOf(t, `=== RUN   TestAccA
=== PAUSE TestAccA
=== RUN   TestAccB
=== PAUSE TestAccB
=== CONT  TestAccA
    a_test.go:1: the reason
=== CONT  TestAccB
from B--- FAIL: TestAccA (1.00s)
=== NAME  TestAccB
it said --- FAIL: TestAccA (1.00s)
it said --- FAIL: TestAccOther (1.00s)
--- PASS: TestAccB (1.00s)
FAIL
`)
	if !strings.Contains(got, "1 passed, 1 failed") || !strings.HasSuffix(got, "\n--- FAIL: TestAccA (1.00s)\n  |     a_test.go:1: the reason\n") {
		t.Error(got)
	}
}

// Whatever a passing test leaves before its result, it passes.
func TestSummaryOutputBeforePass(t *testing.T) {
	for _, before := range []string{"   ", "---", "--- ", "text", "\t", "--- FAIL: TestAccA (", "text\n=== RUN   TestAccA\n  "} {
		// A goroutine may hide the line that says the test runs, too.
		for _, run := range []string{"=== RUN   TestAccA\n", "text=== RUN   TestAccA\n"} {
			dir := t.TempDir()
			log := run + before + "--- PASS: TestAccA (1.00s)\nPASS\nlate FAIL\n"
			if err := os.WriteFile(filepath.Join(dir, "shard-1.log"), []byte(log), 0o644); err != nil {
				t.Fatal(err)
			}
			r := checkResult{plan: checkPlan{tests: 1}}
			readShard(&r, dir, "shard-1", shardRun{name: "check-1", tests: []string{"TestAccA"}}, true)
			if r.failed() || r.pass != 1 {
				t.Errorf("%q: %d passed, %q", log, r.pass, r.failures)
			}
		}
	}
}

// PASS or FAIL in the output of a test, before its result, is not the end of
// the binary: one that stops after the last result did not end well.
func TestSummaryOfEarlyEnd(t *testing.T) {
	for _, tc := range []struct{ word, exit, want string }{
		{"PASS", "", "test binary ended without PASS"},
		{"FAIL", "test binary failed (exit status 2)", "test binary failed (exit status 2) before the end of the tests"},
	} {
		dir := t.TempDir()
		log := "=== RUN   TestAccA\nsome text " + tc.word + "\n--- PASS: TestAccA (1.00s)\n"
		if err := os.WriteFile(filepath.Join(dir, "shard-1.log"), []byte(log), 0o644); err != nil {
			t.Fatal(err)
		}
		var r checkResult
		readShard(&r, dir, "shard-1", shardRun{name: "check-1", tests: []string{"TestAccA"}, exit: tc.exit}, true)
		if got := strings.Join(r.failures, "\n"); !r.failed() || !strings.Contains(got, tc.want) {
			t.Errorf("%s: failures %q, want %q", tc.word, got, tc.want)
		}
	}
}

// A log that cannot be read to its end may hide a failure.
func TestSummaryOfUnreadableLog(t *testing.T) {
	got := summaryOf(t, "=== RUN   TestAccBig\n"+strings.Repeat("x", 17<<20)+"\n--- FAIL: TestAccBig (1.00s)\nFAIL\n")
	if !strings.Contains(got, "1 failed") || !strings.Contains(got, "shard-1.log: bufio.Scanner: token too long") {
		t.Errorf("%.500s", got)
	}
}

// The logs of an earlier run in the same directory are removed, but nothing
// else.
func TestShardLogs(t *testing.T) {
	dir := t.TempDir()
	logs := []string{"shard-1.log", "shard-12.log", "shard-1.start-2.up.log", "shard-1.start-1.console.log", "shard-1.start-1.proxy.log"}
	others := []string{"smoke.log", "shard-notes.log", "shard-1.txt", "my-shard-1.log"}
	for _, f := range append(append([]string{}, logs...), others...) {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("--- FAIL: TestOld (1.00s)\n"), 0o644); err != nil {
			t.Fatal(err)
		}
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
