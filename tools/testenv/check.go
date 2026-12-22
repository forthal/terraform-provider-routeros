package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sethvargo/go-githubactions"
)

// cmdCheck runs the acceptance suite on fresh test routers. With CHANNEL or
// VERSION it tests that one version; otherwise the newest release of every
// channel, all at once (a version shared by two channels runs once). Each
// version gets SHARDS routers; the tests are split over them round-robin and
// the first shard also runs the smoke test. Support policy (TESTING.md):
// failures on long-term or stable fail the run, failures on testing or
// development are reported only.
//
// Settings: CHANNEL, VERSION, SHARDS (default 4 for one version, 2 each for
// all channels), RUN (test regex), SMOKE=1 (smoke test also with RUN), TESTACC_TIMEOUT (default 120m), OUT (log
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
	timeout := os.Getenv("TESTACC_TIMEOUT")
	if timeout == "" {
		timeout = "120m"
	}
	run := os.Getenv("RUN")
	// The smoke test runs with the whole suite, or with RUN when SMOKE=1.
	smoke := run == "" || os.Getenv("SMOKE") == "1"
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
	testBin := filepath.Join(logDir, "routeros.test")
	build := exec.CommandContext(ctx, "go", "test", "-c", "-o", testBin, "./routeros")
	build.Dir = root
	if b, err := build.CombinedOutput(); err != nil {
		return fmt.Errorf("go test -c: %v\n%s", err, b)
	}
	tests, err := listTests(ctx, root, testBin, run)
	if err != nil {
		return err
	}
	if len(tests) == 0 {
		return fmt.Errorf("no acceptance test matches RUN=%q", run)
	}

	firstBoot, err := firstBootTimeout(s, os.Getenv("BOOT_TIMEOUT"))
	if err != nil {
		return err
	}

	fmt.Fprintf(out, "Acceptance tests: %d on %d version(s), %d routers each, logs in %s\n",
		len(tests), len(targets), shards, logDir)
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
			r := runShards(ctx, root, self, s.name, t, tests, shards, dir, testBin, timeout, smoke, mustRun, firstBoot, out)
			results[i] = r
		}()
		time.Sleep(5 * time.Second) // stagger the downloads and boots
	}
	wg.Wait()
	reportRetries(githubactions.New(), targets, results)
	return printCheckSummary(out, targets, results)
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
// about the notices of up.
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
	}
	if retried && a.Getenv("GITHUB_OUTPUT") != "" {
		a.SetOutput("router_retried", "true")
	}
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
	cmd := exec.CommandContext(ctx, testBin, "-test.list", run)
	cmd.Dir = filepath.Join(root, "routeros")
	b, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("listing the tests: %v", err)
	}
	var tests []string
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "TestAcc") {
			tests = append(tests, line)
		}
	}
	return tests, nil
}

type checkResult struct {
	pass, fail, skip int
	failures         []string // top-level --- FAIL lines, with the reason below
	reasonLines      int      // lines of reasons in failures
	retried          []string // routers that needed a second start, and why
	notices          []string // of up (noticef), with the router's name
	smoke            string   // "", "OK" or "FAILED"
	elapsed          time.Duration
	err              error
}

func (r checkResult) failed() bool {
	return r.err != nil || r.fail > 0 || r.smoke == "FAILED"
}

