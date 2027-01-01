// Command testenv runs disposable RouterOS CHR routers in QEMU for the
// acceptance tests. Design and rationale: adr/0001-test-environment.md.
//
// It is normally driven through make (testenv-versions, testenv-up,
// testenv-env, testenv-list, testenv-down, testacc), but can be run directly:
//
//	go run ./tools/testenv versions
//	CHANNEL=stable ARCH=x86_64 NAME=foo go run ./tools/testenv up
//	eval "$(NAME=foo go run ./tools/testenv env)"
//	go run ./tools/testenv list
//	NAME=foo go run ./tools/testenv down
//	go run ./tools/testenv check      (CHANNEL=stable for one channel)
//	NAME=foo go run ./tools/testenv smoke
//	go run ./tools/testenv examples
//	PARTS=2 go run ./tools/testenv plan
//	gh run view <run> --log | go run ./tools/testenv times
//	RUN=^TestAccIpPool RELEASES=stable,7.24.8 go run ./tools/testenv select
//
// Settings come from environment variables:
//
//	CHANNEL   long-term | stable | testing | development (default: stable)
//	VERSION   exact RouterOS version, e.g. 7.25.3; wins over CHANNEL
//	ARCH      x86_64 | arm64 (default: x86_64)
//	NAME      instance name (default: name of the git worktree or directory)
//	ACCEL     kvm | tcg (default: kvm if /dev/kvm is usable, else tcg)
//	BOOT_TIMEOUT  seconds to wait for the router to boot (default: 300)
//	PACKAGES  extra packages: comma-separated, all or none
//	          (default: container,wireless,user-manager,zerotier,iot,
//	          rose-storage,tr069-client)
//	DEVICE_MODE  device-mode features to enable, comma-separated, e.g.
//	          container (default: none). Each needs a power cycle of the VM.
//	          With container, the router also gets the image of the
//	          container test from the host (container.go).
//	ROUTEROS_CHR_CACHE  cache directory (default: ~/.cache/routeros-chr)
//	QEMU_EFI_CODE, QEMU_EFI_VARS  arm64 UEFI firmware (default: searched)
//
// The ports are served by a small proxy process in front of QEMU's port
// forwarding (see proxy.go). Every port listens on 127.0.0.1 only: the router
// has user admin with an empty password and must never be reachable from the
// network.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const usage = `usage: testenv <command>

commands:
  versions   print the RouterOS version behind each release channel
  up         download/verify the image, boot a router, provision it, wait until ready
  env        print the export ROS_* lines for the router
  list       list routers: name, version, arch, state, ports
  down       stop the router and delete its overlay and state
  proxy      (internal) serve the router's public ports; started by up
  check      acceptance tests and smoke test on fresh routers of every
             channel (or of CHANNEL/VERSION); see check.go for settings
  plan       print which router of check runs each test (SHARDS, PARTS, RUN),
             without starting one
  select     plan a CI run of selected tests (RUN, a regular expression, and
             RELEASES, channels or versions): its jobs, as a matrix
  times      update tools/testenv/times.txt, by which check splits the tests,
             from the output of check or logs of CI on stdin
  unit       the tests of the provider that need no router, or those of PART
  unit-times
             update tools/testenv/unit_times.txt, by which unit splits the
             tests, from logs of CI on stdin
  smoke      terraform apply/plan/destroy of tools/testenv/smoke on NAME
  examples   terraform validate of every example (no router)
  provision-hardware
             add the items of up to a real test router at ROS_PROBE_HOST
             (ROS_USERNAME, ROS_PASSWORD) that has the marker certificate
             routeros-testenv, for tools/schema_changes -hardware, and
             the image of the container test if it can run containers

