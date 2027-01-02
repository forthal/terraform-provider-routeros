package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// The reports that are due: of the three releases that the four channels have.
func TestWatchNews(t *testing.T) {
	const path, query = "/repos/o/r/actions/workflows/module_testing.yml/runs", "branch=main&event=workflow_dispatch&per_page=100"
	type artifact struct{ name, branch, from string }
	artifacts := func(list ...artifact) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			out := []map[string]any{}
			for _, a := range list {
				if a.name == r.URL.Query().Get("name") {
					from := map[string]int{"fork": 2, "": 1}[a.from]
					out = append(out, map[string]any{"name": a.name, "expired": true,
						"workflow_run": map[string]any{"head_branch": a.branch, "repository_id": 1, "head_repository_id": from}})
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"artifacts": out})
		}
	}
	schemas := func(paths ...string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodHead {
				t.Errorf("%s %s downloads the schema", r.Method, r.URL.Path)
			}
			if !slices.Contains(paths, strings.TrimPrefix(r.URL.Path, "/restraml/")) {
				w.WriteHeader(http.StatusNotFound)
			}
		}
	}
	status := func(code int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
	}
	all := schemas("7.24.8/x86", "7.24.8/arm64", "7.25.4/x86", "7.25.4/arm64", "7.26rc3/x86", "7.26rc3/arm64")
	due := func(version, channels, old string) string {
		return `{"version":"` + version + `","channels":"` + channels + `","old":"` + old + `"}`
	}
	longTerm, stable, testing_ := due("7.24.8", "long-term", ""), due("7.25.4", "stable", ""), due("7.26rc3", "testing, development", "")

	for _, tc := range []struct {
		name               string
		artifacts, schemas http.HandlerFunc
		event              string
		news, summary      string
	}{
		{"all are due", artifacts(), all, "schedule", "[" + longTerm + "," + stable + "," + testing_ + "]", "RouterOS 7.25.4: the schema is there"},
		{"one is, and expired ones count", artifacts(artifact{"routeros-news-7.24.8", "main", ""}, artifact{"routeros-news-7.25.4", "main", ""}), all,
			"schedule", "[" + due("7.26rc3", "testing, development", "7.25.4") + "]", "RouterOS 7.24.8: has its report."},
		// rc1 had its schema too late: what it brought is in no report yet. A candidate is before no release.
		{"one without a report between", artifacts(artifact{"routeros-news-7.24.8", "main", ""}, artifact{"routeros-news-7.25.1", "main", ""},
			artifact{"routeros-news-7.25rc2", "main", ""}, artifact{"routeros-news-7.26beta2", "main", ""}, artifact{"routeros-news-7.26beta1", "main", ""}), all, "schedule",
			"[" + due("7.25.4", "stable", "7.25.1") + "," + due("7.26rc3", "testing, development", "7.26beta2") + "]", "the report is due, compared with 7.26beta2."},
		{"a report that failed is not due again", artifacts(artifact{"routeros-news-failed-7.26rc3", "main", ""}, artifact{"routeros-news-7.24.8", "main", ""},
			artifact{"routeros-news-7.25.4", "main", ""}), all, "schedule", "[]", "RouterOS 7.26rc3: its report failed. Start it by hand after a fix."},
		{"nor does another build on it", artifacts(artifact{"routeros-news-failed-7.26rc2", "main", ""}, artifact{"routeros-news-7.26rc1", "ci/x", ""},
			artifact{"routeros-news-7.24.8", "main", ""}, artifact{"routeros-news-7.25.4", "main", ""}), all, "schedule",
			"[" + due("7.26rc3", "testing, development", "7.25.4") + "]", "compared with 7.25.4."},
		{"of a pull request or a branch", artifacts(artifact{"routeros-news-7.24.8", "main", "fork"}, artifact{"routeros-news-7.25.4", "ci/x", ""},
			artifact{"routeros-news-7.26rc3", "main", ""}), all, "schedule", "[" + longTerm + "," + stable + "]", "RouterOS 7.26rc3: has its report."},
		{"not published", artifacts(), schemas("7.24.8/x86", "7.24.8/arm64", "7.26rc3/x86"), "schedule", "[" + longTerm + "]",
			"RouterOS 7.26rc3: waits for the arm64 schema"},
		{"the site is down", artifacts(), status(http.StatusBadGateway), "schedule", "[]", "RouterOS 7.25.4: not known, tried again in an hour."},
		{"no artifacts API", status(http.StatusForbidden), all, "schedule", "[]", "RouterOS 7.25.4: not known, tried again in an hour."},
		{"pull request", artifacts(), all, "pull_request", "[]", "Would start the reports that are due, but the event is pull_request."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, output, summary := fakeCI(t, path, query, http.StatusOK, runs(runTitle(key52)))
			newsArtifacts, newsSchemas = tc.artifacts, tc.schemas
			t.Setenv("GITHUB_REF", "refs/heads/main")
			t.Setenv("GITHUB_EVENT_NAME", tc.event)
			if err := cmdWatch(context.Background(), &bytes.Buffer{}); err != nil { // never the reports
				t.Fatal(err)
			}
			if out := readFile(t, output); !strings.Contains(out, "\n"+tc.news+"\n") {
				t.Errorf("output:\n%s\nwant news=%s", out, tc.news)
			}
			if got := readFile(t, summary); !strings.Contains(got, tc.summary) {
				t.Errorf("summary:\n%s\nwant %q", got, tc.summary)
			}
		})
	}
}

