package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// The smoke test runs Terraform as users do: the provider built from this
// checkout (dev_overrides) applies tools/testenv/smoke/main.tf to a test
// router, once over REST and once over the API. Apply must succeed, the
// next plan must be empty and destroy must succeed; any Terraform warning or
// error fails it.

// cmdSmoke runs the smoke test on the router NAME.
func cmdSmoke(ctx context.Context, s *settings, out io.Writer) error {
	root, err := repoRoot()
	if err != nil {
		return err
	}
	env, err := routerEnv(s)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "smoke.")
	if err != nil {
		return err
	}
	if err := runSmoke(ctx, root, env, dir, out); err != nil {
		return fmt.Errorf("%w (files in %s)", err, dir)
	}
	return os.RemoveAll(dir)
}

// errSmoke marks a smoke test that ran and failed.
var errSmoke = errors.New("smoke test failed")

// runSmoke runs the smoke test against the router whose ROS_* variables are
// in routerEnv, with its files in dir, and reports to out.
func runSmoke(ctx context.Context, root string, routerEnv []string, dir string, out io.Writer) error {
	tfEnv, err := devProvider(ctx, root, dir)
	if err != nil {
		return err
	}
	vars := envMap(routerEnv)
	tf := terraformBin()
	version, _ := exec.CommandContext(ctx, tf, "version").Output()
	first, _, _ := strings.Cut(string(version), "\n")
	fmt.Fprintf(out, "Terraform: %s, RouterOS %s\n", first, vars["ROS_VERSION_FULL"])

	config, err := os.ReadFile(filepath.Join(root, "tools", "testenv", "smoke", "main.tf"))
	if err != nil {
		return err
	}
	failed := false
	for _, transport := range []string{"rest", "api"} {
		work := filepath.Join(dir, transport)
		if err := os.MkdirAll(work, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(work, "main.tf"), config, 0o644); err != nil {
			return err
		}
		env := append(append(os.Environ(), routerEnv...), tfEnv...)
		if transport == "api" {
			env = append(env, "ROS_HOSTURL=apis://127.0.0.1:"+vars["ROS_TEST_APIS_PORT"])
		}
		// step runs one terraform command; it returns the exit code and
		// whether it failed (error, or a warning or error diagnostic).
		step := func(name string, args ...string) (int, bool) {
			args = append(args, "-json", "-no-color", "-var", "transport="+transport)
			cmd := exec.CommandContext(ctx, tf, args...)
			cmd.Dir, cmd.Env = work, env
			output, err := cmd.CombinedOutput()
			_ = os.WriteFile(filepath.Join(work, name+".log"), output, 0o644)
			code := 0
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				code = exit.ExitCode()
			} else if err != nil {
				fmt.Fprintf(out, "%s: %s: %v\n", transport, name, err)
				return -1, true
			}
			diags := streamDiagnostics(output)
			for _, d := range diags {
				fmt.Fprintf(out, "  %s\n", d)
			}
			bad := len(diags) > 0 || (code != 0 && !(name == "plan" && code == 2))
			if bad {
				fmt.Fprintf(out, "%s: %s failed (exit %d), see %s\n", transport, name,
					code, filepath.Join(work, name+".log"))
			}
			return code, bad
		}

		ok := true
		if _, bad := step("apply", "apply", "-auto-approve"); bad {
			ok = false
		} else if code, bad := step("plan", "plan", "-detailed-exitcode"); bad {
			ok = false
		} else if code == 2 {
			fmt.Fprintf(out, "%s: plan after apply is not empty, see %s\n", transport, filepath.Join(work, "plan.log"))
			ok = false
		}
		// Always clean up, also after a failed apply.
		if _, bad := step("destroy", "destroy", "-auto-approve"); bad {
			ok = false
		}
		if ok {
			fmt.Fprintf(out, "%s: apply, empty plan, destroy: OK\n", transport)
		}
		failed = failed || !ok
	}
	if failed {
		return errSmoke
	}
	return nil
}

// envMap turns KEY=VALUE lines into a map.
func envMap(env []string) map[string]string {
	m := map[string]string{}
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			m[k] = v
		}
	}
	return m
}

// routerEnv returns the ROS_* variables of the running router NAME, as
// KEY=VALUE pairs.
func routerEnv(s *settings) ([]string, error) {
	var buf bytes.Buffer
	if err := cmdEnv(s, &buf); err != nil {
		return nil, err
	}
	var env []string
	for _, line := range strings.Split(buf.String(), "\n") {
		if kv, ok := strings.CutPrefix(line, "export "); ok {
			env = append(env, kv)
		}
	}
	return env, nil
}
