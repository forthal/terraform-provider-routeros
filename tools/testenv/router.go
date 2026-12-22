package main

import (
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"maps"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Port blocks: base+0 -> 80, +1 -> 443, +2 -> 8728, +3 -> 8729, +4 -> 22 are
// the public ports, served by the proxy (proxy.go); base+5..base+9 are the
// same router ports forwarded by QEMU, used only by the proxy.
// 20000-32749 stays below the ephemeral port ranges of Linux and macOS.
const (
	portMin    = 20000
	portBlock  = 10
	portBlocks = 1275
)

// guestPorts are the router's ports, in the order of a port block.
var guestPorts = []int{80, 443, 8728, 8729, 22}

// instance is one router: its state lives in dir.
type instance struct {
	name string
	dir  string
}

func (i instance) path(file string) string { return filepath.Join(i.dir, file) }

func (i instance) read(file string) string {
	b, _ := os.ReadFile(i.path(file))
	return strings.TrimSpace(string(b))
}

func (i instance) write(file, value string) error {
	return os.WriteFile(i.path(file), []byte(value+"\n"), 0o644)
}

func (i instance) portBase() (int, error) {
	return strconv.Atoi(i.read("port_base"))
}

func (i instance) pid() int {
	pid, _ := strconv.Atoi(i.read("qemu.pid"))
	return pid
}

// running reports whether the QEMU of the instance is alive. It checks the
// command name too, so a recycled PID is never mistaken for our router.
func (i instance) running() bool {
	return processAlive(i.pid(), "qemu")
}

// processAlive reports whether pid runs a command whose name contains comm.
func processAlive(pid int, comm string) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil || p.Signal(syscall.Signal(0)) != nil {
		return false
	}
	out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "comm=").Output()
	return err == nil && strings.Contains(string(out), comm)
}

// stop terminates the proxy and QEMU, politely first.
func (i instance) stop() {
	i.stopProxy()
	if !i.running() {
		return
	}
	p, _ := os.FindProcess(i.pid())
	_ = p.Signal(syscall.SIGTERM)
	for n := 0; n < 20 && i.running(); n++ {
		time.Sleep(500 * time.Millisecond)
	}
	if i.running() {
		_ = p.Kill()
	}
}

var reNameChars = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// instanceName is NAME, or the name of the git worktree (or directory).
func instanceName(name string) (string, error) {
	if name == "" {
		if out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output(); err == nil {
			name = filepath.Base(strings.TrimSpace(string(out)))
		} else if wd, err := os.Getwd(); err == nil {
			name = filepath.Base(wd)
		}
	}
	name = reNameChars.ReplaceAllString(name, "-")
	if name == "" || name == "." || name == ".." {
		return "", fmt.Errorf("invalid NAME %q", name)
	}
	return name, nil
}

func getInstance(s *settings) (instance, error) {
	name, err := instanceName(s.name)
	if err != nil {
		return instance{}, err
	}
	return instance{name: name, dir: filepath.Join(s.instancesDir(), name)}, nil
}

func allInstances(s *settings) []instance {
	entries, _ := os.ReadDir(s.instancesDir())
	var list []instance
	for _, e := range entries {
		in := instance{name: e.Name(), dir: filepath.Join(s.instancesDir(), e.Name())}
		if _, err := in.portBase(); err == nil {
			list = append(list, in)
		}
	}
	return list
}

func portFree(port int) bool {
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return false
	}
	l.Close()
	return true
}

// pickPortBase returns a block of host ports derived from the name, moving on
// to the next block while one is stored by another instance or in use.
func pickPortBase(name string, reserved map[int]bool, free func(int) bool) (int, error) {
	i := int(crc32.ChecksumIEEE([]byte(name)) % portBlocks)
	for tries := 0; tries < portBlocks; tries++ {
		base := portMin + i*portBlock
		ok := !reserved[base]
		for p := base; ok && p < base+portBlock; p++ {
			ok = free(p)
		}
		if ok {
			return base, nil
		}
		i = (i + 1) % portBlocks
	}
	return 0, fmt.Errorf("no free port block in %d-%d", portMin, portMin+portBlocks*portBlock-1)
}

