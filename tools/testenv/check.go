package main

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sethvargo/go-githubactions"
)

// cmdCheck runs the acceptance suite on fresh test routers. With CHANNEL or
// VERSION it tests that one version; otherwise the newest release of every
// channel, all at once (a version shared by two channels runs once). Each
// version gets SHARDS routers; the tests are split over them by the time they
// took in CI (split.go), and the first shard also runs the smoke test. Support
// policy (TESTING.md): failures on long-term or stable fail the run, failures
// on testing or development are reported only.
//
// Settings: CHANNEL, VERSION, SHARDS (default 4 for one version, 2 each for
// all channels), PART (1/2 and 2/2: each runs one half of the tests, on SHARDS
// routers of its own; the smoke test is in the first), RUN (test regex), SMOKE=1 (smoke test also with RUN), TESTACC_TIMEOUT (default 120m), OUT (log
// directory, default a new temporary one), ROS_STRICT_SCHEMA (default 1),
// NAME (prefix of the router names, default check), and ARCH, ACCEL,
// PACKAGES, BOOT_TIMEOUT as for up.
//
// A router that does not start is started once more from a clean disk. The
// summary, and in Actions a warning and the output router_retried, say so; a
// router that does not start twice is a failure. So do the notices of up
// (noticef): what it had to work around, or could not do.
//
// MUST_RUN=1 makes a skipped test a failure, for a selection that is there to
// run (make check-container). Without it a skip is fine: some tests need
// hardware, another architecture or a device-mode.
func cmdCheck(ctx context.Context, s *settings, out io.Writer) error {
	root, err := repoRoot()
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	targets, err := checkTargets(ctx, s)
	if err != nil {
		return err
	}
	shards := 4
	if len(targets) > 1 {
		shards = 2
	}
	if v := os.Getenv("SHARDS"); v != "" {
		if shards, err = strconv.Atoi(v); err != nil || shards < 1 {
			return fmt.Errorf("invalid SHARDS %q", v)
		}
	}
	// planCheck reads it again; a wrong one does not wait for the build.
	if _, err := parsePart(os.Getenv("PART")); err != nil {
		return err
	}
	times, err := parseTimes(timesFile)
	if err != nil {
		return err
	}
	now := currentTimes(times, os.Getenv)
	timeout := os.Getenv("TESTACC_TIMEOUT")
	if timeout == "" {
		timeout = "120m"
	}
	run := os.Getenv("RUN")
	mustRun := os.Getenv("MUST_RUN") == "1"
	logDir := os.Getenv("OUT")
	if logDir == "" {
		if logDir, err = os.MkdirTemp("", "check."); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return err
	}

	// One test binary for every version and shard.
	testBin, tests, err := buildTests(ctx, root, logDir, run)
	if err != nil {
		return err
	}
	plan, err := planCheck(tests, now, shards, os.Getenv)
	if err != nil {
		return err
	}

	firstBoot, err := firstBootTimeout(s, os.Getenv("BOOT_TIMEOUT"))
	if err != nil {
		return err
	}

	which := ""
	if plan.part.of > 1 {
		which = fmt.Sprintf(" (part %d/%d of %d)", plan.part.n, plan.part.of, len(tests))
	}
	_, _ = fmt.Fprintf(out, "Acceptance tests: %d%s on %d version(s), %d routers each, logs in %s\n",
		plan.tests, which, len(targets), shards, logDir)
	if unknown := withoutTime(tests, now); len(unknown) > 0 {
		_, _ = fmt.Fprintf(out, "No time in %s: %d of %d tests, which count as average ones\n", timesPath, len(unknown), len(tests))
		if os.Getenv("GITHUB_ACTIONS") == "true" && plan.timesOutdated(run, len(unknown), len(tests)) {
			githubactions.New().Noticef("%d of %d tests have no time in %s, so the routers may end far apart: update it (TESTING.md, \"Times of the tests\")",
				len(unknown), len(tests), timesPath)
		}
	}
	results := make([]checkResult, len(targets))
	var wg sync.WaitGroup
	for i, t := range targets {
		dir := logDir
		if len(targets) > 1 {
			dir = filepath.Join(logDir, t.version)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := runShards(ctx, root, self, s.name, t, plan.groups, dir, testBin, timeout, plan.smoke, mustRun, firstBoot, out)
			r.plan = plan
			results[i] = r
		}()
		time.Sleep(5 * time.Second) // stagger the downloads and boots
	}
	wg.Wait()
	reportRetries(githubactions.New(), targets, results)
	if os.Getenv("GITHUB_ACTIONS") == "true" {
		for i, t := range targets {
			_, _ = fmt.Fprintf(out, "::group::Time of each test on RouterOS %s\n", t.version)
			printTimes(out, now, results[i].took)
			_, _ = fmt.Fprintln(out, "::endgroup::")
		}
	}
	return printCheckSummary(out, targets, results)
}

