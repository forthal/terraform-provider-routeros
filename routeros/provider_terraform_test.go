package routeros

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-plugin"
	"github.com/hashicorp/terraform-exec/tfexec"
	tfjson "github.com/hashicorp/terraform-json"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5/tf5server"
)

// terraformCLI is Terraform itself, for what the test framework does not show, such as the warnings. Its answers are data
// (-json), and no test looks for a text of Terraform: that changes with its version.
type terraformCLI struct {
	t      *testing.T
	exec   *tfexec.Terraform
	server func() tfprotov5.ProviderServer
	shows  func() tfprotov5.ProviderServer // The same one, made once: a file of a plan needs only its schemas.
	secret string
}

func newTerraformCLI(t *testing.T) terraformCLI {
	t.Helper()
	path, err := exec.LookPath("terraform")
	if err != nil {
		t.Fatal(err)
	}
	tf, err := tfexec.NewTerraform(t.TempDir(), path)
	if err != nil {
		t.Fatal(err)
	}
	return terraformCLI{t: t, exec: tf}.with(NewProviderServer)
}

// with is the same directory and state with another provider, such as released.
func (tf terraformCLI) with(server func() tfprotov5.ProviderServer) terraformCLI {
	tf.server, tf.shows = server, sync.OnceValue(server)
	return tf
}

// hiding fails the test when what Terraform says has the secret, or a plan has it in an attribute that is not sensitive.
// The JSON of a plan has every secret as it is, and marks it: Terraform shows those as (sensitive value).
func (tf terraformCLI) hiding(secret string) terraformCLI {
	tf.t.Helper()
	if asJSON(secret) != `"`+secret+`"` {
		tf.t.Fatalf("the JSON writes %q in another way, so nothing would find it there", secret)
	}
	tf.secret = secret
	return tf
}

// plan makes a plan, which has to work. planFails is for one that has to fail, and so on.
func (tf terraformCLI) plan(config string, options ...tfexec.PlanOption) terraformResult {
	tf.t.Helper()
	return tf.runPlan(config, false, options)
}

func (tf terraformCLI) planFails(config string, options ...tfexec.PlanOption) terraformResult {
	tf.t.Helper()
	return tf.runPlan(config, true, options)
}

func (tf terraformCLI) apply(config string, options ...tfexec.ApplyOption) terraformResult {
	tf.t.Helper()
	return tf.runApply(config, false, options)
}

func (tf terraformCLI) applyFails(config string, options ...tfexec.ApplyOption) terraformResult {
	tf.t.Helper()
	return tf.runApply(config, true, options)
}

func (tf terraformCLI) runPlan(config string, fails bool, options []tfexec.PlanOption) terraformResult {
	tf.t.Helper()
	file, err := os.CreateTemp(tf.exec.WorkingDir(), "plan")
	if err != nil {
		tf.t.Fatal(err)
	}
	_ = file.Close()
	r := tf.run(config, fails, func(ctx context.Context, at *tfexec.ReattachOption, out *bytes.Buffer) error {
		defer tf.exec.SetStdout(nil)
		_, err := tf.exec.PlanJSON(ctx, out, append(options, at, tfexec.Out(file.Name()))...)
		return err
	})
	if fails {
		return r
	}
	r.plan = sync.OnceValue(func() (plan *tfjson.Plan) {
		tf.t.Helper()
		tf.serve(tf.shows, func(ctx context.Context, at *tfexec.ReattachOption) {
			if plan, err = tf.exec.ShowPlanFile(ctx, file.Name(), at, tfexec.JSONNumber(true)); err != nil {
				tf.t.Fatal(err)
			}
		})
		return plan
	})
	if tf.secret != "" && len(r.did) > 0 {
		for _, c := range r.plan().ResourceChanges {
			for _, side := range [][2]any{{c.Change.Before, c.Change.BeforeSensitive}, {c.Change.After, c.Change.AfterSensitive}} {
				if at := shownSecret(side[0], side[1], tf.secret); at != "" {
					tf.t.Errorf("the plan shows the secret in %s%s", c.Address, at)
				}
			}
		}
	}
	return r
}

func (tf terraformCLI) runApply(config string, fails bool, options []tfexec.ApplyOption) terraformResult {
	tf.t.Helper()
	return tf.run(config, fails, func(ctx context.Context, at *tfexec.ReattachOption, out *bytes.Buffer) error {
		defer tf.exec.SetStdout(nil)
		return tf.exec.ApplyJSON(ctx, out, append(options, at)...)
	})
}

