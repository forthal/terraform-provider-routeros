package main

// GitHub Actions commands:
//
//	watch       the RouterOS release watch (routeros-release-watch.yml):
//	            decides whether the acceptance tests must run on main
//	ci-summary  the result table of an acceptance run (module_testing.yml)
//
// Both read the GitHub REST API with GITHUB_TOKEN (optional when run by hand
// on a public repository) and write their report to GITHUB_STEP_SUMMARY, or
// to stdout outside Actions. ADR-0001, decision 10.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Overridden in tests.
var (
	retryDelay = 20 * time.Second
	now        = time.Now
)

// Names that module_testing.yml gives its runs and jobs; the commands below
// find runs and jobs by them.
const (
	runTitlePrefix = "Acceptance tests ("
	defaultRepo    = "forthal/terraform-provider-routeros"
)

func jobName(arch, channels, version string) string {
	return fmt.Sprintf("%s %s (%s)", arch, channels, version)
}

// A dispatched run is named "Acceptance tests (<key>; <reason>)", the key
// being "<ISO week>: <channel> <version>, ...".
var reKeyedTitle = regexp.MustCompile(`^Acceptance tests \((\d{4}-W\d{2}: [^;]+);`)

// release is what MikroTik publishes for a channel.
type release struct {
	channel   string
	version   string
	published time.Time // zero if MikroTik gave no time
}

// channelRelease reads NEWESTa7.<channel>: "<version> <unix time>".
func channelRelease(ctx context.Context, channel string) (release, error) {
	url := upgradeURL + "/NEWESTa7." + channel
	body, err := httpGet(ctx, url, 20*time.Second)
	if err != nil {
		return release{}, fmt.Errorf("cannot resolve channel %q: %w", channel, err)
	}
	f := strings.Fields(string(body))
	if len(f) == 0 || !reVersion.MatchString(f[0]) {
		if len(body) > 200 {
			body = body[:200]
		}
		// %q keeps it on one line, so it cannot act as a workflow command.
		return release{}, fmt.Errorf("unexpected answer for channel %q from %s: %q", channel, url, body)
	}
	r := release{channel: channel, version: f[0]}
	if len(f) > 1 {
		if sec, err := strconv.ParseInt(f[1], 10, 64); err == nil {
			r.published = time.Unix(sec, 0).UTC()
		}
	}
	return r, nil
}

// retry calls f up to attempts times, retryDelay apart.
func retry[T any](ctx context.Context, attempts int, f func() (T, error)) (T, error) {
	for i := 1; ; i++ {
		v, err := f()
		if err == nil || i == attempts {
			return v, err
		}
		logf("%v; retrying in %s", err, retryDelay)
		select {
		case <-ctx.Done():
			return v, ctx.Err()
		case <-time.After(retryDelay):
		}
	}
}

// githubGet decodes a GET of the REST API into v, trying three times.
func githubGet(ctx context.Context, path string, v any) error {
	api := strings.TrimSuffix(os.Getenv("GITHUB_API_URL"), "/")
	if api == "" {
		api = "https://api.github.com"
	}
	_, err := retry(ctx, 3, func() (struct{}, error) {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, api+path, nil)
		if err != nil {
			return struct{}{}, err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		if t := os.Getenv("GITHUB_TOKEN"); t != "" {
			req.Header.Set("Authorization", "Bearer "+t)
		}
		res, err := httpClient.Do(req)
		if err != nil {
			return struct{}{}, err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return struct{}{}, fmt.Errorf("GET %s: %s", path, res.Status)
		}
		return struct{}{}, json.NewDecoder(res.Body).Decode(v)
	})
	return err
}

func githubRepo() string {
	if r := os.Getenv("GITHUB_REPOSITORY"); r != "" {
		return r
	}
	return defaultRepo
}

// report collects the markdown of a run summary.
type report struct{ strings.Builder }

func (r *report) line(format string, a ...any) { fmt.Fprintf(r, format+"\n", a...) }

