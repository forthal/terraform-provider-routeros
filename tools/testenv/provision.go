package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// routerClient talks to a fresh router's REST API over plain HTTP, user admin
// with an empty password.
type routerClient struct {
	base string // http://127.0.0.1:<port>
	http *http.Client
	// user and password: admin and empty on a fresh CHR (newRouterClient).
	user, password string
}

func newRouterClient(httpPort int) *routerClient {
	return &routerClient{
		base: "http://127.0.0.1:" + strconv.Itoa(httpPort),
		user: "admin",
		http: &http.Client{
			Timeout: time.Minute,
			Transport: &http.Transport{
				// The router's certificate is self-signed and local.
				TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
			},
		},
	}
}

// call sends a REST request and decodes a JSON answer into result (if not nil).
func (c *routerClient) call(ctx context.Context, method, url string, body any, result any) error {
	var r io.Reader
	var js []byte
	if body != nil {
		var err error
		if js, err = json.Marshal(body); err != nil {
			return err
		}
		r = bytes.NewReader(js)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, r)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.user, c.password)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	answer, _ := io.ReadAll(res.Body)
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("%s %s %s -> %d: %s", method, url, js, res.StatusCode, bytes.TrimSpace(answer))
	}
	if result != nil {
		if err := json.Unmarshal(answer, result); err != nil {
			return fmt.Errorf("%s %s -> %d: %w in %.200s", method, url, res.StatusCode, err, bytes.TrimSpace(answer))
		}
	}
	return nil
}

func (c *routerClient) rest(ctx context.Context, method, path string, body map[string]string) error {
	if err := c.call(ctx, method, c.base+"/rest"+path, body, nil); err != nil {
		return err
	}
	js, _ := json.Marshal(body)
	logf("  %s %s %s", method, path, js)
	return nil
}

// sleep waits d, or returns the context's error.
func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// probeTimeout bounds one probe of waitREST. No answer for that long means
// that nothing reaches the router: one that is up answers in milliseconds.
const probeTimeout = 5 * time.Second

