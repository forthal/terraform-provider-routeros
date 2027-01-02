package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/terraform-routeros/terraform-provider-routeros/tools/internal/restraml"
)

const key52 = "2026-W52: long-term 7.24.8, stable 7.25.4, testing 7.26rc3, development 7.26rc3"

// fakeCI serves the four channel files and one GitHub API path with its
// query, and points the command and the Actions variables at them. A status
// other than 200 fails every API call. It returns the number of API calls
// and the output and summary files.
//
// It first clears every Actions variable of the process: the tests run in
// Actions too, also on main (make check), and must not see that run's
// GITHUB_REF or GITHUB_EVENT_NAME.
func fakeCI(t *testing.T, apiPath, query string, status int, body any) (calls *int, output, summary string) {
	t.Helper()
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "GITHUB_") || strings.HasPrefix(k, "RUNNER_") || k == "DRY_RUN" || k == "MATRIX" {
			t.Setenv(k, "")
		}
	}
	old := retryWait
	retryWait = 0
	oldNow := now
	now = func() time.Time { return time.Date(2026, 12, 21, 8, 17, 0, 0, time.UTC) } // 2026-W52
	t.Cleanup(func() { retryWait, now = old, oldNow })

	calls = new(int)
	mux := http.NewServeMux()
	for ch, v := range map[string]string{"long-term": "7.24.8", "stable": "7.25.4", "testing": "7.26rc3", "development": "7.26rc3"} {
		mux.HandleFunc("/NEWESTa7."+ch, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(v + " 1796645366\n")) })
	}
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		*calls++
		if r.URL.Path != "/api"+apiPath || r.URL.Query().Encode() != query {
			t.Errorf("GET %s?%s, want /api%s?%s", r.URL.Path, r.URL.Query().Encode(), apiPath, query)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer tok" {
			t.Errorf("Authorization = %q", got)
		}
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(body)
	})
	// Without a report, and without a schema for one, where a test does not say it.
	mux.HandleFunc("/api/repos/o/r/actions/artifacts", func(w http.ResponseWriter, r *http.Request) { newsArtifacts(w, r) })
	mux.HandleFunc("/restraml/", func(w http.ResponseWriter, r *http.Request) { newsSchemas(w, r) })
	oldArtifacts, oldSchemas := newsArtifacts, newsSchemas
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	oldTrees := inspectTrees
	inspectTrees = []restraml.Tree{{Arch: "x86", URL: srv.URL + "/restraml/%s/x86"}, {Arch: "arm64", URL: srv.URL + "/restraml/%s/arm64"}}
	t.Cleanup(func() { inspectTrees, newsArtifacts, newsSchemas = oldTrees, oldArtifacts, oldSchemas })
	oldURL := upgradeURL
	upgradeURL = srv.URL
	t.Cleanup(func() { upgradeURL = oldURL })

	dir := t.TempDir()
	output, summary = filepath.Join(dir, "output"), filepath.Join(dir, "summary")
	for k, v := range map[string]string{
		"GITHUB_API_URL": srv.URL + "/api", "GITHUB_TOKEN": "tok", "GITHUB_REPOSITORY": "o/r",
		"GITHUB_OUTPUT": output, "GITHUB_STEP_SUMMARY": summary,
	} {
		t.Setenv(k, v)
	}
	return calls, output, summary
}

