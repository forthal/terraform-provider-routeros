package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeRestraml publishes the schemas of some versions, with the arguments
// given for /x, and answers with the status of broken for others. asked are the
// versions somebody asked for, in order.
type fakeRestraml struct {
	published map[string]string
	broken    map[string]int
	x86Only   string // its arm64 schema is not there yet
	asked     []string
	requests  map[string]int
}

func (f *fakeRestraml) start(t *testing.T) *bytes.Buffer {
	t.Helper()
	f.requests = map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v, arch, _ := strings.Cut(strings.Trim(r.URL.Path, "/"), "/")
		f.requests[v]++
		if !slices.Contains(f.asked, v) {
			f.asked = append(f.asked, v)
		}
		if code := f.broken[v]; code != 0 {
			w.WriteHeader(code)
			return
		}
		args, ok := f.published[v]
		if !ok || v == f.x86Only && arch == "arm64" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var set []string
		for _, a := range strings.Fields(args) {
			set = append(set, fmt.Sprintf(`%q:{"_type":"arg"}`, a))
		}
		fmt.Fprintf(w, `{"x":{"set":{%s}}}`, strings.Join(set, ","))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("ROUTEROS_CHR_CACHE", t.TempDir())
	oldTrees, oldClient := inspectTrees, httpClient
	inspectTrees = slices.Clone(inspectTrees)
	for i, tree := range inspectTrees {
		inspectTrees[i].url = srv.URL + "/%s/" + tree.arch
	}
	httpClient = retryingClient(time.Millisecond)
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() {
		inspectTrees, httpClient = oldTrees, oldClient
		log.SetOutput(os.Stderr)
	})
	return &logged
}

