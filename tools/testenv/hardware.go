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
	if ip == nil || !ip.IsPrivate() && !ip.IsLinkLocalUnicast() {
		return fmt.Errorf("ROS_PROBE_HOST=%q: not an IP address of a private network", host)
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
	// and no www-ssl yet: the first provisioning, which makes them, goes over
	// plain HTTP on the cable to the router; any later one over HTTPS.
	probe, cancel := context.WithTimeout(ctx, 10*time.Second)
	err := c.call(probe, "GET", c.base+"/rest/system/resource", nil, nil)
	cancel()
	if err != nil {
		fmt.Fprintf(os.Stderr, "no HTTPS on %s yet (%v): provisioning over plain HTTP\n", host, err)
		c.base = "http://" + net.JoinHostPort(host, "80")
	}
	return provisionHardware(ctx, c, host, s.cacheDir)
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
