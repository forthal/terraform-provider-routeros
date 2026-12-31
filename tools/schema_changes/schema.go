package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/go-retryablehttp"
)

// RouterOS command tree as /console/inspect describes it, with every package
// installed, published by tikoci/restraml for every release: built on x86
// CHR, and on arm64 CHR, which has some features x86 lacks (Back to Home,
// ZeroTier, some RouterBOARD menus). Real devices add the rest: device.go.
var inspectTrees = []struct{ arch, url string }{
	{"x86", "https://tikoci.dev/restraml/%s/extra/inspect.json"},
	{"arm64", "https://tikoci.dev/restraml/%s/extra/deep-inspect.arm64.json"},
}

type Schema map[string]any

var channels = []string{"long-term", "stable", "testing", "development"}

var httpClient = retryingClient(2 * time.Second)

// retryingClient tries three times when the connection fails or the server
// answers 5xx or 429. A 404 is an answer. The server may ask to wait longer
// (Retry-After), but not for more than 5*wait.
func retryingClient(wait time.Duration) *http.Client {
	c := retryablehttp.NewClient()
	c.RetryMax = 2
	c.RetryWaitMin, c.RetryWaitMax = wait, 5*wait
	c.Backoff = func(least, most time.Duration, n int, resp *http.Response) time.Duration {
		return min(retryablehttp.DefaultBackoff(least, most, n, resp), most)
	}
	c.HTTPClient.Timeout = time.Minute
	c.Logger = nil
	// The last answer, so that the error names its status.
	c.ErrorHandler = func(resp *http.Response, err error, _ int) (*http.Response, error) {
		if resp != nil {
			return resp, nil
		}
		return nil, err
	}
	return c.StandardClient()
}

// errNotPublished is a 404: tikoci publishes a schema hours or days after the
// release, and leaves some releases out.
var errNotPublished = errors.New("not published")

// notPublishedError says which tree of which version is not published.
type notPublishedError struct{ version, arch string }

func (e notPublishedError) Error() string {
	return fmt.Sprintf("the %s schema of RouterOS %s is not published", e.arch, e.version)
}

func (e notPublishedError) Unwrap() error { return errNotPublished }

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
// arm64 trees, downloading each once. Only what is a schema is kept.
func load(version string) (Schema, error) {
	var merged Schema
	for i, tree := range inspectTrees {
		path := filepath.Join(cacheDir(), fmt.Sprintf("%s.%d.json", version, i))
		var s Schema
		b, err := os.ReadFile(path)
		if err == nil {
			err = json.Unmarshal(b, &s)
		}
		if err != nil { // not there, or cut off
			s = nil
			b, err = download(fmt.Sprintf(tree.url, version))
			if errors.Is(err, errNotPublished) {
				return nil, notPublishedError{version, tree.arch}
			}
			if err == nil {
				err = json.Unmarshal(b, &s)
			}
			if err != nil {
				return nil, fmt.Errorf("%s schema of RouterOS %s: %w", tree.arch, version, err)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
				_ = os.WriteFile(path, b, 0o644)
			}
		}
		if merged == nil {
			merged = s
		} else {
			mergeInto(merged, s)
		}
	}
	return merged, nil
}

// maxPreRelease is the highest beta and rc number to ask for when the last one
// of a series is not known (7.26, whose last rc may be rc4). No series of
// 7.20 to 7.26 had more than 8.
const maxPreRelease = 10

var reVersionParts = regexp.MustCompile(`^(7\.\d+)(?:\.(\d+)|(rc|beta)(\d+))?$`)

// earlier lists the versions of the same series that can be before version,
// newest first: of 7.26rc4 rc3 to rc1, then the betas; of 7.26.1 first 7.26.
// Whether there was such a release only the server knows.
func earlier(version string) []string {
	m := reVersionParts.FindStringSubmatch(version)
	if m == nil {
		return nil
	}
	series, patch, kind := m[1], m[2], m[3]
	var out []string
	down := func(prefix string, from int) {
		for n := from; n > 0; n-- {
			out = append(out, prefix+strconv.Itoa(n))
		}
	}
	number := func(s string) int { n, _ := strconv.Atoi(s); return n }
	rc, beta := maxPreRelease, maxPreRelease
	switch {
	case patch != "":
		down(series+".", number(patch)-1)
		out = append(out, series)
	case kind == "rc":
		rc = number(m[4]) - 1
	case kind == "beta":
		rc, beta = 0, number(m[4])-1
	}
	down(series+"rc", rc)
	down(series+"beta", beta)
	return out
}

