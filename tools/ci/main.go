// Command ci holds the GitHub Actions steps of this repository that are
// logic rather than glue (ADR-0001, decision 10):
//
//	go run ./tools/ci watch    routeros-release-watch.yml: do the current
//	                           RouterOS releases still need the acceptance
//	                           tests on main, and a report about what is new?
//	go run ./tools/ci summary  module_testing.yml: the result of every job
//	                           with tests, as a table
//
// Run outside Actions, they print their report to stdout and set nothing.
// Neither needs a router, so their tests run in tool_testing.yml, not in
// the CHR matrix.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/go-github/v93/github"
	"github.com/hashicorp/go-retryablehttp"
	"github.com/sethvargo/go-githubactions"

	"github.com/terraform-routeros/terraform-provider-routeros/tools/internal/channel"
)

func main() {
	if len(os.Args) != 2 || (os.Args[1] != "watch" && os.Args[1] != "summary") {
		fmt.Fprintln(os.Stderr, "usage: ci watch|summary")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cmd := cmdWatch
	if os.Args[1] == "summary" {
		cmd = cmdSummary
	}
	if err := cmd(ctx, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "ci %s: error: %v\n", os.Args[1], err)
		os.Exit(1)
	}
}

func logf(format string, a ...any) { fmt.Fprintf(os.Stderr, format+"\n", a...) }

// Overridden in tests.
var (
	retryWait  = 5 * time.Second
	now        = time.Now
	upgradeURL = channel.BaseURL
)

// The jobs of module_testing.yml for what needs no router: the part comes after
// the name of the first one.
const (
	unitJob   = "Unit tests"
	staticJob = "Examples and schema"
)

// module_testing.yml names a run it gets from the watcher "Acceptance tests
// (<reason>)", and its matrix jobs "<arch> <channels> (<version>)", with the
// part after it where a version has several x86 jobs.
func runTitle(key string) string { return "Acceptance tests (" + key + ")" }

func jobName(arch, channels, version, part string) string {
	return strings.TrimSpace(fmt.Sprintf("%s %s (%s) %s", arch, channels, version, part))
}

// retryingClient retries connection errors and 5xx answers. A server may ask to wait
// longer (Retry-After), but not for more than 6*retryWait.
func retryingClient(retries int) *http.Client {
	c := retryablehttp.NewClient()
	c.RetryMax = retries
	c.RetryWaitMin, c.RetryWaitMax = retryWait, 6*retryWait
	c.Backoff = func(least, most time.Duration, n int, resp *http.Response) time.Duration {
		return min(retryablehttp.DefaultBackoff(least, most, n, resp), most)
	}
	c.HTTPClient.Timeout = 20 * time.Second
	c.Logger = nil
	return c.StandardClient()
}

// githubClient talks to the API of the Actions run (GITHUB_API_URL), with
// GITHUB_TOKEN if set. Outside Actions the repository is the fork.
func githubClient(a *githubactions.Action) (*github.Client, *githubactions.GitHubContext, string, string, error) {
	gc, err := a.Context()
	if err != nil {
		return nil, nil, "", "", err
	}
	api := strings.TrimSuffix(gc.APIURL, "/") + "/"
	opts := []github.ClientOptionsFunc{github.WithHTTPClient(retryingClient(2)), github.WithURLs(&api, nil)}
	if t := a.Getenv("GITHUB_TOKEN"); t != "" {
		opts = append(opts, github.WithAuthToken(t))
	}
	gh, err := github.NewClient(opts...)
	if err != nil {
		return nil, nil, "", "", err
	}
	owner, repo, ok := strings.Cut(gc.Repository, "/")
	if !ok {
		owner, repo = "forthal", "terraform-provider-routeros"
	}
	return gh, gc, owner, repo, nil
}

// report adds markdown to the step summary, or prints it outside Actions.
func report(a *githubactions.Action, out io.Writer, md string) error {
	if a.Getenv("GITHUB_STEP_SUMMARY") == "" {
		_, err := io.WriteString(out, md)
		return err
	}
	a.AddStepSummary(md)
	return nil
}