// run writes the configuration, runs a command, and reads what it says.
func (tf terraformCLI) run(config string, fails bool, command func(context.Context, *tfexec.ReattachOption, *bytes.Buffer) error) terraformResult {
	tf.t.Helper()
	if err := os.WriteFile(filepath.Join(tf.exec.WorkingDir(), "main.tf"), []byte(providerConfig+config), 0o600); err != nil {
		tf.t.Fatal(err)
	}
	var out bytes.Buffer
	var err error
	tf.serve(tf.server, func(ctx context.Context, at *tfexec.ReattachOption) { err = command(ctx, at, &out) })
	if (err != nil) != fails {
		tf.t.Fatalf("terraform: %v\n%s", err, out.String())
	}
	if tf.secret != "" && strings.Contains(out.String()+fmt.Sprint(err), tf.secret) {
		tf.t.Errorf("Terraform says the secret:\n%s", out.String())
	}
	return newTerraformResult(tf.t, out.Bytes())
}

// serve runs the provider for a command. There is nothing to init.
func (tf terraformCLI) serve(server func() tfprotov5.ProviderServer, command func(context.Context, *tfexec.ReattachOption)) {
	tf.t.Helper()
	const name = "registry.terraform.io/hashicorp/routeros"
	ctx, cancel := context.WithCancel(tf.t.Context())
	defer cancel()
	started, closed, ended := make(chan *plugin.ReattachConfig), make(chan struct{}), make(chan error, 1)
	go func() {
		ended <- tf5server.Serve(name, server, tf5server.WithDebug(ctx, started, closed),
			tf5server.WithGoPluginLogger(hclog.NewNullLogger()), tf5server.WithLoggingSink(tf.t))
	}()
	var at *plugin.ReattachConfig
	select {
	case at = <-started:
	case err := <-ended:
		tf.t.Fatalf("the server of the provider has ended before it started: %v", err)
	}
	defer func() {
		cancel()
		<-closed
		if err := <-ended; err != nil {
			tf.t.Error(err)
		}
	}()
	command(ctx, tfexec.Reattach(tfexec.ReattachInfo{name: {Protocol: string(at.Protocol), ProtocolVersion: at.ProtocolVersion, Pid: at.Pid, Test: true,
		Addr: tfexec.ReattachConfigAddr{Network: at.Addr.Network(), String: at.Addr.String()}}}))
}

// terraformResult is what a command said. did has the actions by address: what a plan wants to do, and what an apply has
// done. plan has the values of a plan that worked. It asks Terraform again, so most tests only look at did and said.
type terraformResult struct {
	t    *testing.T
	said []tfjson.Diagnostic
	did  map[string]tfjson.Actions
	plan func() *tfjson.Plan
}

func newTerraformResult(t *testing.T, out []byte) terraformResult {
	t.Helper()
	r := terraformResult{t: t, did: map[string]tfjson.Actions{}}
	planned, applied, apply := map[string]tfjson.Actions{}, map[string]tfjson.Actions{}, false
	for line := range bytes.Lines(out) {
		message, err := tfjson.UnmarshalLogMessage(line)
		if err != nil {
			t.Fatalf("%v in %s", err, line)
		}
		if d, ok := message.(tfjson.DiagnosticLogMessage); ok {
			same := func(o tfjson.Diagnostic) bool {
				return o.Severity == d.Severity && o.Address == d.Address && o.Summary == d.Summary && o.Detail == d.Detail
			}
			if !slices.ContainsFunc(r.said, same) { // An apply says a warning of its plan twice.
				r.said = append(r.said, d.Diagnostic)
			}
			continue
		}
		var m struct { // terraform-json has no type for these messages.
			Type   string
			Change struct {
				Resource struct{ Addr string }
				Action   tfjson.Action
			}
			Hook struct {
				Resource struct{ Addr string }
				Action   tfjson.Action
			}
			Changes struct{ Operation string }
		}
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatalf("%v in %s", err, line)
		}
		switch m.Type {
		case "planned_change":
			planned[m.Change.Resource.Addr] = append(planned[m.Change.Resource.Addr], m.Change.Action)
		case "apply_start":
			apply = true
		case "apply_complete":
			applied[m.Hook.Resource.Addr] = append(applied[m.Hook.Resource.Addr], m.Hook.Action)
		case "change_summary":
			apply = apply || m.Changes.Operation != "plan"
		}
	}
	if r.did = planned; apply {
		r.did = applied
	}
	return r
}

