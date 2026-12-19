package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Running Terraform against the provider built from this checkout, for the
// examples and the smoke test.

// terraformBin is the Terraform binary: TERRAFORM, else terraform on PATH.
func terraformBin() string {
	if tf := os.Getenv("TERRAFORM"); tf != "" {
		return tf
	}
	return "terraform"
}

// repoRoot checks that the command runs in the repository root, where make
// and go run start it.
func repoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(dir, "tools", "testenv", "main.go")); err != nil {
		return "", fmt.Errorf("run this from the repository root (%s is not)", dir)
	}
	return dir, nil
}

// devProvider builds the provider into dir/bin and writes a Terraform CLI
// configuration that uses it (dev_overrides). It returns the environment
// Terraform needs.
func devProvider(ctx context.Context, root, dir string) ([]string, error) {
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return nil, err
	}
	build := exec.CommandContext(ctx, "go", "build", "-o", filepath.Join(bin, "terraform-provider-routeros"), ".")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("go build of the provider: %v\n%s", err, out)
	}
	rc := filepath.Join(dir, "terraformrc")
	conf := fmt.Sprintf(`provider_installation {
  dev_overrides {
    "terraform-routeros/routeros" = %q
  }
  direct {}
}
`, bin)
	if err := os.WriteFile(rc, []byte(conf), 0o644); err != nil {
		return nil, err
	}
	return []string{"TF_CLI_CONFIG_FILE=" + rc, "TF_IN_AUTOMATION=1"}, nil
}

// diagnostic is one entry of Terraform's -json diagnostics.
type diagnostic struct {
	Severity string `json:"severity"`
	Summary  string `json:"summary"`
	Detail   string `json:"detail"`
	Range    struct {
		Filename string `json:"filename"`
	} `json:"range"`
}

func (d diagnostic) String() string {
	detail, _, _ := strings.Cut(strings.TrimSpace(d.Detail), "\n")
	where := ""
	if d.Range.Filename != "" {
		where = " (" + d.Range.Filename + ")"
	}
	return fmt.Sprintf("%s: %s%s. %s", d.Severity, d.Summary, where, detail)
}

// devOverridesNotice is the warning Terraform always gives with dev_overrides.
func devOverridesNotice(d diagnostic) bool {
	return strings.Contains(d.Summary, "development overrides")
}

// streamDiagnostics returns the warnings and errors in the JSON lines that
// terraform apply/plan/destroy -json print.
func streamDiagnostics(out []byte) []diagnostic {
	var found []diagnostic
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var m struct {
			Type       string      `json:"type"`
			Diagnostic *diagnostic `json:"diagnostic"`
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.Type != "diagnostic" || m.Diagnostic == nil {
			continue
		}
		if !devOverridesNotice(*m.Diagnostic) {
			found = append(found, *m.Diagnostic)
		}
	}
	return found
}
