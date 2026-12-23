// Command helpers checks that the resources and data sources use the shared
// validators, comparisons and attributes of the package routeros instead of
// writing them again (AGENTS.md, "Helpers"). `make lint` runs it.
//
// The places that were there before the check are in known.txt. That list only
// gets shorter: a line that no longer matches fails the check, and so does one
// that the merge base with -base does not have. An exception in new code is a
// comment with a reason, on the line of the finding or on the one above:
//
//	//helpers:allow number-regexp only multiples of 16
//
// Usage: go run ./tools/helpers [-base origin/main] [-update]
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
)

const (
	packageDir = "routeros"
	knownFile  = "tools/helpers/known.txt"
)

func main() {
	log.SetFlags(0)
	base := flag.String("base", "", "Git revision: fail on lines of "+knownFile+" that the merge base with it lacks")
	update := flag.Bool("update", false, "Remove the lines of "+knownFile+" that no longer match")
	flag.Parse()

	findings, problems, err := checkDir(packageDir)
	if err != nil {
		log.Fatal(err)
	}
	content, err := os.ReadFile(knownFile)
	if err != nil {
		log.Fatal(err)
	}
	fresh, stale := compare(findings, parseKnown(string(content)))
	if *update && len(stale) > 0 {
		if err := os.WriteFile(knownFile, []byte(without(string(content), stale)), 0o644); err != nil {
			log.Fatal(err)
		}
		stale = nil
	}
	for _, f := range fresh {
		problems = append(problems, f.String())
	}
	for _, k := range stale {
		problems = append(problems, fmt.Sprintf("%s: %q no longer matches: remove the line (go run ./tools/helpers -update)",
			knownFile, k))
	}
	if *base != "" {
		old, found, err := knownAt(*base)
		if err != nil {
			log.Fatal(err)
		}
		if found {
			for _, k := range added(old, parseKnown(string(content))) {
				problems = append(problems, fmt.Sprintf("%s: %q is new: the list only gets shorter. Use the helper, or "+
					"write //helpers:allow %s <reason> in the code", knownFile, k, k.rule))
			}
		}
	}
	if len(problems) > 0 {
		for _, p := range problems {
			fmt.Println(p)
		}
		fmt.Printf("%d problems. AGENTS.md, \"Helpers\", has the list of helpers.\n", len(problems))
		os.Exit(1)
	}
}

// knownAt is the list at the merge base of revision and HEAD; found is false
// when there was none yet.
func knownAt(revision string) (list []known, found bool, err error) {
	git := func(args ...string) (string, error) {
		cmd := exec.Command("git", args...)
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
		}
		return string(out), nil
	}
	mergeBase, err := git("merge-base", revision, "HEAD")
	if err != nil {
		return nil, false, err
	}
	mergeBase = strings.TrimSpace(mergeBase)
	if name, err := git("ls-tree", "--name-only", mergeBase, knownFile); err != nil || name == "" {
		return nil, false, err
	}
	content, err := git("show", mergeBase+":"+knownFile)
	return parseKnown(content), err == nil, err
}
