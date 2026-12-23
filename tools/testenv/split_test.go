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
	log.WriteString("something else\n")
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

	// A run with the variable updates the line that counted.
	var out bytes.Buffer
	printTimes(&out, timesOf(t, want, "ROS_TEST_ALL_PAIRS"), map[string]float64{"TestAccX": 300})
	if out.String() != "test-time 300.0 TestAccX ROS_TEST_ALL_PAIRS\n" {
		t.Errorf("got %q", out.String())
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
	groups := []testGroup{{tests: []string{"TestAccA"}}, {}, {tests: []string{"TestAccB", "TestAccC"}}}
	r := runShards(context.Background(), root, self, "c", checkTarget{version: "7.25.3"}, groups,
		filepath.Join(dir, "logs"), "none", "1m", false, false, 0, &bytes.Buffer{})
	b, _ := os.ReadFile(filepath.Join(dir, "up"))
	started := strings.Fields(string(b))
	slices.Sort(started)
	// Two starts each: the first one failed. The group without tests has none.
	if got := strings.Join(started, " "); got != "c-7-25-3-1 c-7-25-3-1 c-7-25-3-3 c-7-25-3-3" {
		t.Errorf("started %q", got)
	}
	if r.fail != 2 {
		t.Errorf("%d failures, want 2: %v", r.fail, r.failures)
	}
}