// runShards runs the tests of one version on shards fresh routers. self is
// the testenv that starts and removes them.
func runShards(ctx context.Context, root, self, prefix string, t checkTarget, tests []string, shards int,
	dir, testBin, timeout string, smoke, mustRun bool, firstBoot time.Duration, out io.Writer) checkResult {
	start := time.Now()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return checkResult{err: err}
	}
	if err := removeShardLogs(dir); err != nil {
		return checkResult{err: err}
	}
	groups := make([][]string, shards)
	for i, name := range tests {
		groups[i%shards] = append(groups[i%shards], name)
	}
	if prefix == "" {
		prefix = "check"
	}
	prefix += "-" + strings.ReplaceAll(t.version, ".", "-")
	var wg sync.WaitGroup
	smokeResult := ""
	retried := make([]string, shards) // by shard: each goroutine has its own
	for i, group := range groups {
		if len(group) == 0 {
			continue
		}
		n := i + 1
		name := fmt.Sprintf("%s-%d", prefix, n)
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, why := runShard(ctx, root, self, t.version, name, group, testBin, timeout,
				filepath.Join(dir, fmt.Sprintf("shard-%d", n)), smoke && n == 1, filepath.Join(dir, "smoke"), firstBoot, out)
			if r != "" {
				smokeResult = r
			}
			retried[i] = why
			fmt.Fprintf(out, "%s shard %d: done\n", t.version, n)
		}()
		time.Sleep(2 * time.Second) // stagger the boots
	}
	wg.Wait()

	r := checkResult{smoke: smokeResult, elapsed: time.Since(start)}
	for _, why := range retried {
		if why != "" {
			r.retried = append(r.retried, why)
		}
	}
	readLogs(&r, dir, mustRun)
	if mustRun && r.fail == 0 && r.pass < len(tests) {
		r.fail++
		r.failures = append(r.failures, fmt.Sprintf("--- FAIL: %d of %d tests passed, and all have to (MUST_RUN)",
			r.pass, len(tests)))
	}
	return r
}

// reShardLog matches the files check writes for a shard: the output of its
// tests, and for each start of the router the logs of up, the console and
// the proxy.
var reShardLog = regexp.MustCompile(`^(shard-\d+)(?:\.start-\d+\.(up|console|proxy))?\.log$`)

// removeShardLogs removes the logs of an earlier run in dir: readLogs would
// count them again.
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

