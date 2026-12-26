package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/sethvargo/go-githubactions"
)

func TestSelectTests(t *testing.T) {
	all := []string{"TestAccIpPoolTest_basic", "TestAccIpPoolTest_basicMore", "TestAccZerotierTest_arm64"}
	for run, want := range map[string]int{
		"^TestAccIpPoolTest_basic$":        1,
		"TestAccIpPoolTest_basic":          2,
		"IpPool|_arm64$":                   3,
		"^TestAcc(IpPoolTest|Zerotier)\\w": 3,
	} {
		if got, err := selectTests(all, run); err != nil || len(got) != want {
			t.Errorf("%q: %v, %v, want %d", run, got, err, want)
		}
	}
	for run, want := range map[string]string{
		"":                           "RUN is empty",
		"TestAccNoSuchTest":          "no acceptance test matches",
		"TestAcc(":                   "missing closing",
		"TestAcc'; id; '":            "invalid RUN",
		"TestAcc\"":                  "invalid RUN",
		"TestAcc`id`":                "invalid RUN",
		"TestAcc|x y":                "invalid RUN",
		"TestAcc\n::error::x":        "invalid RUN",
		"TestAcc\n":                  "invalid RUN",
		"TestAccIpPoolTest_basic/x":  "invalid RUN",
		"${{github.token}}":          "invalid RUN",
		"TestAcc;id":                 "invalid RUN",
		strings.Repeat("x", 1001):    "invalid RUN",
		"$(id)TestAccIpPoolTest":     "no acceptance test matches",
		"^TestAccIpPoolTest_basicX$": "no acceptance test matches",
	} {
		got, err := selectTests(all, run)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, %v, want an error with %q", run, got, err, want)
		} else if strings.Contains(err.Error(), "\n") {
			t.Errorf("%q: the error has a line break: %v", run, err)
		}
	}
}

// fakeChannels serves the four channels, two of them with one release.
func fakeChannels(t *testing.T) {
	mux := http.NewServeMux()
	for ch, v := range map[string]string{"long-term": "7.24.8", "stable": "7.25.3", "testing": "7.26rc4", "development": "7.26rc4"} {
		mux.HandleFunc("/NEWESTa7."+ch, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(v + " 1796645366\n")) })
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	withURLs(t, srv.URL)
}

func TestReleaseTargets(t *testing.T) {
	fakeChannels(t)
	for releases, want := range map[string]string{
		"":                            "long-term 7.24.8, stable 7.25.3, testing 7.26rc4",
		"stable":                      "stable 7.25.3",
		" stable , 7.22.1 ":           "stable 7.25.3, VERSION 7.22.1",
		"testing,development":         "testing,development 7.26rc4",
		"7.25.3,stable,stable":        "stable 7.25.3",
		"long-term,stable,7.24.8":     "long-term 7.24.8, stable 7.25.3",
		"7.26beta2,7.26rc4,7.26beta2": "VERSION 7.26beta2, VERSION 7.26rc4",
	} {
		targets, err := releaseTargets(context.Background(), releases)
		var got []string
		for _, target := range targets {
			got = append(got, target.label()+" "+target.version)
		}
		if err != nil || strings.Join(got, ", ") != want {
			t.Errorf("%q: %q, %v, want %q", releases, got, err, want)
		}
	}
	for _, releases := range []string{"nightly", "stable,", "stable;id", "7.25.3 stable", "$(id)", "../7.25.3", "stable\n7.25.3"} {
		if got, err := releaseTargets(context.Background(), releases); err == nil || !strings.Contains(err.Error(), "invalid release") {
			t.Errorf("%q: %v, %v, want an error", releases, got, err)
		}
	}
}

