package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// The serial console of a router is console.log, and a Unix socket next to
// it, console.sock. A router that boots but does not answer over the network
// can still be asked there what it looks like from the inside.

// maxSocketPath is the longest path of a Unix socket on macOS (Linux has a
// few bytes more).
const maxSocketPath = 103

// serialArgs are the QEMU options of the serial console. A path too long for
// a socket leaves only the log.
func serialArgs(dir string) []string {
	log, sock := filepath.Join(dir, "console.log"), filepath.Join(dir, "console.sock")
	if len(sock) > maxSocketPath {
		return []string{"-serial", "file:" + log}
	}
	return []string{"-chardev", "socket,id=c0,path=" + sock + ",server=on,wait=off,logfile=" + log,
		"-serial", "chardev:c0"}
}

// consoleCommands show why a router that is up has no network: which NIC
// (MAC address) became ether1, the only one with forwarded ports, whether it
// got an address, what runs, and the router's own log. A fresh test router
// has no secrets to print.
var consoleCommands = []string{
	"/system/resource/print",
	"/interface/print detail without-paging",
	"/ip/dhcp-client/print detail without-paging",
	"/ip/address/print without-paging",
	"/ip/arp/print without-paging",
	"/ip/service/print without-paging",
	"/system/package/print without-paging",
	"/ping " + qemuHostAddr + " count=2",
	"/log/print without-paging",
}

var (
	// The prompt is drawn again over a line of spaces.
	rePadding = regexp.MustCompile(` {30,}`)
	reBlank   = regexp.MustCompile(`\n{3,}`)
	reANSI    = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]|\x1b[()][A-Za-z0-9]|\x1b[A-Za-z=>]`)
	// What the console waits at: a login, the questions of a first login,
	// the command prompt.
	reConsoleStop = regexp.MustCompile(`(?i)(login:|password:|\[y/n\]:?|new password>|\] >)\s*$`)
)

// console is a session on the serial console.
type console struct {
	conn net.Conn
	// quiet is how long the router must send nothing for its output to
	// count as complete.
	quiet      time.Duration
	transcript strings.Builder
}

// send writes text and returns what the console stopped at (lower case),
// after adding everything it printed to the transcript.
func (c *console) send(ctx context.Context, text string) (string, error) {
	if _, err := c.conn.Write([]byte(text)); err != nil {
		return "", err
	}
	var out strings.Builder
	defer func() { c.transcript.WriteString(cleanConsole(out.String())) }()
	buf := make([]byte, 4096)
	for {
		if err := ctx.Err(); err != nil {
			return "", fmt.Errorf("the console does not answer: %w", err)
		}
		_ = c.conn.SetReadDeadline(time.Now().Add(c.quiet))
		n, err := c.conn.Read(buf)
		out.Write(buf[:n])
		switch {
		case errors.Is(err, os.ErrDeadlineExceeded):
			if m := reConsoleStop.FindStringSubmatch(cleanConsole(out.String())); m != nil {
				return strings.ToLower(m[1]), nil
			}
		case err != nil:
			return "", err
		}
	}
}

// login logs in as admin with an empty password, the state of a fresh CHR.
func (c *console) login(ctx context.Context) error {
	text := "\r"
	for range 10 {
		at, err := c.send(ctx, text)
		if err != nil {
			return err
		}
		switch at {
		case "] >":
			return nil
		case "login:":
			text = "admin+cet200w\r" // no colours, a dumb terminal, 200 columns
		case "password:":
			text = "\r"
		case "new password>":
			text = "\x03" // keep the empty one
		default: // the question whether to show the licence
			text = "n"
		}
	}
	return errors.New("cannot log in on the console")
}

// consoleReport runs consoleCommands on the serial console behind sock and
// returns the session, also as far as it got when it fails.
func consoleReport(ctx context.Context, sock string, quiet time.Duration) (string, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", sock)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	c := &console{conn: conn, quiet: quiet}
	if err := c.login(ctx); err != nil {
		return c.transcript.String(), err
	}
	for _, cmd := range consoleCommands {
		if _, err := c.send(ctx, cmd+"\r"); err != nil {
			return c.transcript.String(), fmt.Errorf("%s: %w", cmd, err)
		}
	}
	return c.transcript.String(), nil
}

// cleanConsole drops escape sequences, carriage returns and other control
// characters from console output.
func cleanConsole(s string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' && r != '\n' && r != '\t' || r == 0x7f {
			return -1
		}
		return r
	}, reANSI.ReplaceAllString(s, ""))
}

// explainFailure logs what can still be learnt from a router that did not
// get ready, before its QEMU is stopped: whether QEMU's own port answers
// without the proxy, the router's state as its console tells it, and the end
// of the console log.
func explainFailure(ctx context.Context, in instance, base int) {
	if !in.running() {
		logf("QEMU is not running.")
	} else {
		logf("--- without the proxy (port %d) ---", base+len(guestPorts))
		if err := newRouterClient(base+len(guestPorts)).probe(ctx, probeTimeout); err != nil {
			logf("%s: %v", probeKind(err), err)
		} else {
			logf("the router answers")
		}
		reportCtx, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		logf("--- console session ---")
		text, err := consoleReport(reportCtx, in.path("console.sock"), 500*time.Millisecond)
		text = reBlank.ReplaceAllString(rePadding.ReplaceAllString(text, " "), "\n\n")
		logf("%s", strings.TrimSpace(text))
		if err != nil {
			logf("console session: %v", err)
		}
	}
	if b, err := os.ReadFile(in.path("console.log")); err == nil {
		// The log has the session above too: only what came before it.
		boot, _, _ := strings.Cut(cleanConsole(string(b)), "admin+cet200w")
		logf("--- console.log before the session (tail) ---\n%s", lastLines(boot, 30))
	}
}