// readLogs adds the results and notices in the logs of a version's shards.
// It reads the lines as they are, and masks what it keeps: a masked line may
// not be a result any more.
func readLogs(r *checkResult, dir string, mustRun bool) {
	mask := checkMasker()
	files, _ := os.ReadDir(dir)
	for _, file := range files {
		m := reShardLog.FindStringSubmatch(file.Name())
		if m == nil || m[2] != "" && m[2] != "up" {
			continue
		}
		shard, upLog := m[1], m[2] == "up"
		f, err := os.Open(filepath.Join(dir, file.Name()))
		if err != nil {
			r.fail++
			r.failures = append(r.failures, fmt.Sprintf("--- FAIL: %v", err))
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		output := newTestOutput()
		var failLines []string
		for last := ""; sc.Scan(); {
			line := sc.Text()
			if upLog {
				if n, ok := strings.CutPrefix(line, noticePrefix); ok {
					r.notices = append(r.notices, shard+": "+mask.text(n))
				}
				continue
			}
			line = output.add(line)
			switch {
			case strings.HasPrefix(line, "--- PASS"):
				r.pass++
			case strings.HasPrefix(line, "--- SKIP") && mustRun:
				r.fail++ // go test prints the reason on the line before
				r.failures = append(r.failures, mask.text(fmt.Sprintf("--- FAIL%s was skipped, but has to run: %s",
					strings.TrimPrefix(line, "--- SKIP"), strings.TrimSpace(last))))
			case strings.HasPrefix(line, "--- SKIP"):
				r.skip++
			case strings.HasPrefix(line, "--- FAIL"):
				r.fail++
				failLines = append(failLines, line)
			}
			last = line
		}
		f.Close()
		for _, l := range failLines {
			r.failures = append(r.failures, r.withReason(mask, l, output.reason(l), shard+".log"))
		}
		if err := sc.Err(); err != nil { // the rest was not read
			r.fail++
			r.failures = append(r.failures, fmt.Sprintf("--- FAIL: %s: %v", file.Name(), err))
		}
	}
}

// runShard starts router name, runs the tests in it, optionally the smoke
// test, and removes the router. Results go to base+".log"; failures that
// stop the tests from running are written there as --- FAIL lines. It
// returns the smoke test result ("" when it did not run) and why the router
// needed a second start ("" when it did not).
func runShard(ctx context.Context, root, self, version, name string, tests []string,
	testBin, timeout, base string, smoke bool, smokeDir string, firstBoot time.Duration,
	out io.Writer) (smokeResult, retried string) {
	logPath := base + ".log"
	fail := func(format string, a ...any) {
		_ = os.WriteFile(logPath, []byte("--- FAIL: "+fmt.Sprintf(format, a...)+"\n"), 0o644)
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
		fail("router %s: %v", name, err)
		return "", ""
	}
	s.name = name
	in, err := getInstance(s)
	if err != nil {
		fail("router %s: %v", name, err)
		return "", ""
	}
	retried, err = startRouter(ctx, self, in, routerEnvVars, base, firstBoot, down, out)
	if err != nil {
		fail("%v", err)
		return "", retried
	}
	renv, err := routerEnv(s)
	if err != nil {
		fail("router %s: %v", name, err)
		return "", retried
	}

	strict := "1"
	if v, ok := os.LookupEnv("ROS_STRICT_SCHEMA"); ok {
		strict = v
	}
	logFile, err := os.Create(logPath)
	if err != nil {
		fail("router %s: %v", name, err)
		return "", retried
	}
	cmd := exec.CommandContext(ctx, testBin, "-test.v", "-test.count=1", "-test.timeout", timeout,
		"-test.run", "^("+strings.Join(quoteTests(tests), "|")+")$")
	cmd.Dir = filepath.Join(root, "routeros")
	cmd.Env = append(append(os.Environ(), renv...), "TF_ACC=1", "ROS_STRICT_SCHEMA="+strict)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	err = cmd.Run()
	logFile.Close()
	// A timeout or crash ends the run without a final FAIL line, and the
	// tests that did not run report nothing: count it as a failure. So is one
	// that says it failed and has no FAIL line that readLogs counts.
	var exit *exec.ExitError
	if errors.As(err, &exit) && !hasLine(logPath, "FAIL") {
		appendLine(logPath, fmt.Sprintf("--- FAIL: %s: test binary exited with status %d (timeout or crash)",
			name, exit.ExitCode()))
	} else if exit != nil && countFails(logPath) == 0 {
		appendLine(logPath, fmt.Sprintf("--- FAIL: %s: test binary exited with status %d, but no test has a FAIL line",
			name, exit.ExitCode()))
	} else if err != nil && exit == nil {
		appendLine(logPath, fmt.Sprintf("--- FAIL: %s: %v", name, err))
	}

	if !smoke {
		return "", retried
	}
	f, err := os.Create(filepath.Join(filepath.Dir(base), "smoke.log"))
	if err != nil {
		return "FAILED", retried
	}
	defer f.Close()
	if err := runSmoke(ctx, root, renv, smokeDir, f); err != nil {
		fmt.Fprintf(f, "smoke: %v\n", err)
		return "FAILED", retried
	}
	return "OK", retried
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

func hasLine(path, want string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		if line == want {
			return true
		}
	}
	return false
}

// countFails returns how many failures readLogs finds in a log.
func countFails(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n := 0
	output := newTestOutput()
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(output.add(line), "--- FAIL") {
			n++
		}
	}
	return n
}

// appendLine adds a line to a file, on its own also when the last one there
// has no newline.
func appendLine(path, line string) {
	if b, err := os.ReadFile(path); err == nil && len(b) > 0 && b[len(b)-1] != '\n' {
		line = "\n" + line
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, line)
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
		if !r.failed() {
			continue
		}
		fmt.Fprintf(out, "\n== %s (%s)\n", t.version, t.label())
		for _, f := range r.failures {
			fmt.Fprintln(out, f)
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
