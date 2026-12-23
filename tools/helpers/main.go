// Command helpers checks that the resources and data sources use the shared
// validators, comparisons and attributes of the package routeros instead of
// writing them again (AGENTS.md, "Helpers"). `make lint` runs it.
//
// The places that were there before their rule are in known.txt, and that list
// only gets shorter. A new place fails the check, and so does a line of the
// list that no longer matches or that is new. With -base only what the change
// since the merge base causes fails, and the rest is a warning; a change of the
// rules has to leave nothing. An exception in new code is a comment with a
// reason, at the end of the line or on the line above it:
//
//	//helpers:allow number-regexp only multiples of 16
//
// -update removes the lines that no longer match, and with -base it adds the
// places that the merge base has and its list lacks, which is how a new rule
// gets its lines.
//
// Usage: go run ./tools/helpers [-base origin/main] [-update]
package main

import (
	"archive/tar"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"strings"
)

const (
	packageDir = "routeros"
	toolDir    = "tools/helpers"
	knownFile  = toolDir + "/known.txt"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout))
}

// run returns the exit code: 1 for problems in the code or in the list, 2 when
// it could not check them.
func run(args []string, out io.Writer) int {
	flags := flag.NewFlagSet("helpers", flag.ContinueOnError)
	flags.SetOutput(out)
	revision := flags.String("base", "", "Git revision: fail only on what changed since the merge base with it")
	update := flags.Bool("update", false, "Remove the lines of "+knownFile+" that no longer match; with -base, add the "+
		"places that the merge base has and its list lacks")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	failures, warnings, err := helpers(*revision, *update)
	var lines []string
	code := 0
	for _, w := range warnings {
		lines = append(lines, "warning, not from this change: "+w)
	}
	if len(warnings) > 0 {
		// Not the revision given: with HEAD, as in the pre-commit hook, the places
		// that the branch itself added would go into the list.
		lines = append(lines, fmt.Sprintf("To correct the list: go run ./%s -base origin/main -update", toolDir))
	}
	if len(failures) > 0 {
		code = 1
		lines = append(lines, failures...)
		lines = append(lines, fmt.Sprintf("%d problems. AGENTS.md, \"Helpers\", has the list of helpers.", len(failures)))
	}
	if err != nil {
		code = 2
		lines = append(lines, err.Error())
	}
	for _, line := range lines {
		_, _ = fmt.Fprintln(out, line)
	}
	return code
}

// state is what the check finds in one version of the code.
type state struct {
	list     []known
	findings []finding
	fresh    []finding // not in the list
	stale    []known   // in the list, without a finding
	problems []problem
}

func newState(files map[string][]byte, content string) (s state, err error) {
	findings, problems, err := check(files)
	if err != nil {
		return state{}, err
	}
	s.list, s.findings, s.problems = parseKnown(content), findings, problems
	s.fresh, s.stale = compare(findings, s.list)
	return s, nil
}

// helpers checks the working tree. With a revision only what its merge base does
// not have is a failure, unless the rules differ: a change of the rules leaves
// a list that is right.
func helpers(revision string, update bool) (failures, warnings []string, err error) {
	files, err := readDir(packageDir)
	if err != nil {
		return nil, nil, err
	}
	content, err := os.ReadFile(knownFile)
	if err != nil {
		return nil, nil, err
	}
	now, err := newState(files, string(content))
	if err != nil {
		return nil, nil, err
	}
	var base state
	newRules := false
	if revision != "" {
		if base, newRules, err = stateAt(revision); err != nil {
			return nil, nil, err
		}
	}
	if update {
		more, _, _ := match(now.fresh, keys(base.fresh, finding.known), finding.known)
		text := rewrite(string(content), now.stale, more)
		if err := os.WriteFile(knownFile, []byte(text), 0o644); err != nil {
			return nil, nil, err
		}
		if now, err = newState(files, text); err != nil {
			return nil, nil, err
		}
	}

	oldProblems, problems, _ := match(now.problems, keys(base.problems, problem.key), problem.key)
	oldFresh, fresh, _ := match(now.fresh, keys(base.fresh, finding.known), finding.known)
	oldStale, stale, unused := match(now.stale, base.stale, same)
	// A new copy that takes a line left over at the merge base.
	_, more, _ := match(now.findings, keys(base.findings, finding.known), finding.known)
	_, more, _ = match(more, keys(now.fresh, finding.known), finding.known)
	again, _, _ := match(more, unused, finding.known)
	staleLine := func(k known) string {
		return fmt.Sprintf("%s: %q no longer matches: remove the line (go run ./%s -update)", knownFile, k, toolDir)
	}
	failures = append(failures, keys(problems, problem.String)...)
	failures = append(failures, keys(fresh, finding.String)...)
	if revision != "" {
		for _, f := range again {
			failures = append(failures, fmt.Sprintf("%s; its line in %s is left over from an earlier copy", f, knownFile))
		}
	}
	failures = append(failures, keys(stale, staleLine)...)
	if revision != "" {
		_, list, _ := match(now.list, now.stale, same) // a stale line is reported once
		for _, k := range added(base.list, base.fresh, list, func(file string) bool { return files[file] != nil }) {
			failures = append(failures, fmt.Sprintf("%s: %q is new: the list only gets shorter. Use the helper, or write "+
				"//helpers:allow %s <reason> in the code", knownFile, k, k.rule))
		}
	}
	old := append(keys(oldProblems, problem.String), keys(oldFresh, finding.String)...)
	old = append(old, keys(oldStale, staleLine)...)
	if newRules {
		return append(failures, old...), nil, nil
	}
	return failures, old, nil
}

// stateAt is what the rules of today find at the merge base of revision and
// HEAD, and whether the rules have changed since.
func stateAt(revision string) (s state, newRules bool, err error) {
	out, err := git("merge-base", revision, "HEAD")
	if err != nil {
		return state{}, false, err
	}
	base := strings.TrimSpace(string(out))
	files, err := filesAt(base)
	if err != nil {
		return state{}, false, err
	}
	var content []byte
	if out, err = git("ls-tree", "--name-only", base, knownFile); err != nil {
		return state{}, false, err
	}
	if len(out) > 0 { // the first version of the check has no list there
		if content, err = git("show", base+":"+knownFile); err != nil {
			return state{}, false, err
		}
	}
	if s, err = newState(files, string(content)); err != nil {
		return state{}, false, err
	}
	rules := []string{"--", toolDir + "/*.go", ":!" + toolDir + "/*_test.go"}
	changed, err := git(append([]string{"diff", "--name-only", base}, rules...)...)
	if err != nil {
		return state{}, false, err
	}
	untracked, err := git(append([]string{"ls-files", "--others", "--exclude-standard"}, rules...)...)
	return s, len(changed)+len(untracked) > 0, err
}

// filesAt is readDir for a commit.
func filesAt(commit string) (map[string][]byte, error) {
	out, err := git("archive", "--format=tar", commit, packageDir)
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for r := tar.NewReader(bytes.NewReader(out)); ; {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return files, nil
		}
		if err != nil {
			return nil, err
		}
		if path.Dir(h.Name) != packageDir || !isSource(h.Name) {
			continue
		}
		if files[path.Base(h.Name)], err = io.ReadAll(r); err != nil {
			return nil, err
		}
	}
}

func git(args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return out, nil
}
