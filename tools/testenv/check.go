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
// PACKAGES as for up.
func cmdCheck(ctx context.Context, s *settings, out io.Writer) error {
	root, err := repoRoot()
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
			r := runShards(ctx, root, s.name, t, tests, shards, dir, testBin, timeout, smoke, out)
			results[i] = r
		}()
		time.Sleep(5 * time.Second) // stagger the downloads and boots
	}
	wg.Wait()
	return printCheckSummary(out, targets, results)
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
	failures         []string // top-level --- FAIL lines
	smoke            string   // "", "OK" or "FAILED"
	elapsed          time.Duration
	err              error
}

func (r checkResult) failed() bool {
	return r.err != nil || r.fail > 0 || r.smoke == "FAILED"
}

// runShards runs the tests of one version on shards fresh routers.
func runShards(ctx context.Context, root, prefix string, t checkTarget, tests []string, shards int,
	dir, testBin, timeout string, smoke bool, out io.Writer) checkResult {
	start := time.Now()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return checkResult{err: err}
	}
	self, err := os.Executable()
	if err != nil {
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
	for i, group := range groups {
		if len(group) == 0 {
			continue
		}
		n := i + 1
		name := fmt.Sprintf("%s-%d", prefix, n)
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := runShard(ctx, root, self, t.version, name, group, testBin, timeout,
				filepath.Join(dir, fmt.Sprintf("shard-%d", n)), smoke && n == 1, filepath.Join(dir, "smoke"))
			if r != "" {
				smokeResult = r
			}
			fmt.Fprintf(out, "%s shard %d: done\n", t.version, n)
		}()
		time.Sleep(2 * time.Second) // stagger the boots
	}
	wg.Wait()

	r := checkResult{smoke: smokeResult, elapsed: time.Since(start)}
	logs, _ := filepath.Glob(filepath.Join(dir, "shard-*.log"))
	for _, l := range logs {
		f, err := os.Open(l)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			line := sc.Text()
			switch {
			case strings.HasPrefix(line, "--- PASS"):
				r.pass++
			case strings.HasPrefix(line, "--- SKIP"):
				r.skip++
			case strings.HasPrefix(line, "--- FAIL"):
				r.fail++
				r.failures = append(r.failures, line)
			}
		}
		f.Close()
	}
	return r
}

// runShard starts router name, runs the tests in it, optionally the smoke
// test, and removes the router. Results go to base+".log"; failures that
// stop the tests from running are written there as --- FAIL lines. It
// returns the smoke test result ("" when it did not run).
func runShard(ctx context.Context, root, self, version, name string, tests []string,
	testBin, timeout, base string, smoke bool, smokeDir string) string {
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

	upLog, err := os.Create(base + ".up.log")
	if err != nil {
		fail("router %s: %v", name, err)
		return ""
	}
	up := exec.CommandContext(ctx, self, "up")
	up.Env = append(os.Environ(), routerEnvVars...)
	up.Stdout, up.Stderr = upLog, upLog
	err = up.Run()
	upLog.Close()
	if err != nil {
		fail("router %s did not start, see %s", name, base+".up.log")
		return ""
	}
	s, err := loadSettings()
	if err != nil {
		fail("router %s: %v", name, err)
		return ""
	}
	s.name = name
	renv, err := routerEnv(s)
	if err != nil {
		fail("router %s: %v", name, err)
		return ""
	}

	strict := "1"
	if v, ok := os.LookupEnv("ROS_STRICT_SCHEMA"); ok {
		strict = v
	}
	logFile, err := os.Create(logPath)
	if err != nil {
		fail("router %s: %v", name, err)
		return ""
	}
	cmd := exec.CommandContext(ctx, testBin, "-test.v", "-test.count=1", "-test.timeout", timeout,
		"-test.run", "^("+strings.Join(quoteTests(tests), "|")+")$")
	cmd.Dir = filepath.Join(root, "routeros")
	cmd.Env = append(append(os.Environ(), renv...), "TF_ACC=1", "ROS_STRICT_SCHEMA="+strict)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	err = cmd.Run()
	logFile.Close()
	// A timeout or crash ends the run without a final FAIL line, and the
	// tests that did not run report nothing: count it as a failure.
	var exit *exec.ExitError
	if errors.As(err, &exit) && !hasLine(logPath, "FAIL") {
		appendLine(logPath, fmt.Sprintf("--- FAIL: %s: test binary exited with status %d (timeout or crash)",
			name, exit.ExitCode()))
	} else if err != nil && exit == nil {
		appendLine(logPath, fmt.Sprintf("--- FAIL: %s: %v", name, err))
	}

	if !smoke {
		return ""
	}
	f, err := os.Create(filepath.Join(filepath.Dir(base), "smoke.log"))
	if err != nil {
		return "FAILED"
	}
	defer f.Close()
	if err := runSmoke(ctx, root, renv, smokeDir, f); err != nil {
		fmt.Fprintf(f, "smoke: %v\n", err)
		return "FAILED"
	}
	return "OK"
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

func appendLine(path, line string) {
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
		fmt.Fprintf(out, "%-22s %-10s %-16s %s\n", t.label(), t.version, mark, tests)
	}
	for i, t := range targets {
		r := results[i]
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
