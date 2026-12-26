package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/sethvargo/go-githubactions"

	"github.com/terraform-routeros/terraform-provider-routeros/tools/internal/channel"
)

// The jobs of a CI run of selected tests (selected_testing.yml).

// defaultReleases are the channels of a run that names none. development is
// left out: most of the time it has the release of testing.
const defaultReleases = "long-term,stable,testing"

// reSelection is what RUN may contain: enough for a regular expression over
// test names. It goes into logs and the summary of the run, so no spaces,
// quotes or line breaks; and no slash, as subtests cannot be selected.
var reSelection = regexp.MustCompile(`^[A-Za-z0-9_^$|()\[\]?:.*+\\-]{1,1000}$`)

var reTestFunc = regexp.MustCompile(`(?m)^func (TestAcc\w*)\(\w+ \*testing\.T\)`)

const (
	routerSeconds = 120 // of tests that are worth another router
	maxRouters    = 4   // of one job: the runner has four CPUs
)

// selectedJob is one job: the selected tests of one architecture on one
// version. Its values go to make check as they are, so they are all made here:
// Run lists the names of tests, not what the caller gave.
type selectedJob struct {
	Label      string `json:"label"` // stable (7.25.3), or 7.25.3
	Version    string `json:"version"`
	Arch       string `json:"arch"` // of testenv
	ArchLabel  string `json:"arch_label"`
	DeviceMode string `json:"device_mode"`
	Shards     int    `json:"shards"`
	Run        string `json:"run"`
}

// cmdSelect plans a run of selected tests: the tests that match RUN, on the
// channels and versions of RELEASES. It sets the output matrix, and says in
// the summary of the run what is selected; outside Actions it prints both.
// No test, or a value that is not valid, is an error.
func cmdSelect(ctx context.Context, out io.Writer) error {
	root, err := repoRoot()
	if err != nil {
		return err
	}
	all, err := sourceTests(filepath.Join(root, "routeros"))
	if err != nil {
		return err
	}
	tests, err := selectTests(all, os.Getenv("RUN"))
	if err != nil {
		return err
	}
	targets, err := releaseTargets(ctx, os.Getenv("RELEASES"))
	if err != nil {
		return err
	}
	times, err := parseTimes(timesFile)
	if err != nil {
		return err
	}
	jobs := selectedJobs(targets, tests, currentTimes(times, os.Getenv))
	matrix, err := json.Marshal(map[string]any{"include": jobs})
	if err != nil {
		return err
	}

	var md strings.Builder
	fmt.Fprintf(&md, "**%d of %d acceptance tests**, selected with `%s`. This is not a full run: "+
		"it does not replace the acceptance tests of a pull request.\n\n", len(tests), len(all), os.Getenv("RUN"))
	for _, j := range jobs {
		fmt.Fprintf(&md, "- %s %s: `make check VERSION=%s OFFLINE=0 SHARDS=%d", j.ArchLabel, j.Label, j.Version, j.Shards)
		if j.Arch != "x86_64" {
			fmt.Fprintf(&md, " ARCH=%s", j.Arch)
		}
		if j.DeviceMode != "" {
			fmt.Fprintf(&md, " DEVICE_MODE=%s", j.DeviceMode)
		}
		md.WriteString(" RUN='...'`\n")
	}
	fmt.Fprintf(&md, "\n<details><summary>The tests</summary>\n\n%s\n\n</details>\n", strings.Join(tests, "<br>"))

	_, _ = fmt.Fprintf(out, "%d of %d tests selected:\n%s\nmatrix=%s\n", len(tests), len(all), strings.Join(tests, "\n"), matrix)
	a := githubactions.New()
	if a.Getenv("GITHUB_STEP_SUMMARY") != "" {
		a.AddStepSummary(md.String())
	}
	if a.Getenv("GITHUB_OUTPUT") != "" {
		a.SetOutput("matrix", string(matrix))
	}
	return nil
}

// sourceTests reads the names of the acceptance tests from the source, which
// is much faster than building the test binary for its list. The check lists
// them from the binary again, and fails when it has none of them.
func sourceTests(dir string) ([]string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	if err != nil {
		return nil, err
	}
	var tests []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		for _, m := range reTestFunc.FindAllSubmatch(b, -1) {
			tests = append(tests, string(m[1]))
		}
	}
	if len(tests) == 0 {
		return nil, fmt.Errorf("no acceptance tests in %s", dir)
	}
	slices.Sort(tests)
	return tests, nil
}

