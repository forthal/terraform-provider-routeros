package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Overridden in tests.
var (
	upgradeURL  = "https://upgrade.mikrotik.com/routeros"
	downloadURL = "https://download.mikrotik.com/routeros"
)

// channels in the order they are printed.
var channels = []string{"long-term", "stable", "testing", "development"}

var reVersion = regexp.MustCompile(`^\d+\.\d+(\.\d+)?([a-z]+\d+)?$`)

var httpClient = &http.Client{Timeout: 10 * time.Minute}

func httpGet(ctx context.Context, url string, timeout time.Duration) ([]byte, error) {
	return httpGetWith(ctx, httpClient, url, timeout)
}

func httpGetWith(ctx context.Context, c *http.Client, url string, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, res.Status)
	}
	return io.ReadAll(res.Body)
}

// channelVersion returns the newest RouterOS 7 version in a release channel,
// published by MikroTik as "<version> <timestamp>".
func channelVersion(ctx context.Context, channel string) (string, error) {
	return channelVersionWith(ctx, httpClient, channel, 20*time.Second)
}

// channelVersionWith is channelVersion over another client, such as one
// that retries; timeout covers every attempt.
func channelVersionWith(ctx context.Context, c *http.Client, channel string, timeout time.Duration) (string, error) {
	url := upgradeURL + "/NEWESTa7." + channel
	body, err := httpGetWith(ctx, c, url, timeout)
	if err != nil {
		return "", fmt.Errorf("cannot resolve channel %q: %w", channel, err)
	}
	f := strings.Fields(string(body))
	if len(f) == 0 || !reVersion.MatchString(f[0]) {
		if len(body) > 200 {
			body = body[:200]
		}
		return "", fmt.Errorf("unexpected answer for channel %q from %s: %q", channel, url, body)
	}
	return f[0], nil
}

// resolveVersion returns VERSION if set, else the newest version in CHANNEL
// (default stable), and a description of where it came from.
func resolveVersion(ctx context.Context, s *settings) (version, source string, err error) {
	if s.version != "" {
		if !reVersion.MatchString(s.version) {
			return "", "", fmt.Errorf("invalid VERSION %q", s.version)
		}
		return s.version, "pinned by VERSION", nil
	}
	ch := s.channel
	if ch == "" {
		ch = "stable"
	}
	known := false
	for _, c := range channels {
		known = known || c == ch
	}
	if !known {
		return "", "", fmt.Errorf("unknown CHANNEL %q (one of: %s)", ch, strings.Join(channels, " "))
	}
	v, err := channelVersion(ctx, ch)
	return v, "channel " + ch, err
}

func cmdVersions(ctx context.Context, out io.Writer) error {
	for _, ch := range channels {
		v, err := channelVersion(ctx, ch)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "%-12s %s\n", ch, v)
	}
	return nil
}

// imagePath is where the raw disk image of a version/arch is cached.
func imagePath(cacheDir, version, arch string) string {
	suffix := ""
	if arch == "arm64" {
		suffix = "-arm64"
	}
	return filepath.Join(cacheDir, version, "chr-"+version+suffix+".img")
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ensureImage makes sure the raw image of version/arch is in the cache,
// checked against MikroTik's published sha256 of the zip it came from.
func ensureImage(ctx context.Context, cacheDir, version, arch string) (string, error) {
	img := imagePath(cacheDir, version, arch)
	zipPath := img + ".zip"
	okPath := img + ".sha256-ok"
	name := filepath.Base(zipPath)
	url := downloadURL + "/" + version + "/" + name

	if sum, err := os.ReadFile(okPath); err == nil {
		if _, err := os.Stat(img); err == nil {
			logf("Image:   %s (cached, zip sha256 %s)", img, strings.TrimSpace(string(sum)))
			return img, nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(img), 0o755); err != nil {
		return "", err
	}

	want, err := ensureZip(ctx, url, zipPath)
	if err != nil {
		return "", fmt.Errorf("%w (does RouterOS %s exist?)", err, version)
	}

	if err := unzipEntry(zipPath, filepath.Base(img), img); err != nil {
		return "", err
	}
	if err := os.WriteFile(okPath, []byte(want+"\n"), 0o644); err != nil {
		return "", err
	}
	logf("Image:   %s", img)
	return img, nil
}

// ensureZip makes sure zipPath holds the file at url and matches the sha256
// MikroTik publishes next to it (url + ".sha256"); it returns that sha256.
func ensureZip(ctx context.Context, url, zipPath string) (string, error) {
	name := filepath.Base(zipPath)
	body, err := httpGet(ctx, url+".sha256", 30*time.Second)
	if err != nil {
		return "", fmt.Errorf("cannot fetch the checksum of %s: %w", name, err)
	}
	f := strings.Fields(string(body))
	if len(f) == 0 || len(f[0]) != 64 {
		return "", fmt.Errorf("unexpected checksum file at %s.sha256", url)
	}
	want := strings.ToLower(f[0])
	if got, err := sha256File(zipPath); err == nil && got == want {
		logf("Cached:  %s", zipPath)
		return want, nil
	}
	logf("Download: %s", url)
	// A temporary file of its own, so routers started at the same time never
	// write to the same file; the rename is atomic.
	part, err := tempPath(zipPath)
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
	if err := os.Rename(part, zipPath); err != nil {
		return "", err
	}
	logf("sha256:  %s OK", want)
	return want, nil
}

func download(ctx context.Context, url, dst string) error {
	var err error
	for attempt := 1; attempt <= 3; attempt++ {
		if err = downloadOnce(ctx, url, dst); err == nil || ctx.Err() != nil {
			return err
		}
		logf("Download attempt %d failed: %v", attempt, err)
		time.Sleep(time.Duration(attempt) * 2 * time.Second)
	}
	return err
}

func downloadOnce(ctx context.Context, url, dst string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	res, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", url, res.Status)
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, res.Body)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		logf("Downloaded %.1f MB", float64(n)/1e6)
	}
	return err
}

// unzipEntry extracts one file of a zip archive to dst, read-only.
func unzipEntry(zipPath, entry, dst string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != entry {
			continue
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		defer in.Close()
		part, err := tempPath(dst)
		if err != nil {
			return err
		}
		defer os.Remove(part) // no-op after the rename
		out, err := os.OpenFile(part, os.O_WRONLY|os.O_TRUNC, 0)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
		if err := os.Chmod(part, 0o444); err != nil {
			return err
		}
		// rename replaces dst atomically; QEMUs already using the old file
		// keep their open handle.
		return os.Rename(part, dst)
	}
	return fmt.Errorf("%s not found in %s", entry, zipPath)
}

// tempPath creates an empty, uniquely named file next to path and returns
// its name.
func tempPath(path string) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.part")
	if err != nil {
		return "", err
	}
	name := f.Name()
	return name, f.Close()
}