// timesOutdated reports whether a run has to say that times.txt lacks unknown of
// all tests. A few new ones are fine. Only the first part of a full run says it,
// so once a version, and not one with a RUN.
func (p checkPlan) timesOutdated(run string, unknown, all int) bool {
	return p.smoke && run == "" && unknown > all/10
}

// kvmFirstBoot is how long the first start of a router may take to answer
// under KVM: a healthy one needs about 26 s, and waiting 300 s did not help the ones that
// failed in CI (ADR-0001, decision 5).
const kvmFirstBoot = 90 * time.Second

// firstBootTimeout is the BOOT_TIMEOUT of a router's first start, 0 for the
// default: shorter under KVM only, and never with a BOOT_TIMEOUT given.
func firstBootTimeout(s *settings, given string) (time.Duration, error) {
	arch, err := normArch(s.arch)
	if err != nil {
		return 0, err
	}
	accel, err := pickAccel(s.accel, arch)
	if err != nil || accel != "kvm" || given != "" {
		return 0, err
	}
	return kvmFirstBoot, nil
}

// reportRetries tells Actions about routers that needed a second start (a
// warning on the run, and an output for the step that uploads the logs) and
// about the notices of up. Of the tests that RUN chose it says which were
// skipped.
func reportRetries(a *githubactions.Action, targets []checkTarget, results []checkResult) {
	if a.Getenv("GITHUB_ACTIONS") != "true" {
		return
	}
	retried := false
	for i, r := range results {
		for _, why := range r.retried {
			retried = true
			a.Warningf("RouterOS %s: %s", targets[i].version, why)
		}
		for _, n := range r.notices {
			a.Noticef("RouterOS %s: %s", targets[i].version, n)
		}
		if r.untested() {
			a.Warningf("RouterOS %s: nothing was tested, all %d selected tests were skipped: %s",
				targets[i].version, r.plan.tests, strings.Join(firstOf(r.skipped, 5), "; "))
		} else if r.plan.chosen && len(r.skipped) > 0 {
			a.Noticef("RouterOS %s: some of the selected tests were skipped: %s",
				targets[i].version, strings.Join(firstOf(r.skipped, 5), "; "))
		}
	}
	if retried && a.Getenv("GITHUB_OUTPUT") != "" {
		a.SetOutput("router_retried", "true")
	}
}

// firstOf returns the first n lines, and says how many more there are.
func firstOf(lines []string, n int) []string {
	if len(lines) <= n {
		return lines
	}
	return append(slices.Clone(lines[:n]), fmt.Sprintf("and %d more", len(lines)-n))
}

// checkTarget is one RouterOS version and the channels it stands for.
type checkTarget struct {
	version  string
	channels []string
}

// required reports whether failures on this version fail the run.
func (t checkTarget) required() bool {
	for _, c := range t.channels {
		if c == "long-term" || c == "stable" {
			return true
		}
	}
	return len(t.channels) == 0 // a pinned VERSION
}

func (t checkTarget) label() string {
	if len(t.channels) == 0 {
		return "VERSION"
	}
	return strings.Join(t.channels, ",")
}