// What fakeCI answers about the reports.
var (
	newsArtifacts http.HandlerFunc = func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"artifacts":[]}`)) }
	newsSchemas   http.HandlerFunc = http.NotFound
)

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

func runs(titles ...string) map[string]any {
	var r []map[string]string
	for _, t := range titles {
		r = append(r, map[string]string{"display_title": t})
	}
	return map[string]any{"total_count": len(r), "workflow_runs": r}
}

func TestWatch(t *testing.T) {
	const path = "/repos/o/r/actions/workflows/module_testing.yml/runs"
	// Only runs dispatched on main count; PR runs are named after the PR.
	const query = "branch=main&event=workflow_dispatch&per_page=100"
	older := runs("Acceptance tests", "Acceptance tests (2026-W52: long-term 7.24.8, stable 7.25.3, testing 7.26rc2, development 7.26rc2)")
	for _, tc := range []struct {
		name, ref, event, dryRun string
		runs                     any
		dispatch, summary        string
	}{
		{"new release", "refs/heads/main", "schedule", "", older, "true", "starting the acceptance tests"},
		{"by hand", "refs/heads/main", "workflow_dispatch", "false", runs(), "true", "starting the acceptance tests"},
		{"tested", "refs/heads/main", "schedule", "", runs(runTitle(key52)), "false", "Already tested this week."},
		{"dry run", "refs/heads/main", "workflow_dispatch", "true", older, "false", "but dry_run is set"},
		{"branch", "refs/heads/ci/x", "workflow_dispatch", "", older, "false", "but this is not a run on main"},
		{"pull request", "refs/pull/3/merge", "pull_request", "", older, "false", "but this is not a run on main"},
		{"other event on main", "refs/heads/main", "push", "", older, "false", "but the event is push"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, output, summary := fakeCI(t, path, query, http.StatusOK, tc.runs)
			t.Setenv("GITHUB_REF", tc.ref)
			t.Setenv("GITHUB_EVENT_NAME", tc.event)
			t.Setenv("DRY_RUN", tc.dryRun)
			if err := cmdWatch(context.Background(), &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			out := readFile(t, output)
			if !strings.Contains(out, "\n"+tc.dispatch+"\n") || !strings.Contains(out, "\n"+key52+"\n") {
				t.Errorf("output:\n%s\nwant dispatch=%s and key %q", out, tc.dispatch, key52)
			}
			if got := readFile(t, summary); !strings.Contains(got, tc.summary) || !strings.Contains(got, key52) {
				t.Errorf("summary %q, want %q and the key", got, tc.summary)
			}
		})
	}

	t.Run("GitHub API fails", func(t *testing.T) {
		calls, output, _ := fakeCI(t, path, query, http.StatusBadGateway, nil)
		t.Setenv("GITHUB_REF", "refs/heads/main")
		t.Setenv("GITHUB_EVENT_NAME", "schedule")
		if err := cmdWatch(context.Background(), &bytes.Buffer{}); err == nil {
			t.Error("no error")
		}
		if *calls != 3 {
			t.Errorf("%d calls, want 3", *calls)
		}
		if got := readFile(t, output); got != "" {
			t.Errorf("outputs set on failure: %q", got)
		}
	})

	t.Run("by hand outside Actions", func(t *testing.T) {
		fakeCI(t, path, query, http.StatusOK, older)
		t.Setenv("GITHUB_OUTPUT", "")
		t.Setenv("GITHUB_STEP_SUMMARY", "")
		var out bytes.Buffer
		if err := cmdWatch(context.Background(), &out); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "but this is not a run on main") {
			t.Errorf("got %q", out.String())
		}
	})
}

func TestSummary(t *testing.T) {
	_, _, summary := fakeCI(t, "/repos/o/r/actions/runs/42/jobs", "filter=latest&per_page=100", http.StatusOK, map[string]any{
		"total_count": 12,
		"jobs": []map[string]any{
			{"name": "Resolve channels", "conclusion": "success"},
			{"name": "Unit tests 1/2", "conclusion": "success"},
			{"name": "Unit tests 2/2", "conclusion": "failure"},
			{"name": "Examples and schema", "conclusion": "success"},
			{"name": "x86 long-term (7.24.8) 1/2", "conclusion": "success"},
			{"name": "x86 long-term (7.24.8) 2/2", "conclusion": "failure"},
			{"name": "x86 long-term (7.24.8) container", "conclusion": "success"},
			{"name": "arm64 long-term (7.24.8)", "conclusion": "failure"},
			{"name": "x86 stable (7.25.3) 1/2", "conclusion": "cancelled"},
			{"name": "x86 stable (7.25.3) 2/2", "conclusion": "success"},
			{"name": "arm64 stable (7.25.3)", "conclusion": "skipped"},
			{"name": "x86 testing,development (7.26rc2) 1/2", "conclusion": "failure"},
		},
	})
	t.Setenv("GITHUB_RUN_ID", "42")
	t.Setenv("MATRIX", `{"include":[`+
		`{"version":"7.24.8","channels":"long-term","required":true},`+
		`{"version":"7.25.3","channels":"stable","required":true},`+
		`{"version":"7.26rc2","channels":"testing,development","required":false}]}`)
	t.Setenv("PARTS", `["1/2","2/2","container"]`)
	t.Setenv("UNIT_PARTS", `["1/2","2/2"]`)
	if err := cmdSummary(context.Background(), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, summary)
	if n := strings.Count(got, "\n| "); n != 15 {
		t.Errorf("%d rows, want one for each of the 15 jobs:\n%s", n, got)
	}
	for _, row := range []string{
		"| all | all | no router, unit tests 1/2 | ✅ passed |",
		"| all | all | no router, unit tests 2/2 | ❌ failure |",
		"| all | all | no router, examples and schema | ✅ passed |",
		"| long-term | 7.24.8 | x86 1/2 | ✅ passed |",
		"| long-term | 7.24.8 | x86 2/2 | ❌ failure |",
		"| long-term | 7.24.8 | x86 container | ✅ passed |",
		"| long-term | 7.24.8 | arm64 | ❌ failure |",
		"| stable | 7.25.3 | x86 1/2 | ❌ cancelled |",
		"| stable | 7.25.3 | x86 2/2 | ✅ passed |",
		"| stable | 7.25.3 | x86 container | ⏭️ not run |",
		"| stable | 7.25.3 | arm64 | ⏭️ not run |",
		"| testing, development | 7.26rc2 | x86 1/2 | ⚠️ failure (does not block) |",
		"| testing, development | 7.26rc2 | arm64 | ⏭️ not run |",
	} {
		if !strings.Contains(got, row) {
			t.Errorf("missing %q in:\n%s", row, got)
		}
	}

	t.Run("no matrix", func(t *testing.T) {
		t.Setenv("MATRIX", "")
		if err := cmdSummary(context.Background(), &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, summary); !strings.Contains(got, "could not be resolved") {
			t.Errorf("got %q", got)
		}
	})
}

// A run of selected tests cannot be taken for a full one: not by the release
// watch, which reads the names of the runs of module_testing.yml, not by the
// badge, and not by what requires "Acceptance result" of a pull request, which has
// the jobs of both workflows when it changes selected_testing.yml.
func TestSelectedRunsAreNotAcceptanceRuns(t *testing.T) {
	workflow := func(name string) string {
		s := readFile(t, "../../.github/workflows/"+name)
		if s == "" {
			t.Fatalf("no %s", name)
		}
		return s
	}
	acceptance, selected := workflow("module_testing.yml"), workflow("selected_testing.yml")

	// The name of the workflow, and those of its jobs up to the first value.
	reName := regexp.MustCompile(`(?m)^(?:    )?name: ([^$\n#]*)`)
	names := func(text string) (names []string) {
		for _, m := range reName.FindAllStringSubmatch(text, -1) {
			names = append(names, strings.TrimSpace(m[1]))
		}
		return names
	}
	full, part := names(acceptance), names(selected)
	if !slices.Contains(full, "Acceptance result") || !slices.Contains(full, unitJob) || !slices.Contains(full, staticJob) || len(part) != 3 {
		t.Fatalf("names of module_testing.yml %q, of selected_testing.yml %q", full, part)
	}
	for _, p := range part {
		if !strings.HasPrefix(p, "Select") {
			t.Errorf("%q in selected_testing.yml does not say that only some tests run", p)
		}
		for _, f := range full {
			if strings.HasPrefix(p, f) || strings.HasPrefix(f, p) {
				t.Errorf("selected_testing.yml has %q, module_testing.yml %q", p, f)
			}
		}
	}
	_, title, _ := strings.Cut(selected, "\nrun-name: >-\n")
	if !strings.HasPrefix(title, "  Selected tests: ") {
		t.Error("the runs of selected_testing.yml are not named \"Selected tests: ...\"")
	}
	readme := readFile(t, "../../README.md")
	if !strings.Contains(readme, "module_testing.yml/badge.svg") || strings.Contains(readme, "selected_testing.yml") {
		t.Error("the badge in the README is not that of module_testing.yml alone")
	}

	if !strings.Contains(selected, "save-cache: 'false'") || strings.Contains(selected, "actions/cache@") {
		t.Error("runs of selected tests save caches of their own for each branch")
	}

	// The inputs are only values of variables, never part of a script.
	if strings.Contains(selected, "\nconcurrency:") {
		t.Error("runs of selected tests wait for each other")
	}
	for _, line := range valuesInScripts(selected) {
		t.Errorf("selected_testing.yml: a value in a script: %s", line)
	}
	for _, line := range valuesInScripts(workflow("menu_probe.yml")) {
		t.Errorf("menu_probe.yml: a value in a script: %s", line)
	}
}

// valuesInScripts returns the lines of the scripts (run:) of a workflow that
// have a ${{ }} in them. A script is the line of its run: and the lines below
// that are indented more, as in a block (run: |).
func valuesInScripts(workflow string) (found []string) {
	reRun := regexp.MustCompile(`^( *(?:- +)?)run:( |$)`)
	script := -1 // the column of run:
	for line := range strings.Lines(workflow) {
		line = strings.TrimRight(line, "\n")
		if m := reRun.FindStringSubmatch(line); m != nil {
			script = len(m[1])
		} else if text := strings.TrimLeft(line, " "); text != "" && len(line)-len(text) <= script {
			script = -1
		}
		if script >= 0 && strings.Contains(line, "${{") {
			found = append(found, strings.TrimSpace(line))
		}
	}
	return found
}

func TestValuesInScripts(t *testing.T) {
	for script, want := range map[string]int{
		"        run: echo ${{ inputs.run }}\n":                                       1,
		"      - run: echo ${{ inputs.run }}\n":                                       1,
		"        run: |\n          a\n\n          b ${{ inputs.run }}\n":              1,
		"      - run: >-\n          a\n          ${{ inputs.run }}\n":                 1,
		"      - run: |\n          a\n        env:\n          X: ${{ inputs.run }}\n": 0,
		"        run: a\n        env:\n          RUN: ${{ inputs.run }}\n":            0,
		"    inputs:\n      run:\n        type: string\n    x: ${{ inputs.run }}\n":   0,
	} {
		if got := valuesInScripts("    steps:\n" + script); len(got) != want {
			t.Errorf("%d lines %q, want %d, in:\n%s", len(got), got, want, script)
		}
	}
}