// does compares all actions, such as "update routeros_ip_upnp.test". Without one nothing changes.
func (r terraformResult) does(want ...string) terraformResult {
	r.t.Helper()
	got := []string{}
	for address, actions := range r.did {
		for _, action := range actions {
			got = append(got, string(action)+" "+address)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		r.t.Errorf("Terraform does %q, want %q", got, want)
	}
	return r
}

// attributeChange is a value before and after a plan. A value that is known only after the apply is unknownValue.
type attributeChange struct{ before, after any }

const unknownValue = "(unknown)"

// changes compares all attributes that a plan changes in one resource. nil is no value.
func (r terraformResult) changes(address string, want map[string]attributeChange) terraformResult {
	r.t.Helper()
	got := map[string]attributeChange{}
	for _, c := range r.plan().ResourceChanges {
		if c.Address != address {
			continue
		}
		before, _ := c.Change.Before.(map[string]any)
		after, _ := c.Change.After.(map[string]any)
		unknown, _ := c.Change.AfterUnknown.(map[string]any)
		after = maps.Clone(after)
		for name, v := range unknown {
			if v == true {
				after[name] = unknownValue
			}
		}
		for name := range maps.Keys(before) {
			if change := (attributeChange{before[name], after[name]}); asJSON(change.before) != asJSON(change.after) {
				got[name] = change
			}
		}
		for name, v := range after {
			if _, ok := before[name]; !ok && v != nil {
				got[name] = attributeChange{nil, v}
			}
		}
	}
	same := func(a, b attributeChange) bool {
		return asJSON(a.before) == asJSON(b.before) && asJSON(a.after) == asJSON(b.after)
	}
	if !maps.EqualFunc(got, want, same) {
		r.t.Errorf("the plan changes %v of %s, want %v", got, address, want)
	}
	return r
}

func asJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// quiet has no warning and no error.
func (r terraformResult) quiet() terraformResult {
	r.t.Helper()
	if len(r.said) > 0 {
		r.t.Errorf("Terraform says %+v, want nothing", r.said)
	}
	return r
}

// warns has one warning, and no error. It is about this resource, and its summary or its detail has each of the texts.
func (r terraformResult) warns(address string, texts ...string) terraformResult {
	r.t.Helper()
	return r.says(tfjson.DiagnosticSeverityWarning, address, texts)
}

// refuses has one error, and no warning.
func (r terraformResult) refuses(address string, texts ...string) terraformResult {
	r.t.Helper()
	return r.says(tfjson.DiagnosticSeverityError, address, texts)
}

func (r terraformResult) says(severity tfjson.DiagnosticSeverity, address string, texts []string) terraformResult {
	r.t.Helper()
	if len(r.said) != 1 || r.said[0].Severity != severity || r.said[0].Address != address {
		r.t.Errorf("Terraform says %+v, want one %s about %s", r.said, severity, address)
		return r
	}
	for _, text := range texts {
		if !strings.Contains(r.said[0].Summary, text) && !strings.Contains(r.said[0].Detail, text) {
			r.t.Errorf("the %s has no %q: %s\n%s", severity, text, r.said[0].Summary, r.said[0].Detail)
		}
	}
	return r
}

// omits has none of the texts in any warning or error.
func (r terraformResult) omits(texts ...string) terraformResult {
	r.t.Helper()
	for _, said := range r.said {
		for _, text := range texts {
			if strings.Contains(said.Summary+"\n"+said.Detail, text) {
				r.t.Errorf("the %s has %q: %s\n%s", said.Severity, text, said.Summary, said.Detail)
			}
		}
	}
	return r
}

// shownSecret is the path of the first value with the secret that is not marked as sensitive.
func shownSecret(v, sensitive any, secret string) string {
	if sensitive == true {
		return ""
	}
	switch v := v.(type) {
	case string:
		if strings.Contains(v, secret) {
			return " "
		}
	case map[string]any:
		marks, _ := sensitive.(map[string]any)
		for _, name := range slices.Sorted(maps.Keys(v)) {
			if at := shownSecret(v[name], marks[name], secret); at != "" {
				return "." + name + at
			}
		}
	case []any:
		marks, _ := sensitive.([]any)
		for i, item := range v {
			var mark any
			if i < len(marks) {
				mark = marks[i]
			}
			if at := shownSecret(item, mark, secret); at != "" {
				return fmt.Sprintf("[%d]%s", i, at)
			}
		}
	}
	return ""
}
