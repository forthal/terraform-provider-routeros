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
	"slices"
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

	older, err := olderTerraform(ctx)
	if err != nil {
		return err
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
				if older && writesOnly(dir) {
					p = problemsOfOlder(p)
				}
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

// olderTerraform tells whether the Terraform or OpenTofu is older than 1.11, which has no write-only attributes.
func olderTerraform(ctx context.Context) (bool, error) {
	out, err := exec.CommandContext(ctx, terraformBin(), "version", "-json").Output()
	if err != nil {
		return false, fmt.Errorf("%s version: %w", terraformBin(), err)
	}
	var v struct {
		Version string `json:"terraform_version"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return false, fmt.Errorf("%s version: %w", terraformBin(), err)
	}
	var major, minor int
	if _, err := fmt.Sscanf(v.Version, "%d.%d", &major, &minor); err != nil {
		return false, fmt.Errorf("version %q: %w", v.Version, err)
	}
	return major == 1 && minor < 11 || major < 1, nil
}

// writesOnly tells whether an example has a write-only attribute.
func writesOnly(dir string) bool {
	files, _ := filepath.Glob(filepath.Join(dir, "*.tf"))
	return slices.ContainsFunc(files, func(file string) bool {
		b, _ := os.ReadFile(file)
		return strings.Contains(string(b), "_wo_version")
	})
}

// problemsOfOlder returns what is wrong with the problems of an example with a write-only attribute in a Terraform that has none.
// There has to be an error, and it names the version, or the ephemeral variable: OpenTofu 1.10 has none, and Terraform 1.10
// takes none in a resource.
func problemsOfOlder(problems []string) []string {
	if len(problems) == 0 {
		return []string{"has a write-only attribute, and a Terraform without them takes it"}
	}
	return slices.DeleteFunc(slices.Clone(problems), func(p string) bool {
		return strings.Contains(p, "1.11") || strings.Contains(p, "phemeral")
	})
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
		provider := "terraform {\n  required_providers {\n    routeros = { source = \"forthal/routeros\" }\n  }\n}\n"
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