func checkTargets(ctx context.Context, s *settings) ([]checkTarget, error) {
	if s.version != "" || s.channel != "" {
		v, _, err := resolveVersion(ctx, s)
		if err != nil {
			return nil, err
		}
		t := checkTarget{version: v}
		if s.version == "" {
			t.channels = []string{s.channel}
		}
		return []checkTarget{t}, nil
	}
	var targets []checkTarget
	for _, ch := range channels {
		v, err := channelVersion(ctx, ch)
		if err != nil {
			return nil, err
		}
		found := false
		for i := range targets {
			if targets[i].version == v {
				targets[i].channels = append(targets[i].channels, ch)
				found = true
			}
		}
		if !found {
			targets = append(targets, checkTarget{version: v, channels: []string{ch}})
		}
	}
	return targets, nil
}

// listTests returns the acceptance tests (TestAcc*) matching run.
func listTests(ctx context.Context, root, testBin, run string) ([]string, error) {
	if run == "" {
		run = "^TestAcc"
	}
	return listMatching(ctx, root, testBin, run, reAccTest)
}

var reAccTest = regexp.MustCompile(`^TestAcc`)

// listMatching returns what of the test binary matches run, of the names in keep.
func listMatching(ctx context.Context, root, testBin, run string, keep *regexp.Regexp) ([]string, error) {
	cmd := exec.CommandContext(ctx, testBin, "-test.list", run)
	cmd.Dir = filepath.Join(root, "routeros")
	b, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("listing the tests: %v", err)
	}
	var tests []string
	for _, line := range strings.Split(string(b), "\n") {
		if keep.MatchString(line) {
			tests = append(tests, line)
		}
	}
	return tests, nil
}

type checkResult struct {
	plan             checkPlan // what had to run
	pass, fail, skip int
	skipped          []string           // tests and subtests that were skipped, and why
	hollow           int                // tests in pass of which every subtest was skipped
	failures         []string           // top-level --- FAIL lines, with the reason below
	reasonLines      int                // lines of reasons in failures
	retried          []string           // routers that needed a second start, and why
	notices          []string           // of up (noticef), with the router's name
	smoke            string             // "", "OK" or "FAILED"
	took             map[string]float64 // seconds of each test that passed or was skipped, and of the smoke test
	elapsed          time.Duration
	err              error
}

func (r checkResult) failed() bool {
	return r.err != nil || r.fail > 0 || r.smoke == "FAILED" || r.lost() != ""
}

// untested reports whether every selected test was skipped, or all its
// subtests were, so that a green check says nothing about them.
func (r checkResult) untested() bool {
	return r.plan.chosen && !r.failed() && r.pass == r.hollow && len(r.skipped) > 0
}

// lost says what of the plan was lost on the way, "" when each test, and the
// smoke test, has its result. A failure explains missing results itself: a
// router that does not start is one failure, however many tests it had.
func (r checkResult) lost() string {
	if r.err != nil || r.fail > 0 {
		return ""
	}
	if n := r.pass + r.skip; n != r.plan.tests {
		return fmt.Sprintf("%d results for %d tests", n, r.plan.tests)
	}
	if r.plan.smoke && r.smoke == "" {
		return "the smoke test did not run"
	}
	return ""
}

// runShards runs the tests of one version, each group on a fresh router. self
// is the testenv that starts and removes them.
func runShards(ctx context.Context, root, self, prefix string, t checkTarget, groups []testGroup,
	dir, testBin, timeout string, smoke, mustRun bool, firstBoot time.Duration, out io.Writer) checkResult {
	start := time.Now()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return checkResult{err: err}
	}
	if err := removeShardLogs(dir); err != nil {
		return checkResult{err: err}
	}
	if prefix == "" {
		prefix = "check"
	}
	prefix += "-" + strings.ReplaceAll(t.version, ".", "-")
	var wg sync.WaitGroup
	runs := make([]shardRun, len(groups)) // each goroutine has its own
	for i, group := range groups {
		if len(group.tests) == 0 && (!smoke || i > 0) {
			continue // shardResults fails for any other group without a run
		}
		n := i + 1
		name := fmt.Sprintf("%s-%d", prefix, n)
		wg.Add(1)
		go func() {
			defer wg.Done()
			start := time.Now()
			runs[i] = runShard(ctx, root, self, t.version, name, group.tests, testBin, timeout,
				filepath.Join(dir, fmt.Sprintf("shard-%d", n)), smoke && n == 1, filepath.Join(dir, "smoke"), firstBoot, out)
			_, _ = fmt.Fprintf(out, "%s shard %d: done, %d tests in %s with the start of the router (expected %s without)\n",
				t.version, n, len(group.tests), time.Since(start).Round(time.Second),
				time.Duration(group.seconds*float64(time.Second)).Round(time.Second))
		}()
		if n < len(groups) {
			time.Sleep(2 * time.Second) // stagger the boots
		}
	}
	wg.Wait()

	r := shardResults(dir, groups, runs, smoke, mustRun)
	r.elapsed = time.Since(start)
	return r
}

