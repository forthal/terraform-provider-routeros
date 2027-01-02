package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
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
	const stable, testing_ = `{"version":"7.25.4","channels":"stable"}`, `{"version":"7.26rc3","channels":"testing, development"}`
	const longTerm = `{"version":"7.24.8","channels":"long-term"}`

	for _, tc := range []struct {
		name               string
		artifacts, schemas http.HandlerFunc
		event              string
		news, summary      string
	}{
		{"all are due", artifacts(), all, "schedule", "[" + longTerm + "," + stable + "," + testing_ + "]", "RouterOS 7.25.4: the schema is there"},
		{"one is, and expired ones count", artifacts(artifact{"routeros-news-7.24.8", "main", ""}, artifact{"routeros-news-7.25.4", "main", ""}), all,
			"schedule", "[" + testing_ + "]", "RouterOS 7.24.8: has its report."},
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
	if !strings.Contains(news, "'"+newsArtifact("")+"{0}'") {
		t.Errorf("the artifact is not named %s<version>, which the watch looks for", newsArtifact(""))
	}
	_, job, _ := strings.Cut(watch, "\n  news:\n")
	for _, want := range []string{"uses: ./.github/workflows/routeros-news.yml", "github.ref == 'refs/heads/main'", "needs.watch.outputs.news != '[]'",
		"!inputs.dry_run", "    permissions:\n      contents: read\n"} {
		if !strings.Contains(job, want) {
			t.Errorf("the job news of the watch lacks %q", want)
		}
	}
}