// selectTests returns the tests that match run, as go test -run does it for
// whole tests.
func selectTests(all []string, run string) ([]string, error) {
	if run == "" {
		return nil, fmt.Errorf("RUN is empty: give a regular expression for the names of the tests")
	}
	if !reSelection.MatchString(run) {
		return nil, fmt.Errorf("invalid RUN %q: only letters, digits and _^$|()[]?:.*+\\- are allowed, at most 1000", run)
	}
	re, err := regexp.Compile(run)
	if err != nil {
		return nil, fmt.Errorf("invalid RUN: %w", err)
	}
	var tests []string
	for _, t := range all {
		if re.MatchString(t) {
			tests = append(tests, t)
		}
	}
	if len(tests) == 0 {
		return nil, fmt.Errorf("no acceptance test matches RUN=%q", run)
	}
	return tests, nil
}

// releaseTargets resolves a comma-separated list of channels and versions. A
// version that is there twice, as two channels often share one, is one target.
func releaseTargets(ctx context.Context, releases string) ([]checkTarget, error) {
	if strings.TrimSpace(releases) == "" {
		releases = defaultReleases
	}
	var targets []checkTarget
	for _, r := range strings.Split(releases, ",") {
		r = strings.TrimSpace(r)
		t := checkTarget{version: r}
		if slices.Contains(channels, r) {
			v, err := channelVersion(ctx, r)
			if err != nil {
				return nil, err
			}
			t = checkTarget{version: v, channels: []string{r}}
		} else if !channel.ValidVersion(r) {
			return nil, fmt.Errorf("invalid release %q: give channels (%s) or versions such as 7.25.3, separated by commas",
				r, strings.Join(channels, ", "))
		}
		i := slices.IndexFunc(targets, func(o checkTarget) bool { return o.version == t.version })
		if i < 0 {
			targets = append(targets, t)
			continue
		}
		for _, c := range t.channels {
			if !slices.Contains(targets[i].channels, c) {
				targets[i].channels = append(targets[i].channels, c)
			}
		}
	}
	return targets, nil
}

// selectedJobs makes one x86 job for each version, and an arm64 one only for
// tests of arm64 features (names ending in _arm64). A router with device-mode
// container takes one more boot, so it is only for tests with Container in
// their name, and for the common test of an app, whose name is generated.
func selectedJobs(targets []checkTarget, tests []string, times map[string]testTime) []selectedJob {
	var x86, arm64 []string
	deviceMode := ""
	for _, t := range tests {
		if strings.HasSuffix(t, "_arm64") {
			arm64 = append(arm64, t)
			continue
		}
		x86 = append(x86, t)
		if strings.Contains(t, "Container") || strings.HasPrefix(t, "TestAccAppTest_") {
			deviceMode = "container"
		}
	}
	var jobs []selectedJob
	for _, t := range targets {
		label := t.version
		if len(t.channels) > 0 {
			label = fmt.Sprintf("%s (%s)", t.label(), t.version)
		}
		if len(x86) > 0 {
			jobs = append(jobs, selectedJob{label, t.version, "x86_64", "x86", deviceMode, routersFor(x86, times), exactly(x86)})
		}
		if len(arm64) > 0 {
			jobs = append(jobs, selectedJob{label, t.version, "arm64", "arm64", "", 1, exactly(arm64)})
		}
	}
	return jobs
}

// exactly is the regular expression that matches these tests and no others.
func exactly(tests []string) string {
	return "^(" + strings.Join(quoteTests(tests), "|") + ")$"
}

// routersFor is how many routers the tests are worth, by their times. One
// without a time, as every new test, counts as an average one.
func routersFor(tests []string, times map[string]testTime) int {
	average := 0.0
	for _, t := range times {
		average += t.seconds / float64(len(times))
	}
	sum := 0.0
	for _, name := range tests {
		if t, ok := times[name]; ok {
			sum += t.seconds
		} else {
			sum += average
		}
	}
	return max(1, min(int(math.Ceil(sum/routerSeconds)), maxRouters, len(tests)))
}
