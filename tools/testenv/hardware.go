package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"
	"time"
)

// cmdProvisionHardware prepares a real test router for the probe of
// tools/schema_changes (-hardware): the items testenv-up adds, so the probe
// and the syntax dump see what they see on a CHR. The router is at
// ROS_PROBE_HOST, an address of a private network, as ROS_USERNAME with
// ROS_PASSWORD, and must have the marker already, added by hand: that is
// what says it is a test router. A router that can run containers also gets
// the image of TestAccContainerTest_basic (container.go), which it fetches
// from the host at the host's address on the router's network.
func cmdProvisionHardware(ctx context.Context, s *settings) error {
	host := os.Getenv("ROS_PROBE_HOST")
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() == nil || !ip.IsPrivate() && !ip.IsLinkLocalUnicast() {
		return fmt.Errorf("ROS_PROBE_HOST=%q: not an IPv4 address of a private network", host)
	}
	c := &routerClient{
		base:     "https://" + net.JoinHostPort(host, "443"),
		user:     os.Getenv("ROS_USERNAME"),
		password: os.Getenv("ROS_PASSWORD"),
		// The certificate is the self-signed one provisioning makes.
		http: &http.Client{Timeout: time.Minute,
			Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}},
	}
	if c.user == "" {
		c.user = "admin"
	}
	// A router reset without its default configuration has no certificate
	// and no www-ssl yet: only then, when 443 refuses the connection, does
	// the first provisioning go over plain HTTP on the cable to the router.
	// Any other failure (a password refused, a timeout, a TLS error) stops
	// it, so the password is never sent in clear text after HTTPS failed.
	probe, cancel := context.WithTimeout(ctx, 10*time.Second)
	err := c.call(probe, "GET", c.base+"/rest/system/resource", nil, nil)
	cancel()
	https := c.base
	switch {
	case err == nil:
	case refused(err):
		fmt.Fprintf(os.Stderr, "no HTTPS on %s yet: the first provisioning goes over plain HTTP\n", host)
		c.base = "http://" + net.JoinHostPort(host, "80")
	default:
		return fmt.Errorf("HTTPS of %s: %w", host, err)
	}
	if err := provisionHardware(ctx, c, host, s.cacheDir); err != nil {
		return err
	}
	// Plain HTTP and the plain API off, over HTTPS, once www-ssl answers:
	// both would send the password in clear. The tests and the probe of a
	// real router use api-ssl and www-ssl.
	c.base = https
	for deadline := time.Now().Add(time.Minute); ; {
		err := c.call(ctx, http.MethodGet, c.base+"/rest/system/resource", nil, nil)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("www-ssl of %s after provisioning: %w", host, err)
		}
		if err := sleep(ctx, 2*time.Second); err != nil {
			return err
		}
	}
	for _, svc := range []string{"www", "api"} {
		if err := c.rest(ctx, "POST", "/ip/service/set", map[string]string{".id": svc, "disabled": "yes"}); err != nil {
			return err
		}
	}
	return nil
}

// refused is a connection the router refused: nothing listens on the port.
func refused(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED)
}

func provisionHardware(ctx context.Context, c *routerClient, host, cacheDir string) error {
	var res map[string]string
	if err := c.call(ctx, http.MethodGet, c.base+"/rest/system/resource", nil, &res); err != nil {
		return err
	}
	if b := res["board-name"]; b == "CHR" || strings.HasPrefix(b, "CHR ") {
		return errors.New("a CHR: make testenv-up provisions it")
	}
	has, err := c.has(ctx, "/certificate", testenvMarker)
	if err != nil {
		return err
	}
	if !has {
		return fmt.Errorf("no certificate %s on the %s: add it by hand on a test router "+
			"(/certificate add name=%[1]s common-name=%[1]s)", testenvMarker, res["board-name"])
	}
	logf("provisioning the %s, RouterOS %s", res["board-name"], res["version"])
	if err := c.provisionItems(ctx); err != nil {
		return err
	}
	// Without the image the test pulls it from the registry: a warning only.
	ok, err := c.provisionHardwareContainer(ctx, cacheDir, res["architecture-name"], host)
	switch {
	case err != nil:
		logf("Warning: no container image on the router: %v", err)
	case ok:
		logf("For TestAccContainerTest_basic: export ROS_TEST_CONTAINER_FILE=%s", containerFile())
	}
	return nil
}