// The outputs for the tests are there before the first question about a report, which has a time limit, and no server
// decides how long the watch waits.
func TestWatchNewsIsNoDelay(t *testing.T) {
	_, output, _ := fakeCI(t, "/repos/o/r/actions/workflows/module_testing.yml/runs", "branch=main&event=workflow_dispatch&per_page=100", http.StatusOK, runs())
	asked := false
	newsArtifacts = func(w http.ResponseWriter, r *http.Request) {
		if out := readFile(t, output); !strings.Contains(out, "\ntrue\n") || !strings.Contains(out, key52) {
			t.Errorf("asked about a report with these outputs:\n%s", out)
		}
		asked = true
		_, _ = w.Write([]byte(`{"artifacts":[]}`))
	}
	tries := 0
	newsSchemas = func(w http.ResponseWriter, _ *http.Request) {
		tries++
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(http.StatusTooManyRequests)
	}
	t.Setenv("GITHUB_REF", "refs/heads/main")
	t.Setenv("GITHUB_EVENT_NAME", "schedule")
	start := time.Now()
	if err := cmdWatch(context.Background(), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !asked || tries < 2 || time.Since(start) > 30*time.Second {
		t.Errorf("asked %v, %d tries in %s", asked, tries, time.Since(start))
	}

	// With the time over nothing is due, and the watch goes on.
	old := newsTime
	newsTime = 50 * time.Millisecond
	t.Cleanup(func() { newsTime = old })
	newsSchemas = func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }
	start = time.Now()
	if err := cmdWatch(context.Background(), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 10*time.Second || !strings.Contains(readFile(t, output), "\n[]\n") {
		t.Errorf("%s:\n%s", took, readFile(t, output))
	}
}

// The workflow of the report can only read, calls no model, and takes its inputs as variables.
func TestNewsWorkflow(t *testing.T) {
	news, watch := readFile(t, "../../.github/workflows/routeros-news.yml"), readFile(t, "../../.github/workflows/routeros-release-watch.yml")
	if news == "" {
		t.Fatal("no routeros-news.yml")
	}
	if strings.Contains(news, ": write") || strings.Contains(news, "secrets.") || strings.Contains(news, "github.token") ||
		strings.Count(news, "permissions:") != 1 || !strings.Contains(news, "\npermissions:\n  contents: read\n\n") {
		t.Error("routeros-news.yml has more than contents: read")
	}
	for _, line := range append(valuesInScripts(news), valuesInScripts(watch)...) {
		t.Errorf("a value in a script: %s", line)
	}
	// The watch looks for these names: success is never called failed, nor the other way round.
	if want := "format('" + newsArtifact("") + "{0}{1}', steps.report.outcome != 'success' && '" + strings.TrimPrefix(failedNewsArtifact(""), newsArtifact("")) +
		"' || '', inputs.new)"; !strings.Contains(news, want) {
		t.Errorf("the artifact is not named as the watch looks for it: %s", want)
	}
	if !strings.Contains(news, "        id: report\n") || !strings.Contains(news, "\n        timeout-minutes: ") || !strings.Contains(news, "if: ${{ !cancelled() }}") {
		t.Error("a report that fails or hangs leaves no artifact, and starts again every hour")
	}
	_, job, _ := strings.Cut(watch, "\n  news:\n")
	for _, want := range []string{"uses: ./.github/workflows/routeros-news.yml", "github.ref == 'refs/heads/main'", "needs.watch.outputs.news != '[]'",
		"!inputs.dry_run", "old: ${{ matrix.release.old }}", "    permissions:\n      contents: read\n"} {
		if !strings.Contains(job, want) {
			t.Errorf("the job news of the watch lacks %q", want)
		}
	}
}
