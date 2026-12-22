package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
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
// the licence question, the prompt for a new password, then commands.
func fakeConsole(t *testing.T, password string) string {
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
		for {
			say("\r\n[admin@CHR] > ")
			cmd := line()
			if cmd == "\x00" {
				return
			}
			say(cmd + "\n")
			// The output comes in two parts, the prompt sign in the first.
			say("answer [x] > to ")
			time.Sleep(5 * time.Millisecond)
			say(cmd)
		}
	}()
	return sock
}

func TestConsoleReport(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	text, err := consoleReport(ctx, fakeConsole(t, ""), 50*time.Millisecond)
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
	if text, err := consoleReport(ctx, fakeConsole(t, "secret"), 20*time.Millisecond); err == nil ||
		!strings.Contains(text, "Login failed") {
		t.Errorf("wrong password: %v\n%s", err, text)
	}
	if _, err := consoleReport(ctx, filepath.Join(t.TempDir(), "none"), time.Millisecond); err == nil {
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

	// An interrupted run does not start the router again.
	self, in := fakeUp(t, 9)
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
	results := []checkResult{{pass: 3, retried: []string{why}}, {pass: 3}}
	var out bytes.Buffer
	if err := printCheckSummary(&out, targets, results); err != nil {
		t.Error(err)
	}
	if s := out.String(); strings.Count(s, "1 router(s) needed a second start") != 1 || strings.Count(s, why) != 1 {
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
	if !strings.Contains(log.String(), "::warning::RouterOS 7.25.3: "+why) || !strings.Contains(string(b), "router_retried") {
		t.Errorf("Actions: %q, output %q", log.String(), b)
	}
}

// setLinks turns ether2-ether4, and never ether1 (n0), off and on.
func TestSetLinks(t *testing.T) {
	dir, err := os.MkdirTemp("", "qmp")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "qmp.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var got []string
	unknown := "" // the backend this QEMU does not have
	served := make(chan struct{})
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			fmt.Fprintln(c, `{"QMP": {"version": {}, "capabilities": []}}`)
			for sc := bufio.NewScanner(c); sc.Scan(); {
				var cmd struct {
					Execute   string
					Arguments struct {
						Name string
						Up   bool
					}
				}
				if err := json.Unmarshal(sc.Bytes(), &cmd); err != nil {
					t.Error(err)
				}
				got = append(got, fmt.Sprint(cmd.Execute, cmd.Arguments))
				if cmd.Arguments.Name != "" && cmd.Arguments.Name == unknown {
					fmt.Fprintln(c, `{"error": {"class": "DeviceNotFound", "desc": "no such device"}}`)
					continue
				}
				fmt.Fprintln(c, `{"event": "NIC_RX_FILTER_CHANGED"}`)
				fmt.Fprintln(c, `{"return": {}}`)
			}
			c.Close()
			served <- struct{}{}
		}
	}()
	for _, up := range []bool{false, true} {
		got = nil
		if err := setLinks(context.Background(), sock, up); err != nil {
			t.Fatal(err)
		}
		<-served
		want := fmt.Sprintf("[qmp_capabilities{ false} set_link{n1 %[1]v} set_link{n2 %[1]v} set_link{n3 %[1]v}]", up)
		if fmt.Sprint(got) != want {
			t.Errorf("got %v, want %s", got, want)
		}
	}
	unknown = "n2"
	if err := setLinks(context.Background(), sock, true); err == nil || !strings.Contains(err.Error(), "n2: no such device") {
		t.Errorf("a QEMU without n2: %v", err)
	}
	<-served
	// The backends named are the ones qemuArgs gives to ether2-ether4.
	line := shellLine(qemuArgs("x86_64", "kvm", 21000, "/d", ""))
	for _, id := range isolatedNICs {
		if !strings.Contains(line, "-netdev user,id="+id+",restrict=on ") {
			t.Errorf("no isolated backend %s in %s", id, line)
		}
	}
	if !strings.Contains(line, "-qmp unix:/d/qmp.sock,server=on,wait=off") {
		t.Errorf("no QMP socket in %s", line)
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