// probe asks for /rest/system/resource once; nil is a 200.
func (c *routerClient) probe(ctx context.Context, timeout time.Duration) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/rest/system/resource", nil)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.user, c.password)
	// A connection of its own for every probe: one left over from before a
	// reboot would only time out.
	res, err := (&http.Client{Timeout: timeout, Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusOK {
		return nil
	}
	body, _ := io.ReadAll(io.LimitReader(res.Body, 200))
	return statusError{res.StatusCode, string(bytes.TrimSpace(body))}
}

// statusError is an answer other than 200.
type statusError struct {
	code int
	body string
}

func (e statusError) Error() string {
	return strings.TrimSpace(fmt.Sprintf("HTTP %d %s", e.code, e.body))
}

// probeKind names a probe's error in a word or two. Through the proxy and
// QEMU's port forwarding, "closed" is a router that refuses the connection
// (www is not up yet) and "timeout" one that does not get it (no address, no
// link).
func probeKind(err error) string {
	var status statusError
	var netErr net.Error
	switch {
	case errors.As(err, &status):
		return "HTTP " + strconv.Itoa(status.code)
	case errors.Is(err, syscall.ECONNREFUSED):
		return "refused"
	case errors.Is(err, syscall.ECONNRESET):
		return "reset"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "closed"
	case errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	}
	return "error"
}

// waitREST polls /rest/system/resource until it answers 200, giving up when
// the timeout passes or alive reports that QEMU is gone. It logs every change
// of what the probes get; the error has their number and the last answer.
func (c *routerClient) waitREST(ctx context.Context, timeout time.Duration, alive func() bool) error {
	return c.waitFirstBoot(ctx, timeout, alive, timeout, nil)
}

// waitFirstBoot is waitREST that calls onSlow, once, when the router has not
// answered after slow.
func (c *routerClient) waitFirstBoot(ctx context.Context, timeout time.Duration, alive func() bool,
	slow time.Duration, onSlow func()) error {
	start := time.Now()
	last := ""
	for n := 1; ; n++ {
		err := c.probe(ctx, probeTimeout)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if kind := probeKind(err); kind != last {
			logf("  probe %d after %s: %s", n, time.Since(start).Round(time.Second), kind)
			last = kind
		}
		if !alive() {
			return fmt.Errorf("QEMU exited during boot; %d probes, the last: %s: %w", n, last, err)
		}
		if onSlow != nil && time.Since(start) > slow {
			onSlow()
			onSlow = nil
		}
		if time.Since(start) > timeout {
			return fmt.Errorf("router not ready after %s; %d probes, the last: %s: %w", timeout, n, last, err)
		}
		if err := sleep(ctx, 2*time.Second); err != nil {
			return err
		}
	}
}

// testenvMarker names a certificate template every router of testenv has:
// tools/schema_changes probes (changes) only a router that has it, as a
// tunnel to another CHR is on 127.0.0.1 too. Nothing else uses it.
const testenvMarker = "routeros-testenv"

// provision prepares a fresh router for the acceptance tests.
func (c *routerClient) provision(ctx context.Context) error {
	if err := c.rest(ctx, "POST", "/certificate/add",
		map[string]string{"name": testenvMarker, "common-name": testenvMarker}); err != nil {
		return err
	}
	// Another name than a new router has: the probe can then tell a value that is this
	// name from a default of RouterOS (supplicant-identity is MikroTik on a new item).
	if err := c.rest(ctx, "POST", "/system/identity/set", map[string]string{"name": testenvMarker}); err != nil {
		return err
	}
	return c.provisionItems(ctx)
}

// provisionItems adds the items the acceptance tests and the probe of
// tools/schema_changes name (the certificate ssl, a bridge, the pool dhcp,
// wg1, the interface list list) and turns on the TLS services. An item
// that exists already is left as it is.
func (c *routerClient) provisionItems(ctx context.Context) error {
	has, err := c.has(ctx, "/certificate", "ssl")
	if err != nil {
		return err
	}
	if !has {
		if err := c.rest(ctx, "POST", "/certificate/add",
			map[string]string{"name": "ssl", "common-name": "router", "key-size": "prime256v1"}); err != nil {
			return err
		}
		if err := c.rest(ctx, "POST", "/certificate/sign", map[string]string{".id": "ssl"}); err != nil {
			return err
		}
	}
	if err := c.waitCertificate(ctx, "ssl", 2*time.Minute); err != nil {
		return err
	}
	steps := []struct {
		method, path string
		body         map[string]string
	}{
		{"POST", "/ip/service/set", map[string]string{".id": "www-ssl", "disabled": "no", "certificate": "ssl"}},
		{"POST", "/ip/service/set", map[string]string{".id": "api-ssl", "disabled": "no", "certificate": "ssl"}},
		{"PUT", "/interface/bridge", map[string]string{"name": "bridge"}},
		{"PUT", "/ip/pool", map[string]string{"name": "dhcp", "ranges": "192.168.88.100-192.168.88.200"}},
		{"PUT", "/interface/wireguard", map[string]string{"name": "wg1"}},
		{"PUT", "/interface/list", map[string]string{"name": "list"}},
	}
	for _, st := range steps {
		if st.method == "PUT" {
			if has, err := c.has(ctx, st.path, st.body["name"]); err != nil {
				return err
			} else if has {
				continue
			}
		}
		if err := c.rest(ctx, st.method, st.path, st.body); err != nil {
			return err
		}
	}
	return nil
}

// has tells whether the menu has an item of that name. An answer that is no
// list is logged and asked for again: a CHR that has just booted (seen on
// 7.24.8 and 7.26rc2) sometimes answers the first lookup with the {"ret":"*1"} of
// the add before it, status 200.
func (c *routerClient) has(ctx context.Context, path, name string) (bool, error) {
	for attempt := 1; ; attempt++ {
		var items []map[string]string
		err := c.call(ctx, http.MethodGet, c.base+"/rest"+path+"?name="+name, nil, &items)
		if err == nil {
			return len(items) > 0, nil
		}
		var wrongType *json.UnmarshalTypeError
		if attempt == 3 || !errors.As(err, &wrongType) {
			return false, err
		}
		noticef("lookup %d of 3 answered with no list: %v", attempt, err)
		if err := sleep(ctx, 2*time.Second); err != nil {
			return false, err
		}
	}
}

// waitCertificate waits until the named certificate carries a private key and
// a fingerprint: certificate/sign answers before the signed certificate
// exists (seen on arm64 under TCG).
func (c *routerClient) waitCertificate(ctx context.Context, name string, timeout time.Duration) error {
	t0 := time.Now()
	for {
		var certs []map[string]string
		err := c.call(ctx, http.MethodGet, c.base+"/rest/certificate?name="+name, nil, &certs)
		if err == nil && len(certs) == 1 && certs[0]["private-key"] == "true" && certs[0]["fingerprint"] != "" {
			logf("  certificate '%s' signed after %s", name, time.Since(t0).Round(time.Second))
			return nil
		}
		if time.Since(t0) > timeout {
			return fmt.Errorf("certificate '%s' not signed after %s (%v)", name, timeout, err)
		}
		if err := sleep(ctx, time.Second); err != nil {
			return err
		}
	}
}

// waitTLS waits until www-ssl answers over HTTPS and api-ssl accepts
// connections.
func (c *routerClient) waitTLS(ctx context.Context, httpsPort, apisPort int, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	url := "https://127.0.0.1:" + strconv.Itoa(httpsPort) + "/rest/system/resource"
	for {
		err := c.call(ctx, http.MethodGet, url, nil, nil)
		if err == nil {
			var conn net.Conn
			conn, err = net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(apisPort), 3*time.Second)
			if err == nil {
				conn.Close()
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("www-ssl/api-ssl not reachable after provisioning: %v", err)
		}
		if err := sleep(ctx, time.Second); err != nil {
			return err
		}
	}
}

// enableDeviceMode turns on device-mode features (container, ...). RouterOS
// applies /system/device-mode/update only after a power cycle that happens
// while the update request is still waiting for it, so the request is left
// open while powerCycle kills and restarts QEMU on the same disk. An update
// that did not take is tried again, up to three times.
func (c *routerClient) enableDeviceMode(ctx context.Context, features []string, powerCycle func() error,
	timeout time.Duration, alive func() bool) error {
	var err error
	for attempt := 1; attempt <= 3; attempt++ {
		if err = c.updateDeviceMode(ctx, features, powerCycle, timeout, alive); err == nil || ctx.Err() != nil {
			return err
		}
		logf("  device-mode attempt %d: %v", attempt, err)
	}
	return err
}

func (c *routerClient) updateDeviceMode(ctx context.Context, features []string, powerCycle func() error,
	timeout time.Duration, alive func() bool) error {
	body := map[string]string{}
	for _, f := range features {
		body[f] = "yes"
	}
	updateCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		// Never answers: the router goes down while it waits.
		_ = c.call(updateCtx, "POST", c.base+"/rest/system/device-mode/update", body, nil)
	}()
	deadline := time.Now().Add(time.Minute)
	for {
		var mode map[string]string
		err := c.call(ctx, "GET", c.base+"/rest/system/device-mode", nil, &mode)
		// While the update waits, the www service answers every other
		// request with "Session closed".
		if err != nil && strings.Contains(err.Error(), "Session closed") {
			break
		}
		if err != nil {
			return err
		}
		if mode["attempt-count"] != "" && mode["attempt-count"] != "0" {
			break
		}
		if time.Now().After(deadline) {
			return errors.New("device-mode update did not start")
		}
		if err := sleep(ctx, time.Second); err != nil {
			return err
		}
	}
	logf("  device-mode update pending; power cycle")
	if err := powerCycle(); err != nil {
		return err
	}
	cancel()
	if err := c.waitREST(ctx, timeout, alive); err != nil {
		return err
	}
	var mode map[string]string
	if err := c.call(ctx, "GET", c.base+"/rest/system/device-mode", nil, &mode); err != nil {
		return err
	}
	for _, f := range features {
		if mode[f] != "true" && mode[f] != "yes" {
			return fmt.Errorf("device-mode %s is %q after the power cycle", f, mode[f])
		}
	}
	logf("  device-mode: %s enabled", strings.Join(features, ", "))
	return nil
}