settings (environment): CHANNEL, VERSION, ARCH, NAME, ACCEL, BOOT_TIMEOUT,
PACKAGES, DEVICE_MODE, ROUTEROS_CHR_CACHE, QEMU_EFI_CODE, QEMU_EFI_VARS; check also
SHARDS, PART, RUN, MUST_RUN, TESTACC_TIMEOUT, OUT, ROS_STRICT_SCHEMA; smoke and examples
TERRAFORM
`

// settings holds everything read from the environment.
type settings struct {
	channel     string // empty: not given
	version     string // empty: not given
	arch        string // empty: not given
	name        string // empty: not given
	accel       string // empty: auto
	bootTimeout time.Duration
	cacheDir    string
	efiCode     string
	efiVars     string
	packages    []string // extra packages to install
	deviceMode  []string // device-mode features to enable
}

func loadSettings() (*settings, error) {
	s := &settings{
		channel: os.Getenv("CHANNEL"),
		version: os.Getenv("VERSION"),
		arch:    os.Getenv("ARCH"),
		name:    os.Getenv("NAME"),
		accel:   os.Getenv("ACCEL"),
		efiCode: os.Getenv("QEMU_EFI_CODE"),
		efiVars: os.Getenv("QEMU_EFI_VARS"),
	}
	pkgs, set := os.LookupEnv("PACKAGES")
	s.packages = parsePackages(pkgs, set)
	for _, f := range strings.Split(os.Getenv("DEVICE_MODE"), ",") {
		if f = strings.TrimSpace(f); f != "" && f != "none" {
			s.deviceMode = append(s.deviceMode, f)
		}
	}
	s.bootTimeout = 300 * time.Second
	if v := os.Getenv("BOOT_TIMEOUT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("invalid BOOT_TIMEOUT %q (seconds)", v)
		}
		s.bootTimeout = time.Duration(n) * time.Second
	}
	s.cacheDir = os.Getenv("ROUTEROS_CHR_CACHE")
	if s.cacheDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		s.cacheDir = filepath.Join(home, ".cache", "routeros-chr")
	}
	return s, nil
}

func (s *settings) instancesDir() string { return filepath.Join(s.cacheDir, "instances") }

// logOut is where logf writes; tests replace it.
var logOut io.Writer = os.Stderr

// logf writes progress to stderr; stdout is reserved for data (env, list).
func logf(format string, a ...any) {
	fmt.Fprintf(logOut, format+"\n", a...)
}

// noticePrefix marks a line of up that check repeats in its summary.
const noticePrefix = "Notice: "

// noticef logs what went another way than it should, though the router may
// be fine: something worked around, or left out.
func noticef(format string, a ...any) {
	logf(noticePrefix+format, a...)
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	s, err := loadSettings()
	if err == nil {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		err = run(ctx, s, os.Args[1], os.Stdout)
		stop()
	}
	var ue usageError
	switch {
	case errors.As(err, &ue):
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	case err != nil:
		logf("testenv: error: %v", err)
		os.Exit(1)
	}
}

type usageError struct{}

func (usageError) Error() string { return "usage" }

func run(ctx context.Context, s *settings, cmd string, out io.Writer) error {
	switch cmd {
	case "versions":
		return cmdVersions(ctx, out)
	case "up":
		return cmdUp(ctx, s)
	case "env":
		return cmdEnv(s, out)
	case "list":
		return cmdList(s, out)
	case "down":
		return cmdDown(s)
	case "proxy":
		return cmdProxy(ctx, s)
	case "check":
		return cmdCheck(ctx, s, out)
	case "plan":
		return cmdPlan(ctx, out)
	case "select":
		return cmdSelect(ctx, out)
	case "times":
		root, err := repoRoot()
		if err != nil {
			return err
		}
		return cmdTimes(os.Stdin, filepath.Join(root, timesPath))
	case "unit":
		return cmdUnit(ctx, out)
	case "unit-times":
		root, err := repoRoot()
		if err != nil {
			return err
		}
		return cmdUnitTimes(os.Stdin, filepath.Join(root, unitTimesPath))
	case "smoke":
		return cmdSmoke(ctx, s, out)
	case "examples":
		return cmdExamples(ctx, out)
	case "provision-hardware":
		return cmdProvisionHardware(ctx, s)
	default:
		return usageError{}
	}
}
