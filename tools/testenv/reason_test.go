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

func TestSummaryMasksSecrets(t *testing.T) {
	t.Setenv("ROS_PASSWORD", "pw1")
	t.Setenv("GITHUB_TOKEN", "ghs_0123456789")
	t.Setenv("SOME_TOKEN", "1") // too short to be one
	got := summaryOf(t, `=== RUN   TestAccLeak
    login with "pw1" at 1 of 1
    token ghs_0123456789.
    Authorization: Basic YWRtaW46cHcx
    map[Authorization:[Bearer abc.def-ghi]]
    dial http://user:hunter2@127.0.0.1:3128/x
    basic settings, comment = "secret"
--- FAIL: TestAccLeak (1.00s)
`)
	for _, s := range []string{"pw1", "ghs_", "YWRt", "abc.def", "hunter2"} {
		if strings.Contains(got, s) {
			t.Errorf("%q in:\n%s", s, got)
		}
	}
	for _, s := range []string{`login with "***" at 1 of 1`, "http://user:***@127.0.0.1:3128/x", `basic settings, comment = "secret"`} {
		if !strings.Contains(got, s) {
			t.Errorf("no %q in:\n%s", s, got)
		}
	}
}
