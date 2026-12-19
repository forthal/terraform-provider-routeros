package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
)

// cmdExamples runs `terraform validate` on every example under examples/
// (the code shown in the documentation) against the provider built from
// this checkout. No router needed. Any error or warning fails it.
func cmdExamples(ctx context.Context, out io.Writer) error {
	root, err := repoRoot()
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "examples.")
	if err != nil {
		return err
	}
	env, err := devProvider(ctx, root, work)
	if err != nil {
		return err
	}

	var dirs []string
	for _, pattern := range []string{"examples/provider", "examples/resources/*", "examples/data-sources/*"} {
		matches, _ := filepath.Glob(filepath.Join(root, pattern))
		for _, d := range matches {
			if tf, _ := filepath.Glob(filepath.Join(d, "*.tf")); len(tf) > 0 {
				dirs = append(dirs, d)
			}
		}
	}

	problems := map[string][]string{}
	var mu sync.Mutex
	jobs := make(chan string)
	var wg sync.WaitGroup
	for range runtime.NumCPU() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for dir := range jobs {
				p := validateExample(ctx, env, root, dir, filepath.Join(work, "work"))
				if len(p) > 0 {
					mu.Lock()
					problems[dir] = p
					mu.Unlock()
				}
			}
		}()
	}
	for _, d := range dirs {
		jobs <- d
	}
	close(jobs)
	wg.Wait()

	names := make([]string, 0, len(problems))
	count := 0
	for d, p := range problems {
		names = append(names, d)
		count += len(p)
	}
	sort.Strings(names)
	for _, d := range names {
		rel, _ := filepath.Rel(root, d)
		for _, p := range problems[d] {
			fmt.Fprintf(out, "%s: %s\n", rel, p)
		}
	}
	fmt.Fprintf(out, "Examples: %d validated, %d problem(s)\n", len(dirs), count)
	if count > 0 {
		return fmt.Errorf("%d problem(s) in the examples, work files in %s", count, work)
	}
	return os.RemoveAll(work)
}

// validateExample copies one example directory, adds the provider source
// when it has no terraform block, and returns the problems terraform
// validate reports.
func validateExample(ctx context.Context, env []string, root, dir, workRoot string) []string {
	rel, _ := filepath.Rel(root, dir)
	work := filepath.Join(workRoot, strings.ReplaceAll(rel, string(filepath.Separator), "_"))
	if err := os.MkdirAll(work, 0o755); err != nil {
		return []string{err.Error()}
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.tf"))
	declared := false
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return []string{err.Error()}
		}
		declared = declared || strings.Contains(string(b), "required_providers")
		if err := os.WriteFile(filepath.Join(work, filepath.Base(f)), b, 0o644); err != nil {
			return []string{err.Error()}
		}
	}
	if !declared {
		provider := "terraform {\n  required_providers {\n    routeros = { source = \"terraform-routeros/routeros\" }\n  }\n}\n"
		if err := os.WriteFile(filepath.Join(work, "_provider.tf"), []byte(provider), 0o644); err != nil {
			return []string{err.Error()}
		}
	}

	cmd := exec.CommandContext(ctx, terraformBin(), "validate", "-json", "-no-color")
	cmd.Dir = work
	cmd.Env = append(os.Environ(), env...)
	output, _ := cmd.Output() // validate exits 1 when invalid; the JSON says why
	var result struct {
		Diagnostics []diagnostic `json:"diagnostics"`
	}
	if err := json.Unmarshal(output, &result); err != nil {
		return []string{fmt.Sprintf("no JSON from terraform validate: %v: %.300s", err, output)}
	}
	var problems []string
	for _, d := range result.Diagnostics {
		if !devOverridesNotice(d) {
			problems = append(problems, d.String())
		}
	}
	return problems
}
