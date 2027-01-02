package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A Terraform without write-only attributes has to refuse an example that has one, and only for that.
func TestProblemsOfOlder(t *testing.T) {
	const version, other = "error: needs Terraform 1.11 and later", "error: no such attribute"
	const variable, value = `error: An argument named "ephemeral" is not expected here`, "error: Invalid use of ephemeral value"
	for name, tt := range map[string]struct{ problems, want []string }{
		"refused":     {[]string{version, variable, value}, nil},
		"another one": {[]string{version, other}, []string{other}},
		"only other":  {[]string{other}, []string{other}},
		"taken":       {nil, []string{"has a write-only attribute, and a Terraform without them takes it"}},
	} {
		if got := problemsOfOlder(tt.problems); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, want %q", name, got, tt.want)
		}
	}
}

func TestOlderTerraformVersion(t *testing.T) {
	program := filepath.Join(t.TempDir(), "terraform")
	t.Setenv("TERRAFORM", program)
	for version, want := range map[string]bool{"0.12.31": true, "1.9.8": true, "1.10.10": true, "1.11.0": false, "1.13.14": false, "2.0.0": false} {
		script := "#!/bin/sh\necho '{\"terraform_version\": \"" + version + "\"}'\n"
		if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
		if got, err := olderTerraform(t.Context()); err != nil || got != want {
			t.Errorf("%s: %t, %v, want %t", version, got, err, want)
		}
	}
}

func TestWritesOnly(t *testing.T) {
	for config, want := range map[string]bool{"password_wo         = var.a\n  password_wo_version = 1": true, "password = var.a": false} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "resource.tf"), []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := writesOnly(dir); got != want {
			t.Errorf("%q: %t, want %t", config, got, want)
		}
	}
}
