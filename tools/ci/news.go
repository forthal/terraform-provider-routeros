package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/google/go-github/v93/github"

	"github.com/terraform-routeros/terraform-provider-routeros/tools/internal/restraml"
)

// The report about a new release (routeros-news.yml, tools/schema_changes -news) needs the
// schema that tikoci/restraml publishes hours or days after the release. So the watch looks
// every hour, and starts the report when the schema is there. Waiting costs nothing: the
// report compares with the newest release before it that has a schema, so that the
// changes of one that never gets a schema are in the report of the next.
//
// As with the acceptance tests the run history is the only state: a release has its
// report when a run on main left the artifact routeros-news-<version>.

// inspectTrees is overridden in tests.
var inspectTrees = restraml.Trees

func newsArtifact(version string) string { return "routeros-news-" + version }

// newsRelease is a release that needs its report, as the matrix of the workflow has it.
type newsRelease struct {
	Version  string `json:"version"`
	Channels string `json:"channels"`
}

// newsReleases returns the releases among "<channel> <version>" that need a report now, and a line for the
// summary about each. Nothing here fails the watch, whose first task are the tests: what
// cannot be read is a warning, and the next hour tries again.
func newsReleases(ctx context.Context, gh *github.Client, owner, repo string, channels []string) (due []newsRelease, lines, warnings []string) {
	var all []newsRelease
	for _, c := range channels {
		ch, version, _ := strings.Cut(c, " ")
		if i := slices.IndexFunc(all, func(r newsRelease) bool { return r.Version == version }); i >= 0 {
			all[i].Channels += ", " + ch
		} else {
			all = append(all, newsRelease{version, ch})
		}
	}
	client := retryingClient(2)
	for _, r := range all {
		done, err := hasArtifact(ctx, gh, owner, repo, newsArtifact(r.Version))
		missing := ""
		if err == nil && !done {
			missing, err = notPublished(ctx, client, r.Version)
		}
		switch {
		case err != nil:
			warnings = append(warnings, fmt.Sprintf("report about RouterOS %s: %v", r.Version, err))
			lines = append(lines, fmt.Sprintf("RouterOS %s: not known, tried again in an hour.", r.Version))
		case done:
			lines = append(lines, fmt.Sprintf("RouterOS %s: has its report.", r.Version))
		case missing != "":
			lines = append(lines, fmt.Sprintf("RouterOS %s: waits for the %s schema of tikoci/restraml.", r.Version, missing))
		default:
			due = append(due, r)
			lines = append(lines, fmt.Sprintf("RouterOS %s: the schema is there, and the report is due.", r.Version))
		}
	}
	return due, lines, warnings
}

// hasArtifact tells whether a run on main of this repository left an artifact, also one that has
// expired. A pull request can leave one with any name.
func hasArtifact(ctx context.Context, gh *github.Client, owner, repo, name string) (bool, error) {
	list, _, err := gh.Actions.ListArtifacts(ctx, owner, repo, &github.ListArtifactsOptions{Name: &name, ListOptions: github.ListOptions{PerPage: 100}})
	if err != nil {
		return false, fmt.Errorf("cannot list the artifacts: %w", err)
	}
	return slices.ContainsFunc(list.Artifacts, func(a *github.Artifact) bool {
		run := a.GetWorkflowRun()
		return a.GetName() == name && run.GetHeadBranch() == "main" && run.GetHeadRepositoryID() == run.GetRepositoryID()
	}), nil
}

// notPublished returns the architecture whose schema is not there yet, or "".
func notPublished(ctx context.Context, client *http.Client, version string) (string, error) {
	for _, tree := range inspectTrees {
		url := fmt.Sprintf(tree.URL, version)
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
		if err != nil {
			return "", err
		}
		res, err := client.Do(req)
		if err != nil {
			return "", err
		}
		_ = res.Body.Close()
		switch res.StatusCode {
		case http.StatusOK:
		case http.StatusNotFound:
			return tree.Arch, nil
		default:
			return "", fmt.Errorf("HEAD %s: %s", url, res.Status)
		}
	}
	return "", nil
}

// newsMatrix is the matrix of the workflow: [] starts nothing.
func newsMatrix(due []newsRelease) string {
	if len(due) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(due) // two strings
	return string(b)
}