func TestSelectedJobs(t *testing.T) {
	targets := []checkTarget{{version: "7.25.3", channels: []string{"stable"}}, {version: "7.22.1"}}
	times := timesOf(t, "50 TestAccA\n150 TestAccB\n400 TestAccC\n1 TestAccD\n")
	jobs := func(tests ...string) string {
		var s []string
		for _, j := range selectedJobs(targets, tests, times) {
			s = append(s, strings.TrimSpace(strings.Join([]string{j.ArchLabel, j.Label, j.Version, j.Run, strings.Repeat("r", j.Shards), j.DeviceMode}, " ")))
		}
		return strings.Join(s, "\n")
	}
	for want, tests := range map[string][]string{
		"x86 stable (7.25.3) 7.25.3 ^(TestAccA)$ r\nx86 7.22.1 7.22.1 ^(TestAccA)$ r": {"TestAccA"},
		"arm64 stable (7.25.3) 7.25.3 ^(TestAccX_arm64)$ r\narm64 7.22.1 7.22.1 ^(TestAccX_arm64)$ r": {
			"TestAccX_arm64"},
	} {
		if got := jobs(tests...); got != want {
			t.Errorf("%q:\n%s\nwant:\n%s", tests, got, want)
		}
	}
	// The arm64 tests have a job of their own; device-mode only where needed.
	got := jobs("TestAccA", "TestAccContainerX", "TestAccX_arm64")
	if want := "x86 stable (7.25.3) 7.25.3 ^(TestAccA|TestAccContainerX)$ rr container\n" +
		"arm64 stable (7.25.3) 7.25.3 ^(TestAccX_arm64)$ r\n"; !strings.HasPrefix(got, want) {
		t.Errorf("got:\n%s\nwant first:\n%s", got, want)
	}
	if got, want := jobs("TestAccAppTest_basic"), "x86 stable (7.25.3) 7.25.3 ^(TestAccAppTest_basic)$ r container\n"; !strings.HasPrefix(got, want) {
		t.Errorf("got:\n%s\nwant first:\n%s", got, want)
	}
	for _, tc := range []struct {
		tests []string
		want  int
	}{
		{[]string{"TestAccD"}, 1},
		{[]string{"TestAccC"}, 1}, // one test is on one router
		{[]string{"TestAccA", "TestAccB"}, 2},
		{[]string{"TestAccA", "TestAccB", "TestAccC", "TestAccD"}, 4},
		{[]string{"TestAccA", "TestAccB", "TestAccC", "TestAccD", "TestAccNew", "TestAccNew2"}, 4},
		{[]string{"TestAccNew", "TestAccNew2"}, 2}, // 150 s each
	} {
		if got := routersFor(tc.tests, times); got != tc.want {
			t.Errorf("%q: %d routers, want %d", tc.tests, got, tc.want)
		}
	}
	if got := routersFor([]string{"TestAccA"}, nil); got != 1 {
		t.Errorf("without times: %d routers", got)
	}
}

// Every acceptance test in the source is found, and the rules of selectedJobs
// hold for all of them.
func TestSourceTests(t *testing.T) {
	t.Chdir("../..")
	root, err := repoRoot()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "routeros")
	tests, err := sourceTests(dir)
	if err != nil || len(tests) < 300 {
		t.Fatalf("%d tests, %v", len(tests), err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*_test.go"))
	reName := regexp.MustCompile(`^TestAcc\w*`)
	n := 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, code := range strings.Split(string(b), "\nfunc ") {
			name := reName.FindString(code)
			if name == "" {
				continue
			}
			n++
			if !slices.Contains(tests, name) {
				t.Errorf("%s is not in the list", name)
			}
			if strings.Contains(code, `testRequireDeviceMode(t, "container")`) && !strings.Contains(name, "Container") {
				t.Errorf("%s needs device-mode container: a run of selected tests gives it only to tests with Container in the name", name)
			}
			if strings.Contains(code, `testRequireArch(t, "arm64")`) != strings.HasSuffix(name, "_arm64") {
				t.Errorf("%s: the tests of arm64 features, and no others, have names that end in _arm64", name)
			}
		}
	}
	if n != len(tests) {
		t.Errorf("%d tests in the list, %d in the source", len(tests), n)
	}
	if _, err := sourceTests(t.TempDir()); err == nil {
		t.Error("no error for a directory without tests")
	}
}

// A regular expression reaches the tools through make as it is. The $ in the
// middle is the one that every make would expand; 3.81 also drops the last one.
func TestMakePassesRunOn(t *testing.T) {
	t.Chdir("../..")
	t.Setenv("MAKEFLAGS", "") // of a make that runs this test
	const run = "^TestAccA$|^TestAccB$"
	for target, want := range map[string]string{
		"check":      "RUN='" + run + "'",
		"check-plan": "RUN='" + run + "'",
		"testacc":    "-run '" + run + "'",
	} {
		b, err := exec.Command("make", "-n", target, "VERSION=7.25.3", "OFFLINE=0", "RUN="+run).CombinedOutput()
		if err != nil || !strings.Contains(string(b), want) {
			t.Errorf("make %s: %v, no %q in:\n%s", target, err, want, b)
		}
	}
}

// make ci-test names the default channels, so that the name of the run has them.
// make -n only prints the command.
func TestMakeCITestReleases(t *testing.T) {
	t.Chdir("../..")
	t.Setenv("MAKEFLAGS", "")
	t.Setenv("RELEASES", "")
	if err := os.Unsetenv("RELEASES"); err != nil { // t.Setenv puts it back
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, defaultReleases},
		{[]string{"RELEASES=stable,7.24.8"}, "stable,7.24.8"},
	} {
		b, err := exec.Command("make", append([]string{"-n", "ci-test", "RUN=x"}, tc.args...)...).CombinedOutput()
		if want := "-f releases='" + tc.want + "'"; err != nil || !strings.Contains(string(b), want) {
			t.Errorf("make ci-test %q: %v, no %q in:\n%s", tc.args, err, want, b)
		}
	}
}

