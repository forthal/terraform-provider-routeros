package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sethvargo/go-githubactions"
)

// Every way a router does not answer has its own name in the error.
func TestWaitRESTSaysWhy(t *testing.T) {
	serve := func(h http.HandlerFunc) string {
		srv := httptest.NewServer(h)
		t.Cleanup(srv.Close)
		return srv.URL
	}
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	refused := "http://" + closed.Addr().String()
	closed.Close()
	hijack := func(end func(net.Conn)) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			c, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			end(c)
		}
	}
	for want, base := range map[string]string{
		"HTTP 401": serve(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no such user", http.StatusUnauthorized) }),
		"refused":  refused,
		"closed":   serve(hijack(func(c net.Conn) { c.Close() })),
		"reset": serve(hijack(func(c net.Conn) {
			_ = c.(*net.TCPConn).SetLinger(0)
			c.Close()
		})),
	} {
		c := &routerClient{base: base, user: "admin"}
		err := c.waitREST(context.Background(), 0, func() bool { return true })
		if err == nil || !strings.Contains(err.Error(), "1 probes, the last: "+want) {
			t.Errorf("%s: %v", want, err)
		}
	}

	slow := &routerClient{base: serve(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })}
	if err := slow.probe(context.Background(), 50*time.Millisecond); probeKind(err) != "timeout" {
		t.Errorf("timeout: %s: %v", probeKind(err), err)
	}
	up := &routerClient{base: serve(func(http.ResponseWriter, *http.Request) {})}
	if err := up.waitREST(context.Background(), 0, func() bool { return true }); err != nil {
		t.Errorf("a router that answers: %v", err)
	}
	dead := &routerClient{base: refused}
	if err := dead.waitREST(context.Background(), time.Minute, func() bool { return false }); err == nil ||
		!strings.Contains(err.Error(), "QEMU exited") || !strings.Contains(err.Error(), "refused") {
		t.Errorf("QEMU gone: %v", err)
	}
}

// fakeConsole is the serial console of a fresh CHR: login, empty password,
// the licence question, the prompt for a new password, then commands, which
// answer has the output of. Output that ends in a NUL is not followed by a
// prompt.
func fakeConsole(t *testing.T, password string, answer func(cmd string) string) string {
	dir, err := os.MkdirTemp("", "con") // t.TempDir is too long for a socket
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "console.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		line := func() string {
			var b []byte
			for one := make([]byte, 1); ; {
				if _, err := c.Read(one); err != nil {
					return "\x00"
				}
				if one[0] == '\r' || one[0] == 3 || one[0] == 'n' && len(b) == 0 {
					return string(append(b, one[0]))
				}
				b = append(b, one[0])
			}
		}
		say := func(s string) { fmt.Fprint(c, s) }
		if line() != "\r" {
			t.Error("no return key first")
		}
		for {
			say("\r\n\x1b[1mCHR Login: \x1b[m")
			user := line()
			if user == "\x00" {
				return
			}
			say("Password: ")
			if line() == password+"\r" && user == "admin+cet200w\r" {
				break
			}
			say("\r\nLogin failed, incorrect username or password\r\n")
		}
		say("\r\nDo you want to see the software license? [Y/n]: ")
		if line() != "n" {
			t.Error("the licence question")
		}
		say("\r\nChange your password\r\nnew password> ")
		if line() != "\x03" {
			t.Error("the new password was not skipped")
		}
		for prompt := true; ; {
			if prompt {
				say("\r\n[admin@CHR] > ")
			}
			cmd := line()
			if cmd == "\x00" {
				return
			}
			say(cmd + "\n")
			text := answer(strings.TrimSuffix(cmd, "\r"))
			prompt = !strings.HasSuffix(text, "\x00")
			// In two parts, the first of which may end in a prompt sign.
			half := strings.Index(text, "> ") + 1
			say(text[:half])
			time.Sleep(5 * time.Millisecond)
			say(strings.TrimSuffix(text[half:], "\x00"))
		}
	}()
	return sock
}

