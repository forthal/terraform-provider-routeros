package routeros

import (
	"bytes"
	"cmp"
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
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// terraformCLI is Terraform itself, for what the test framework does not show, such as the warnings. Its answers are data
// (-json), and no test looks for a text of Terraform: that changes with its version.
type terraformCLI struct {
	t       testing.TB // A *testing.T, but in the tests of the helper.
	exec    *tfexec.Terraform
	server  func() tfprotov5.ProviderServer // nil for a provider that Terraform starts itself.
	shows   func() tfprotov5.ProviderServer // The same one, made once: a plan or a state needs only its schemas.
	secrets []string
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
	if tf.server, tf.shows = server, nil; server != nil {
		tf.shows = sync.OnceValue(server)
	}
	return tf
}

// hiding fails the test when what Terraform says has one of the secrets, or a plan has it in an attribute that is not
// sensitive. The JSON of a plan has every secret as it is, and marks it: Terraform shows those as (sensitive value). An
// apply says no values, so a test needs a plan as well.
func (tf terraformCLI) hiding(secrets ...string) terraformCLI {
	tf.t.Helper()
	for _, secret := range secrets {
		if asJSON(secret) != `"`+secret+`"` {
			tf.t.Fatalf("the JSON writes %q in another way, so nothing would find it there", secret)
		}
	}
	tf.secrets = secrets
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

func (tf terraformCLI) destroy(config string, options ...tfexec.DestroyOption) terraformResult {
	tf.t.Helper()
	return tf.runDestroy(config, false, options)
}

func (tf terraformCLI) destroyFails(config string, options ...tfexec.DestroyOption) terraformResult {
	tf.t.Helper()
	return tf.runDestroy(config, true, options)
}

// planRefresh is plan -refresh-only, and refresh the apply of one. Both tell what the state gets from the router.
func (tf terraformCLI) planRefresh(config string) terraformResult {
	tf.t.Helper()
	r := tf.plan(config, tfexec.RefreshOnly(true))
	r.did, r.refresh = r.drift, true
	// OpenTofu and an older Terraform, such as 1.14, also name a resource of which only the private data is another one.
	maps.DeleteFunc(r.did, func(address string, _ tfjson.Actions) bool {
		i := slices.IndexFunc(r.plan().ResourceDrift, func(c *tfjson.ResourceChange) bool { return c.Address == address })
		return i >= 0 && onlyPrivate(r.plan().ResourceDrift[i].Change)
	})
	return r
}

// onlyPrivate tells whether an update changes no value, and nothing of what is sensitive.
func onlyPrivate(c *tfjson.Change) bool {
	return c.Actions.Update() && asJSON(c.Before) == asJSON(c.After) && asJSON(c.BeforeSensitive) == asJSON(c.AfterSensitive)
}

func (tf terraformCLI) refresh(config string) terraformResult {
	tf.t.Helper()
	r := tf.apply(config, tfexec.RefreshOnly(true))
	r.did = r.drift
	return r
}

// updates plans and then applies an update of one resource, and nothing else. An apply does not say the values.
func (tf terraformCLI) updates(config, address string, want planned) terraformResult {
	tf.t.Helper()
	tf.plan(config).does("update "+address).changes(address, want)
	return tf.apply(config).does("update " + address)
}

// resource is what the state has of a resource, or nil.
func (tf terraformCLI) resource(address string) (found *tfjson.StateResource) {
	tf.t.Helper()
	tf.serve(tf.shows, func(ctx context.Context, at *tfexec.ReattachOption) {
		state, err := tf.exec.Show(ctx, at)
		if err != nil {
			tf.t.Fatal(err)
		}
		if state.Values == nil {
			return
		}
		for _, r := range state.Values.RootModule.Resources {
			if r.Address == address {
				found = r
			}
		}
	})
	return found
}

// stateFile is for the private data, which no command shows.
func (tf terraformCLI) stateFile() string {
	return filepath.Join(tf.exec.WorkingDir(), "terraform.tfstate")
}

// imports runs terraform import, which has no -json: only that it works counts, and that it says no secret.
func (tf terraformCLI) imports(config, address, id string) {
	tf.t.Helper()
	tf.write(config)
	tf.serve(tf.server, func(ctx context.Context, at *tfexec.ReattachOption) {
		tf.t.Helper()
		tf.listen(func() error { return tf.exec.Import(ctx, address, id, at) })
	})
}

// These change only the file of the state, without the provider.
func (tf terraformCLI) stateRm(address string) {
	tf.t.Helper()
	tf.listen(func() error { return tf.exec.StateRm(tf.t.Context(), address) })
}
func (tf terraformCLI) stateMv(from, to string) { tf.works(tf.exec.StateMv(tf.t.Context(), from, to)) }
func (tf terraformCLI) taint(address string)    { tf.works(tf.exec.Taint(tf.t.Context(), address)) }
func (tf terraformCLI) untaint(address string)  { tf.works(tf.exec.Untaint(tf.t.Context(), address)) }

// listen runs a command without -json, which has to work, and looks only for the secrets in its output.
func (tf terraformCLI) listen(command func() error) {
	tf.t.Helper()
	var out, errs bytes.Buffer // Two, as each has a goroutine that writes.
	tf.exec.SetStdout(&out)
	tf.exec.SetStderr(&errs)
	defer tf.exec.SetStdout(nil)
	defer tf.exec.SetStderr(nil)
	err := command()
	tf.saysNoSecret(out.String() + errs.String())
	tf.works(err)
}

func (tf terraformCLI) saysNoSecret(out string) {
	tf.t.Helper()
	for _, secret := range tf.secrets {
		if strings.Contains(out, secret) {
			tf.t.Errorf("Terraform says the secret %s:\n%s", secret, out)
		}
	}
}

func (tf terraformCLI) works(err error) {
	tf.t.Helper()
	if err != nil {
		tf.t.Fatal(err)
	}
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
	if len(tf.secrets) > 0 && len(r.did)+len(r.drift) > 0 {
		for _, c := range slices.Concat(r.plan().ResourceChanges, r.plan().ResourceDrift) {
			for _, side := range [][2]any{{c.Change.Before, c.Change.BeforeSensitive}, {c.Change.After, c.Change.AfterSensitive}} {
				for _, secret := range tf.secrets {
					if at := shownSecret(side[0], side[1], secret); at != "" {
						tf.t.Errorf("the plan shows the secret %s in %s%s", secret, c.Address, at)
					}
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

func (tf terraformCLI) runDestroy(config string, fails bool, options []tfexec.DestroyOption) terraformResult {
	tf.t.Helper()
	return tf.run(config, fails, func(ctx context.Context, at *tfexec.ReattachOption, out *bytes.Buffer) error {
		defer tf.exec.SetStdout(nil)
		return tf.exec.DestroyJSON(ctx, out, append(options, at)...)
	})
}

func (tf terraformCLI) write(config string) {
	tf.t.Helper()
	tf.works(os.WriteFile(filepath.Join(tf.exec.WorkingDir(), "main.tf"), []byte(providerConfig+config), 0o600))
}

// run writes the configuration, runs a command, and reads what it says.
func (tf terraformCLI) run(config string, fails bool, command func(context.Context, *tfexec.ReattachOption, *bytes.Buffer) error) terraformResult {
	tf.t.Helper()
	tf.write(config)
	var out bytes.Buffer
	var err error
	tf.serve(tf.server, func(ctx context.Context, at *tfexec.ReattachOption) { err = command(ctx, at, &out) })
	if (err != nil) != fails {
		tf.t.Fatalf("terraform: %v\n%s", err, out.String())
	}
	tf.saysNoSecret(out.String() + fmt.Sprint(err))
	return newTerraformResult(tf.t, out.Bytes(), !fails)
}

// serve runs the provider for a command. There is nothing to init.
func (tf terraformCLI) serve(server func() tfprotov5.ProviderServer, command func(context.Context, *tfexec.ReattachOption)) {
	tf.t.Helper()
	if server == nil {
		command(tf.t.Context(), tfexec.Reattach(nil))
		return
	}
	// OpenTofu looks for the short name of the configuration in its own registry. The test framework reads the same variable.
	name := cmp.Or(os.Getenv(resource.EnvTfAccProviderHost), "registry.terraform.io") + "/hashicorp/routeros"
	ctx, cancel := context.WithCancel(tf.t.Context())
	defer cancel()
	started, closed, ended := make(chan *plugin.ReattachConfig), make(chan struct{}), make(chan error, 1)
	go func() {
		ended <- tf5server.Serve(name, server, tf5server.WithDebug(ctx, started, closed),
			tf5server.WithGoPluginLogger(hclog.NewNullLogger()), tf5server.WithLoggingSink(tf.t.(*testing.T)))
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
// done. why has the reasons that Terraform gives for some of them, and drift what has changed on the router. plan has the
// values of a plan that worked. It asks Terraform again, so most tests only look at did and said.
type terraformResult struct {
	t          testing.TB
	said       []tfjson.Diagnostic
	did, drift map[string]tfjson.Actions
	why        map[string]string
	plan       func() *tfjson.Plan
	refresh    bool
}

// newTerraformResult reads the messages of a command. One that worked ends with a summary, whose numbers have to be those of
// the actions: otherwise a later Terraform says them in another way, and no test would see what it does.
func newTerraformResult(t testing.TB, out []byte, worked bool) terraformResult {
	t.Helper()
	r := terraformResult{t: t, drift: map[string]tfjson.Actions{}, why: map[string]string{}}
	plans, applied, apply := map[string]tfjson.Actions{}, map[string]tfjson.Actions{}, false
	var summary *actionCounts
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
				Reason   string
			}
			Hook struct {
				Resource struct{ Addr string }
				Action   tfjson.Action
			}
			Changes struct {
				Operation string
				actionCounts
			}
		}
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatalf("%v in %s", err, line)
		}
		if m.Change.Action == tfjson.ActionRead || m.Hook.Action == tfjson.ActionRead {
			continue // A data source, which changes nothing.
		}
		switch m.Type {
		case "planned_change":
			plans[m.Change.Resource.Addr] = append(plans[m.Change.Resource.Addr], m.Change.Action)
			r.why[m.Change.Resource.Addr] = m.Change.Reason
		case "resource_drift":
			r.drift[m.Change.Resource.Addr] = append(r.drift[m.Change.Resource.Addr], m.Change.Action)
		case "apply_start":
			apply = true
		case "apply_complete":
			applied[m.Hook.Resource.Addr] = append(applied[m.Hook.Resource.Addr], m.Hook.Action)
		case "change_summary":
			apply, summary = apply || m.Changes.Operation != "plan", &m.Changes.actionCounts
		}
	}
	if r.did = plans; apply {
		r.did = applied
	}
	if !worked {
		return r
	}
	if got := countActions(r.did); summary == nil || *summary != got {
		t.Fatalf("the summary of Terraform is %+v, and its messages have %+v:\n%s", summary, got, out)
	}
	return r
}

// actionCounts are the numbers in the summary of Terraform. A replacement is an add and a remove.
type actionCounts struct{ Add, Change, Remove int }

func countActions(did map[string]tfjson.Actions) (n actionCounts) {
	for _, actions := range did {
		for _, action := range actions {
			switch action {
			case tfjson.ActionCreate:
				n.Add++
			case tfjson.ActionUpdate:
				n.Change++
			case tfjson.ActionDelete:
				n.Remove++
			case "replace":
				n.Add++
				n.Remove++
			}
		}
	}
	return n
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
	want = slices.Sorted(slices.Values(want))
	if !slices.Equal(got, want) {
		r.t.Errorf("Terraform does %q, want %q", got, want)
	}
	return r
}

// because compares the reason that Terraform gives for an action of a plan, such as "tainted".
func (r terraformResult) because(address, want string) terraformResult {
	r.t.Helper()
	if got, ok := r.why[address]; !ok || got != want {
		r.t.Errorf("the reason for %s is %q (in the plan: %t), want %q", address, got, ok, want)
	}
	return r
}

// forcedBy compares the attributes for which a plan replaces a resource.
func (r terraformResult) forcedBy(address string, want ...string) terraformResult {
	r.t.Helper()
	got := []string{}
	for _, path := range r.change(address).ReplacePaths {
		steps, _ := path.([]any)
		names := []string{}
		for _, step := range steps {
			names = append(names, fmt.Sprint(step))
		}
		got = append(got, strings.Join(names, "."))
	}
	slices.Sort(got)
	if !slices.Equal(got, slices.Sorted(slices.Values(want))) {
		r.t.Errorf("the plan replaces %s for %q, want %q", address, got, want)
	}
	return r
}

// attributeChange is a value before and after a plan. A value that is known only after the apply is unknownValue.
type attributeChange struct{ before, after any }

const unknownValue = "(unknown)"

// planned has the changes by the name of the attribute.
type planned map[string]attributeChange

// changes compares all attributes that a plan changes in one resource. nil is no value.
func (r terraformResult) changes(address string, want planned) terraformResult {
	r.t.Helper()
	if got := r.changed(address); !maps.EqualFunc(got, want, sameChange) {
		r.t.Errorf("the plan changes %v of %s, want %v", got, address, want)
	}
	return r
}

// includes compares only these attributes, where a plan changes others that do not matter. An empty attributeChange is for
// one that stays as it is.
func (r terraformResult) includes(address string, want planned) terraformResult {
	r.t.Helper()
	got := r.changed(address)
	before, after := sidesOf(r.change(address))
	for name, change := range want {
		_, had := before[name]
		if _, has := after[name]; !had && !has {
			r.t.Fatalf("%s has no attribute %s", address, name)
		}
		if !sameChange(got[name], change) {
			r.t.Errorf("the plan changes %s of %s from %v to %v, want %v to %v", name, address, got[name].before, got[name].after, change.before, change.after)
		}
	}
	return r
}

func sameChange(a, b attributeChange) bool {
	return asJSON(a.before) == asJSON(b.before) && asJSON(a.after) == asJSON(b.after)
}

// change is what a plan has of a resource, also of one that stays as it is.
func (r terraformResult) change(address string) *tfjson.Change {
	r.t.Helper()
	if r.plan == nil {
		r.t.Fatal("only a plan that worked has values")
	}
	all := r.plan().ResourceChanges
	if r.refresh {
		all = r.plan().ResourceDrift
	}
	i := slices.IndexFunc(all, func(c *tfjson.ResourceChange) bool { return c.Address == address })
	if i < 0 {
		r.t.Fatalf("the plan has no %s", address)
	}
	return all[i].Change
}

// sidesOf has the attributes before and after a change, with unknownValue where Terraform does not know one.
func sidesOf(c *tfjson.Change) (before, after map[string]any) {
	before, _ = c.Before.(map[string]any)
	after, _ = withUnknown(c.After, c.AfterUnknown).(map[string]any)
	return before, after
}

// withUnknown puts unknownValue into a value wherever unknown has a true, which can be deep in a block.
func withUnknown(v, unknown any) any {
	if unknown == true {
		return unknownValue
	}
	if !hasUnknown(unknown) {
		return v
	}
	switch unknown := unknown.(type) {
	case map[string]any:
		old, _ := v.(map[string]any)
		all := map[string]any{}
		maps.Copy(all, old)
		for name, u := range unknown {
			if hasUnknown(u) {
				all[name] = withUnknown(old[name], u)
			}
		}
		return all
	case []any:
		old, _ := v.([]any)
		all := slices.Clone(old)
		for i, u := range unknown {
			if i >= len(all) {
				all = append(all, nil)
			}
			all[i] = withUnknown(all[i], u)
		}
		return all
	}
	return v
}

func hasUnknown(unknown any) bool {
	switch unknown := unknown.(type) {
	case bool:
		return unknown
	case map[string]any:
		return slices.ContainsFunc(slices.Collect(maps.Values(unknown)), hasUnknown)
	case []any:
		return slices.ContainsFunc(unknown, hasUnknown)
	}
	return false
}

func (r terraformResult) changed(address string) planned {
	r.t.Helper()
	got := planned{}
	before, after := sidesOf(r.change(address))
	for name := range before {
		if change := (attributeChange{before[name], after[name]}); !sameChange(change, attributeChange{before[name], before[name]}) {
			got[name] = change
		}
	}
	for name, v := range after {
		if _, ok := before[name]; !ok && v != nil {
			got[name] = attributeChange{nil, v}
		}
	}
	return got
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
		r.t.Errorf("Terraform says %q, want nothing", r.summaries())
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
		r.t.Errorf("Terraform says %q, want one %s about %s", r.summaries(), severity, address)
		return r
	}
	for _, text := range texts {
		if !saidText(r.said[0], text) {
			r.t.Errorf("the %s has no %q: %s\n%s", severity, text, r.said[0].Summary, r.said[0].Detail)
		}
	}
	return r
}

func (r terraformResult) summaries() (all []string) {
	for _, said := range r.said {
		all = append(all, fmt.Sprintf("%s about %s: %s", said.Severity, said.Address, said.Summary))
	}
	return all
}

// omits has none of the texts in any warning or error.
func (r terraformResult) omits(texts ...string) terraformResult {
	r.t.Helper()
	for _, said := range r.said {
		for _, text := range texts {
			if saidText(said, text) {
				r.t.Errorf("the %s has %q: %s\n%s", said.Severity, text, said.Summary, said.Detail)
			}
		}
	}
	return r
}

// about leaves only the warnings and errors about one resource, where several are right.
func (r terraformResult) about(address string) terraformResult {
	r.t.Helper()
	if _, ok := r.why[address]; !ok && !slices.ContainsFunc(r.said, func(d tfjson.Diagnostic) bool { return d.Address == address }) {
		r.t.Fatalf("Terraform says nothing of %s, and does nothing with it", address)
	}
	r.said = slices.DeleteFunc(slices.Clone(r.said), func(d tfjson.Diagnostic) bool { return d.Address != address })
	return r
}

// split has a result for each of n warnings and errors, in their order, where one is not enough.
func (r terraformResult) split(n int) (all []terraformResult) {
	r.t.Helper()
	if len(r.said) != n {
		r.t.Fatalf("Terraform says %q, want %d of them", r.summaries(), n)
	}
	for i := range r.said {
		one := r
		one.said = r.said[i : i+1]
		all = append(all, one)
	}
	return all
}

// errors leaves only those, where a command also warns.
func (r terraformResult) errors() terraformResult {
	r.said = slices.DeleteFunc(slices.Clone(r.said), func(d tfjson.Diagnostic) bool { return d.Severity != tfjson.DiagnosticSeverityError })
	return r
}

// saidText looks for a text of the provider. Its line breaks count as spaces.
func saidText(said tfjson.Diagnostic, text string) bool {
	return slices.ContainsFunc([]string{said.Summary, said.Detail}, func(all string) bool {
		return strings.Contains(strings.Join(strings.Fields(all), " "), text)
	})
}

// shownSecret is the path of the first value, or key of a map, with the secret that is not marked as sensitive.
func shownSecret(v, sensitive any, secret string) string {
	if sensitive == true {
		return ""
	}
	switch v := v.(type) {
	case string:
		if strings.Contains(v, secret) {
			return " "
		}
	case json.Number:
		return shownSecret(v.String(), nil, secret)
	case map[string]any:
		marks, _ := sensitive.(map[string]any)
		for _, name := range slices.Sorted(maps.Keys(v)) {
			if strings.Contains(name, secret) {
				return ", in a key"
			}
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
