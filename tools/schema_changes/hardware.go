package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"regexp"
	"strings"

	"github.com/go-routeros/routeros/v3"
)

// The probe and the syntax dump on a real router, for the menus a CHR has
// no hardware for (wireless, LTE, the switch chip, LEDs). A real router is
// never found by accident: -hardware names it, ROS_PROBE_HOST is an address
// of a private network, and the router has the testenv marker, added by hand
// (/certificate add name=routeros-testenv common-name=routeros-testenv).
// The probe also wants the router reset without its default configuration
// and the management address on ether1 itself, which it leaves alone, and
// the items of testenv-up (go run ./tools/testenv provision-hardware), so it
// sees what it sees on a CHR.
var hardware = flag.String("hardware", "", "With -list-probe or -syntax-dump: probe a real test router at "+
	"ROS_PROBE_HOST instead of make testenv-env; the name goes into the file names (<version>-<name>)")

var reHardwareName = regexp.MustCompile(`^[a-z0-9]+$`)

// hardwareBoards: the board-name (/system/resource) of each real test router
// of -hardware. The probe takes samples from the syntax dump of the name
// (cpu-frequency, LED names) and writes the lists file of the name, so the
// router it reaches must be that one: it stops before any write if not.
var hardwareBoards = map[string]string{"hapac3": "RBD53GR-5HacD2HnD", "hapax3": "hAP ax^3"}

// checkHardwareBoard fails unless the router is the one -hardware names.
func checkHardwareBoard(name, board string) error {
	want, ok := hardwareBoards[name]
	if !ok {
		return fmt.Errorf("-hardware %s: not in hardwareBoards (hardware.go), add its board-name there", name)
	}
	if board != want {
		return fmt.Errorf("-hardware %s is a %s, but the router is a %s: probe it under its own name", name, want, board)
	}
	return nil
}

// hardwareAddress is the API address of the real router of -hardware: api-ssl
// (8729), which make testenv-provision-hardware turns on, so the password
// does not cross the network in clear text.
func hardwareAddress(name string) (string, error) {
	if !reHardwareName.MatchString(name) {
		return "", fmt.Errorf("-hardware %q: lower case letters and digits only (hapac3)", name)
	}
	host := os.Getenv("ROS_PROBE_HOST")
	ip := net.ParseIP(host)
	if ip == nil {
		return "", errors.New("-hardware: ROS_PROBE_HOST is not an IP address of the test router")
	}
	// IPv4 only: the probe checks the management address in /ip/address,
	// and a link-local IPv6 address needs a zone to be reached.
	if ip.To4() == nil {
		return "", fmt.Errorf("-hardware: %s is not an IPv4 address", host)
	}
	if !ip.IsPrivate() && !ip.IsLinkLocalUnicast() {
		return "", fmt.Errorf("-hardware: %s is not an address of a private network", host)
	}
	return net.JoinHostPort(host, "8729"), nil
}

// dialAPI connects to the router of the probe or the syntax dump: the CHR of
// make testenv-up over the API on 127.0.0.1, a real router (-hardware) over
// api-ssl. Its certificate is the self-signed one of provisioning, so it is
// not verified: TLS keeps the password off the cable, the address and
// routeros-testenv say it is the test router.
func dialAPI(ctx context.Context, address, user, password string) (*routeros.Client, error) {
	if *hardware == "" {
		return routeros.DialContext(ctx, address, user, password)
	}
	c, err := routeros.DialTLSContext(ctx, address, user, password, &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		return nil, fmt.Errorf("api-ssl of %s (make testenv-provision-hardware turns it on): %w", address, err)
	}
	return c, nil
}

// hardwareVersion names the files of a real router: its version and the
// name of -hardware (7.25.3-hapac3), whatever its architecture.
func hardwareVersion(version, name string) string {
	return strings.TrimSuffix(version, "-arm64") + "-" + name
}

// bareRouter fails unless a real router looks reset without its default
// configuration, with host on ether1 itself: the probe protects only what
// names ether1, so a management address on a bridge, or ether1 in one,
// would be cut off, and the default firewall could lock it out. A bridge
// without ether1 is fine (testenv provision-hardware adds one).
func bareRouter(ctx context.Context, r probeRouter, host string) error {
	reset := "reset it without the default configuration (/system reset-configuration no-defaults=yes) " +
		"and put the address on ether1"
	addrs, _, err := r.run(ctx, "/ip/address/print")
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	on := ""
	for _, a := range addrs {
		if _, n, err := net.ParseCIDR(a["address"]); err == nil && n.Contains(ip) {
			on = a["interface"]
		}
	}
	if on != "ether1" {
		return fmt.Errorf("the address of %s is on %q, not on ether1: %s", host, on, reset)
	}
	ports, _, err := r.run(ctx, "/interface/bridge/port/print")
	if err != nil {
		return err
	}
	for _, p := range ports {
		if p["interface"] == "ether1" {
			return fmt.Errorf("ether1 is a port of %s: %s", p["bridge"], reset)
		}
	}
	for _, menu := range []string{"/ip/firewall/filter", "/ip/firewall/nat"} {
		rows, _, err := r.run(ctx, menu+"/print")
		if err != nil {
			return err
		}
		if len(rows) > 0 {
			return fmt.Errorf("%s has %d item(s): %s", menu, len(rows), reset)
		}
	}
	return nil
}