func normArch(arch string) (string, error) {
	switch arch {
	case "", "x86_64", "amd64", "x86":
		return "x86_64", nil
	case "arm64", "aarch64":
		return "arm64", nil
	}
	return "", fmt.Errorf("unknown ARCH %q (x86_64 or arm64)", arch)
}

func hostArch() string {
	switch runtime.GOARCH {
	case "amd64":
		return "x86_64"
	default:
		return runtime.GOARCH
	}
}

// pickAccel returns kvm when /dev/kvm is usable and guest = host
// architecture, else tcg. HVF is never used: CHR arm64 kernel-panics under it
// on Apple Silicon (ADR-0001).
func pickAccel(accel, guest string) (string, error) {
	switch accel {
	case "kvm", "tcg":
		return accel, nil
	case "":
	default:
		return "", fmt.Errorf("unknown ACCEL %q (kvm or tcg)", accel)
	}
	if guest == hostArch() {
		if f, err := os.OpenFile("/dev/kvm", os.O_RDWR, 0); err == nil {
			f.Close()
			return "kvm", nil
		}
	}
	return "tcg", nil
}

func firstFile(paths ...string) string {
	for _, p := range paths {
		if p == "" {
			continue
		}
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// findEFI returns the arm64 UEFI firmware and a template for its variable
// store (empty if none was found).
func findEFI(s *settings, qemu string) (code, vars string, err error) {
	var prefix string
	if p, err := exec.LookPath(qemu); err == nil {
		if p, err = filepath.EvalSymlinks(p); err == nil {
			prefix = filepath.Join(filepath.Dir(p), "..", "share", "qemu", "edk2-aarch64-code.fd")
		}
	}
	code = firstFile(s.efiCode, prefix,
		"/opt/homebrew/share/qemu/edk2-aarch64-code.fd",
		"/usr/local/share/qemu/edk2-aarch64-code.fd",
		"/usr/share/qemu/edk2-aarch64-code.fd",
		"/usr/share/AAVMF/AAVMF_CODE.fd")
	if code == "" {
		return "", "", errors.New("arm64 UEFI firmware not found (install qemu-efi-aarch64, or set QEMU_EFI_CODE)")
	}
	varsName := "edk2-aarch64-vars.fd"
	if filepath.Base(code) == "AAVMF_CODE.fd" {
		varsName = "AAVMF_VARS.fd"
	}
	return code, firstFile(s.efiVars, filepath.Join(filepath.Dir(code), varsName)), nil
}

// qemuArgs builds the QEMU command line. Only the first NIC (ether1) has
// forwarded ports, all bound to 127.0.0.1 at base+5..base+9 (the internal
// half of the port block, behind the proxy); ether2-ether4 exist for the
// tests and are isolated.
func qemuArgs(arch, accel string, base int, dir, efiCode string) []string {
	var args []string
	if arch == "x86_64" {
		args = []string{"qemu-system-x86_64", "-M", "q35"}
		if accel == "kvm" {
			args = append(args, "-accel", "kvm", "-cpu", "host")
		} else {
			args = append(args, "-accel", "tcg,thread=multi", "-cpu", "max")
		}
	} else {
		args = []string{"qemu-system-aarch64", "-M", "virt"}
		if accel == "kvm" {
			args = append(args, "-accel", "kvm", "-cpu", "host")
		} else {
			args = append(args, "-accel", "tcg,thread=multi", "-cpu", "cortex-a72")
		}
		args = append(args,
			"-drive", "if=pflash,format=raw,readonly=on,file="+efiCode,
			"-drive", "if=pflash,format=raw,file="+filepath.Join(dir, "efi-vars.fd"))
	}
	fwd := make([]string, len(guestPorts))
	for i, gp := range guestPorts {
		fwd[i] = fmt.Sprintf("hostfwd=tcp:127.0.0.1:%d-:%d", base+len(guestPorts)+i, gp)
	}
	args = append(args, "-smp", "2", "-m", "1024",
		"-drive", "if=none,id=d0,file="+filepath.Join(dir, "disk.qcow2")+",format=qcow2",
		"-device", "virtio-blk-pci,drive=d0",
		"-netdev", "user,id=n0,"+strings.Join(fwd, ","),
		"-device", "virtio-net-pci,netdev=n0,romfile=")
	// romfile= leaves out the network boot ROM, which CHR does not use and
	// distributions package apart (Ubuntu's ipxe-qemu).
	for i := 1; i <= 3; i++ {
		args = append(args,
			"-netdev", fmt.Sprintf("user,id=n%d,restrict=on", i),
			"-device", fmt.Sprintf("virtio-net-pci,netdev=n%d,romfile=", i))
	}
	args = append(args, serialArgs(dir)...)
	args = append(args, qmpArgs(dir)...)
	return append(args, "-display", "none", "-monitor", "none", "-daemonize", "-pidfile", filepath.Join(dir, "qemu.pid"))
}

var reShellSafe = regexp.MustCompile(`^[A-Za-z0-9_./:=,@%+-]+$`)

// shellLine renders args as one shell command line, quoting only where needed.
func shellLine(args []string) string {
	q := make([]string, len(args))
	for i, a := range args {
		if reShellSafe.MatchString(a) {
			q[i] = a
		} else {
			q[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
	}
	return strings.Join(q, " ")
}

func createVarsStore(dst, template, code string) error {
	if template != "" {
		b, err := os.ReadFile(template)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	}
	// No template: an empty store of the firmware's size; edk2 initialises it.
	st, err := os.Stat(code)
	if err != nil {
		return err
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	if err := f.Truncate(st.Size()); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func cmdUp(ctx context.Context, s *settings) error {
	in, err := getInstance(s)
	if err != nil {
		return err
	}
	arch, err := normArch(s.arch)
	if err != nil {
		return err
	}

	if in.running() {
		cur := fmt.Sprintf("RouterOS %s %s", in.read("version"), in.read("arch"))
		if s.version == "" && s.channel == "" && s.arch == "" {
			logf("Router '%s' is already running: %s.", in.name, cur)
			return nil
		}
		ver, _, err := resolveVersion(ctx, s)
		if err != nil {
			return err
		}
		if ver == in.read("version") && arch == in.read("arch") {
			logf("Router '%s' is already running: %s.", in.name, cur)
			return nil
		}
		return fmt.Errorf("router '%s' already runs %s; stop it first: make testenv-down NAME=%s", in.name, cur, in.name)
	}

	qemu := map[string]string{"x86_64": "qemu-system-x86_64", "arm64": "qemu-system-aarch64"}[arch]
	for _, tool := range []string{qemu, "qemu-img"} {
		if _, err := exec.LookPath(tool); err != nil {
			return fmt.Errorf("%s not found in PATH (install QEMU)", tool)
		}
	}

	ver, source, err := resolveVersion(ctx, s)
	if err != nil {
		return err
	}
	logf("RouterOS: %s (%s), %s", ver, source, arch)
	img, err := ensureImage(ctx, s.cacheDir, ver, arch)
	if err != nil {
		return err
	}
	pkgFiles, err := ensurePackages(ctx, s.cacheDir, s.packages, ver, arch)
	if err != nil {
		return err
	}
	pkgNames := slices.Sorted(maps.Keys(pkgFiles))
	// The image of the container test, which the router then needs no
	// internet for. Without it the test pulls the image: a warning only.
	var containerImage string
	if slices.Contains(s.deviceMode, "container") && pkgFiles["container"] != "" {
		if containerImage, err = ensureContainerImage(ctx, s.cacheDir, arch); err != nil {
			logf("Warning: %v", err)
		}
	}

	// Leftovers of a router that is no longer running: start from scratch.
	if err := os.RemoveAll(in.dir); err != nil {
		return err
	}
	if err := os.MkdirAll(in.dir, 0o755); err != nil {
		return err
	}
	reserved := map[int]bool{}
	for _, other := range allInstances(s) {
		if b, err := other.portBase(); err == nil {
			reserved[b] = true
		}
	}
	base, err := pickPortBase(in.name, reserved, portFree)
	if err != nil {
		return err
	}
	accel, err := pickAccel(s.accel, arch)
	if err != nil {
		return err
	}
	for f, v := range map[string]string{"version": ver, "arch": arch, "accel": accel, "port_base": strconv.Itoa(base),
		"packages": strings.Join(pkgNames, ",")} {
		if err := in.write(f, v); err != nil {
			return err
		}
	}

	if out, err := exec.Command("qemu-img", "create", "-q", "-f", "qcow2",
		"-b", img, "-F", "raw", in.path("disk.qcow2")).CombinedOutput(); err != nil {
		return fmt.Errorf("qemu-img: %v: %s", err, out)
	}
	var efiCode string
	if arch == "arm64" {
		code, vars, err := findEFI(s, qemu)
		if err != nil {
			return err
		}
		if err := createVarsStore(in.path("efi-vars.fd"), vars, code); err != nil {
			return err
		}
		efiCode = code
	}
	args := qemuArgs(arch, accel, base, in.dir, efiCode)
	line := shellLine(args)
	if err := in.write("qemu.cmd", line); err != nil {
		return err
	}

	logf("Name:    %s", in.name)
	logf("Ports:   127.0.0.1:%d http, %d https, %d api, %d api-ssl, %d ssh", base, base+1, base+2, base+3, base+4)
	logf("Accel:   %s", accel)
	logf("QEMU:\n  %s", line)

	t0 := time.Now()
	if out, err := exec.Command(args[0], args[1:]...).CombinedOutput(); err != nil {
		return fmt.Errorf("QEMU failed to start: %v: %s", err, out)
	}
	ready := false
	defer func() {
		// A failure from here on stops QEMU again; the state directory
		// (console log, QEMU command) stays until the next up or down.
		if !ready {
			if ctx.Err() == nil {
				explainFailure(ctx, in, base)
			}
			logf("Stopping QEMU after the failure; console log: %s", in.path("console.log"))
			in.stop()
		}
	}()
	// Right after the start: the guest is still in its firmware.
	links := len(qmpArgs(in.dir)) > 0
	if links {
		if err := setLinks(ctx, in.path("qmp.sock"), false); err != nil {
			return fmt.Errorf("links of ether2-ether4 down: %w", err)
		}
	} else {
		logf("Warning: %s is too long for a control socket; the first boot may miss ether1", in.dir)
	}
	if err := startProxy(in); err != nil {
		return err
	}
	if err := waitPorts(ctx, base, 10*time.Second); err != nil {
		return err
	}

	rc := newRouterClient(base)
	logf("Waiting for REST on %s ...", rc.base)
	if err := rc.waitREST(ctx, s.bootTimeout, in.running); err != nil {
		return err
	}
	if links {
		if err := setLinks(ctx, in.path("qmp.sock"), true); err != nil {
			return fmt.Errorf("links of ether2-ether4 up: %w", err)
		}
	}
	if len(pkgFiles) > 0 {
		logf("REST ready after %s. Installing packages: %s", time.Since(t0).Round(time.Second), strings.Join(pkgNames, ", "))
		if err := rc.installPackages(ctx, pkgFiles, s.bootTimeout, in.running); err != nil {
			return err
		}
	}
	if len(s.deviceMode) > 0 {
		logf("REST ready after %s. Enabling device-mode: %s", time.Since(t0).Round(time.Second), strings.Join(s.deviceMode, ", "))
		powerCycle := func() error {
			if p, err := os.FindProcess(in.pid()); err == nil {
				_ = p.Kill()
			}
			for n := 0; n < 20 && in.running(); n++ {
				time.Sleep(500 * time.Millisecond)
			}
			if out, err := exec.Command(args[0], args[1:]...).CombinedOutput(); err != nil {
				return fmt.Errorf("QEMU failed to start again: %v: %s", err, out)
			}
			return nil
		}
		if err := rc.enableDeviceMode(ctx, s.deviceMode, powerCycle, s.bootTimeout, in.running); err != nil {
			return err
		}
		if err := in.write("device_mode", strings.Join(s.deviceMode, ",")); err != nil {
			return err
		}
	}
	boot := time.Since(t0)
	logf("REST ready after %s. Provisioning:", boot.Round(time.Second))
	t1 := time.Now()
	if err := rc.provision(ctx); err != nil {
		return err
	}
	if containerImage != "" {
		// After the power cycles of device-mode, which could lose a file
		// the router has not written to its disk yet.
		if err := rc.putContainerImage(ctx, containerImage, "127.0.0.1:0", qemuHostAddr); err != nil {
			logf("Warning: no container image on the router: %v", err)
		} else if err := in.write("container_file", containerFile()); err != nil {
			return err
		}
	}
	if err := rc.waitTLS(ctx, base+1, base+3, time.Minute); err != nil {
		return err
	}
	ready = true
	logf("Ready: RouterOS %s %s '%s' (boot %s, provisioning %s, pid %d, proxy pid %d).",
		ver, arch, in.name, boot.Round(time.Second), time.Since(t1).Round(time.Second), in.pid(), in.proxyPid())
	logf("Use it: eval \"$(make -s testenv-env NAME=%s)\"  or  make testacc NAME=%s RUN=<regex>", in.name, in.name)
	return nil
}

// lastLines returns the last n lines of s.
func lastLines(s string, n int) string {
	l := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return strings.Join(l[max(0, len(l)-n):], "\n")
}

var reNumericVersion = regexp.MustCompile(`^\d+\.\d+(\.\d+)?`)

// numericVersion drops a pre-release suffix (7.26rc2 -> 7.26): the tests'
// version gates (testCheckMinVersion) only parse dot-separated numbers.
func numericVersion(version string) string {
	if v := reNumericVersion.FindString(version); v != "" {
		return v
	}
	return version
}

// writeEnv prints the variables the provider and its tests read.
// ROS_VERSION is numeric; ROS_VERSION_FULL keeps a pre-release suffix.
// ROS_ARCH (x86_64 or arm64) lets tests of arm64-only features skip on x86.
// ROS_TEST_CONTAINER_FILE names the image file the container test imports
// (empty: it pulls the image from the registry).
func writeEnv(out io.Writer, version, arch, deviceMode, containerFile string, base int) {
	fmt.Fprintf(out, `export ROS_HOSTURL=https://127.0.0.1:%d
export ROS_USERNAME=admin
export ROS_PASSWORD=
export ROS_INSECURE=true
export ROS_VERSION=%s
export ROS_VERSION_FULL=%s
export ROS_ARCH=%s
export ROS_DEVICE_MODE=%s
export ROS_TEST_CONTAINER_FILE=%s
export ROS_TEST_REST_PORT=%d
export ROS_TEST_API_PORT=%d
export ROS_TEST_APIS_PORT=%d
`, base+1, numericVersion(version), version, arch, deviceMode, containerFile, base+1, base+2, base+3)
}

func cmdEnv(s *settings, out io.Writer) error {
	in, err := getInstance(s)
	if err != nil {
		return err
	}
	if !in.running() || !in.proxyRunning() {
		return fmt.Errorf("router '%s' is not running (make testenv-up NAME=%s)", in.name, in.name)
	}
	base, err := in.portBase()
	if err != nil {
		return err
	}
	writeEnv(out, in.read("version"), in.read("arch"), in.read("device_mode"), in.read("container_file"), base)
	return nil
}

func cmdList(s *settings, out io.Writer) error {
	const format = "%-24s %-10s %-7s %-5s %-8s %-6v %-6v %-6v %-7v %v\n"
	fmt.Fprintf(out, format, "NAME", "VERSION", "ARCH", "ACCEL", "STATE", "HTTP", "HTTPS", "API", "API-SSL", "SSH")
	list := allInstances(s)
	for _, in := range list {
		base, _ := in.portBase()
		state := "stopped"
		switch {
		case in.running() && in.proxyRunning():
			state = "running"
		case in.running():
			state = "noproxy"
		}
		fmt.Fprintf(out, format, in.name, in.read("version"), in.read("arch"), in.read("accel"), state,
			base, base+1, base+2, base+3, base+4)
	}
	if len(list) == 0 {
		logf("(no routers)")
	}
	return nil
}

func cmdDown(s *settings) error {
	in, err := getInstance(s)
	if err != nil {
		return err
	}
	if _, err := os.Stat(in.dir); err != nil {
		logf("Router '%s' does not exist.", in.name)
		return nil
	}
	if in.running() {
		logf("Stopping '%s' (QEMU pid %d) ...", in.name, in.pid())
	}
	in.stop()
	if err := os.RemoveAll(in.dir); err != nil {
		return err
	}
	logf("Router '%s' removed.", in.name)
	return nil
}