func TestConsoleRun(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	echo := func(cmd string) string { return "answer [x] > to " + cmd }
	text, err := consoleRun(ctx, fakeConsole(t, "", echo), 50*time.Millisecond, consoleCommands...)
	if err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	for _, cmd := range consoleCommands {
		if !strings.Contains(text, "answer [x] > to "+cmd) {
			t.Errorf("no answer to %s in:\n%s", cmd, text)
		}
	}
	if strings.ContainsAny(text, "\x1b\r\x03") {
		t.Errorf("control characters in %q", text)
	}

	// A console that does not let us in, or says nothing, is an error, with
	// what it printed.
	if text, err := consoleRun(ctx, fakeConsole(t, "secret", echo), 20*time.Millisecond); err == nil ||
		!strings.Contains(text, "Login failed") {
		t.Errorf("wrong password: %v\n%s", err, text)
	}
	if _, err := consoleRun(ctx, filepath.Join(t.TempDir(), "none"), time.Millisecond); err == nil {
		t.Error("no console: no error")
	}
}

func TestSerialArgs(t *testing.T) {
	if got := shellLine(serialArgs("/d")); got !=
		"-chardev socket,id=c0,path=/d/console.sock,server=on,wait=off,logfile=/d/console.log -serial chardev:c0" {
		t.Error(got)
	}
	long := "/" + strings.Repeat("d", maxSocketPath)
	if got := shellLine(serialArgs(long)); got != "-serial file:"+long+"/console.log" {
		t.Error(got)
	}
}