func TestCmdSelect(t *testing.T) {
	t.Chdir("../..")
	fakeChannels(t)
	dir := t.TempDir()
	output, summary := filepath.Join(dir, "output"), filepath.Join(dir, "summary")
	t.Setenv("GITHUB_OUTPUT", output)
	t.Setenv("GITHUB_STEP_SUMMARY", summary)
	t.Setenv("RELEASES", "stable,long-term")
	t.Setenv("RUN", "^TestAccIpPoolTest_basic$")
	if err := cmdSelect(context.Background(), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(output)
	_, value, _ := strings.Cut(string(b), "\n") // matrix<<delimiter
	value, _, _ = strings.Cut(value, "\n")
	var matrix struct{ Include []selectedJob }
	if err := json.Unmarshal([]byte(value), &matrix); err != nil || !strings.HasPrefix(string(b), "matrix<<") {
		t.Fatalf("output %q: %v", b, err)
	}
	if len(matrix.Include) != 2 || matrix.Include[1].Label != "long-term (7.24.8)" ||
		matrix.Include[0].Run != "^(TestAccIpPoolTest_basic)$" {
		t.Errorf("matrix %+v", matrix.Include)
	}
	if b, _ := os.ReadFile(summary); !strings.Contains(string(b), "This is not a full run") ||
		!strings.Contains(string(b), "x86 stable (7.25.3)") || !strings.Contains(string(b), "TestAccIpPoolTest_basic") {
		t.Errorf("summary:\n%s", b)
	}

	// Nothing is planned without a test.
	_ = os.Remove(output)
	t.Setenv("RUN", "^TestAccNoSuchTest$")
	if err := cmdSelect(context.Background(), &bytes.Buffer{}); err == nil {
		t.Error("no error without a matching test")
	}
	if b, err := os.ReadFile(output); err == nil {
		t.Errorf("output without a test: %q", b)
	}
}

// The summary has the reason of each skipped test that RUN chose, and a check
// that tested nothing does not look like one that passed. go test counts a test
// as passed when all its subtests were skipped.
func TestSkippedSelectedTests(t *testing.T) {
	const (
		skipped = "=== RUN   TestAccA\n    a_test.go:9: needs a radio\n--- SKIP: TestAccA (0.00s)\n"
		hollow  = "=== RUN   TestAccB\n=== RUN   TestAccB/api\n    b_test.go:9: hangs\n=== RUN   TestAccB/rest\n    b_test.go:9: hangs\n" +
			"--- PASS: TestAccB (0.00s)\n    --- SKIP: TestAccB/api (0.00s)\n    --- SKIP: TestAccB/rest (0.00s)\n"
		partly = "=== RUN   TestAccC\n=== RUN   TestAccC/api\n    c_test.go:9: no field\n=== RUN   TestAccC/rest\n" +
			"--- PASS: TestAccC (0.10s)\n    --- SKIP: TestAccC/api (0.00s)\n    --- PASS: TestAccC/rest (0.10s)\n"
		passed = "=== RUN   TestAccD\n--- PASS: TestAccD (0.10s)\n"
	)
	for name, tc := range map[string]struct {
		log, status, actions string
		list                 []string
	}{
		"skipped": {skipped, "nothing tested", "::warning::RouterOS 7.25.3: nothing was tested, all 1 selected tests were skipped: TestAccA: a_test.go:9: needs a radio",
			[]string{"\nTestAccA: a_test.go:9: needs a radio\n"}},
		"subtests": {hollow + skipped, "nothing tested", "::warning::RouterOS 7.25.3: nothing was tested, all 2 selected tests",
			[]string{"\nTestAccB/api: b_test.go:9: hangs\n", "\nTestAccB/rest: b_test.go:9: hangs\n", "needs a radio\n"}},
		"some subtests":  {partly, "ok", "::notice::RouterOS 7.25.3: some of the selected tests were skipped: TestAccC/api: ", []string{"no field\n"}},
		"one of several": {skipped + passed, "ok", "::notice::", []string{"needs a radio\n"}},
		"passed":         {passed, "ok", "", nil},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "shard-1.log"), []byte(tc.log+"PASS\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		targets := []checkTarget{{version: "7.25.3"}}
		r := readShards(dir, []string{tc.log + "PASS\n"})
		r.plan = checkPlan{tests: r.pass + r.skip, chosen: true}
		var out, log bytes.Buffer
		if err := printCheckSummary(&out, targets, []checkResult{r}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if !regexp.MustCompile(`7\.25\.3 +` + tc.status + ` `).Match(out.Bytes()) {
			t.Errorf("%s: want status %q in:\n%s", name, tc.status, &out)
		}
		for _, l := range tc.list {
			if !strings.Contains(out.String(), l) {
				t.Errorf("%s: no %q in:\n%s", name, l, &out)
			}
		}
		a := githubactions.New(githubactions.WithWriter(&log), githubactions.WithGetenv(func(k string) string {
			return map[string]string{"GITHUB_ACTIONS": "true"}[k]
		}))
		reportRetries(a, targets, []checkResult{r})
		if !strings.Contains(log.String(), tc.actions) || tc.actions == "" && log.Len() > 0 {
			t.Errorf("%s: Actions got %q, want %q", name, &log, tc.actions)
		}

		// A full run does not list them.
		r.plan.chosen = false
		out.Reset()
		log.Reset()
		_ = printCheckSummary(&out, targets, []checkResult{r})
		reportRetries(a, targets, []checkResult{r})
		if strings.Contains(out.String(), "skipped tests of") || strings.Contains(out.String(), "nothing tested") || log.Len() > 0 {
			t.Errorf("%s: a full run got:\n%s%s", name, &out, &log)
		}
	}
}
