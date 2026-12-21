package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeChannels serves NEWESTa7.<channel> for the four channels.
func fakeChannels(t *testing.T, versions map[string]string) {
	t.Helper()
	mux := http.NewServeMux()
	for ch, body := range versions {
		mux.HandleFunc("/NEWESTa7."+ch, func(w http.ResponseWriter, _ *http.Request) {
			w.Write([]byte(body))
		})
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	withURLs(t, srv.URL)
}

// fakeGitHub serves one API path; status other than 200 fails every call.
func fakeGitHub(t *testing.T, path string, status int, body any) *int {
	t.Helper()
	calls := new(int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*calls++
		if r.URL.RequestURI() != path {
			t.Errorf("GET %s, want %s", r.URL.RequestURI(), path)
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer tok" {
			t.Errorf("Authorization = %q", got)
		}
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("GITHUB_API_URL", srv.URL)
	t.Setenv("GITHUB_TOKEN", "tok")
	t.Setenv("GITHUB_REPOSITORY", "o/r")
	return calls
}

// actionsFiles points GITHUB_OUTPUT and GITHUB_STEP_SUMMARY at temp files.
func actionsFiles(t *testing.T) (output, summary string) {
	t.Helper()
	dir := t.TempDir()
	output, summary = filepath.Join(dir, "output"), filepath.Join(dir, "summary")
	t.Setenv("GITHUB_OUTPUT", output)
	t.Setenv("GITHUB_STEP_SUMMARY", summary)
	return output, summary
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

func noRetryDelay(t *testing.T) {
	old := retryDelay
	retryDelay = 0
	t.Cleanup(func() { retryDelay = old })
}

func TestReleaseKey(t *testing.T) {
	rels := []release{{channel: "long-term", version: "7.24.8"}, {channel: "stable", version: "7.25.3"}}
	// 2027-01-01 is a Friday of ISO week 53 of 2026.
	got := releaseKey(time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC), rels)
	if want := "2026-W53: long-term 7.24.8, stable 7.25.3"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestDecide(t *testing.T) {
	rels := []release{
		{channel: "long-term", version: "7.24.8"},
		{channel: "stable", version: "7.25.4"},
		{channel: "testing", version: "7.26rc3"},
	}
	key := "2026-W52: long-term 7.24.8, stable 7.25.4, testing 7.26rc3"
	for _, tc := range []struct {
		name             string
		titles           []string
		tested           bool
		previous, reason string
	}{
		{name: "no runs", reason: "first check"},
		{
			name:   "only runs without a key",
			titles: []string{"Acceptance tests", "Acceptance tests (by hand)"},
			reason: "first check",
		},
		{
			name: "new release",
			titles: []string{
				"Acceptance tests (2026-W52: long-term 7.24.8, stable 7.25.3, testing 7.26rc2; weekly run)",
				"Acceptance tests (2026-W51: long-term 7.24.8, stable 7.25.2, testing 7.26rc2; first check)",
			},
			previous: "2026-W52: long-term 7.24.8, stable 7.25.3, testing 7.26rc2",
			reason:   "new release: stable 7.25.3 → 7.25.4, testing 7.26rc2 → 7.26rc3",
		},
		{
			name:     "tested",
			titles:   []string{"Acceptance tests", "Acceptance tests (" + key + "; new release: x)"},
			tested:   true,
			previous: key,
			reason:   "weekly run",
		},
		{
			name:     "same versions, new week",
			titles:   []string{"Acceptance tests (2026-W51: long-term 7.24.8, stable 7.25.4, testing 7.26rc3; x)"},
			previous: "2026-W51: long-term 7.24.8, stable 7.25.4, testing 7.26rc3",
			reason:   "weekly run",
		},
		{
			name:     "a key that only starts like ours",
			titles:   []string{"Acceptance tests (2026-W52: long-term 7.24.8, stable 7.25.4, testing 7.26rc31; x)"},
			previous: "2026-W52: long-term 7.24.8, stable 7.25.4, testing 7.26rc31",
			reason:   "new release: testing 7.26rc31 → 7.26rc3",
		},
		{
			name:     "a channel the previous key lacks",
			titles:   []string{"Acceptance tests (2026-W52: long-term 7.24.8, stable 7.25.4; x)"},
			previous: "2026-W52: long-term 7.24.8, stable 7.25.4",
			reason:   "new release: testing ? → 7.26rc3",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := decide(key, rels, tc.titles)
			if d.tested != tc.tested || d.previous != tc.previous || d.reason != tc.reason {
				t.Errorf("got tested=%v previous=%q reason=%q\nwant tested=%v previous=%q reason=%q",
					d.tested, d.previous, d.reason, tc.tested, tc.previous, tc.reason)
			}
		})
	}
}

func TestWatch(t *testing.T) {
	noRetryDelay(t)
	oldNow := now
	now = func() time.Time { return time.Date(2026, 12, 21, 8, 17, 0, 0, time.UTC) } // 2026-W52
	t.Cleanup(func() { now = oldNow })
	const runsPath = "/repos/o/r/actions/workflows/module_testing.yml/runs?branch=main&event=workflow_dispatch&per_page=100"
	key := "2026-W52: long-term 7.24.8, stable 7.25.4, testing 7.26rc3, development 7.26rc3"
	current := map[string]string{
		"long-term":   "7.24.8 1796642033\n",
		"stable":      "7.25.4 1796645366\n",
		"testing":     "7.26rc3 1796733836\n",
		"development": "7.26rc3 1796733836\n",
	}
	older := map[string]any{"workflow_runs": []map[string]string{
		{"display_title": "Acceptance tests (2026-W52: long-term 7.24.8, stable 7.25.3, testing 7.26rc2, development 7.26rc2; weekly run)"},
	}}
	tested := map[string]any{"workflow_runs": []map[string]string{
		{"display_title": "Acceptance tests (" + key + "; new release: x)"},
	}}
	newRelease := "new release: stable 7.25.3 → 7.25.4, testing 7.26rc2 → 7.26rc3, development 7.26rc2 → 7.26rc3"

	for _, tc := range []struct {
		name, ref, event, dryRun string
		runs                     any
		output, summary          string
	}{
		{
			name: "new release on main", ref: "refs/heads/main", event: "schedule", runs: older,
			output:  "dispatch=true\nreason=" + key + "; " + newRelease + "\n",
			summary: "starting the acceptance tests on main",
		},
		{
			name: "manual run on main", ref: "refs/heads/main", event: "workflow_dispatch", dryRun: "false", runs: older,
			output: "dispatch=true\n",
		},
		{
			name: "already tested", ref: "refs/heads/main", event: "schedule", runs: tested,
			output:  "dispatch=false\n",
			summary: "already tested this week",
		},
		{
			name: "dry run", ref: "refs/heads/main", event: "workflow_dispatch", dryRun: "true", runs: older,
			output:  "dispatch=false\n",
			summary: "but dry_run is set",
		},
		{
			name: "branch", ref: "refs/heads/ci/x", event: "workflow_dispatch", runs: older,
			output:  "dispatch=false\n",
			summary: `but this run is on "refs/heads/ci/x", not main`,
		},
		{
			name: "pull request", ref: "refs/heads/main", event: "pull_request", runs: older,
			output:  "dispatch=false\n",
			summary: "but the event is pull_request",
		},
		{
			name: "first run", ref: "refs/heads/main", event: "schedule", runs: map[string]any{"workflow_runs": []any{}},
			output:  "dispatch=true\nreason=" + key + "; first check\n",
			summary: "Newest key tested on main: `none`",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakeChannels(t, current)
			fakeGitHub(t, runsPath, http.StatusOK, tc.runs)
			output, summary := actionsFiles(t)
			t.Setenv("GITHUB_REF", tc.ref)
			t.Setenv("GITHUB_EVENT_NAME", tc.event)
			t.Setenv("DRY_RUN", tc.dryRun)
			if err := cmdWatch(context.Background(), &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			if got := readFile(t, output); !strings.Contains(got, tc.output) {
				t.Errorf("output:\n%s\nwant it to contain:\n%s", got, tc.output)
			}
			got := readFile(t, summary)
			if !strings.Contains(got, tc.summary) || !strings.Contains(got, "| stable | 7.25.4 | 2026-12-07 12:09 UTC |") {
				t.Errorf("summary:\n%s\nwant %q and the stable row", got, tc.summary)
			}
		})
	}

	t.Run("GitHub API fails", func(t *testing.T) {
		fakeChannels(t, current)
		calls := fakeGitHub(t, runsPath, http.StatusBadGateway, nil)
		output, _ := actionsFiles(t)
		t.Setenv("GITHUB_REF", "refs/heads/main")
		t.Setenv("GITHUB_EVENT_NAME", "schedule")
		err := cmdWatch(context.Background(), &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "502") {
			t.Errorf("err = %v, want a 502", err)
		}
		if *calls != 3 {
			t.Errorf("%d calls, want 3", *calls)
		}
		if got := readFile(t, output); got != "" {
			t.Errorf("outputs set on failure: %q", got)
		}
	})

	t.Run("unexpected MikroTik answer", func(t *testing.T) {
		bad := map[string]string{}
		for ch, v := range current {
			bad[ch] = v
		}
		bad["testing"] = "::add-mask::x\n<html>" + strings.Repeat("y", 500)
		fakeChannels(t, bad)
		fakeGitHub(t, runsPath, http.StatusOK, older)
		output, _ := actionsFiles(t)
		t.Setenv("GITHUB_REF", "refs/heads/main")
		t.Setenv("GITHUB_EVENT_NAME", "schedule")
		err := cmdWatch(context.Background(), &bytes.Buffer{})
		if err == nil || strings.Contains(err.Error(), "\n") || len(err.Error()) > 400 {
			t.Errorf("err = %q, want one short line", err)
		}
		if got := readFile(t, output); got != "" {
			t.Errorf("outputs set on failure: %q", got)
		}
	})
}

func TestSummary(t *testing.T) {
	noRetryDelay(t)
	t.Setenv("GITHUB_RUN_ID", "42")
	t.Setenv("MATRIX", `{"include":[`+
		`{"version":"7.24.8","channels":"long-term","required":true},`+
		`{"version":"7.25.3","channels":"stable","required":true},`+
		`{"version":"7.26rc2","channels":"testing,development","required":false}]}`)
	fakeGitHub(t, "/repos/o/r/actions/runs/42/jobs?filter=latest&per_page=100", http.StatusOK, map[string]any{
		"jobs": []map[string]any{
			{"name": "Resolve channels", "conclusion": "success"},
			{"name": "x86 long-term (7.24.8)", "conclusion": "success"},
			{"name": "arm64 long-term (7.24.8)", "conclusion": "failure"},
			{"name": "x86 stable (7.25.3)", "conclusion": "cancelled"},
			{"name": "arm64 stable (7.25.3)", "conclusion": "skipped"},
			{"name": "x86 testing,development (7.26rc2)", "conclusion": "failure"},
			{"name": "Acceptance result", "conclusion": nil},
		},
	})
	_, summary := actionsFiles(t)
	if err := cmdSummary(context.Background(), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, summary)
	for _, row := range []string{
		"| long-term | 7.24.8 | x86 | ✅ passed |",
		"| long-term | 7.24.8 | arm64 | ❌ failure |",
		"| stable | 7.25.3 | x86 | ❌ cancelled |",
		"| stable | 7.25.3 | arm64 | ⏭️ not run |",
		"| testing, development | 7.26rc2 | x86 | ⚠️ failure (does not block) |",
		"| testing, development | 7.26rc2 | arm64 | ⏭️ not run |",
	} {
		if !strings.Contains(got, row) {
			t.Errorf("missing %q in:\n%s", row, got)
		}
	}

	t.Run("no matrix", func(t *testing.T) {
		t.Setenv("MATRIX", "")
		var out bytes.Buffer
		t.Setenv("GITHUB_STEP_SUMMARY", "")
		if err := cmdSummary(context.Background(), &out); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "could not be resolved") {
			t.Errorf("got %q", out.String())
		}
	})
}