// dumpDirOf makes syntax dumps: the arguments of /x by the name of the dump.
func dumpDirOf(t *testing.T, dumps map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, args := range dumps {
		d := syntaxDump{}
		for _, a := range strings.Fields(args) {
			d["/x "+a] = argSyntax{}
		}
		var b bytes.Buffer
		if err := d.write(&b); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".json"), b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestLoadSchemas(t *testing.T) {
	old := map[string]string{"7.24.8": "a", "7.25.3": "a b"}
	published := func(more ...string) map[string]string {
		m := map[string]string{"7.24.8": old["7.24.8"], "7.25.3": old["7.25.3"]}
		for _, v := range more {
			m[v] = "a b new"
		}
		return m
	}
	for _, c := range []struct {
		name     string
		server   fakeRestraml
		dumps    map[string]string
		releases []string
		versions []string // the schemas
		skipped  []string
		asked    []string // after 7.24.8 and 7.25.3
		newArg   bool     // one of the schemas has it
		log      string
	}{
		{
			name: "published", server: fakeRestraml{published: published("7.26rc4", "7.26rc2")},
			releases: []string{"7.26rc4"}, versions: []string{"7.26rc4"}, asked: []string{"7.26rc4"}, newArg: true,
		},
		{
			name: "rc4 missing, rc2 there", server: fakeRestraml{published: published("7.26rc1", "7.26rc2", "7.26beta8")},
			releases: []string{"7.26rc4"}, versions: []string{"7.26rc2"}, asked: []string{"7.26rc4", "7.26rc3", "7.26rc2"}, newArg: true,
			log: "the x86 schema of RouterOS 7.26rc4 is not published: 7.26rc2 stands in for it",
		},
		{
			name: "two channels with one release", server: fakeRestraml{published: published("7.26rc2")},
			releases: []string{"7.26rc4", "7.26rc4"}, versions: []string{"7.26rc2"}, asked: []string{"7.26rc4", "7.26rc3", "7.26rc2"}, newArg: true,
			log: "7.26rc2 stands in for it",
		},
		{
			name: "rc4 without its arm64 schema", server: fakeRestraml{published: published("7.26rc4", "7.26rc3"), x86Only: "7.26rc4"},
			releases: []string{"7.26rc4"}, versions: []string{"7.26rc3"}, asked: []string{"7.26rc4", "7.26rc3"}, newArg: true,
			log: "the arm64 schema of RouterOS 7.26rc4 is not published: 7.26rc3 stands in for it",
		},
		{
			name: "only betas", server: fakeRestraml{published: published("7.26beta3")},
			releases: []string{"7.26beta5"}, versions: []string{"7.26beta3"}, asked: []string{"7.26beta5", "7.26beta4", "7.26beta3"}, newArg: true,
			log: "7.26beta3 stands in for it",
		},
		{
			name: "final release", server: fakeRestraml{published: published("7.26rc8", "7.26rc7")},
			releases: []string{"7.26"}, versions: []string{"7.26rc8"}, asked: []string{"7.26", "7.26rc10", "7.26rc9", "7.26rc8"}, newArg: true,
			log: "RouterOS 7.26 is not published: 7.26rc8 stands in for it",
		},
		{
			name: "patch release, its stand-in is there already", server: fakeRestraml{published: published()},
			releases: []string{"7.25.4"}, asked: []string{"7.25.4"},
			log: "7.25.4 is not published: 7.25.3 stands in for it",
		},
		{
			name: "nothing of the series, but a syntax dump", server: fakeRestraml{published: published()},
			dumps:    map[string]string{"7.25.3": "a b", "7.26beta1": "a", "7.26rc2": "a b new", "7.26rc2-arm64": "arm", "7.26rc2-hapax3": "hw"},
			releases: []string{"7.26rc4"}, versions: []string{"7.26rc2"}, newArg: true,
			log: "RouterOS 7.26rc4 is not published, nor an earlier one of 7.26: the syntax dump of 7.26rc2 stands in for it",
		},
		{
			name: "a syntax dump of the release itself, and a newer one", server: fakeRestraml{published: map[string]string{"7.24.8": "a", "7.25.3": "a b", "7.26rc2": "a b"}},
			dumps:    map[string]string{"7.26rc4": "a b new", "7.26rc10": "a b"},
			releases: []string{"7.26rc4"}, versions: []string{"7.26rc4"}, asked: []string{"7.26rc4"}, newArg: true,
			log: "7.26rc4 is not published: its syntax dump stands in for it",
		},
		{
			name: "only a newer syntax dump", server: fakeRestraml{published: published()},
			dumps:    map[string]string{"7.26rc2": "a b new"},
			releases: []string{"7.26beta1"}, skipped: []string{"7.26beta1"}, asked: []string{"7.26beta1"},
			log: "skipped: the x86 schema of RouterOS 7.26beta1 is not published",
		},
		{
			name: "nothing at all", server: fakeRestraml{published: published()}, dumps: map[string]string{"7.25.3": "a b"},
			releases: []string{"7.26beta1"}, skipped: []string{"7.26beta1"}, asked: []string{"7.26beta1"},
			log: "skipped: the x86 schema of RouterOS 7.26beta1 is not published",
		},
		{
			name: "an error is no 404", dumps: map[string]string{"7.26rc2": "a b new"},
			server:   fakeRestraml{published: published("7.26rc2"), broken: map[string]int{"7.26rc4": 500}},
			releases: []string{"7.26rc4"}, skipped: []string{"7.26rc4"}, asked: []string{"7.26rc4"}, log: "HTTP 500",
		},
		{
			name: "an error on the way", dumps: map[string]string{"7.26rc2": "a b new"},
			server:   fakeRestraml{published: published("7.26rc2"), broken: map[string]int{"7.26rc3": 503}},
			releases: []string{"7.26rc4"}, skipped: []string{"7.26rc4"}, asked: []string{"7.26rc4", "7.26rc3"}, log: "HTTP 503",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			logged := c.server.start(t)
			set, err := loadSchemas(append([]string{"7.24.8", "7.25.3"}, c.releases...), dumpDirOf(t, c.dumps))
			if err != nil {
				t.Fatal(err)
			}
			if want := append([]string{"7.24.8", "7.25.3"}, c.versions...); !slices.Equal(set.versions, want) || len(set.schemas) != len(want) {
				t.Errorf("schemas of %v (%d), want %v", set.versions, len(set.schemas), want)
			}
			if !slices.Equal(set.skipped, c.skipped) {
				t.Errorf("skipped %v, want %v", set.skipped, c.skipped)
			}
			if want := append([]string{"7.24.8", "7.25.3"}, slices.Compact(slices.Clone(c.releases))...); !slices.Equal(set.releases, want) {
				t.Errorf("releases %v, want %v", set.releases, want)
			}
			if got := c.server.asked[2:]; c.asked != nil && !slices.Equal(got, c.asked) {
				t.Errorf("asked for %v, want %v", got, c.asked)
			}
			found := slices.ContainsFunc(set.schemas, func(s Schema) bool { args, _ := s.args("/x"); return args["new"] })
			if found != c.newArg {
				t.Errorf("the argument of 7.26 found: %v, want %v", found, c.newArg)
			}
			if !strings.Contains(logged.String(), c.log) || c.log == "" && logged.Len() > 0 {
				t.Errorf("log %q, want %q", logged, c.log)
			}
			for v, code := range c.server.broken {
				if n := c.server.requests[v]; n != 3 {
					t.Errorf("HTTP %d of %s: %d requests, want 3", code, v, n)
				}
			}
		})
	}
}

