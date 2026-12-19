package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// RouterOS command tree as /console/inspect describes it, with every package
// installed, published by tikoci/restraml for every release: built on x86
// CHR, and on arm64 CHR, which has some features x86 lacks (Back to Home,
// ZeroTier, some RouterBOARD menus). Real devices add the rest: device.go.
var inspectURLs = []string{
	"https://tikoci.dev/restraml/%s/extra/inspect.json",
	"https://tikoci.dev/restraml/%s/extra/deep-inspect.arm64.json",
}

type Schema map[string]any

var channels = []string{"long-term", "stable", "testing", "development"}

var httpClient = &http.Client{Timeout: 2 * time.Minute}

// resolve turns a channel name into the newest RouterOS version on it; a
// version is returned as is.
func resolve(v string) (string, error) {
	if !slices.Contains(channels, v) {
		return v, nil
	}
	resp, err := httpClient.Get("https://upgrade.mikrotik.com/routeros/NEWESTa7." + v)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 256))
	if err != nil || resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("version of channel %s: HTTP %d %v", v, resp.StatusCode, err)
	}
	version, _, _ := strings.Cut(strings.TrimSpace(string(b)), " ")
	if !regexp.MustCompile(`^7\.\d+(\.\d+)?((beta|rc)\d+)?$`).MatchString(version) {
		return "", fmt.Errorf("version of channel %s: unexpected answer %q", v, b)
	}
	return version, nil
}

// cacheDir is where downloaded schemas are kept.
func cacheDir() string {
	if d := os.Getenv("ROUTEROS_CHR_CACHE"); d != "" {
		return filepath.Join(d, "schema")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".cache", "routeros-chr", "schema")
}

// load returns the schema of a RouterOS version, the union of the x86 and
// arm64 trees, downloading each once.
func load(version string) (Schema, error) {
	var merged Schema
	for i, url := range inspectURLs {
		path := filepath.Join(cacheDir(), fmt.Sprintf("%s.%d.json", version, i))
		b, err := os.ReadFile(path)
		if err != nil {
			if b, err = download(fmt.Sprintf(url, version)); err != nil {
				return nil, fmt.Errorf("schema of RouterOS %s: %w", version, err)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
				_ = os.WriteFile(path, b, 0o644)
			}
		}
		var s Schema
		if err := json.Unmarshal(b, &s); err != nil {
			return nil, fmt.Errorf("schema of RouterOS %s: %w", version, err)
		}
		if merged == nil {
			merged = s
		} else {
			mergeInto(merged, s)
		}
	}
	return merged, nil
}

// mergeInto adds to dst what only src has.
func mergeInto(dst, src map[string]any) {
	for k, v := range src {
		d, ok := dst[k]
		if !ok {
			dst[k] = v
			continue
		}
		dm, ok1 := d.(map[string]any)
		sm, ok2 := v.(map[string]any)
		if ok1 && ok2 {
			mergeInto(dm, sm)
		}
	}
}

func download(url string) ([]byte, error) {
	resp, err := httpClient.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

// node returns the directory at path (e.g. /ip/address), or nil.
func (s Schema) node(path string) map[string]any {
	var n map[string]any = s
	for _, part := range strings.Split(strings.Trim(path, "/"), "/") {
		next, ok := n[part].(map[string]any)
		if !ok {
			return nil
		}
		n = next
	}
	return n
}

// args returns the arguments the add and set commands at path take.
func (s Schema) args(path string) (map[string]bool, bool) {
	dir := s.node(path)
	if dir == nil {
		return nil, false
	}
	args := map[string]bool{}
	for _, cmd := range []string{"add", "set"} {
		c, ok := dir[cmd].(map[string]any)
		if !ok {
			continue
		}
		for name, v := range c {
			if m, ok := v.(map[string]any); ok && m["_type"] == "arg" {
				args[name] = true
			}
		}
	}
	return args, true
}
