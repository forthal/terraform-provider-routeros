package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func timesOf(t *testing.T, text string, env ...string) map[string]testTime {
	t.Helper()
	times, err := parseTimes(text)
	if err != nil {
		t.Fatal(err)
	}
	return currentTimes(times, func(name string) string {
		if slices.Contains(env, name) {
			return "1"
		}
		return ""
	})
}

// Whatever the times say, every test is in one group of one part.
func TestSplitRunsEveryTestOnce(t *testing.T) {
	var tests []string
	for i := range 101 {
		tests = append(tests, fmt.Sprintf("TestAcc%03d", i))
	}
	for name, times := range map[string]string{
		"no times":       "",
		"some times":     "500 TestAcc007\n3 TestAcc008\n0.0 TestAcc009\n15 smoke\n1 TestAccGone\n",
		"no test's time": "3 TestAccGone\n",
		"only zeros":     "0 TestAcc001\n0 TestAcc002\n",
	} {
		for _, shards := range []int{1, 4, 60} {
			for _, of := range []int{1, 2, 3} {
				var ran []string
				for n := 1; n <= of; n++ {
					// Each part splits on its own, as its job does.
					groups := partGroups(splitTests(tests, timesOf(t, times), shards*of, true), testPart{n, of})
					if len(groups) != shards {
						t.Fatalf("%s: %d groups, want %d", name, len(groups), shards)
					}
					for _, g := range groups {
						ran = append(ran, g.tests...)
					}
				}
				slices.Sort(ran)
				if !slices.Equal(ran, tests) {
					t.Errorf("%s, %d shards, %d parts: ran %v", name, shards, of, ran)
				}
			}
		}
	}
}

func TestWithoutTime(t *testing.T) {
	tests := []string{"TestAccNew", "TestAccOld", "TestAccSkipped"}
	times := map[string]testTime{"TestAccOld": {name: "TestAccOld", seconds: 3}, "TestAccSkipped": {name: "TestAccSkipped"}}
	if got := withoutTime(tests, times); !slices.Equal(got, []string{"TestAccNew"}) || len(tests) != 3 || tests[1] != "TestAccOld" {
		t.Errorf("got %v, of %v", got, tests)
	}
}

func TestSplitByTime(t *testing.T) {
	tests := []string{"TestAccA", "TestAccB", "TestAccC", "TestAccD", "TestAccE", "TestAccNew"}
	times := timesOf(t, "60 TestAccA\n10 TestAccB\n20 TestAccC\n25 TestAccD\n5 TestAccE\n10 smoke\n")
	got := splitTests(tests, times, 2, true)
	// A new test counts as the average, 24 s.
	if fmt.Sprint(got) != "[{[TestAccD TestAccNew TestAccC] 79} {[TestAccA TestAccB TestAccE] 75}]" {
		t.Errorf("got %v", got)
	}
	// Without the smoke test the first group has no head start.
	if got := splitTests([]string{"TestAccA"}, times, 2, false); len(got[0].tests) != 1 {
		t.Errorf("got %v", got)
	}
}