// write appends the report to GITHUB_STEP_SUMMARY, or prints it to out.
func (r *report) write(out io.Writer) error {
	path := os.Getenv("GITHUB_STEP_SUMMARY")
	if path == "" {
		_, err := io.WriteString(out, r.String())
		return err
	}
	return appendFile(path, r.String())
}

// setOutputs appends name=value lines to GITHUB_OUTPUT, if set.
func setOutputs(kv ...string) error {
	path := os.Getenv("GITHUB_OUTPUT")
	if path == "" {
		return nil
	}
	var b strings.Builder
	for i := 0; i+1 < len(kv); i += 2 {
		if strings.ContainsAny(kv[i+1], "\r\n") {
			return fmt.Errorf("output %s spans lines", kv[i])
		}
		fmt.Fprintf(&b, "%s=%s\n", kv[i], kv[i+1])
	}
	return appendFile(path, b.String())
}

func appendFile(path, s string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(s); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// releaseKey is "<ISO week>: <channel> <version>, ...".
func releaseKey(t time.Time, rels []release) string {
	y, w := t.UTC().ISOWeek()
	parts := make([]string, len(rels))
	for i, r := range rels {
		parts[i] = r.channel + " " + r.version
	}
	return fmt.Sprintf("%d-W%02d: %s", y, w, strings.Join(parts, ", "))
}

// changes names the channels whose version differs from the previous key:
// "stable 7.25.3 → 7.25.4, ...". Empty when nothing changed.
func changes(previous string, rels []release) string {
	before := map[string]string{}
	if _, list, ok := strings.Cut(previous, ": "); ok {
		for _, e := range strings.Split(list, ", ") {
			if ch, v, ok := strings.Cut(e, " "); ok {
				before[ch] = v
			}
		}
	}
	var out []string
	for _, r := range rels {
		if b := before[r.channel]; b != r.version {
			if b == "" {
				b = "?"
			}
			out = append(out, fmt.Sprintf("%s %s → %s", r.channel, b, r.version))
		}
	}
	return strings.Join(out, ", ")
}

// watchDecision is what cmdWatch decides from the releases and the names of
// the runs dispatched on main (newest first).
type watchDecision struct {
	key      string
	previous string // newest key of a dispatched run; empty if none
	tested   bool   // a run with key exists
	reason   string // for the run name
}

func decide(key string, rels []release, titles []string) watchDecision {
	d := watchDecision{key: key}
	for _, t := range titles {
		m := reKeyedTitle.FindStringSubmatch(t)
		if m == nil {
			continue
		}
		if d.previous == "" {
			d.previous = m[1]
		}
		if m[1] == key {
			d.tested = true
		}
	}
	switch c := changes(d.previous, rels); {
	case d.previous == "":
		d.reason = "first check"
	case c != "":
		d.reason = "new release: " + c
	default:
		d.reason = "weekly run"
	}
	return d
}

// cmdWatch reads the four channels and the dispatched runs of
// module_testing.yml on main. It sets the outputs dispatch (true when this
// run may and should start the tests) and reason (for -f reason=...), and
// writes a report. It starts nothing itself: that is a separate job with
// write permission. Errors (MikroTik or GitHub unreachable after retries)
// make it fail, and then nothing starts.
func cmdWatch(ctx context.Context, out io.Writer) error {
	var rels []release
	for _, ch := range channels {
		r, err := retry(ctx, 6, func() (release, error) { return channelRelease(ctx, ch) })
		if err != nil {
			return err
		}
		rels = append(rels, r)
	}

	var runs struct {
		WorkflowRuns []struct {
			DisplayTitle string `json:"display_title"`
		} `json:"workflow_runs"`
	}
	// Newest first. A week has far fewer than 100 dispatched runs, and the
	// key contains the week, so older runs cannot match it.
	path := "/repos/" + githubRepo() + "/actions/workflows/module_testing.yml/runs?branch=main&event=workflow_dispatch&per_page=100"
	if err := githubGet(ctx, path, &runs); err != nil {
		return fmt.Errorf("cannot list the runs of module_testing.yml: %w", err)
	}
	var titles []string
	for _, r := range runs.WorkflowRuns {
		titles = append(titles, r.DisplayTitle)
	}
	d := decide(releaseKey(now(), rels), rels, titles)

	why := ""
	switch ref, event := os.Getenv("GITHUB_REF"), os.Getenv("GITHUB_EVENT_NAME"); {
	case d.tested:
	case ref == "":
		why = "this is not a GitHub Actions run"
	case ref != "refs/heads/main":
		why = fmt.Sprintf("this run is on %q, not main", ref)
	case event != "schedule" && event != "workflow_dispatch":
		why = "the event is " + event
	case os.Getenv("DRY_RUN") == "true":
		why = "dry_run is set"
	}
	dispatch := !d.tested && why == ""

	var r report
	r.line("### RouterOS channels")
	r.line("")
	r.line("| Channel | Version | Published |")
	r.line("|---|---|---|")
	for _, rel := range rels {
		when := "?"
		if !rel.published.IsZero() {
			when = rel.published.Format("2006-01-02 15:04 UTC")
		}
		r.line("| %s | %s | %s |", rel.channel, rel.version, when)
	}
	r.line("")
	r.line("Key: `%s`", d.key)
	r.line("")
	prev := d.previous
	if prev == "" {
		prev = "none"
	}
	r.line("Newest key tested on main: `%s`", prev)
	r.line("")
	switch {
	case d.tested:
		r.line("These versions were already tested this week; nothing to do.")
	case dispatch:
		r.line("Not tested yet (%s); starting the acceptance tests on main.", d.reason)
	default:
		r.line("Not tested yet (%s). Would start the acceptance tests on main, but %s.", d.reason, why)
	}
	logf("tested=%v dispatch=%v reason=%s", d.tested, dispatch, d.reason)
	if err := r.write(out); err != nil {
		return err
	}
	return setOutputs("dispatch", strconv.FormatBool(dispatch), "reason", d.key+"; "+d.reason)
}

// cmdSummary writes the table of an acceptance run: channel, version, arch
// and result of every job, read from the jobs API because `needs` has only
// one result per matrix. MATRIX is the output of the versions job;
// GITHUB_RUN_ID names the run.
func cmdSummary(ctx context.Context, out io.Writer) error {
	var r report
	r.line("### Acceptance tests")
	r.line("")
	if os.Getenv("MATRIX") == "" {
		r.line("The channels could not be resolved; no tests ran.")
		return r.write(out)
	}
	var m struct {
		Include []struct {
			Version  string `json:"version"`
			Channels string `json:"channels"`
			Required bool   `json:"required"`
		} `json:"include"`
	}
	if err := json.Unmarshal([]byte(os.Getenv("MATRIX")), &m); err != nil {
		return fmt.Errorf("MATRIX: %w", err)
	}
	runID := os.Getenv("GITHUB_RUN_ID")
	if runID == "" {
		return errors.New("GITHUB_RUN_ID is not set")
	}
	var jobs struct {
		Jobs []struct {
			Name       string `json:"name"`
			Conclusion string `json:"conclusion"`
		} `json:"jobs"`
	}
	path := "/repos/" + githubRepo() + "/actions/runs/" + runID + "/jobs?filter=latest&per_page=100"
	if err := githubGet(ctx, path, &jobs); err != nil {
		return err
	}
	conclusion := map[string]string{}
	for _, j := range jobs.Jobs {
		conclusion[j.Name] = j.Conclusion
	}

	r.line("| Channel | Version | Arch | Result |")
	r.line("|---|---|---|---|")
	for _, e := range m.Include {
		for _, arch := range []string{"x86", "arm64"} {
			c := conclusion[jobName(arch, e.Channels, e.Version)]
			var result string
			switch {
			case c == "success":
				result = "✅ passed"
			case c == "" || c == "skipped":
				result = "⏭️ not run"
			case e.Required:
				result = "❌ " + c
			default:
				result = "⚠️ " + c + " (does not block)"
			}
			r.line("| %s | %s | %s | %s |", strings.ReplaceAll(e.Channels, ",", ", "), e.Version, arch, result)
		}
	}
	return r.write(out)
}