// shardResults adds up the runs of the groups. A group that had something to
// run and has no run is a failure.
func shardResults(dir string, groups []testGroup, runs []shardRun, smoke, mustRun bool) checkResult {
	r := checkResult{took: map[string]float64{}}
	tests := 0
	for i, run := range runs {
		tests += len(groups[i].tests)
		if run.name == "" {
			if len(groups[i].tests) > 0 || smoke && i == 0 {
				r.fail++
				r.failures = append(r.failures, fmt.Sprintf("--- FAIL: shard %d did not run its %d tests", i+1, len(groups[i].tests)))
			}
			continue
		}
		if run.smoke != "" {
			r.smoke = run.smoke
		}
		if run.smoke == "OK" {
			r.took[smokeTest] = run.smokeTook.Seconds()
		}
		if run.retried != "" {
			r.retried = append(r.retried, run.retried)
		}
		readShard(&r, dir, fmt.Sprintf("shard-%d", i+1), run, mustRun)
	}
	readNotices(&r, dir)
	if mustRun && r.fail == 0 && r.pass < tests {
		r.fail++
		r.failures = append(r.failures, fmt.Sprintf("--- FAIL: %d of %d tests passed, and all have to (MUST_RUN)",
			r.pass, tests))
	}
	return r
}

// reShardLog matches the files check writes for a shard: the output of its
// tests, and for each start of the router the logs of up, the console and
// the proxy.
var reShardLog = regexp.MustCompile(`^(shard-\d+)(?:\.start-\d+\.(up|console|proxy))?\.log$`)