// cmdWatch builds the key "<ISO week>: <channel> <version>, ..." and looks
// for a run of module_testing.yml dispatched on main with that key in its
// name. Without one, a scheduled or manual run on main sets the output
// dispatch=true (and key, for the run name); the workflow's next job starts
// the tests. The week in the key adds a run every week. Any error (MikroTik
// or GitHub unreachable after retries) fails the command, and nothing starts.
//
// The output news has the releases whose report is due (news.go), for another job. They come after the
// outputs for the tests, and have a time limit: nothing about a report may keep the tests from starting.
func cmdWatch(ctx context.Context, out io.Writer) error {
	a := githubactions.New()
	mikrotik := retryingClient(5)
	var versions []string
	for _, ch := range channel.All {
		v, err := channel.Newest(ctx, mikrotik, upgradeURL, ch)
		if err != nil {
			return err
		}
		versions = append(versions, ch+" "+v)
	}
	y, w := now().UTC().ISOWeek()
	key := fmt.Sprintf("%d-W%02d: %s", y, w, strings.Join(versions, ", "))

	gh, gc, owner, repo, err := githubClient(a)
	if err != nil {
		return err
	}
	// Newest first; a week has far fewer than 100 dispatched runs.
	runs, _, err := gh.Actions.ListWorkflowRunsByFileName(ctx, owner, repo, "module_testing.yml",
		&github.ListWorkflowRunsOptions{Branch: "main", Event: "workflow_dispatch", ListOptions: github.ListOptions{PerPage: 100}})
	if err != nil {
		return fmt.Errorf("cannot list the runs of module_testing.yml: %w", err)
	}
	tested := false
	for _, r := range runs.WorkflowRuns {
		tested = tested || r.GetDisplayTitle() == runTitle(key)
	}

	why := "" // nothing starts
	switch {
	case gc.Ref != "refs/heads/main":
		why = "this is not a run on main"
	case gc.EventName != "schedule" && gc.EventName != "workflow_dispatch":
		why = "the event is " + gc.EventName
	case a.Getenv("DRY_RUN") == "true":
		why = "dry_run is set"
	}
	dispatch := !tested && why == ""
	msg := "Already tested this week."
	switch {
	case dispatch:
		msg = "Not tested yet: starting the acceptance tests on main."
	case !tested:
		msg = "Not tested yet. Would start the acceptance tests on main, but " + why + "."
	}
	logf("%s: %s", key, msg)
	if a.Getenv("GITHUB_OUTPUT") != "" {
		a.SetOutput("dispatch", strconv.FormatBool(dispatch))
		a.SetOutput("key", key)
	}

	due, lines, warnings := newsReleases(ctx, gh, owner, repo, versions)
	for _, w := range warnings {
		logf("warning: %s", w)
		if a.Getenv("GITHUB_ACTIONS") == "true" {
			a.Warningf("%s", w)
		}
	}
	if why != "" && len(due) > 0 {
		lines = append(lines, "Would start the reports that are due, but "+why+".")
		due = nil
	}
	if err := report(a, out, fmt.Sprintf("RouterOS `%s`\n\n%s\n\nReports about new releases:\n\n- %s\n", key, msg,
		strings.Join(lines, "\n- "))); err != nil {
		return err
	}
	if a.Getenv("GITHUB_OUTPUT") != "" {
		a.SetOutput("news", newsMatrix(due))
	}
	return nil
}

// cmdSummary writes the result of every job of the run that has tests: the
// one without a router, and channel, version and arch of each matrix job. They
// are read from the jobs API because `needs` has one result per matrix.
// MATRIX, PARTS (the x86 jobs of a version) and UNIT_PARTS (the jobs of the unit
// tests) are outputs of the versions job.
func cmdSummary(ctx context.Context, out io.Writer) error {
	a := githubactions.New()
	var m struct {
		Include []struct {
			Version  string `json:"version"`
			Channels string `json:"channels"`
			Required bool   `json:"required"`
		} `json:"include"`
	}
	if a.Getenv("MATRIX") == "" {
		return report(a, out, "The channels could not be resolved; no tests ran.\n")
	}
	if err := json.Unmarshal([]byte(a.Getenv("MATRIX")), &m); err != nil {
		return fmt.Errorf("MATRIX: %w", err)
	}
	var parts, unitParts []string
	if err := json.Unmarshal([]byte(a.Getenv("PARTS")), &parts); err != nil {
		return fmt.Errorf("PARTS: %w", err)
	}
	if err := json.Unmarshal([]byte(a.Getenv("UNIT_PARTS")), &unitParts); err != nil {
		return fmt.Errorf("UNIT_PARTS: %w", err)
	}
	gh, gc, owner, repo, err := githubClient(a)
	if err != nil {
		return err
	}
	if gc.RunID == 0 {
		return fmt.Errorf("GITHUB_RUN_ID is not set")
	}
	jobs, _, err := gh.Actions.ListWorkflowJobs(ctx, owner, repo, gc.RunID,
		&github.ListWorkflowJobsOptions{Filter: "latest", ListOptions: github.ListOptions{PerPage: 100}})
	if err != nil {
		return err
	}
	conclusion := map[string]string{}
	for _, j := range jobs.Jobs {
		conclusion[j.GetName()] = j.GetConclusion()
	}

	var b strings.Builder
	b.WriteString("| Channel | Version | Arch | Result |\n|---|---|---|---|\n")
	row := func(channels, version, arch, result string, required bool) {
		switch {
		case result == "success":
			result = "✅ passed"
		case result == "" || result == "skipped":
			result = "⏭️ not run"
		case required:
			result = "❌ " + result
		default:
			result = "⚠️ " + result + " (does not block)"
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", strings.ReplaceAll(channels, ",", ", "), version, arch, result)
	}
	for _, p := range unitParts {
		row("all", "all", "no router, unit tests "+p, conclusion[unitJob+" "+p], true)
	}
	row("all", "all", "no router, examples and schema", conclusion[staticJob], true)
	type job struct{ arch, part string }
	var each []job // of a version
	for _, p := range parts {
		each = append(each, job{"x86", p})
	}
	each = append(each, job{"arm64", ""})
	for _, e := range m.Include {
		for _, j := range each {
			row(e.Channels, e.Version, strings.TrimSpace(j.arch+" "+j.part),
				conclusion[jobName(j.arch, e.Channels, e.Version, j.part)], e.Required)
		}
	}
	return report(a, out, b.String())
}
