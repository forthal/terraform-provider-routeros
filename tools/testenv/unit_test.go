package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// All parts together run every test once, and new tests are spread evenly.
func TestUnitGroup(t *testing.T) {
	times := timesOf(t, "57.5 TestLong\n38 TestSlow\n0.9 TestA\n0.9 TestB\n9 TestGone\n")
	tests := []string{"TestLong", "TestSlow", "TestA", "TestB"}
	for i := range 400 {
		tests = append(tests, fmt.Sprintf("TestNew%d", i))
	}
	for _, parts := range []int{1, 2, 3, 5} {
		var all []string
		var seconds []float64
		for n := 1; n <= parts; n++ {
			g := unitGroup(tests, times, testPart{n, parts})
			all = append(all, g.tests...)
			seconds = append(seconds, g.seconds)
		}
		slices.Sort(all)
		if want := slices.Sorted(slices.Values(tests)); !slices.Equal(all, want) {
			t.Errorf("%d parts run %d tests, want each of the %d once", parts, len(all), len(want))
		}
		if parts == 2 && slices.Max(seconds)-slices.Min(seconds) > 1 {
			t.Errorf("parts of %.1f s", seconds)
		}
	}
}

func TestReadUnit(t *testing.T) {
	event := func(action, test, output string, elapsed float64) string {
		return fmt.Sprintf(`{"Action":%q,"Test":%q,"Output":%q,"Elapsed":%g}`+"\n", action, test, output, elapsed)
	}
	log := event("output", "TestGood", "good\n", 0) + event("pass", "TestGood", "", 2) +
		event("skip", "TestSkipped", "", 0) +
		event("output", "TestBad/one", "why it is bad\n", 0) + event("fail", "TestBad/one", "", 1) + event("fail", "TestBad", "", 1) +
		event("pause", "TestTogether/one", "", 0) + event("pause", "TestTogether/two", "", 0) +
		event("pass", "TestTogether/one", "", 6) + event("pass", "TestTogether/two", "", 2) + event("pass", "TestTogether", "", 0) +
		event("pause", "TestShared", "", 0) + event("pass", "TestShared", "", 4)
	tests := []string{"TestGood", "TestSkipped", "TestBad", "TestTogether", "TestShared"}

	var out bytes.Buffer
	r, err := readUnit(strings.NewReader(log), &out, 4)
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != "why it is bad\n" {
		t.Errorf("printed %q, want only what is of the test that failed", out.String())
	}
	for name, want := range map[string]float64{"TestGood": 2, "TestBad": 1, "TestTogether": 2, "TestShared": 1} {
		if r.took[name] != want {
			t.Errorf("%s took %g, want %g", name, r.took[name], want)
		}
	}
	if err := r.check(tests); err == nil || err.Error() != "unit tests failed: TestBad" {
		t.Errorf("got %v", err)
	}

	// The binary ends in the middle of a test.
	out.Reset()
	r, err = readUnit(strings.NewReader(event("pass", "TestGood", "", 1)+event("output", "TestSkipped", "in the middle\n", 0)+
		event("output", "", "panic: out of time\n", 0)+"not an event\n"), &out, 4)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"in the middle", "panic: out of time", "not an event"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %q in %q", want, out.String())
		}
	}
	if err := r.check([]string{"TestGood", "TestSkipped"}); err == nil || !strings.Contains(err.Error(), "1 of 2 unit tests have no result: TestSkipped") {
		t.Errorf("got %v", err)
	}
}

func TestUnitTimes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unit_times.txt")
	log := "Unit tests 1/2\tmake\t2026-12-25T12:18:35Z unit-time 4.0 TestA\nUnit tests 1/2\tmake\t2026-12-25T12:18:35Z unit-time 0.1 TestShort\n" +
		"Unit tests 2/2\tmake\t2026-12-25T12:18:35Z unit-time 2.0 TestA\nx86\tcheck\t2026-12-25T12:18:35Z test-time 9.0 TestAccB\n"
	if err := cmdUnitTimes(strings.NewReader(log), path); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != unitTimesHeader+"3.0 TestA\n" {
		t.Errorf("got:\n%s", b)
	}
	if err := cmdUnitTimes(strings.NewReader("no times\n"), path); err == nil {
		t.Error("no error for a log without times")
	}
	// The file in the repository.
	if times := timesOf(t, unitTimesFile); len(times) < 20 || !strings.HasPrefix(unitTimesFile, unitTimesHeader) {
		t.Errorf("%s: %d times, or another header", unitTimesPath, len(times))
	}
}