// removeShardLogs removes the logs of an earlier run in dir.
func removeShardLogs(dir string) error {
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, f := range files {
		if reShardLog.MatchString(f.Name()) {
			if err := os.Remove(filepath.Join(dir, f.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// shardRun is how the run of a shard went, as far as check itself knows.
// The logs have the details, but the disk may be full.
type shardRun struct {
	name    string   // of the router
	tests   []string // that had to run
	broken  string   // why they did not run, "" when they did
	exit    string   // how the test binary failed, "" when it did not
	smoke   string   // result of the smoke test, "" when it did not run
	retried string   // why the router needed a second start

	smokeTook time.Duration
}

// readShard adds the results of a shard from its log. Whatever the log has,
// or if it has nothing, the shard only counts as good when the test binary
// did not fail, ended with PASS, and had a result for each test.
//
// It reads the lines as they are, and masks what it keeps: a masked line may
// not be a result any more.
func readShard(r *checkResult, dir, shard string, run shardRun, mustRun bool) {
	mask := checkMasker()
	output := newTestOutput(run.tests)
	fail := func(failLine string) {
		r.fail++
		r.failures = append(r.failures, r.withReason(mask, failLine, output.reason(failLine), shard+".log"))
	}
	if run.broken != "" {
		fail("--- FAIL: " + run.broken)
		return
	}
	var failLines []string
	results := map[string]string{} // PASS, FAIL or SKIP of each subtest, and PASS of tests
	end := map[string]bool{}       // has the PASS or FAIL after the last test
	readErr := eachLine(filepath.Join(dir, shard+".log"), func(line, last string) string {
		line = output.add(line)
		m := reTestResult.FindStringSubmatch(line)
		switch {
		case m == nil || m[1] != "":
			if m != nil {
				results[m[3]] = m[2]
			}
			for _, e := range []string{"PASS", "FAIL"} {
				if strings.HasSuffix(line, e) {
					end[e] = true
				}
			}
			return line
		}
		if s, err := strconv.ParseFloat(m[4], 64); err == nil && m[2] != "FAIL" && r.took != nil {
			r.took[m[3]] = s
		}
		switch {
		case m[2] == "PASS":
			r.pass++
			results[m[3]] = m[2]
		case m[2] == "SKIP" && mustRun:
			r.fail++ // go test prints the reason on the line before
			r.failures = append(r.failures, mask.text(fmt.Sprintf("--- FAIL%s was skipped, but has to run: %s",
				strings.TrimPrefix(line, "--- SKIP"), strings.TrimSpace(last))))
		case m[2] == "SKIP":
			r.skip++
			r.skipped = append(r.skipped, mask.text(m[3]+": "+strings.TrimSpace(last)))
		default:
			failLines = append(failLines, line)
		}
		clear(end)
		return line
	})
	for _, l := range failLines {
		fail(l)
	}
	r.addSkippedSubtests(mask, results, output.last)

	if limit, running := output.timedOut(); limit != "" && len(output.missing) > 0 {
		failLine := fmt.Sprintf("--- FAIL: %s: the tests reached the time limit of %s (TESTACC_TIMEOUT); %d of %d have no result",
			run.name, limit, len(output.missing), len(run.tests))
		if readErr != nil {
			failLine += "; " + readErr.Error()
		}
		r.fail++
		r.failures = append(r.failures, r.withReason(mask, failLine, output.timeoutReason(running, shard+".log"), shard+".log"))
		return
	}
	var why []string
	if run.exit != "" && !end["FAIL"] {
		why = append(why, run.exit+" before the end of the tests")
	} else if run.exit != "" && len(failLines) == 0 {
		why = append(why, run.exit+", but no test has a FAIL line")
	} else if run.exit == "" && !end["PASS"] {
		why = append(why, "test binary ended without PASS")
	}
	if readErr != nil {
		why = append(why, readErr.Error())
	}
	if missing := output.missing; len(missing) > 0 {
		names := slices.Sorted(maps.Keys(missing))
		if len(names) > 5 {
			names = append(names[:5], "...")
		}
		why = append(why, fmt.Sprintf("%d of %d tests have no result: %s", len(missing), len(run.tests), strings.Join(names, ", ")))
	}
	if len(why) > 0 {
		fail("--- FAIL: " + run.name + ": " + strings.Join(why, "; "))
	}
}

// addSkippedSubtests lists the subtests that were skipped, by the result of
// each, with the last line each one printed, and counts the tests that have no
// others: go test reports such a test as passed.
func (r *checkResult) addSkippedSubtests(mask *masker, results, last map[string]string) {
	skips, others := map[string]bool{}, map[string]bool{} // by test
	names := slices.Sorted(maps.Keys(results))
	for _, name := range names {
		if slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, name+"/") }) {
			continue // its own subtests say what ran
		}
		top, _, _ := strings.Cut(name, "/")
		if results[name] != "SKIP" {
			others[top] = true
			continue
		}
		skips[top] = true
		r.skipped = append(r.skipped, mask.text(name+": "+strings.TrimSpace(last[name])))
	}
	for top := range skips {
		if !others[top] && results[top] == "PASS" {
			r.hollow++
		}
	}
}

// readNotices adds the notices in the logs of up.
func readNotices(r *checkResult, dir string) {
	mask := checkMasker()
	files, _ := os.ReadDir(dir)
	for _, file := range files {
		m := reShardLog.FindStringSubmatch(file.Name())
		if m == nil || m[2] != "up" {
			continue
		}
		_ = eachLine(filepath.Join(dir, file.Name()), func(line, _ string) string {
			if n, ok := strings.CutPrefix(line, noticePrefix); ok {
				r.notices = append(r.notices, m[1]+": "+mask.text(n))
			}
			return line
		})
	}
}

// eachLine calls f with each line of a file and what f returned for the one
// before.
func eachLine(path string, f func(line, last string) string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	sc := bufio.NewScanner(file)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for last := ""; sc.Scan(); {
		last = f(sc.Text(), last)
	}
	if err := sc.Err(); err != nil { // the rest was not read
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return nil
}

// runShard starts router name, runs the tests in it, optionally the smoke
// test, and removes the router. The output of the tests goes to base+".log".
func runShard(ctx context.Context, root, self, version, name string, tests []string,
	testBin, timeout, base string, smoke bool, smokeDir string, firstBoot time.Duration,
	out io.Writer) shardRun {
	run := shardRun{name: name, tests: tests}
	broken := func(err error) shardRun {
		run.broken = fmt.Sprintf("router %s: %v", name, err)
		return run
	}
	routerEnvVars := []string{"NAME=" + name, "VERSION=" + version, "CHANNEL="}
	down := func() {
		cmd := exec.Command(self, "down")
		cmd.Env = append(os.Environ(), routerEnvVars...)
		_ = cmd.Run()
	}
	defer down()

	s, err := loadSettings()
	if err != nil {
		return broken(err)
	}
	s.name = name
	in, err := getInstance(s)
	if err != nil {
		return broken(err)
	}
	run.retried, err = startRouter(ctx, self, in, routerEnvVars, base, firstBoot, down, out)
	if err != nil {
		run.broken = err.Error()
		return run
	}
	renv, err := routerEnv(s)
	if err != nil {
		return broken(err)
	}

	strict := "1"
	if v, ok := os.LookupEnv("ROS_STRICT_SCHEMA"); ok {
		strict = v
	}
	logFile, err := os.Create(base + ".log")
	if err != nil {
		return broken(err)
	}
	// GOGC: the provider and Terraform read the schema of every resource with each
	// command, and nearly a third of the CPU time went to the garbage collector. The four
	// routers and their tests share four CPUs in CI, and there is memory to spare.
	// paniconexit0, as go test sets it: an os.Exit(0) in a test is a panic.
	cmd := exec.CommandContext(ctx, testBin, "-test.v", "-test.count=1", "-test.paniconexit0", "-test.timeout", timeout,
		"-test.run", "^("+strings.Join(quoteTests(tests), "|")+")$")
	cmd.Dir = filepath.Join(root, "routeros")
	cmd.Env = append(append(os.Environ(), renv...), "TF_ACC=1", "ROS_STRICT_SCHEMA="+strict,
		"GOGC="+cmp.Or(os.Getenv("GOGC"), "400"))
	cmd.Stdout, cmd.Stderr = logFile, logFile
	err = cmd.Run()
	logFile.Close()
	var exit *exec.ExitError
	if err != nil && ctx.Err() != nil {
		run.exit = fmt.Sprintf("test binary stopped (%v)", ctx.Err())
	} else if errors.As(err, &exit) {
		run.exit = fmt.Sprintf("test binary failed (%v)", exit) // status or signal
	} else if err != nil {
		return broken(err)
	}

	if !smoke {
		return run
	}
	run.smoke = "FAILED"
	f, err := os.Create(filepath.Join(filepath.Dir(base), "smoke.log"))
	if err != nil {
		return run
	}
	defer f.Close()
	start := time.Now()
	if err := runSmoke(ctx, root, renv, smokeDir, f); err != nil {
		fmt.Fprintf(f, "smoke: %v\n", err)
		return run
	}
	run.smoke, run.smokeTook = "OK", time.Since(start)
	return run
}

// startRouter runs "up" for a router and, when it fails, once more from a
// clean disk. Each start logs to base.start-<n>.up.log. After a failed one
// the end of that log goes to out, and the router's console.log and proxy.log
// are kept next to it. retried is what went wrong when a second start was
// needed, also if that one failed too.
func startRouter(ctx context.Context, self string, in instance, env []string, base string,
	firstBoot time.Duration, down func(), out io.Writer) (retried string, err error) {
	const starts = 2
	for n := 1; ; n++ {
		logBase := fmt.Sprintf("%s.start-%d", base, n)
		upLog, err := os.Create(logBase + ".up.log")
		if err != nil {
			return retried, fmt.Errorf("router %s: %w", in.name, err)
		}
		up := exec.CommandContext(ctx, self, "up")
		up.Env = append(os.Environ(), env...)
		if n == 1 && firstBoot > 0 {
			up.Env = append(up.Env, fmt.Sprintf("BOOT_TIMEOUT=%d", int(firstBoot.Seconds())))
		}
		up.Stdout, up.Stderr = upLog, upLog
		err = up.Run()
		upLog.Close()
		if err == nil {
			return retried, nil
		}
		if ctx.Err() != nil {
			return retried, fmt.Errorf("router %s: %w", in.name, ctx.Err())
		}
		for _, f := range []string{"console.log", "proxy.log"} {
			if b, err := os.ReadFile(in.path(f)); err == nil {
				_ = os.WriteFile(logBase+"."+f, b, 0o644)
			}
		}
		b, _ := os.ReadFile(logBase + ".up.log")
		upText := checkMasker().text(string(b))
		why := strings.TrimPrefix(lastLines(upText, 1), "testenv: error: ")
		if why == "" {
			why = err.Error()
		}
		// One write, so that the shards do not mix their lines.
		fmt.Fprintf(out, "\n== router %s did not start (start %d of %d): %s\n%s\n== end of %s\n\n",
			in.name, n, starts, why, lastLines(upText, 120), logBase+".up.log")
		if n == starts {
			return retried, fmt.Errorf("router %s did not start (%d starts): %s, see %s",
				in.name, starts, why, logBase+".up.log")
		}
		retried = fmt.Sprintf("router %s needed a second start: %s", in.name, why)
		down()
	}
}

func quoteTests(tests []string) []string {
	q := make([]string, len(tests))
	for i, t := range tests {
		q[i] = regexp.QuoteMeta(t)
	}
	return q
}

// printCheckSummary prints one line per version and the failing tests, and
// returns an error when a required version failed.
func printCheckSummary(out io.Writer, targets []checkTarget, results []checkResult) error {
	fmt.Fprintf(out, "\n%-22s %-10s %-16s %s\n", "CHANNEL", "VERSION", "STATUS", "TESTS")
	failed := false
	for i, t := range targets {
		r := results[i]
		mark := "ok"
		if r.failed() {
			if t.required() {
				mark, failed = "FAIL", true
			} else {
				mark = "fail (allowed)"
			}
		} else if r.untested() {
			mark = "nothing tested"
		}
		tests := fmt.Sprintf("%d passed, %d failed, %d skipped in %s", r.pass, r.fail, r.skip,
			r.elapsed.Round(time.Second))
		if r.err != nil {
			tests = r.err.Error()
		}
		if r.smoke != "" {
			tests += "; smoke test: " + r.smoke
		}
		if len(r.retried) > 0 {
			tests += fmt.Sprintf("; %d router(s) needed a second start", len(r.retried))
		}
		fmt.Fprintf(out, "%-22s %-10s %-16s %s\n", t.label(), t.version, mark, tests)
	}
	for i, t := range targets {
		r := results[i]
		if len(r.retried) > 0 {
			fmt.Fprintf(out, "\n== second starts of %s (%s)\n%s\n", t.version, t.label(), strings.Join(r.retried, "\n"))
		}
		if len(r.notices) > 0 {
			fmt.Fprintf(out, "\n== notices of %s (%s)\n%s\n", t.version, t.label(), strings.Join(r.notices, "\n"))
		}
		if r.plan.chosen && len(r.skipped) > 0 {
			_, _ = fmt.Fprintf(out, "\n== skipped tests of %s (%s)\n%s\n", t.version, t.label(), strings.Join(r.skipped, "\n"))
		}
		if !r.failed() {
			continue
		}
		fmt.Fprintf(out, "\n== %s (%s)\n", t.version, t.label())
		for _, f := range r.failures {
			fmt.Fprintln(out, f)
		}
		if lost := r.lost(); lost != "" {
			_, _ = fmt.Fprintln(out, "--- FAIL: "+lost)
		}
		if r.smoke == "FAILED" {
			fmt.Fprintln(out, "smoke test failed, see smoke.log")
		}
	}
	if failed {
		return errors.New("acceptance tests failed on a supported version")
	}
	return nil
}