// fakeUp is a testenv whose "up" fails the first n times, leaving a
// console.log and a proxy.log as up does, and writes down its BOOT_TIMEOUT.
func fakeUp(t *testing.T, fails int) (self string, in instance) {
	in = instance{name: "r1", dir: t.TempDir()}
	self = filepath.Join(t.TempDir(), "testenv")
	script := fmt.Sprintf(`#!/bin/sh
cd %q
echo x >> starts
n=$(($(wc -l < starts)))
echo "start $n boot ${BOOT_TIMEOUT:-default}" >> seen
echo "booting"
[ $n -gt %d ] && exit 0
echo "console of start $n" > console.log
echo "proxy of start $n" > proxy.log
echo "testenv: error: router not ready, start $n" >&2
exit 1
`, in.dir, fails)
	if err := os.WriteFile(self, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return self, in
}

func TestStartRouter(t *testing.T) {
	t.Setenv("BOOT_TIMEOUT", "")
	for fails, want := range map[int]struct {
		retried, err string
		downs        int
		seen         string
	}{
		0: {"", "", 0, "start 1 boot 90\n"},
		1: {"router r1 needed a second start: router not ready, start 1", "", 1, "start 1 boot 90\nstart 2 boot default\n"},
		// Never more than two starts: a RouterOS that does not start fails.
		9: {"router r1 needed a second start: router not ready, start 1",
			"router r1 did not start (2 starts): router not ready, start 2, see ", 1,
			"start 1 boot 90\nstart 2 boot default\n"},
	} {
		self, in := fakeUp(t, fails)
		base := filepath.Join(t.TempDir(), "shard-1")
		var out bytes.Buffer
		downs := 0
		retried, err := startRouter(context.Background(), self, in, nil, base, 90*time.Second, func() { downs++ }, &out)
		if retried != want.retried || downs != want.downs ||
			(want.err == "") != (err == nil) || err != nil && !strings.HasPrefix(err.Error(), want.err) {
			t.Errorf("%d failures: retried %q, %d downs, error %v", fails, retried, downs, err)
		}
		if seen := in.read("seen") + "\n"; seen != want.seen {
			t.Errorf("%d failures: %q", fails, seen)
		}
		for n := 1; n <= min(fails, 2); n++ {
			for _, log := range []string{"console", "proxy"} {
				b, _ := os.ReadFile(fmt.Sprintf("%s.start-%d.%s.log", base, n, log))
				if string(b) != fmt.Sprintf("%s of start %d\n", log, n) {
					t.Errorf("%s.log of start %d: %q", log, n, b)
				}
			}
			if !strings.Contains(out.String(), fmt.Sprintf("booting\ntestenv: error: router not ready, start %d\n", n)) {
				t.Errorf("the end of the log of start %d is not in the output:\n%s", n, out.String())
			}
		}
		if fails == 0 && out.Len() > 0 {
			t.Errorf("output of a healthy start: %s", out.String())
		}
	}

	// The end of the log is printed without credentials.
	t.Setenv("ROS_PASSWORD", "booting")
	self, in := fakeUp(t, 9)
	var out bytes.Buffer
	if _, err := startRouter(context.Background(), self, in, nil, filepath.Join(t.TempDir(), "s"), 0, func() {}, &out); err == nil ||
		strings.Contains(out.String(), "booting") || strings.Count(out.String(), "***\ntestenv: error: ") != 2 {
		t.Errorf("not masked: %v\n%s", err, out.String())
	}

	// An interrupted run does not start the router again.
	self, in = fakeUp(t, 9)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := startRouter(ctx, self, in, nil, filepath.Join(t.TempDir(), "s"), 0, func() { t.Error("down") },
		&bytes.Buffer{}); !errors.Is(err, context.Canceled) {
		t.Errorf("interrupted: %v", err)
	}
}

func TestFirstBootTimeout(t *testing.T) {
	for _, tc := range []struct {
		accel, given string
		want         time.Duration
	}{{"kvm", "", kvmFirstBoot}, {"kvm", "200", 0}, {"tcg", "", 0}} {
		if got, err := firstBootTimeout(&settings{accel: tc.accel}, tc.given); err != nil || got != tc.want {
			t.Errorf("%s, BOOT_TIMEOUT=%q: %s, %v", tc.accel, tc.given, got, err)
		}
	}
}

// A second start shows in the summary and in Actions, and does not turn a
// failed version into a passed one.
func TestRetriesAreReported(t *testing.T) {
	targets := []checkTarget{{version: "7.25.3", channels: []string{"stable"}}, {version: "7.24.8", channels: []string{"long-term"}}}
	why := "router r1 needed a second start: timeout"
	notice := "shard-1: moved it to ether1"
	results := []checkResult{{plan: checkPlan{tests: 3}, pass: 3, retried: []string{why}, notices: []string{notice}}, {plan: checkPlan{tests: 3}, pass: 3}}
	var out bytes.Buffer
	if err := printCheckSummary(&out, targets, results); err != nil {
		t.Error(err)
	}
	if s := out.String(); strings.Count(s, "1 router(s) needed a second start") != 1 || strings.Count(s, why) != 1 ||
		strings.Count(s, notice) != 1 {
		t.Errorf("summary:\n%s", s)
	}
	results[0].fail = 1
	if err := printCheckSummary(&out, targets, results); err == nil {
		t.Error("a failed stable passes because its router was started twice")
	}

	output := filepath.Join(t.TempDir(), "output")
	env := map[string]string{"GITHUB_ACTIONS": "true", "GITHUB_OUTPUT": output}
	var log bytes.Buffer
	a := githubactions.New(githubactions.WithWriter(&log), githubactions.WithGetenv(func(k string) string { return env[k] }))
	reportRetries(a, targets, results[1:])
	if _, err := os.Stat(output); err == nil || log.Len() > 0 {
		t.Errorf("no retry, but reported: %s", log.String())
	}
	reportRetries(a, targets, results)
	b, _ := os.ReadFile(output)
	if !strings.Contains(log.String(), "::warning::RouterOS 7.25.3: "+why) ||
		!strings.Contains(log.String(), "::notice::RouterOS 7.25.3: "+notice) || !strings.Contains(string(b), "router_retried") {
		t.Errorf("Actions: %q, output %q", log.String(), b)
	}
}

// fixDHCPClient asks where the client is, moves it, and logs what the router
// says after that, not what it asked for.
func TestFixDHCPClient(t *testing.T) {
	for name, tc := range map[string]struct {
		on    string // the client's interface; empty: no client
		stuck bool   // set does nothing
		after string // the client's interface in the end
		log   string
	}{
		"moved":     {"ether3", false, "ether1", "Notice: no answer yet: RouterOS put its DHCP client on ether3; moved it to ether1\n"},
		"stuck":     {"ether3", true, "ether3", "Notice: no answer yet: the DHCP client is on ether3 and did not move to ether1\n"},
		"right":     {"ether1", false, "ether1", "  no answer yet; the DHCP client is on ether1\n"},
		"no client": {"", false, "", "Notice: no answer yet, and the console shows no DHCP client\n"},
	} {
		t.Run(name, func(t *testing.T) {
			on := make(chan string, 1)
			on <- tc.on
			sock := fakeConsole(t, "", func(cmd string) string {
				now := <-on
				defer func() { on <- now }()
				switch {
				case cmd == dhcpToEther1 && now != "" && now != "ether1":
					was := now
					if !tc.stuck {
						now = "ether1"
					}
					return "client was on " + was + "\r\n"
				case cmd == dhcpInterfaces && now != "":
					return "client is on " + now + "\r\n"
				case cmd != dhcpToEther1 && cmd != dhcpInterfaces:
					t.Errorf("command %q", cmd)
				}
				return ""
			})
			log := captureLog(t)
			fixDHCPClient(context.Background(), sock, 50*time.Millisecond)
			if !strings.HasPrefix(log.String(), tc.log) {
				t.Errorf("log %q, want %q", log, tc.log)
			}
			// What the console said is there when something is wrong.
			if shown := strings.Contains(log.String(), dhcpInterfaces); shown != (tc.after != "ether1") {
				t.Errorf("console text %v in %q", shown, log)
			}
			if now := <-on; now != tc.after {
				t.Errorf("the client is on %q, want %q", now, tc.after)
			}
		})
	}

	log := captureLog(t)
	fixDHCPClient(context.Background(), filepath.Join(t.TempDir(), "none"), time.Millisecond)
	if !strings.HasPrefix(log.String(), "Notice: no answer yet, and the console did not say where the DHCP client is: ") {
		t.Errorf("no console: %q", log)
	}
}

// captureLog collects what logf writes until the test ends.
func captureLog(t *testing.T) *bytes.Buffer {
	var b bytes.Buffer
	old := logOut
	logOut = &b
	t.Cleanup(func() { logOut = old })
	return &b
}

// RouterOS prints log lines on the console. One after the prompt hides it,
// and a return key brings a new one.
func TestConsoleLogLineAfterPrompt(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	sock := fakeConsole(t, "", func(cmd string) string {
		if cmd == "" {
			return "" // the return key: only a new prompt
		}
		return "answer\r\n[admin@CHR] > \r\n(1 messages not shown)\r\n2026-12-22 15:00:21 system,error,critical x\x00"
	})
	if text, err := consoleRun(ctx, sock, 20*time.Millisecond, "/a", "/b"); err != nil || strings.Count(text, "answer") != 2 {
		t.Errorf("%v\n%s", err, text)
	}
}

// TestHelperSleep is not a test: TestSkippedTestFailsTheCheck runs it as the
// QEMU of its router.
func TestHelperSleep(t *testing.T) {
	if os.Getenv("HELPER_SLEEP") != "1" {
		t.Skip("only a helper")
	}
	time.Sleep(time.Minute)
}

// fakeShard returns a function that runs a check of one test on one router,
// where up and the test binary are shell scripts, and returns its output and
// error; everything else is the real check.
func fakeShard(ctx context.Context, t *testing.T, upBody string) func(testBody string, mustRun bool) (string, error) {
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// A process called qemu-fake, and this one (testenv.test) as the proxy.
	b, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(dir, "qemu-fake")
	if err := os.WriteFile(fake, b, 0o755); err != nil {
		t.Fatal(err)
	}
	qemu := exec.Command(fake, "-test.run=^TestHelperSleep$")
	qemu.Env = append(os.Environ(), "HELPER_SLEEP=1")
	if err := qemu.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = qemu.Process.Kill(); _ = qemu.Wait() })

	t.Setenv("ROUTEROS_CHR_CACHE", dir)
	t.Setenv("BOOT_TIMEOUT", "")
	script := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	self := script("testenv", fmt.Sprintf(`[ "$1" = up ] || exit 0
d=%q/instances/$NAME
mkdir -p "$d" && cd "$d" || exit 1
echo 21000 > port_base; echo 7.26rc2 > version; echo container > device_mode
echo %d > qemu.pid; echo %d > proxy.pid
%s
`, dir, qemu.Process.Pid, os.Getpid(), upBody))
	return func(testBody string, mustRun bool) (string, error) {
		root := t.TempDir()
		if err := os.Mkdir(filepath.Join(root, "routeros"), 0o755); err != nil {
			t.Fatal(err)
		}
		// Left by an earlier run with more shards: not a result of this one.
		old := filepath.Join(root, "logs", "shard-7.log")
		if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(old, []byte("--- FAIL: TestAccOld (1.00s)\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		target := checkTarget{version: "7.26rc2"}
		var out bytes.Buffer
		r := runShards(ctx, root, self, "c", target, []testGroup{{tests: []string{"TestAccX"}}},
			filepath.Join(root, "logs"), script("routeros.test", testBody), "1m", false, mustRun, 0, &out)
		r.plan.tests = 1
		err := printCheckSummary(&out, []checkTarget{target}, []checkResult{r})
		return out.String(), err
	}
}

// Without the image on the router the container test skips. That fails a
// check whose test has to run, and the output has the reason.
func TestSkippedTestFailsTheCheck(t *testing.T) {
	// up could not get the image: a notice, and no container_file.
	check := fakeShard(context.Background(), t, `echo "Notice: container image library/busybox: 429 Too Many Requests" >&2`)
	for _, mustRun := range []bool{false, true} {
		// What the test does then, as go test -v prints it.
		out, err := check(`if [ -z "$ROS_TEST_CONTAINER_FILE" ]; then
  echo "=== RUN   TestAccX"
  echo "    resource_container_test.go:29: needs the image file on the router"
  echo "--- SKIP: TestAccX (0.00s)"
fi
echo PASS
`, mustRun)
		if (err != nil) != mustRun {
			t.Errorf("MUST_RUN %v: error %v\n%s", mustRun, err, out)
		}
		want := []string{"shard-1: container image library/busybox: 429 Too Many Requests"}
		if mustRun {
			want = append(want, "--- FAIL: TestAccX (0.00s) was skipped, but has to run: "+
				"resource_container_test.go:29: needs the image file on the router")
		}
		for _, w := range want {
			if !strings.Contains(out, w) {
				t.Errorf("MUST_RUN %v: no %q in:\n%s", mustRun, w, out)
			}
		}
	}
}

// A test that has to run can have subtests that are skipped, as those with the answers of a router.
func TestSkippedAnswersPassTheCheck(t *testing.T) {
	check := fakeShard(context.Background(), t, "")
	out, err := check(`echo "=== RUN   TestAccX"
echo "=== RUN   TestAccX/API/asked"
echo "=== RUN   TestAccX/API/answer"
echo "    provider_answers_test.go:16: not skipped, this is the answer: 1"
echo "--- PASS: TestAccX (0.01s)"
echo "    --- PASS: TestAccX/API (0.01s)"
echo "        --- PASS: TestAccX/API/asked (0.00s)"
echo "        --- SKIP: TestAccX/API/answer (0.00s)"
echo PASS
`, true)
	if err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

// A test binary that fails fails the check, whatever it printed.
func TestFailedBinaryFailsTheCheck(t *testing.T) {
	check := fakeShard(context.Background(), t, "")
	for name, tc := range map[string]struct{ body, want string }{
		"a FAIL line":        {`printf '=== RUN   TestAccX\n    why\n--- FAIL: TestAccX (1.00s)\nFAIL\n'; exit 1`, "--- FAIL: TestAccX (1.00s)\n  |     why\n"},
		"after output":       {`printf '=== RUN   TestAccX\nwhy--- FAIL: TestAccX (1.00s)\nFAIL\n'; exit 1`, "--- FAIL: TestAccX (1.00s)\n  | why\n"},
		"no FAIL line":       {`printf '=== RUN   TestAccX\nwhy\nFAIL\n'; exit 1`, "test binary failed (exit status 1), but no test has a FAIL line; 1 of 1 tests have no result: TestAccX\n  | why\n"},
		"hidden FAIL line":   {`printf '=== RUN   TestAccX\nwhy --- FAIL: TestAccX (1.00s) and more\nFAIL\n'; exit 1`, "but no test has a FAIL line; "},
		"no newline, no end": {`printf '=== RUN   TestAccX\nwhy'; exit 2`, "failed (exit status 2) before the end of the tests; 1 of 1 tests have no result: TestAccX\n  | why\n"},
		// The log is lost or cut, as on a full disk.
		"log gone":        {`rm ../logs/shard-1.log; exit 1`, "test binary failed (exit status 1) before the end of the tests; open "},
		"log empty":       {`exit 1`, "test binary failed (exit status 1) before the end of the tests; 1 of 1 tests have no result: TestAccX\n"},
		"log cut, exit 0": {`echo '=== RUN   TestAccX'`, "test binary ended without PASS; 1 of 1 tests have no result: TestAccX\n"},
		"killed":          {`echo '=== RUN   TestAccX'; kill -9 $$`, "test binary failed (signal: killed) before the end of the tests; "},
		// Exit 0 is not enough.
		"no PASS":          {`printf '=== RUN   TestAccX\n--- PASS: TestAccX (1.00s)\n'`, "--- FAIL: c-7-26rc2-1: test binary ended without PASS\n"},
		"test did not run": {`echo PASS`, "--- FAIL: c-7-26rc2-1: 1 of 1 tests have no result: TestAccX\n"},
		"no paniconexit0":  {`case "$*" in *-test.paniconexit0*) echo has it; exit 1;; esac; printf -- '--- PASS: TestAccX (1.00s)\nPASS\n'`, "  | has it\n"},
	} {
		out, err := check(tc.body, false)
		if err == nil || !strings.Contains(out, " passed, 1 failed") || !strings.Contains(out, tc.want) {
			t.Errorf("%s: error %v\n%s", name, err, out)
		}
	}
	for _, last := range []string{"PASS", "no newlinePASS"} {
		if out, err := check(`printf '=== RUN   TestAccX\n--- PASS: TestAccX (1.00s)\n`+last+`\n'`, false); err != nil {
			t.Errorf("a test that passes: %v\n%s", err, out)
		}
	}
}

// An interrupted check says so.
func TestCancelledShard(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := filepath.Join(t.TempDir(), "started")
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(started); err == nil {
				cancel()
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	out, err := fakeShard(ctx, t, "")(fmt.Sprintf("echo > %q; exec sleep 30", started), false)
	if err == nil || !strings.Contains(out, "test binary stopped (context canceled) before the end of the tests") {
		t.Errorf("%v\n%s", err, out)
	}
}

// A slow first boot is looked at once, and a router that answers after that
// is up.
func TestWaitFirstBootLooksOnce(t *testing.T) {
	t.Parallel()
	looked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if looked == 0 {
			http.Error(w, "", http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()
	c := &routerClient{base: srv.URL}
	alive := func() bool { return true }
	if err := c.waitFirstBoot(context.Background(), time.Minute, alive, 0, func() { looked++ }); err != nil || looked != 1 {
		t.Errorf("%v, looked %d times", err, looked)
	}
	if err := c.waitFirstBoot(context.Background(), time.Minute, alive, 0, func() { looked++ }); err != nil || looked != 1 {
		t.Errorf("a healthy router: %v, looked %d times", err, looked)
	}
}

// The proxy logs a connection the router never answers on when the client
// gives up, although the router's side stays open.
func TestProxyLogsNoAnswer(t *testing.T) {
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	pr, pw := io.Pipe()
	log.SetOutput(pw)
	defer log.SetOutput(os.Stderr)
	client, server := net.Pipe()
	go (&serialDialer{hold: time.Millisecond}).proxyConn(server, silent.Addr().String())
	client.Close()
	line, err := bufio.NewReader(pr).ReadString('\n')
	if err != nil || !strings.Contains(line, silent.Addr().String()+": no answer when the client closed") {
		t.Errorf("%q, %v", line, err)
	}
}

// A lookup answered with an object instead of a list is asked again, and the
// error of one that stays so has the answer.
func TestHasAsksAgain(t *testing.T) {
	t.Parallel()
	for objects, wantErr := range map[int]bool{1: false, 3: true} {
		n := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if n++; n <= objects {
				fmt.Fprint(w, `{"ret":"*1"}`)
				return
			}
			fmt.Fprint(w, `[{"name":"ssl"}]`)
		}))
		has, err := (&routerClient{base: srv.URL, http: srv.Client()}).has(context.Background(), "/certificate", "ssl")
		srv.Close()
		if has == wantErr || (err != nil) != wantErr || err != nil && !strings.Contains(err.Error(), `{"ret":"*1"}`) {
			t.Errorf("%d objects: %v, %v", objects, has, err)
		}
	}
}
