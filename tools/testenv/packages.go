package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Extra packages. A CHR image carries only the routeros package; some
// resources need more (routeros_interface_veth, and the tests that build on
// it, need container). Packages are downloaded once, checked against
// MikroTik's sha256 and cached next to the image, then fetched by the router
// from the host during up and activated by a reboot.

// defaultPackages are installed unless PACKAGES says otherwise.
const defaultPackages = "container"

// parsePackages reads PACKAGES: a comma-separated list, "none" for none,
// unset for defaultPackages.
func parsePackages(v string, set bool) []string {
	if !set {
		v = defaultPackages
	}
	var pkgs []string
	for _, p := range strings.Split(v, ",") {
		p = strings.TrimSpace(p)
		if p != "" && p != "none" {
			pkgs = append(pkgs, p)
		}
	}
	return pkgs
}

// packageFile is the name MikroTik publishes a package under.
func packageFile(pkg, version, arch string) string {
	if arch == "arm64" {
		return pkg + "-" + version + "-arm64.npk"
	}
	return pkg + "-" + version + ".npk"
}

// ensurePackage makes sure the package is in the cache and matches the
// published sha256.
func ensurePackage(ctx context.Context, cacheDir, pkg, version, arch string) (string, error) {
	name := packageFile(pkg, version, arch)
	path := filepath.Join(cacheDir, version, name)
	url := downloadURL + "/" + version + "/" + name

	body, err := httpGet(ctx, url+".sha256", 30*time.Second)
	if err != nil {
		return "", fmt.Errorf("cannot fetch the checksum of package %s: %w", name, err)
	}
	f := strings.Fields(string(body))
	if len(f) == 0 || len(f[0]) != 64 {
		return "", fmt.Errorf("unexpected checksum file at %s.sha256", url)
	}
	want := strings.ToLower(f[0])
	if got, err := sha256File(path); err == nil && got == want {
		logf("Package: %s (cached)", path)
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	logf("Download: %s", url)
	part, err := tempPath(path)
	if err != nil {
		return "", err
	}
	defer os.Remove(part)
	if err := download(ctx, url, part); err != nil {
		return "", err
	}
	got, err := sha256File(part)
	if err != nil {
		return "", err
	}
	if got != want {
		return "", fmt.Errorf("sha256 mismatch for %s: got %s, want %s", name, got, want)
	}
	if err := os.Rename(part, path); err != nil {
		return "", err
	}
	logf("Package: %s (sha256 %s OK)", path, want)
	return path, nil
}

// qemuHostAddr is the host as seen from a QEMU user-mode guest; it reaches
// the host's 127.0.0.1.
const qemuHostAddr = "10.0.2.2"

// installPackages serves files on 127.0.0.1 for as long as the router needs
// to fetch them, reboots the router to activate them and waits until REST
// answers again with every package listed.
func (c *routerClient) installPackages(ctx context.Context, files map[string]string, timeout time.Duration, alive func() bool) error {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	for _, path := range files {
		p := path
		mux.HandleFunc("/"+filepath.Base(p), func(w http.ResponseWriter, r *http.Request) {
			http.ServeFile(w, r, p)
		})
	}
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(l) }()
	port := l.Addr().(*net.TCPAddr).Port

	for _, path := range files {
		name := filepath.Base(path)
		var result []map[string]string
		err := c.call(ctx, http.MethodPost, c.base+"/rest/tool/fetch", map[string]string{
			"url":      fmt.Sprintf("http://%s:%d/%s", qemuHostAddr, port, name),
			"dst-path": name,
		}, &result)
		if err != nil {
			srv.Close()
			return fmt.Errorf("router could not fetch %s: %w", name, err)
		}
		if len(result) == 0 || result[len(result)-1]["status"] != "finished" {
			srv.Close()
			return fmt.Errorf("router could not fetch %s: %v", name, result)
		}
		logf("  fetched %s", name)
	}
	srv.Close()

	// The reboot request may get no answer: the router goes down meanwhile.
	_ = c.call(ctx, http.MethodPost, c.base+"/rest/system/reboot", map[string]string{}, nil)
	logf("  rebooting to activate %d package(s)", len(files))
	if err := c.waitDown(ctx, time.Minute); err != nil {
		return err
	}
	if err := c.waitREST(ctx, timeout, alive); err != nil {
		return err
	}
	var installed []map[string]string
	if err := c.call(ctx, http.MethodGet, c.base+"/rest/system/package", nil, &installed); err != nil {
		return err
	}
	have := map[string]bool{}
	for _, p := range installed {
		have[p["name"]] = true
	}
	for pkg := range files {
		if !have[pkg] {
			return fmt.Errorf("package %s is not installed after the reboot", pkg)
		}
	}
	return nil
}

// waitDown waits until REST stops answering (the router is rebooting).
func (c *routerClient) waitDown(ctx context.Context, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	probe := &http.Client{Timeout: 2 * time.Second}
	for time.Now().Before(deadline) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/rest/system/resource", nil)
		req.SetBasicAuth("admin", "")
		res, err := probe.Do(req)
		if err != nil {
			return nil
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return nil
		}
		if err := sleep(ctx, time.Second); err != nil {
			return err
		}
	}
	return errors.New("router did not go down for the reboot")
}
