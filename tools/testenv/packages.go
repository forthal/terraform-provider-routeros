package main

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Extra packages come from the release's all_packages zip, cached next to
// the image; the router fetches them from the host and reboots.

// defaultPackages are the packages provider resources use: container
// (routeros_container*, routeros_interface_veth), wireless (routeros_capsman_*,
// routeros_interface_wireless*), user-manager (routeros_user_manager_*),
// zerotier (routeros_zerotier*, arm64 only), iot (routeros_iot_mqtt_*),
// rose-storage (routeros_disk, routeros_file_*) and tr069-client
// (routeros_tr069_client). A default package the architecture lacks is
// skipped.
var defaultPackages = []string{"container", "wireless", "user-manager", "zerotier", "iot", "rose-storage", "tr069-client"}

// hardwarePackages are drivers for real hardware; PACKAGES=all leaves them
// out (wifi-qcom also conflicts with wireless).
var hardwarePackages = map[string]bool{"wifi-qcom": true, "wifi-qcom-be": true, "switch-marvell": true, "extra-nic": true}

// parsePackages reads PACKAGES: a comma-separated list, "all", "none" or
// unset for defaultPackages.
func parsePackages(v string, set bool) []string {
	if !set {
		return defaultPackages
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

func packagesZip(version, arch string) string {
	if arch == "arm64" {
		return "all_packages-arm64-" + version + ".zip"
	}
	return "all_packages-x86-" + version + ".zip"
}

// packageName: container-7.25.3.npk and container-7.25.3-arm64.npk hold container.
func packageName(file, version string) string {
	name := strings.TrimSuffix(strings.TrimSuffix(file, ".npk"), "-arm64")
	return strings.TrimSuffix(name, "-"+version)
}

// ensurePackages returns the .npk file of each wanted package.
func ensurePackages(ctx context.Context, cacheDir string, wanted []string, version, arch string) (map[string]string, error) {
	files := map[string]string{}
	if len(wanted) == 0 {
		return files, nil
	}
	dir := filepath.Join(cacheDir, version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	zipName := packagesZip(version, arch)
	zipPath := filepath.Join(dir, zipName)
	if _, err := ensureZip(ctx, downloadURL+"/"+version+"/"+zipName, zipPath); err != nil {
		return nil, err
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	inZip := map[string]string{} // package -> file in the zip
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, ".npk") {
			inZip[packageName(f.Name, version)] = f.Name
		}
	}
	zr.Close()

	var pkgs []string
	for _, p := range wanted {
		if p != "all" {
			pkgs = append(pkgs, p)
			continue
		}
		for name := range inZip {
			if !hardwarePackages[name] {
				pkgs = append(pkgs, name)
			}
		}
	}
	isDefault := map[string]bool{}
	for _, p := range defaultPackages {
		isDefault[p] = true
	}
	for _, p := range pkgs {
		entry, ok := inZip[p]
		switch {
		case ok:
		case isDefault[p]:
			logf("Package: %s skipped, not published for %s", p, arch)
			continue
		default:
			return nil, fmt.Errorf("package %s is not in %s", p, zipName)
		}
		path := filepath.Join(dir, arch, entry)
		if _, err := os.Stat(path); err != nil {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return nil, err
			}
			if err := unzipEntry(zipPath, entry, path); err != nil {
				return nil, err
			}
		}
		files[p] = path
	}
	return files, nil
}

// qemuHostAddr is the host's 127.0.0.1 as seen from a QEMU user-mode guest.
const qemuHostAddr = "10.0.2.2"

// installPackages has the router fetch the package files from the host,
// reboots the router to activate them and waits until REST answers again
// with every package listed.
func (c *routerClient) installPackages(ctx context.Context, files map[string]string, timeout time.Duration, alive func() bool) error {
	byName := map[string]string{}
	for _, path := range files {
		byName[filepath.Base(path)] = path
	}
	if err := c.fetchFiles(ctx, "127.0.0.1:0", qemuHostAddr, byName); err != nil {
		return err
	}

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

// fetchFiles serves files (name on the router -> path on the host) on
// listen (host:port; port 0 picks one) for as long as the router needs to
// fetch them, from hostAddr: the host as the router sees it.
func (c *routerClient) fetchFiles(ctx context.Context, listen, hostAddr string, files map[string]string) error {
	l, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	for name, path := range files {
		p := path
		mux.HandleFunc("/"+name, func(w http.ResponseWriter, r *http.Request) {
			http.ServeFile(w, r, p)
		})
	}
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(l) }()
	defer srv.Close()
	port := l.Addr().(*net.TCPAddr).Port

	for _, name := range slices.Sorted(maps.Keys(files)) {
		// A slow router (TCG on a busy host) sometimes ends the fetch with
		// "Session closed" or no status; a second try gets the file.
		var err error
		for attempt := 1; attempt <= 3; attempt++ {
			if err = c.fetchFile(ctx, hostAddr, port, name); err == nil {
				break
			}
			logf("  fetch of %s failed (attempt %d of 3): %v", name, attempt, err)
			if err := sleep(ctx, time.Duration(attempt)*5*time.Second); err != nil {
				return err
			}
		}
		if err != nil {
			return fmt.Errorf("router could not fetch %s: %w", name, err)
		}
		logf("  fetched %s", name)
	}
	return nil
}

// fetchFile has the router download a file from the host.
func (c *routerClient) fetchFile(ctx context.Context, hostAddr string, port int, name string) error {
	var result []map[string]string
	err := c.call(ctx, http.MethodPost, c.base+"/rest/tool/fetch", map[string]string{
		"url":      fmt.Sprintf("http://%s/%s", net.JoinHostPort(hostAddr, strconv.Itoa(port)), name),
		"dst-path": name,
	}, &result)
	if err != nil {
		return err
	}
	if len(result) == 0 || result[len(result)-1]["status"] != "finished" {
		return fmt.Errorf("unexpected result %v", result)
	}
	return nil
}