// loadOrStandIn returns the schema of version. When it is not published,
// another one stands in for it: the syntax dump of version in dumpDir, or the
// newest earlier schema of the series, or the newest earlier dump. The
// name is that of the schema. Only a 404 leads to a stand-in: after any other
// error nobody knows whether there is a schema.
func loadOrStandIn(version, dumpDir string) (Schema, string, error) {
	s, err := load(version)
	if !errors.Is(err, errNotPublished) {
		return s, version, err
	}
	dump, dumped, e := dumpSchema(version, dumpDir)
	if e != nil {
		return nil, "", e
	}
	if dumped == version {
		log.Printf("%v: its syntax dump stands in for it", err)
		return dump, version, nil
	}
	for _, v := range earlier(version) {
		s, e := load(v)
		if errors.Is(e, errNotPublished) {
			continue
		}
		if e != nil {
			return nil, "", fmt.Errorf("%w; in place of it: %w", err, e)
		}
		log.Printf("%v: %s stands in for it", err, v)
		return s, v, nil
	}
	if dump == nil {
		return nil, "", err
	}
	log.Printf("%v, nor an earlier one of %s: the syntax dump of %s stands in for it", err, minorOf(version), dumped)
	return dump, dumped, nil
}

// dumpSchema makes a schema of the syntax dump of version, or else of the
// newest earlier one of the series, with the one of arm64 if there is one, or
// returns nil. A dump has the settings that add and set take, but not the
// commandArgs, such as place-before: an attribute for one of those is found
// only in the other schemas.
func dumpSchema(version, dir string) (Schema, string, error) {
	dumps, err := loadSyntaxDumps(dir)
	if err != nil {
		return nil, "", err
	}
	newest := ""
	for _, v := range sortedVersions(dumps) {
		if minorOf(v) == minorOf(version) && !strings.Contains(v, "-") && !versionAfter(v, version) {
			newest = v
		}
	}
	if newest == "" {
		return nil, "", nil
	}
	s := Schema{}
	for _, v := range []string{newest, newest + "-arm64"} {
		for key := range dumps[v] {
			path, arg, _ := strings.Cut(key, " ")
			var n map[string]any = map[string]any{"set": map[string]any{arg: map[string]any{"_type": "arg"}}}
			parts := strings.Split(strings.Trim(path, "/"), "/")
			for _, part := range slices.Backward(parts) {
				n = map[string]any{part: n}
			}
			mergeInto(s, n)
		}
	}
	return s, newest, nil
}

// minorOf is the release a version belongs to: 7.26 of 7.26rc2 and of 7.26.1.
func minorOf(v string) string { return reMinor.FindString(v) }

var reMinor = regexp.MustCompile(`^\d+\.\d+`)

// schemaSet is what -check compares the provider with.
type schemaSet struct {
	releases []string // what the versions and channels are
	versions []string // the schemas; one may stand in for a release
	schemas  []Schema
	skipped  []string // releases without a schema or a stand-in
}

// loadSchemas loads the schema of each version or channel once.
func loadSchemas(names []string, dumpDir string) (schemaSet, error) {
	var set schemaSet
	for _, name := range names {
		release, err := resolve(name)
		if err != nil {
			return set, err
		}
		if slices.Contains(set.releases, release) {
			continue
		}
		set.releases = append(set.releases, release)
		s, v, err := loadOrStandIn(release, dumpDir)
		if err != nil {
			log.Printf("skipped: %v", err)
			set.skipped = append(set.skipped, release)
			continue
		}
		if !slices.Contains(set.versions, v) {
			set.versions = append(set.versions, v)
			set.schemas = append(set.schemas, s)
		}
	}
	return set, nil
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
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%s: HTTP 404: %w", url, errNotPublished)
	}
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
