package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// QEMU's user-mode networking (libslirp) resets one of two connections
// opened at the same moment, and the provider opens connections in parallel.
// So QEMU forwards to internal ports (base+5..base+9) and this proxy, on the
// public ports (base+0..base+4), lets one new connection through at a time:
// the next is dialled once the previous has carried the router's first reply
// (or after setupHold). Established connections run in parallel.

// setupHold bounds how long one connection's setup holds back the next.
const setupHold = 300 * time.Millisecond

// proxyPairs returns public->internal port pairs for a port block.
func proxyPairs(base int) map[int]int {
	m := map[int]int{}
	for i := range guestPorts {
		m[base+i] = base + len(guestPorts) + i
	}
	return m
}

// serialDialer dials one connection at a time.
type serialDialer struct {
	mu   sync.Mutex
	hold time.Duration
}

// proxyConn copies between client and backend. The dial lock is held until
// the backend has sent its first bytes, the client goes away, or hold passes.
// A connection the backend never answered on is logged (proxy.log): who ended
// it, and after how long.
func (d *serialDialer) proxyConn(client net.Conn, backendAddr string) {
	defer client.Close()
	d.mu.Lock()
	backend, err := net.DialTimeout("tcp", backendAddr, 10*time.Second)
	if err != nil {
		d.mu.Unlock()
		log.Printf("%s: %v", backendAddr, err)
		return
	}
	defer backend.Close()
	start := time.Now()
	var answered atomic.Bool

	first := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(first) }) }
	go func() {
		select {
		case <-first:
		case <-time.After(d.hold):
			release()
		}
		d.mu.Unlock()
	}()

	done := make(chan string, 2) // who ended the connection
	go func() {                  // backend -> client
		buf := make([]byte, 32*1024)
		for {
			n, err := backend.Read(buf)
			if n > 0 {
				answered.Store(true)
				release()
				if _, werr := client.Write(buf[:n]); werr != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
		release()
		closeWrite(client)
		done <- "the router"
	}()
	go func() { // client -> backend
		_, _ = io.Copy(backend, client)
		closeWrite(backend)
		done <- "the client"
	}()
	// Logged now: a router without network never ends its side.
	if who := <-done; !answered.Load() {
		log.Printf("%s: no answer when %s closed the connection after %s", backendAddr, who,
			time.Since(start).Round(time.Millisecond))
	}
	<-done
}

func closeWrite(c net.Conn) {
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.CloseWrite()
	}
}

// serveProxy forwards every public port to its internal one until ctx ends.
func serveProxy(ctx context.Context, pairs map[int]int, hold time.Duration) error {
	d := &serialDialer{hold: hold}
	var listeners []net.Listener
	for pub, internal := range pairs {
		l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(pub)))
		if err != nil {
			for _, o := range listeners {
				o.Close()
			}
			return err
		}
		listeners = append(listeners, l)
		backend := net.JoinHostPort("127.0.0.1", strconv.Itoa(internal))
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				go d.proxyConn(c, backend)
			}
		}()
	}
	<-ctx.Done()
	for _, l := range listeners {
		l.Close()
	}
	return nil
}

// cmdProxy is the background process started by up (testenv proxy).
func cmdProxy(ctx context.Context, s *settings) error {
	in, err := getInstance(s)
	if err != nil {
		return err
	}
	base, err := in.portBase()
	if err != nil {
		return err
	}
	return serveProxy(ctx, proxyPairs(base), setupHold)
}

// startProxy runs this program as "testenv proxy" in its own session, with
// its output in proxy.log, and records its PID.
func startProxy(in instance) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	logFile, err := os.Create(in.path("proxy.log"))
	if err != nil {
		return err
	}
	defer logFile.Close()
	cmd := exec.Command(exe, "proxy")
	cmd.Env = append(os.Environ(), "NAME="+in.name)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start proxy: %w", err)
	}
	if err := in.write("proxy.pid", strconv.Itoa(cmd.Process.Pid)); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}

func (i instance) proxyPid() int {
	pid, _ := strconv.Atoi(i.read("proxy.pid"))
	return pid
}

// proxyRunning reports whether the proxy of the instance is alive.
func (i instance) proxyRunning() bool {
	return processAlive(i.proxyPid(), "testenv")
}

func (i instance) stopProxy() {
	if !i.proxyRunning() {
		return
	}
	p, _ := os.FindProcess(i.proxyPid())
	_ = p.Signal(syscall.SIGTERM)
	for n := 0; n < 10 && i.proxyRunning(); n++ {
		time.Sleep(100 * time.Millisecond)
	}
	if i.proxyRunning() {
		_ = p.Kill()
	}
}

// waitPorts waits until every public port accepts connections.
func waitPorts(ctx context.Context, base int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for p := base; p < base+len(guestPorts); p++ {
		for {
			c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p)), time.Second)
			if err == nil {
				c.Close()
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("proxy port %d not listening: %v", p, err)
			}
			select {
			case <-ctx.Done():
				return errors.Join(ctx.Err(), err)
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	return nil
}