// A 500 that goes away leaves no trace, and one that stays is not "not published".
func TestDownloadRetries(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if n++; n < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		fmt.Fprint(w, "{}")
	}))
	defer srv.Close()
	old := httpClient
	defer func() { httpClient = old }()
	httpClient = retryingClient(time.Millisecond)
	if b, err := download(srv.URL); err != nil || string(b) != "{}" {
		t.Errorf("after two errors: %q, %v", b, err)
	}
	n = -10
	if _, err := download(srv.URL); err == nil || errors.Is(err, errNotPublished) {
		t.Errorf("only errors: %v", err)
	}
}

// A server that asks to come back in an hour is asked again at once.
func TestRetryAfter(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if n++; n < 3 {
			w.Header().Set("Retry-After", "3600")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		fmt.Fprint(w, "{}")
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := retryingClient(time.Millisecond).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if n != 3 {
		t.Errorf("%d requests, want 3", n)
	}
}

// What is not a schema is an error, no missing one, and is not kept: neither
// an answer (a page of a proxy) nor a file of the cache that was cut off.
func TestLoadNoSchema(t *testing.T) {
	answer := "<html>"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, answer) }))
	defer srv.Close()
	(&fakeRestraml{}).start(t)
	for i := range inspectTrees {
		inspectTrees[i].url = srv.URL + "/%s"
	}
	if _, err := load("7.25.3"); err == nil || errors.Is(err, errNotPublished) || !strings.Contains(err.Error(), "x86 schema of RouterOS 7.25.3") {
		t.Errorf("a page: %v", err)
	}
	if files, _ := filepath.Glob(filepath.Join(cacheDir(), "*")); len(files) > 0 {
		t.Errorf("kept %v", files)
	}
	answer = `{"x":{"set":{"a":{"_type":"arg"}}}}`
	if err := os.MkdirAll(cacheDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	cut := filepath.Join(cacheDir(), "7.25.3.0.json")
	if err := os.WriteFile(cut, []byte(answer[:12]), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := load("7.25.3")
	if args, _ := s.args("/x"); err != nil || !args["a"] {
		t.Errorf("after a cut-off file: %v, %v", s, err)
	}
	if b, _ := os.ReadFile(cut); string(b) != answer {
		t.Errorf("the cache has %q", b)
	}
}

// -check with a release that the server fails to give: a line of known.txt
// that matches nothing is no problem then, and the release without a syntax
// dump is named, whether it has a schema or not.
func TestRunCheck(t *testing.T) {
	t.Chdir("../..")
	known := filepath.Join(t.TempDir(), "known.txt")
	if err := os.WriteFile(known, []byte("/t049 gone # only in 7.99\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := *knownFile
	*knownFile = known
	defer func() { *knownFile = old }()
	run := func(server fakeRestraml) (int, string, string) {
		logged := server.start(t)
		var out bytes.Buffer
		n, err := runCheck(&out, []string{"7.25.3", "7.99"})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(logged.String(), "no syntax dump of RouterOS 7.99,") || strings.Contains(logged.String(), "dump of RouterOS 7.25.3,") {
			t.Errorf("warnings: %s", logged)
		}
		return n, out.String(), logged.String()
	}
	// The schemas have next to nothing: the rest of the provider is a problem.
	all, out, _ := run(fakeRestraml{published: map[string]string{"7.25.3": "a", "7.99": "a"}})
	if !strings.Contains(out, "/t049 gone: in known.txt") || strings.Contains(out, "a release is missing") {
		t.Errorf("both releases there:\n%.500s", out)
	}
	skipped, out, logged := run(fakeRestraml{published: map[string]string{"7.25.3": "a"}, broken: map[string]int{"7.99": 500}})
	if !strings.Contains(out, "/t049 gone: in known.txt") || !strings.Contains(out, "a release is missing") {
		t.Errorf("7.99 skipped:\n%.500s", out)
	}
	if !strings.Contains(logged, "not compared with RouterOS 7.99") {
		t.Errorf("7.99 skipped: %s", logged)
	}
	if skipped == 0 || skipped != all-1 {
		t.Errorf("%d problems with 7.99 skipped, %d with it: want one less, the line of known.txt", skipped, all)
	}
	(&fakeRestraml{}).start(t)
	if _, err := runCheck(&bytes.Buffer{}, []string{"7.99"}); err == nil {
		t.Error("no error without any schema")
	}
	// A type problem counts too: a line of known_types.txt that matches nothing.
	oldTypes := *knownTypes
	defer func() { *knownTypes = oldTypes }()
	lines, err := os.ReadFile(oldTypes)
	if err != nil {
		t.Fatal(err)
	}
	*knownTypes = filepath.Join(t.TempDir(), "known_types.txt")
	if err := os.WriteFile(*knownTypes, append(lines, "/t049 gone time # ok: test\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	n, out, logged := run(fakeRestraml{published: map[string]string{"7.25.3": "a", "7.99": "a"}})
	if n != all+1 || !strings.Contains(out, "/t049 gone time") || !strings.Contains(logged, "1 type problem(s)") {
		t.Errorf("%d problems with a type problem, %d without: want one more\n%s", n, all, logged)
	}
	*knownTypes += ".gone"
	(&fakeRestraml{published: map[string]string{"7.25.3": "a"}}).start(t)
	if _, err := runCheck(&bytes.Buffer{}, []string{"7.25.3"}); err == nil {
		t.Error("no error without known_types.txt")
	}
}

func TestDumpSchema(t *testing.T) {
	dir := dumpDirOf(t, map[string]string{"7.26beta1": "old", "7.26rc2": "a", "7.26rc2-arm64": "arm", "7.26rc2-hapax3": "hw", "7.25.3": "b"})
	s, v, err := dumpSchema("7.26.1", dir)
	if err != nil || v != "7.26rc2" {
		t.Fatalf("dump of %q, %v", v, err)
	}
	args, _ := s.args("/x")
	if len(args) != 2 || !args["a"] || !args["arm"] {
		t.Errorf("arguments %v, want a and arm", args)
	}
	if s, v, err := dumpSchema("7.26rc1", dir); v != "7.26beta1" || err != nil {
		t.Errorf("a dump for 7.26rc1: %q %v, %v, want the one of 7.26beta1", v, s, err)
	}
	if s, _, err := dumpSchema("7.2", dir); s != nil || err != nil {
		t.Errorf("a dump for 7.2: %v, %v", s, err)
	}
}

func TestEarlier(t *testing.T) {
	for v, want := range map[string]string{
		"7.26rc2":   "7.26rc1 7.26beta10 7.26beta9",
		"7.26beta3": "7.26beta2 7.26beta1",
		"7.26":      "7.26rc10 7.26rc9",
		"7.26.2":    "7.26.1 7.26 7.26rc10",
		"7.26beta1": "",
		"nonsense":  "",
	} {
		got := strings.Join(earlier(v), " ")
		if !strings.HasPrefix(got, want) || want == "" && got != "" {
			t.Errorf("%s: %s, want %s", v, got, want)
		}
	}
	if n := len(earlier("7.26")); n != 2*maxPreRelease {
		t.Errorf("%d versions for a final release", n)
	}
}

// Without the newest release, an entry of known.txt that matches nothing may
// still be needed there. What no version has stays a problem.
func TestReportIncomplete(t *testing.T) {
	results := []checkResult{{unknown: map[string][]string{"/a": {"wrong"}}}}
	known := map[string]string{"/a gone": "not in 7.26"}
	for complete, want := range map[bool]int{true: 2, false: 1} {
		var buf bytes.Buffer
		if n := report(&buf, []string{"7.25.3"}, results, known, complete, false, false); n != want {
			t.Errorf("complete %v: %d problems, want %d:\n%s", complete, n, want, buf.String())
		}
		if !strings.Contains(buf.String(), "/a wrong: not in RouterOS 7.25.3") {
			t.Errorf("complete %v:\n%s", complete, buf.String())
		}
	}
}