func TestCurrentTimes(t *testing.T) {
	const text = "# comment\n\n0.0 TestAccX\n280.0 TestAccX ROS_TEST_ALL_PAIRS\n"
	if got := timesOf(t, text)["TestAccX"]; got.seconds != 0 || got.env != "" {
		t.Errorf("without the variable: %v", got)
	}
	if got := timesOf(t, text, "ROS_TEST_ALL_PAIRS")["TestAccX"]; got.seconds != 280 {
		t.Errorf("with the variable: %v", got)
	}
	for _, bad := range []string{"TestAccX 3", "3", "-1 TestAccX", "3 TestAccX A B"} {
		if _, err := parseTimes(bad); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

// The file in the repository can be read, and has the times that matter.
func TestTimesFile(t *testing.T) {
	times := timesOf(t, timesFile)
	if times[smokeTest].seconds == 0 || len(times) < 100 {
		t.Errorf("%d times, smoke test %v", len(times), times[smokeTest])
	}
	if !strings.HasPrefix(timesFile, timesHeader) {
		t.Errorf("%s does not start with the header that cmdTimes writes", timesPath)
	}
}

func TestParsePart(t *testing.T) {
	for in, want := range map[string]testPart{"": {1, 1}, "1/1": {1, 1}, "2/2": {2, 2}, "1/3": {1, 3}} {
		if got, err := parsePart(in); err != nil || got != want {
			t.Errorf("%q: %v, %v", in, got, err)
		}
	}
	for _, in := range []string{"1", "0/2", "3/2", "1/", "a/b", "1/2/3", "-1/2"} {
		if got, err := parsePart(in); err == nil {
			t.Errorf("%q: %v, want an error", in, got)
		}
	}
}

// What check prints in CI becomes times.txt.
func TestTimesFromLogs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "times.txt")
	if err := os.WriteFile(path, []byte("5 TestAccA\n5 TestAccGone\n0 TestAccX\n280 TestAccX ROS_TEST_ALL_PAIRS\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	for _, took := range []map[string]float64{{"TestAccA": 10, "TestAccX": 0, "smoke": 14.96}, {"TestAccA": 20}} {
		var out bytes.Buffer
		printTimes(&out, map[string]testTime{}, took)
		for line := range strings.Lines(out.String()) {
			log.WriteString("x86 stable (7.25.3) 1/2\tmake check\t2026-12-23T19:20:57.3279170Z " + line)
		}
	}
	// Other routers: their times do not count.
	log.WriteString("arm64 stable (7.25.3)\tmake check-arm64\t2026-12-23T19:20:57.3279170Z test-time 500.0 smoke\n" +
		"x86 stable (7.25.3) container\tmake check-container\t2026-12-23T19:20:57.3279170Z test-time 500.0 TestAccX\n" +
		"Selected x86 stable (7.25.3)\tmake check\t2026-12-23T19:20:57.3279170Z test-time 500.0 TestAccA\n" +
		"something else\n")
	if err := cmdTimes(&log, path); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	want := timesHeader + "15.0 TestAccA\n0.0 TestAccX\n280.0 TestAccX ROS_TEST_ALL_PAIRS\n15.0 smoke\n"
	if string(b) != want {
		t.Errorf("got:\n%s\nwant:\n%s", b, want)
	}
	if err := cmdTimes(strings.NewReader("no times\n"), path); err == nil {
		t.Error("no error for a log without times")
	}
	if again, _ := os.ReadFile(path); string(again) != want {
		t.Errorf("changed by a log without times:\n%s", again)
	}

	// A run with the variable updates the line that counted, and leaves the
	// other: without it the test would count as an average one.
	if err := cmdTimes(strings.NewReader("test-time 300.0 TestAccX ROS_TEST_ALL_PAIRS\n"), path); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != timesHeader+"0.0 TestAccX\n300.0 TestAccX ROS_TEST_ALL_PAIRS\n" {
		t.Errorf("after a run with the variable:\n%s", b)
	}
	var out bytes.Buffer
	printTimes(&out, timesOf(t, want, "ROS_TEST_ALL_PAIRS"), map[string]float64{"TestAccX": 300})
	if out.String() != "test-time 300.0 TestAccX ROS_TEST_ALL_PAIRS\n" {
		t.Errorf("got %q", out.String())
	}
}

// The parts of a check together run every test once, and the smoke test once.
func TestPlanCheck(t *testing.T) {
	var tests []string
	for i := range 21 {
		tests = append(tests, fmt.Sprintf("TestAcc%02d", i))
	}
	times := timesOf(t, "50 TestAcc03\n2 TestAcc04\n15 smoke\n")
	plan := func(tests []string, vars ...string) (checkPlan, error) {
		return planCheck(tests, times, 4, func(name string) string {
			for _, v := range vars {
				if value, ok := strings.CutPrefix(v, name+"="); ok {
					return value
				}
			}
			return ""
		})
	}
	for _, parts := range [][]string{{""}, {"1/2", "2/2"}, {"1/3", "2/3", "3/3"}} {
		var ran []string
		for n, part := range parts {
			p, err := plan(tests, "PART="+part)
			if err != nil {
				t.Fatalf("PART=%s: %v", part, err)
			}
			if len(p.groups) != 4 || p.smoke != (n == 0) || p.part.n != n+1 || p.part.of != len(parts) {
				t.Errorf("PART=%s: %d groups, smoke test %v, part %v", part, len(p.groups), p.smoke, p.part)
			}
			before := len(ran)
			for _, g := range p.groups {
				ran = append(ran, g.tests...)
			}
			if p.tests != len(ran)-before {
				t.Errorf("PART=%s: counted %d tests, has %d", part, p.tests, len(ran)-before)
			}
		}
		slices.Sort(ran)
		if !slices.Equal(ran, tests) {
			t.Errorf("parts %q ran %v", parts, ran)
		}
	}

	// With RUN the smoke test runs only when SMOKE=1.
	for vars, want := range map[string]bool{"RUN=x": false, "RUN=x SMOKE=1": true, "RUN=x SMOKE=1 PART=2/2": false} {
		if p, err := plan(tests, strings.Fields(vars)...); err != nil || p.smoke != want {
			t.Errorf("%s: smoke test %v, error %v", vars, p.smoke, err)
		}
	}
	// Only tests that someone chose are reported when skipped: a full run, with
	// make check-arm64 and check-container, is not such a choice.
	for vars, want := range map[string]bool{"": false, "RUN=x": true, "RUN=x SMOKE=1": false, "RUN=x MUST_RUN=1": false} {
		if p, err := plan(tests, strings.Fields(vars)...); err != nil || p.chosen != want {
			t.Errorf("%q: chosen %v, error %v", vars, p.chosen, err)
		}
	}
	// One test is in the first of eight groups, so the second part has none.
	if _, err := plan(tests[:1], "RUN=x", "PART=1/2"); err != nil {
		t.Error(err)
	}
	if p, err := plan(tests[:1], "RUN=x", "PART=2/2"); err == nil {
		t.Errorf("a part without tests: no error, %v", p)
	}
	if _, err := plan(tests, "PART=3/2"); err == nil {
		t.Error("PART=3/2: no error")
	}
}

// The notice about times.txt comes once a version, when more than a tenth of the
// tests of a full run have no time.
func TestTimesOutdated(t *testing.T) {
	for _, tc := range []struct {
		smoke        bool
		run          string
		unknown, all int
		want         bool
	}{
		{true, "", 49, 492, false},
		{true, "", 50, 492, true},
		{true, "", 0, 5, false},
		{false, "", 50, 492, false},       // another part
		{true, "TestAcc", 50, 492, false}, // with SMOKE=1
	} {
		if got := (checkPlan{smoke: tc.smoke}).timesOutdated(tc.run, tc.unknown, tc.all); got != tc.want {
			t.Errorf("%+v: got %t", tc, got)
		}
	}
}

// A test without a result fails the check, wherever it was lost.
func TestLostTests(t *testing.T) {
	groups := []testGroup{{tests: []string{"TestAccA"}}, {tests: []string{"TestAccB", "TestAccC"}}, {}}
	r := shardResults(t.TempDir(), groups, make([]shardRun, 3), false, false)
	if got := strings.Join(r.failures, "\n"); r.fail != 2 || got != "--- FAIL: shard 1 did not run its 1 tests\n--- FAIL: shard 2 did not run its 2 tests" {
		t.Errorf("groups without a run: %d failures: %s", r.fail, got)
	}
	if r := shardResults(t.TempDir(), []testGroup{{}}, make([]shardRun, 1), true, false); r.fail != 1 {
		t.Errorf("no run for the smoke test: %d failures", r.fail)
	}

	for _, tc := range []struct {
		r    checkResult
		lost string
	}{
		{checkResult{plan: checkPlan{tests: 5}, pass: 4, skip: 1}, ""},
		{checkResult{plan: checkPlan{tests: 5}, pass: 2, skip: 1}, "--- FAIL: 3 results for 5 tests\n"},
		{checkResult{plan: checkPlan{tests: 5}, pass: 6}, "--- FAIL: 6 results for 5 tests\n"},
		{checkResult{plan: checkPlan{tests: 5, smoke: true}, pass: 5, smoke: "OK"}, ""},
		{checkResult{plan: checkPlan{tests: 5, smoke: true}, pass: 5}, "--- FAIL: the smoke test did not run\n"},
	} {
		var out bytes.Buffer
		err := printCheckSummary(&out, []checkTarget{{version: "7.25.3"}}, []checkResult{tc.r})
		if (err != nil) != (tc.lost != "") || !strings.Contains(out.String(), tc.lost) {
			t.Errorf("%+v: error %v\n%s", tc.r, err, &out)
		}
	}
}

// Every group gets a router, and the results of all of them count.
func TestShardsOfGroups(t *testing.T) {
	root, dir := t.TempDir(), t.TempDir()
	self := filepath.Join(dir, "testenv")
	if err := os.WriteFile(self, []byte("#!/bin/sh\n[ \"$1\" = up ] && echo \"$NAME\" >> "+dir+"/up\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ROUTEROS_CHR_CACHE", dir)
	groups := []testGroup{{tests: []string{"TestAccA"}}, {tests: []string{"TestAccB"}}, {}, {tests: []string{"TestAccC", "TestAccD"}}}
	r := runShards(context.Background(), root, self, "c", checkTarget{version: "7.25.3"}, groups,
		filepath.Join(dir, "logs"), "none", "1m", false, false, 0, &bytes.Buffer{})
	b, _ := os.ReadFile(filepath.Join(dir, "up"))
	started := strings.Fields(string(b))
	slices.Sort(started)
	// Two starts each: the first one failed. The group without tests has none.
	if got := strings.Join(started, " "); got != "c-7-25-3-1 c-7-25-3-1 c-7-25-3-2 c-7-25-3-2 c-7-25-3-4 c-7-25-3-4" {
		t.Errorf("started %q", got)
	}
	if r.fail != 3 {
		t.Errorf("%d failures, want 3: %v", r.fail, r.failures)
	}
}
