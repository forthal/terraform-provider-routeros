package routeros

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

var reBase64 = regexp.MustCompile(`[A-Za-z0-9+/]{16,}={0,2}`)

// secretFile has the value of the ephemeral variable. An argument would be in the log of Terraform.
const secretFile = "secret.auto.tfvars"

// foundIn returns the files below dir that have one of the secrets, but for secretFile: the state and its backup, the plans, which are zip
// files, and the logs. Private data is in base64 in a state.
func foundIn(t *testing.T, dir string, secrets ...string) (found []string) {
	t.Helper()
	has := func(b []byte) bool {
		texts := [][]byte{b}
		for _, text := range reBase64.FindAll(b, -1) {
			if decoded, err := base64.StdEncoding.DecodeString(string(text)); err == nil {
				texts = append(texts, decoded)
			}
		}
		for _, text := range texts {
			for _, secret := range secrets {
				if bytes.Contains(text, []byte(secret)) {
					return true
				}
			}
		}
		return false
	}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() == secretFile {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if has(b) {
			found = append(found, filepath.Base(path))
		}
		if r, err := zip.NewReader(bytes.NewReader(b), int64(len(b))); err == nil {
			for _, f := range r.File {
				in, err := f.Open()
				if err != nil {
					return err
				}
				b, err := io.ReadAll(in)
				if err != nil {
					return err
				}
				if has(b) {
					found = append(found, filepath.Base(path)+"/"+f.Name)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// foundIn finds a secret wherever Terraform can write one.
func TestFoundIn(t *testing.T) {
	dir := t.TempDir()
	var plan bytes.Buffer
	w := zip.NewWriter(&plan)
	f, _ := w.Create("tfplan")
	_, _ = f.Write([]byte(strings.Repeat("a hunter22 b", 50)))
	_ = w.Close()
	for name, b := range map[string][]byte{
		"none": []byte("hunter2"), "state": []byte(`{"password":"hunter22"}`), "plan": plan.Bytes(),
		"private": []byte(`{"private":"` + base64.StdEncoding.EncodeToString([]byte(`{"a":"hunter22"}`)) + `"}`),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(foundIn(t, dir, "hunter22"), " "); got != "plan/tfplan private state" {
		t.Errorf("found in %s", got)
	}
}

// writeOnlyRun is Terraform with a fake router, a secret in an ephemeral variable, and the logs of both in files.
type writeOnlyRun struct {
	terraformCLI
	t     *testing.T
	f     *fakeRouter
	table map[string][]string
	logs  string
}

func newWriteOnlyRun(t *testing.T, table map[string][]string, secrets ...string) writeOnlyRun {
	t.Helper()
	if os.Getenv(envOlderTerraform) != "" {
		t.Skip("needs write-only attributes: TestOlderTerraform has what is without them")
	}
	return startWriteOnlyRun(t, table, secrets...)
}

func startWriteOnlyRun(t *testing.T, table map[string][]string, secrets ...string) writeOnlyRun {
	t.Helper()
	logs := t.TempDir()
	f := testFakeRouter(t, &lifecycleRun{})
	t.Setenv("TF_LOG", "TRACE")
	t.Setenv("TF_ACC_LOG_PATH", filepath.Join(logs, "provider"))
	tf := newTerraformCLI(t).hiding(secrets...).with(func() tfprotov5.ProviderServer { return serverWith(Provider(), table) })
	tf.works(tf.exec.SetLog("TRACE"))
	tf.works(tf.exec.SetLogPath(filepath.Join(logs, "terraform")))
	return writeOnlyRun{tf, t, f, table, logs}
}

const ephemeralSecret = "variable \"secret\" {\n  type      = string\n  sensitive = true\n  ephemeral = true\n}\n"

func (r writeOnlyRun) secret(value string) writeOnlyRun {
	r.t.Helper()
	r.works(os.WriteFile(filepath.Join(r.exec.WorkingDir(), secretFile), []byte("secret = \""+value+"\"\n"), 0o600))
	return r
}

// nowhere checks that neither the files of Terraform nor the logs have a secret.
func (r writeOnlyRun) nowhere() {
	r.t.Helper()
	for _, dir := range []string{r.exec.WorkingDir(), r.logs} {
		if found := foundIn(r.t, dir, r.secrets...); len(found) > 0 {
			r.t.Errorf("a secret is in %v", found)
		}
	}
	for _, name := range []string{"provider", "terraform"} {
		if b, err := os.ReadFile(filepath.Join(r.logs, name)); err != nil || len(b) == 0 {
			r.t.Errorf("no log %s: %v", name, err)
		}
	}
}

func (r writeOnlyRun) onRouter(menu, field, want string) {
	r.t.Helper()
	r.f.mu.Lock()
	defer r.f.mu.Unlock()
	if got := r.f.menus[menu][0][field]; got != want {
		r.t.Errorf("%s on the router is %q, want %q", field, got, want)
	}
}

func (r writeOnlyRun) state(address string, want map[string]any) {
	r.t.Helper()
	got := r.resource(address).AttributeValues
	for name, v := range want {
		if asJSON(got[name]) != asJSON(v) {
			r.t.Errorf("the state has %s = %v, want %v", name, got[name], v)
		}
	}
}

// The whole life of a write-only secret, with Terraform itself. No state, plan, log or message has it.
func TestWriteOnlySecret(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const test, menu, one, two, three = "routeros_ppp_secret.test", "/ppp/secret", "First-Secret-1", "Second-Secret-2", "Third-Secret-3"
	r := newWriteOnlyRun(t, writeOnlyTable, one, two, three)
	config := func(lines string) string {
		return ephemeralSecret + "resource \"routeros_ppp_secret\" \"test\" {\n  name = \"a\"\n  " + lines + "\n}\n"
	}
	version := func(n string) string { return config("password_wo = var.secret\n  password_wo_version = " + n) }

	r.secret(one).plan(version("1")).does("create " + test).quiet()
	r.secret(one).apply(version("1")).does("create " + test).quiet()
	r.onRouter(menu, "password", one)
	r.state(test, map[string]any{"password": nil, "password_wo": nil, "password_wo_version": 1})
	r.secret(one).plan(version("1")).does().quiet() // The refresh has read it from the router.
	r.nowhere()

	// Another secret with the same version is not sent, also with a change of something else.
	r.secret(two).plan(version("1")).does().quiet()
	r.secret(two).apply(config("password_wo = var.secret\n  password_wo_version = 1\n  comment = \"b\"")).does("update " + test).quiet()
	r.onRouter(menu, "password", one)

	// Nobody sees a change on the router, and another version sends the secret.
	r.f.drift(menu, map[string]expected{"name": {value: "a"}}, MikrotikItem{"password": three})
	r.secret(one).plan(version("1")).does("update "+test).changes(test, planned{"comment": {"b", nil}})
	r.secret(two).plan(version("2")).does("update "+test).quiet().includes(test, planned{"password_wo_version": {1, 2}, "password": {}})
	r.secret(two).apply(version("2")).does("update " + test).quiet()
	r.onRouter(menu, "password", two)
	r.refresh(version("2"))
	r.state(test, map[string]any{"password": nil, "password_wo_version": 2})
	r.nowhere()

	// RouterOS refuses the secret and repeats it. The next plan sends it again.
	r.f.refuses["password="+three] = "invalid value " + three + " for argument password"
	r.secret(three).applyFails(version("3")).errors().refuses(test, "invalid value (sensitive) for argument password")
	r.onRouter(menu, "password", two)
	r.state(test, map[string]any{"password": nil, "password_wo_version": 0})
	r.secret(two).plan(version("2")).does("update "+test).quiet().includes(test, planned{"password_wo_version": {0, 2}})
	delete(r.f.refuses, "password="+three)
	r.secret(three).apply(version("3")).does("update " + test).quiet()
	r.onRouter(menu, "password", three)
	r.nowhere()

	// A new item gets the secret without another version.
	r.taint(test)
	r.secret(one).apply(version("3")).does("delete "+test, "create "+test).quiet()
	r.onRouter(menu, "password", one)

	// Without the lines the secret is cleared, and the plan warns.
	gone := []string{"password of routeros_ppp_secret is cleared on the router", "put password_wo and password_wo_version back"}
	r.secret(one).plan(config("")).does("update "+test).warns(test, gone...).changes(test, planned{"password_wo_version": {3, nil}})
	r.secret(one).plan(config("lifecycle { ignore_changes = [password_wo_version] }")).does().quiet()
	r.f.refuses["password"] = "busy"
	r.secret(one).applyFails(config("")).errors().refuses(test, "busy")
	r.state(test, map[string]any{"password": nil, "password_wo_version": 0})
	r.refresh(config(""))
	r.plan(config("")).does("update "+test).warns(test, gone...).changes(test, planned{"password_wo_version": {0, nil}})
	delete(r.f.refuses, "password")
	r.secret(one).apply(config("")).does("update "+test).warns(test, gone...)
	r.onRouter(menu, "password", "")
	r.state(test, map[string]any{"password": nil, "password_wo_version": nil})
	r.secret(one).plan(config("")).does().quiet()
	r.nowhere()
}

// From password to password_wo and back. The state has the secret until the first apply with password_wo, and so has an import.
func TestWriteOnlySecretFromState(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const test, menu, old, one = "routeros_ppp_secret.test", "/ppp/secret", "Secret-of-the-state", "First-Secret-1"
	r := newWriteOnlyRun(t, writeOnlyTable, one)
	config := func(lines string) string {
		return ephemeralSecret + "resource \"routeros_ppp_secret\" \"test\" {\n  name = \"a\"\n  " + lines + "\n}\n"
	}
	twin := config("password_wo = var.secret\n  password_wo_version = 1")
	r.secret(one)
	r.apply(config("password = \"" + old + "\"")).does("create " + test).quiet()
	r.secret(old).plan(twin).does("update "+test).quiet().changes(test, planned{"password": {old, nil}, "password_wo_version": {nil, 1}})

	r.secret(one)

	// After a change that failed nobody knows which one the router has, and the state has neither.
	r.f.refuses["password="+one] = "busy"
	r.applyFails(twin).errors().refuses(test, "busy")
	r.state(test, map[string]any{"password": nil, "password_wo_version": 0})
	delete(r.f.refuses, "password="+one)

	r.apply(twin).does("update " + test).quiet()
	r.onRouter(menu, "password", one)
	r.state(test, map[string]any{"password": nil, "password_wo_version": 1})
	r.plan(twin).does().quiet()

	r.apply(config("password = \"" + old + "\"")).does("update " + test).quiet()
	r.onRouter(menu, "password", old)
	r.state(test, map[string]any{"password": old, "password_wo_version": nil})

	// An import has the secret of the router.
	r.stateRm(test)
	r.imports(config(""), test, "name=a")
	r.state(test, map[string]any{"password": old, "password_wo_version": nil})
	r.plan(twin).does("update " + test).omits("is cleared")
	r.apply(twin).does("update " + test).omits("is cleared")
	r.onRouter(menu, "password", one)
	r.state(test, map[string]any{"password": nil, "password_wo_version": 1})
	r.nowhere()
	_ = os.Remove(r.stateFile() + ".backup")
	if found := foundIn(t, filepath.Dir(r.stateFile()), old); len(found) != 0 {
		for _, name := range found { // The plans from before the apply have it, and the configuration of the first one.
			if !strings.HasPrefix(name, "plan") && !strings.HasPrefix(name, "terraform.tfstate.") {
				t.Errorf("the secret of the state is still in %s", name)
			}
		}
	}
}

// What a configuration cannot have, and a value that is not known before the apply.
func TestWriteOnlySecretValues(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const test, menu, one = "routeros_ppp_secret.test", "/ppp/secret", "First-Secret-1"
	r := newWriteOnlyRun(t, writeOnlyTable, one)
	config := func(lines string) string {
		return ephemeralSecret + "resource \"terraform_data\" \"later\" {\n  input = \"x\"\n}\nresource \"routeros_ppp_secret\" \"test\" {\n  name = \"a\"\n  " + lines + "\n}\n"
	}
	r.secret(one)
	for lines, want := range map[string]string{
		"password_wo = var.secret":                                                "password_wo_version",
		"password_wo_version = 1":                                                 "password_wo",
		"password_wo = var.secret\n  password_wo_version = 0":                     "at least (1)",
		"password_wo = \"\"\n  password_wo_version = 1":                           "password_wo is empty",
		"password_wo = var.secret\n  password_wo_version = 1\n  password = \"b\"": "conflicts with password",
		"password_wo = \"*****\"\n  password_wo_version = 1":                      "which RouterOS shows in place of a secret",
	} {
		r.planFails(config(lines)).errors().refuses(test, want)
	}
	// Only the apply knows that nothing is there, or that it is empty.
	for value, want := range map[string]string{"terraform_data.later.output == \"x\" ? null : \"a\"": "must be specified", "trimprefix(terraform_data.later.output, \"x\")": "is empty"} {
		lines := "password_wo = " + value + "\n  password_wo_version = 1"
		r.plan(config(lines)).does("create "+test, "create terraform_data.later")
		r.applyFails(config(lines)).errors().refuses(test, want)
		if got := len(r.f.menus[menu]); got != 0 {
			t.Errorf("the router has %d items", got)
		}
		r.stateRm("terraform_data.later")
	}
	r.apply(config("password_wo = \"${terraform_data.later.output}-${var.secret}\"\n  password_wo_version = length(terraform_data.later.output)"))
	r.onRouter(menu, "password", "x-"+one)
	r.state(test, map[string]any{"password": nil, "password_wo_version": 1})
	r.nowhere()
}

// Secrets of other kinds work the same way: one that has to be there, one whose removal is refused, and one that a plan
// hides, in resources by hand and generated ones.
func TestWriteOnlySecretKinds(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const one, two = "First-Secret-1", "Second-Secret-2"
	r := newWriteOnlyRun(t, map[string][]string{"routeros_ip_socks_users": {"password"}, "routeros_system_user": {"password"},
		"routeros_interface_gre": {"ipsec_secret"}}, one, two)
	twin := func(name, version string) string {
		return name + "_wo = var.secret\n  " + name + "_wo_version = " + version
	}
	for _, tt := range []struct{ resource, menu, secret, field, lines string }{
		{"routeros_ip_socks_users", "/ip/socks/users", "password", "password", "name = \"a\""},
		{"routeros_system_user", "/user", "password", "password", "name = \"a\"\n  group = \"read\""},
		{"routeros_interface_gre", "/interface/gre", "ipsec_secret", "ipsec-secret", "name = \"a\"\n  remote_address = \"192.0.2.1\"\n  allow_fast_path = false"},
	} {
		test := tt.resource + ".test"
		config := func(more string) string {
			return ephemeralSecret + "resource \"" + tt.resource + "\" \"test\" {\n  " + tt.lines + "\n  " + more + "\n}\n"
		}
		r.secret(one).apply(config(twin(tt.secret, "1"))).does("create " + test)
		r.onRouter(tt.menu, tt.field, one)
		r.secret(two).plan(config(twin(tt.secret, "1"))).does().quiet()
		r.secret(two).apply(config(twin(tt.secret, "1") + "\n  disabled = true")).does("update " + test)
		r.onRouter(tt.menu, tt.field, one)
		r.secret(two).apply(config(twin(tt.secret, "2") + "\n  disabled = true")).does("update " + test)
		r.onRouter(tt.menu, tt.field, two)
		r.state(test, map[string]any{tt.secret: nil, tt.secret + "_wo_version": 2})
		switch tt.resource {
		case "routeros_ip_socks_users":
			r.secret(one).planFails(config("")).errors().refuses(test, "one of `password,password_wo` must be specified")
		case "routeros_system_user":
			r.secret(one).planFails(config("disabled = true")).errors().refuses(test, "password cannot be removed from the configuration",
				"the lines of password_wo and password_wo_version back into the resource")
		case "routeros_interface_gre":
			// One warning, and not two about the same thing.
			r.secret(one).plan(config("disabled = true")).does("update "+test).warns(test, "To keep it encrypted")
			r.secret(one).apply(config("disabled = true")).does("update " + test).about(test)
			r.onRouter(tt.menu, tt.field, "")
			r.secret(one).plan(config("disabled = true")).does().quiet()
		}
		r.secret(one).apply(ephemeralSecret)
	}
	r.nowhere()
}

// envOlderTerraform says that the terraform in PATH is a Terraform or an OpenTofu older than 1.11 (terraform_versions.yml).
const envOlderTerraform = "ROS_TEST_OLDER_TERRAFORM"

// A real Terraform or OpenTofu that is older than 1.11: a twin is an error that says why, before anything is sent or saved, and
// a configuration without one works as before.
func TestOlderTerraform(t *testing.T) {
	if os.Getenv(envOlderTerraform) == "" {
		t.Skip("needs a Terraform older than 1.11 in PATH, and " + envOlderTerraform + "=1")
	}
	if !testInFakeProcess(t) {
		return
	}
	const test, menu, secret = "routeros_ppp_secret.test", "/ppp/secret", "First-Secret-1"
	r := startWriteOnlyRun(t, writeOnlyTable, secret)
	version, _, err := r.exec.Version(t.Context(), true)
	if r.works(err); !version.LessThan(tfversion.Version1_11_0) {
		t.Fatalf("this is %s", version)
	}
	config := func(lines string) string {
		return "resource \"routeros_ppp_secret\" \"test\" {\n  name = \"a\"\n  " + lines + "\n}\n"
	}
	twin := "variable \"secret\" {\n  type      = string\n  sensitive = true\n}\n" + config("password_wo = var.secret\n  password_wo_version = 1")
	refused := func() {
		t.Helper()
		r.secret(secret)
		defer func() { r.works(os.Remove(filepath.Join(r.exec.WorkingDir(), secretFile))) }() // A plan has the value of a variable.
		for _, failed := range []terraformResult{r.planFails(twin), r.applyFails(twin)} {
			failed.errors().refuses(test, "1.11")
		}
	}
	refused()
	if len(r.f.menus[menu]) != 0 {
		t.Errorf("the router has %v", r.f.menus[menu])
	}
	r.apply(config("password = \"old\"\n  comment = \"b\"")).does("create " + test).quiet()
	r.onRouter(menu, "password", "old")
	refused()
	r.onRouter(menu, "password", "old")
	r.plan(config("password = \"old\"\n  comment = \"b\"")).does().quiet()
	r.updates(config("password = \"other\""), test, planned{"password": {"old", "other"}, "comment": {"b", nil}})
	r.onRouter(menu, "password", "other")
	r.onRouter(menu, "comment", "")
	r.apply("").does("delete " + test)
	r.nowhere()
}

// Terraform up to 1.10 knows no write-only attribute, and would save the value. It gets an error for it, and no other change.
func TestWriteOnlySecretOldTerraform(t *testing.T) {
	s := NewProviderServer().(*leftOutServer)
	w := s.writeOnly["routeros_ppp_secret"]
	for name, tt := range map[string]struct {
		values map[string]cty.Value
		allows bool
		want   string
	}{
		"without":     {map[string]cty.Value{"password": cty.StringVal("a")}, false, ""},
		"with":        {map[string]cty.Value{"password_wo": cty.StringVal("a"), "password_wo_version": cty.NumberIntVal(1)}, false, "Terraform 1.11 and later"},
		"with, newer": {map[string]cty.Value{"password_wo": cty.StringVal("a"), "password_wo_version": cty.NumberIntVal(1)}, true, ""},
	} {
		object := map[string]cty.Value{}
		for attr, typ := range w.stateType.AttributeTypes() {
			object[attr] = cty.NullVal(typ)
		}
		object["name"] = cty.StringVal("a")
		b, err := msgpack.Marshal(withValues(cty.ObjectVal(object), tt.values), w.stateType)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := s.ValidateResourceTypeConfig(t.Context(), &tfprotov5.ValidateResourceTypeConfigRequest{TypeName: "routeros_ppp_secret",
			Config:             &tfprotov5.DynamicValue{MsgPack: b},
			ClientCapabilities: &tfprotov5.ValidateResourceTypeConfigClientCapabilities{WriteOnlyAttributesAllowed: tt.allows}})
		if err != nil {
			t.Fatal(err)
		}
		said := ""
		for _, d := range resp.Diagnostics {
			said += d.Summary + " " + d.Detail
		}
		if (said == "") != (tt.want == "") || !strings.Contains(said, tt.want) {
			t.Errorf("%s: says %q, want %q", name, said, tt.want)
		}
	}
}

// The schemas with the twins are valid, a second server of the same provider has the same ones, and the provider itself
// has none, and the client of the last server.
func TestWriteOnlySchemas(t *testing.T) {
	p := Provider()
	p.ConfigureContextFunc = func(context.Context, *schema.ResourceData) (any, diag.Diagnostics) { return "client", nil }
	first, second := providerServer(p).(*leftOutServer), serverWith(p, writeOnlyTable).(*leftOutServer)
	for _, s := range []*leftOutServer{first, second} {
		if err := s.provider.InternalValidate(); err != nil {
			t.Error(err)
		}
	}
	for resource, w := range first.writeOnly {
		if !w.stateType.Equals(second.writeOnly[resource].stateType) {
			t.Errorf("%s has other attributes the second time", resource)
		}
		for _, name := range w.secrets {
			if s := p.ResourcesMap[resource].Schema[name]; s == nil || !s.Sensitive {
				t.Errorf("%s.%s is no secret", resource, name)
			}
			for _, attr := range []string{name + writeOnlySuffix, name + writeOnlyVersionSuffix} {
				if first.resources[resource].schema[attr] != nil || p.ResourcesMap[resource].Schema[attr] != nil || !w.stateType.HasAttribute(attr) {
					t.Errorf("%s.%s", resource, attr)
				}
			}
		}
	}
	if s := p.ResourcesMap["routeros_ip_socks_users"].Schema["password"]; !s.Required || s.ExactlyOneOf != nil {
		t.Error("the provider itself was changed")
	}
	if diags := first.provider.Configure(t.Context(), terraform.NewResourceConfigRaw(nil)); diags.HasError() || p.Meta() != "client" || first.provider.Meta() != "client" {
		t.Errorf("the client is %v, %v", p.Meta(), diags)
	}
}

// With ignore_changes for the version, the apply does what the plan has shown: nothing with the secret.
func TestWriteOnlySecretIgnored(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const test, menu, one, two = "routeros_ppp_secret.test", "/ppp/secret", "First-Secret-1", "Second-Secret-2"
	r := newWriteOnlyRun(t, writeOnlyTable, one, two)
	config := func(ignored, lines string) string {
		return ephemeralSecret + "resource \"routeros_ppp_secret\" \"test\" {\n  name = \"a\"\n  " + lines + "\n  lifecycle { ignore_changes = [" + ignored + "] }\n}\n"
	}
	twin := func(version string) string { return "password_wo = var.secret\n  password_wo_version = " + version }
	const version = "password_wo_version"
	same := map[string]any{"password": nil, "password_wo_version": 1}
	r.secret(one).apply(config(version, twin("1"))).does("create " + test)
	for i, lines := range []string{"", twin("2")} {
		comment := fmt.Sprintf("\n  comment = \"c%d\"", i)
		r.secret(two).plan(config(version, lines+comment)).does("update " + test).omits("cleared").quiet()
		r.apply(config(version, lines+comment)).does("update " + test).quiet()
		r.onRouter(menu, "password", one)
		r.state(test, same)
	}
	// The version shows that the secret goes, whatever is ignored of the secret itself.
	for _, ignored := range []string{"password_wo", "password", "password, password_wo"} {
		r.secret(one).apply(config(ignored, twin("1")))
		r.secret(two).plan(config(ignored, twin("2"))).does("update " + test).quiet()
		r.apply(config(ignored, twin("2"))).does("update " + test).quiet()
		r.onRouter(menu, "password", two)
		r.state(test, map[string]any{"password": nil, "password_wo_version": 2})
		r.plan(config(ignored, twin("2"))).does().quiet()
	}
	// The secret itself next to a version that is ignored stays in the state, and is sent once.
	r.secret(one).apply(config("", twin("1")))
	r.apply(config(version, "password = \"in-the-state\"")).does("update " + test)
	r.onRouter(menu, "password", "in-the-state")
	r.plan(config(version, "password = \"in-the-state\"")).does().quiet()
	// And from there to the twin again, with the old secret ignored.
	r.plan(config("password", twin("3"))).does("update " + test).quiet()
	r.nowhere()
	r.apply(config("password", twin("3"))).does("update " + test).quiet()
	r.onRouter(menu, "password", one)
	r.nowhere()
}

// The first apply with a twin, and ignore_changes for its version: Terraform has the version of the state in the plan, and the
// state has none. The plan is refused, and says what to do.
func TestWriteOnlySecretVersionIgnoredFirst(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const test, menu, one, old = "routeros_ppp_secret.test", "/ppp/secret", "First-Secret-1", "in-the-state"
	r := newWriteOnlyRun(t, writeOnlyTable, one)
	config := func(ignored, lines string) string {
		return ephemeralSecret + "resource \"routeros_ppp_secret\" \"test\" {\n  name = \"a\"\n  " + lines + "\n  lifecycle { ignore_changes = [" + ignored + "] }\n}\n"
	}
	const twin = "password_wo = var.secret\n  password_wo_version = 1"
	refused := func(config string) {
		t.Helper()
		r.planFails(config).errors().refuses(test, "password_wo needs password_wo_version in the state", "out of ignore_changes for the first apply")
		r.applyFails(config).errors().refuses(test, "password_wo needs password_wo_version in the state")
		r.nowhere()
	}
	r.secret(one)
	for _, lines := range []string{"", "password = \"" + old + "\""} {
		r.apply(config("", lines)).does("create " + test)
		refused(config("password_wo_version", twin))
		r.onRouter(menu, "password", strings.Trim(strings.TrimPrefix(lines, "password = "), `"`))
		r.apply(config("", twin)).does("update " + test).quiet()
		r.onRouter(menu, "password", one)
		r.plan(config("password_wo_version", twin)).does().quiet()
		r.state(test, map[string]any{"password": nil, "password_wo_version": 1})
		r.apply(ephemeralSecret)
	}
	r.f.menus[menu] = []MikrotikItem{{".id": "*7", "name": "a", "password": old}}
	refused("import {\n  to = " + test + "\n  id = \"*7\"\n}\n" + config("password_wo_version", twin))
	r.apply("import {\n  to = " + test + "\n  id = \"*7\"\n}\n" + config("", twin))
	r.onRouter(menu, "password", one)
	r.state(test, map[string]any{"password": nil, "password_wo_version": 1})

	// The secret itself cannot be the text that stands for one, where the state has a twin or not.
	r.planFails(config("", "password = \""+writeOnlyPlaceholder+"\"")).errors().refuses(test, "in place of a secret it does not know")
	r.nowhere()
}

// With ignore_changes for both, a plan has neither the twin nor its version, and looks like the removal of the old secret. The
// apply sees the twin, and refuses before it sends anything.
func TestWriteOnlySecretBothIgnored(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const test, menu, one, old = "routeros_ppp_secret.test", "/ppp/secret", "First-Secret-1", "in-the-state"
	r := newWriteOnlyRun(t, writeOnlyTable, one)
	config := func(ignored, lines string) string {
		return ephemeralSecret + "resource \"routeros_ppp_secret\" \"test\" {\n  name = \"a\"\n  " + lines + "\n  lifecycle { ignore_changes = [" + ignored + "] }\n}\n"
	}
	const twin, both, block = "password_wo = var.secret\n  password_wo_version = 1", "password_wo, password_wo_version", "import {\n  to = " + test + "\n  id = \"*7\"\n}\n"
	was := map[string]any{"password": old, "comment": "b", "password_wo_version": nil}
	r.secret(one).apply(config("", "comment = \"b\"\n  password = \""+old+"\"")).does("create " + test)
	r.f.broken = func(method, path string, _ MikrotikItem) bool {
		if method != http.MethodGet {
			t.Errorf("sent %s %s", method, path)
		}
		return false
	}
	for range 2 { // The plan shows the same again: the record of the lines stays, too.
		r.plan(config(both, twin)).does("update "+test).changes(test, planned{"password": {old, nil}, "comment": {"b", nil}})
		r.applyFails(config(both, twin)).errors().refuses(test, "password_wo would not be sent", "Take password_wo and password_wo_version out of ignore_changes")
		r.state(test, was)
	}
	r.f.broken = nil
	r.onRouter(menu, "password", old)
	r.onRouter(menu, "comment", "b")
	r.apply(config("", twin)).does("update " + test).quiet()
	r.onRouter(menu, "password", one)
	r.onRouter(menu, "comment", "")
	r.plan(config(both, twin)).does().quiet()
	r.apply(ephemeralSecret)

	// An item that an import block brings in, and one without a secret, which loses nothing.
	r.f.menus[menu] = []MikrotikItem{{".id": "*7", "name": "a", "password": old}}
	r.applyFails(block+config(both, twin)).errors().refuses(test, "password_wo would not be sent")
	r.onRouter(menu, "password", old)
	r.apply(config("", twin))
	r.onRouter(menu, "password", one)
	r.apply(ephemeralSecret)
	r.apply(config("", "")).does("create " + test)
	r.apply(config(both, twin+"\n  comment = \"b\"")).does("update " + test).quiet()
	r.onRouter(menu, "password", "")
	r.onRouter(menu, "comment", "b")
	r.nowhere()
}

// The router took the secret, and its answer was lost. The next plan sends whatever it has then, also the old version.
func TestWriteOnlySecretAnswerLost(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const test, menu, one, two = "routeros_ppp_secret.test", "/ppp/secret", "First-Secret-1", "Second-Secret-2"
	r := newWriteOnlyRun(t, writeOnlyTable, one, two)
	config := func(lines string) string {
		return ephemeralSecret + "resource \"routeros_ppp_secret\" \"test\" {\n  name = \"a\"\n  " + lines + "\n}\n"
	}
	twin := func(version string) string {
		return config("password_wo = var.secret\n  password_wo_version = " + version)
	}
	lost := func(config string) {
		t.Helper()
		r.f.broken = func(method, path string, item MikrotikItem) bool {
			if v, ok := item["password"]; ok {
				r.f.menus[menu][0]["password"] = v
				r.f.refuses["password"], r.f.refuses["password="+v] = "the answer was lost", "the answer was lost"
			}
			return false
		}
		r.applyFails(config).errors().refuses(test, "the answer was lost")
		r.f.broken = nil
		clear(r.f.refuses)
		r.state(test, map[string]any{"password": nil, "password_wo_version": 0})
		r.nowhere()
	}
	r.secret(one).apply(twin("1"))
	r.secret(two)
	lost(twin("2"))
	r.onRouter(menu, "password", two)
	r.secret(one).plan(twin("1")).does("update "+test).quiet().changes(test, planned{"password_wo_version": {0, 1}})
	r.apply(twin("1")).does("update " + test).quiet()
	r.onRouter(menu, "password", one)

	// From the twin to the secret itself, and back: the state has none of both after a change that failed.
	lost(config("password = \"in-the-state\""))
	r.apply(twin("1")).does("update " + test)
	r.onRouter(menu, "password", one)

	// An item that had no secret, and its first one: removing the lines clears it.
	r.apply(config(""))
	r.plan(config("")).does().quiet()
	lost(twin("1"))
	r.onRouter(menu, "password", one)
	r.plan(config("")).does("update "+test).warns(test, "password of routeros_ppp_secret is cleared on the router")
	r.apply(config("")).does("update " + test)
	r.onRouter(menu, "password", "")
	r.plan(config("")).does().quiet()
	r.nowhere()
}

// A user without a password, whose first one failed next to something else: nobody knows whether the router has it, so the removal
// is refused as for any password, and the error says the way out. That way changes nothing on the router.
func TestWriteOnlySecretFirstOneFailed(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const test, menu, one = "routeros_system_user.test", "/user", "First-Secret-1"
	r := newWriteOnlyRun(t, writeOnlyTable, one)
	config := func(lines string) string {
		return ephemeralSecret + "resource \"routeros_system_user\" \"test\" {\n  name = \"a\"\n  group = \"read\"\n  " + lines + "\n}\n"
	}
	r.secret(one).apply(config("")).does("create " + test)
	r.f.refuses["address=192.0.2.0/24"] = "invalid value"
	r.applyFails(config("address = [\"192.0.2.0/24\"]\n  password_wo = var.secret\n  password_wo_version = 1")).errors().refuses(test, "invalid value")
	clear(r.f.refuses)
	r.state(test, map[string]any{"password": nil, "password_wo_version": 0})
	r.planFails(config("")).errors().refuses(test, "password cannot be removed from the configuration", "An apply with password_wo has failed before",
		"take the resource out of the state (terraform state rm) and import it again")
	id := r.resource(test).AttributeValues["id"].(string)
	r.stateRm(test)
	r.f.broken = func(method, path string, _ MikrotikItem) bool {
		if method != "GET" && path == menu {
			t.Errorf("%s %s after the failed apply", method, path)
		}
		return false
	}
	r.imports(config(""), test, id)
	r.plan(config("")).does().quiet()
	r.f.broken = nil
	r.nowhere()
}

// Each check for a secret sees that the router has the one of a twin, also where nothing sends it again.
func TestWriteOnlySecretIsThere(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const one, two = "First-Secret-1", "Second-Secret-2"
	key := strings.Repeat("A", 42) + "E="
	r := newWriteOnlyRun(t, map[string][]string{"routeros_tool_sms": {"secret"}, "routeros_interface_gre": {"ipsec_secret"}, "routeros_interface_wireguard": {"private_key"},
		"routeros_interface_wireguard_peer": {"preshared_key", "private_key"}, "routeros_system_user": {"password"}, "routeros_interface_pppoe_client": {"password"}}, one, two, key)
	config := func(resource, lines string) string {
		return ephemeralSecret + "resource \"" + resource + "\" \"test\" {\n  " + lines + "\n}\n"
	}
	twin := func(name, version string) string {
		return "\n  " + name + "_wo = var.secret\n  " + name + "_wo_version = " + version
	}
	r.secret(one)

	// RouterOS hides the secret from the login, and the router receives messages.
	sms, test := "receive_enabled = true"+twin("secret", "1"), "routeros_tool_sms.test"
	r.f.settings["/tool/sms"], r.f.menus["/tool/sms"] = true, []MikrotikItem{{}}
	r.apply(config("routeros_tool_sms", sms)).does("create " + test)
	r.f.menus["/tool/sms"][0]["secret"] = hiddenSecret
	r.plan(config("routeros_tool_sms", sms)).does().quiet()
	r.apply(config("routeros_tool_sms", sms+"\n  channel = 2")).does("update " + test).quiet()
	r.onRouter("/tool/sms", "secret", hiddenSecret) // It was not sent.
	r.planFails(config("routeros_tool_sms", "receive_enabled = true")).errors()
	r.stateRm(test)

	// The plan refuses the fast path, and not only the apply.
	tunnel := "name = \"a\"\n  remote_address = \"192.0.2.1\"\n  allow_fast_path = "
	test = "routeros_interface_gre.test"
	r.apply(config("routeros_interface_gre", tunnel+"false"+twin("ipsec_secret", "1"))).does("create " + test)
	r.planFails(config("routeros_interface_gre", tunnel+"true"+twin("ipsec_secret", "1"))).errors().refuses(test, "allow_fast_path cannot be true together with ipsec_secret")
	r.stateRm(test)

	// The SDK keeps the key as it was before its StateFunc, and one of the two keys of a peer has to be there.
	r.secret(key)
	for resource, lines := range map[string]string{"routeros_interface_wireguard": "name = \"a\"", "routeros_interface_wireguard_peer": "interface = \"a\"\n  allowed_address = [\"192.0.2.0/24\"]"} {
		test = resource + ".test"
		menu := map[string]string{"routeros_interface_wireguard": "/interface/wireguard", "routeros_interface_wireguard_peer": "/interface/wireguard/peers"}[resource]
		r.apply(config(resource, lines+twin("private_key", "1"))).does("create " + test)
		r.onRouter(menu, "private-key", key)
		r.plan(config(resource, lines+twin("private_key", "1"))).does().quiet()
		r.nowhere()
		sent := false
		r.f.broken = func(_, _ string, item MikrotikItem) bool {
			_, has := item["private-key"]
			sent = sent || has
			return false
		}
		r.apply(config(resource, lines+twin("private_key", "1")+"\n  comment = \"b\"")).does("update " + test).quiet()
		r.f.broken = nil
		if sent {
			t.Errorf("%s: the key was sent again", resource)
		}
		r.stateRm(test)
	}
	r.planFails(config("routeros_interface_wireguard_peer", "interface = \"a\"\n  allowed_address = [\"192.0.2.0/24\"]")).errors().
		refuses("routeros_interface_wireguard_peer.test", "one of `private_key,private_key_wo,public_key` must be specified")

	// The lines go after a change of something else: a user without a password is refused, and a client has a default.
	r.secret(one)
	test = "routeros_system_user.test"
	user := "name = \"a\"\n  group = \"read\""
	r.apply(config("routeros_system_user", user+twin("password", "1"))).does("create " + test)
	r.apply(config("routeros_system_user", user+twin("password", "1")+"\n  comment = \"b\"")).does("update " + test)
	refused := r.planFails(config("routeros_system_user", user+"\n  comment = \"b\"")).errors().refuses(test, "password cannot be removed from the configuration")
	if strings.Contains(refused.said[0].Detail, "has failed before") {
		t.Errorf("no apply has failed: %s", refused.said[0].Detail)
	}
	r.stateRm(test)

	test = "routeros_interface_pppoe_client.test"
	client := "name = \"a\"\n  interface = [\"ether1\"]\n  user = \"a\""
	r.apply(config("routeros_interface_pppoe_client", client+twin("password", "1"))).does("create " + test)
	r.plan(config("routeros_interface_pppoe_client", client+twin("password", "1"))).does().quiet()
	r.apply(config("routeros_interface_pppoe_client", client+twin("password", "1")+"\n  comment = \"b\"")).does("update " + test).quiet()
	r.onRouter("/interface/pppoe-client", "password", one)
	r.apply(config("routeros_interface_pppoe_client", client+"\n  comment = \"b\"")).does("update "+test).warns(test, "password of routeros_interface_pppoe_client is cleared")
	r.onRouter("/interface/pppoe-client", "password", "")
	r.plan(config("routeros_interface_pppoe_client", client+"\n  comment = \"b\"")).does().quiet()
	r.nowhere()
}

// The functions of a resource see that the router has a secret, in each call, and the serializer does not send it.
func TestWriteOnlyPlaceholderIsSeen(t *testing.T) {
	seen := map[string]string{}
	resSchema := map[string]*schema.Schema{MetaResourcePath: PropResourcePath("/test"), MetaId: PropId(Id), KeyComment: PropCommentRw,
		"key": {Type: schema.TypeString, Optional: true, Sensitive: true}}
	p := &schema.Provider{ResourcesMap: map[string]*schema.Resource{"routeros_test": {
		Schema:        resSchema,
		CreateContext: func(_ context.Context, d *schema.ResourceData, _ any) diag.Diagnostics { d.SetId("*1"); return nil },
		DeleteContext: func(context.Context, *schema.ResourceData, any) diag.Diagnostics { return nil },
		ReadContext: func(_ context.Context, d *schema.ResourceData, _ any) diag.Diagnostics {
			seen["read"] = d.Get("key").(string)
			return nil
		},
		UpdateContext: func(_ context.Context, d *schema.ResourceData, _ any) diag.Diagnostics {
			seen["update"] = d.Get("key").(string)
			item, _ := TerraformResourceDataToMikrotik(resSchema, d)
			if _, ok := item["key"]; ok || item["comment"] != "b" {
				t.Errorf("the update sends %v", item)
			}
			return nil
		},
		CustomizeDiff: func(_ context.Context, d *schema.ResourceDiff, _ any) error {
			seen["plan"] = d.Get("key").(string)
			return nil
		},
	}}}
	w := newWriteOnlyServer(t, serverWith(p, map[string][]string{"routeros_test": {"key"}}).(*leftOutServer), nil, "routeros_test")
	values := map[string]cty.Value{"key_wo": cty.StringVal("First-Secret-1"), "key_wo_version": cty.NumberIntVal(1)}
	if err := w.apply(w.config(values)); err != "" {
		t.Fatal(err)
	}
	clear(seen)
	w.refresh()
	values["comment"] = cty.StringVal("b")
	if err := w.apply(w.config(values)); err != "" {
		t.Fatal(err)
	}
	for _, call := range []string{"read", "plan", "update"} {
		if seen[call] != writeOnlyPlaceholder {
			t.Errorf("%s: the key is %q", call, seen[call])
		}
	}
}

// A function of a resource can put the placeholder into a request without the serializer.
func TestWriteOnlyPlaceholderIsNotSent(t *testing.T) {
	sent := ""
	router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		sent = string(b)
		_, _ = w.Write([]byte("{}"))
	}))
	defer router.Close()
	c := &RestClient{ctx: t.Context(), HostURL: router.URL, Transport: TransportREST, Client: router.Client()}
	item := MikrotikItem{"name": "a", "password": writeOnlyPlaceholder}
	if err := c.SendRequest(crudUpdate, &URL{Path: "/ppp/secret"}, item, &MikrotikItem{}); err != nil || sent != `{"name":"a"}` || len(item) != 2 {
		t.Errorf("sent %s, the item is %v, error %v", sent, item, err)
	}
}

// With ignore_changes for the secret itself, Terraform has the old one in the configuration next to the twin.
func TestWriteOnlySecretNextToTheOldOne(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	server, f := writeOnlyTestServer(t, allWriteOnly)
	w := newWriteOnlyServer(t, server, f, "routeros_ppp_secret")
	w.secrets = []string{"First-Secret-1"}
	values := map[string]cty.Value{"name": cty.StringVal("a"), "password": cty.StringVal("in-the-state")}
	if err := w.apply(w.config(values)); err != "" {
		t.Fatal(err)
	}
	values["password"], values["password_wo"], values["password_wo_version"] = cty.NullVal(cty.String), cty.StringVal(w.secrets[0]), cty.NumberIntVal(1)
	if err := w.apply(w.config(values), "password"); err != "" {
		t.Fatal(err)
	}
	if got := f.menus["/ppp/secret"][0]["password"]; got != w.secrets[0] || !w.state.GetAttr("password").IsNull() {
		t.Errorf("the router has %q, and the state %#v", got, w.state.GetAttr("password"))
	}
}

// A login that RouterOS makes out of a secret, and shows in another attribute, is not in the state either.
func TestWriteOnlySecretCopies(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	server, f := writeOnlyTestServer(t, allWriteOnly)
	w := newWriteOnlyServer(t, server, f, "routeros_app")
	w.secrets = []string{"First-Secret-1"}
	if err := w.apply(w.config(map[string]cty.Value{"yaml_wo": cty.StringVal("a: First-Secret-1"), "yaml_wo_version": cty.NumberIntVal(1)})); err != "" {
		t.Fatal(err)
	}
	f.menus["/app"][0]["default-credentials"] = "admin:First-Secret-1"
	w.refresh()
	if v := w.state.GetAttr("default_credentials"); !v.IsNull() {
		t.Errorf("the state has %#v", v)
	}
	// Without a twin it is there.
	w = newWriteOnlyServer(t, server, f, "routeros_app")
	w.state = withValues(cty.ObjectVal(nullAttributes(w.ty)), map[string]cty.Value{"id": cty.StringVal("*1"), "yaml": cty.StringVal("a")})
	w.refresh()
	if v := w.state.GetAttr("default_credentials"); v.IsNull() {
		t.Error("the state has no default_credentials")
	}
}

// A twin has the checks of its secret, and the rules of other attributes know it.
func TestWriteOnlyTwin(t *testing.T) {
	refuse := func(v any, name string) ([]string, []error) {
		if v == "bad" {
			return nil, []error{errors.New(name + " is bad")}
		}
		return nil, nil
	}
	for name, secret := range map[string]schema.Schema{
		"ValidateFunc":     {ValidateFunc: refuse},
		"ValidateDiagFunc": {ValidateDiagFunc: validation.ToDiagFunc(refuse)},
	} {
		secret.Type, secret.Optional, secret.Sensitive, secret.ConflictsWith = schema.TypeString, true, true, []string{"other"}
		_, twin, _ := writeOnlyTwin("key", secret)
		check := twin.ValidateDiagFunc
		if check == nil {
			check = validation.ToDiagFunc(twin.ValidateFunc)
		}
		for value, refused := range map[string]bool{"good": false, "bad": true, "": true, writeOnlyPlaceholder: true} {
			if got := check(value, cty.GetAttrPath("key_wo")); got.HasError() != refused {
				t.Errorf("%s: %q: %v", name, value, got)
			}
		}
		if !slices.Equal(twin.ConflictsWith, []string{"other", "key"}) || !twin.Sensitive || !twin.WriteOnly {
			t.Errorf("%s: %#v", name, twin)
		}
	}
	rules := orTwin(&schema.Schema{AtLeastOneOf: []string{"key", "a"}, ExactlyOneOf: []string{"a", "key"}, ConflictsWith: []string{"key"}, RequiredWith: []string{"a"}}, "key")
	for _, got := range [][]string{rules.AtLeastOneOf, rules.ExactlyOneOf, rules.ConflictsWith} {
		if !slices.Contains(got, "key_wo") {
			t.Errorf("a rule has %v", got)
		}
	}
	if !slices.Equal(rules.RequiredWith, []string{"a"}) {
		t.Errorf("RequiredWith has %v", rules.RequiredWith)
	}
}

// A function of a resource can have the value in its own error, in a plan and in an apply.
func TestWriteOnlySecretInOwnError(t *testing.T) {
	const secret = "First-Secret-1"
	fails := ""
	change := func(_ context.Context, d *schema.ResourceData, _ any) diag.Diagnostics {
		return diag.Errorf("%s: %s", fails, d.Get("key"))
	}
	p := &schema.Provider{ResourcesMap: map[string]*schema.Resource{"routeros_test": {
		Schema:        map[string]*schema.Schema{MetaResourcePath: PropResourcePath("/test"), MetaId: PropId(Id), "key": {Type: schema.TypeString, Optional: true, Sensitive: true}},
		CreateContext: change, UpdateContext: change, DeleteContext: change,
		ReadContext: func(context.Context, *schema.ResourceData, any) diag.Diagnostics { return nil },
		CustomizeDiff: func(_ context.Context, d *schema.ResourceDiff, _ any) error {
			if fails == "plan" {
				return fmt.Errorf("plan: %s", d.Get("key"))
			}
			return nil
		},
	}}}
	w := newWriteOnlyServer(t, serverWith(p, map[string][]string{"routeros_test": {"key"}}).(*leftOutServer), nil, "routeros_test")
	w.secrets = []string{secret}
	for _, fails = range []string{"plan", "apply"} {
		got := w.apply(w.config(map[string]cty.Value{"key_wo": cty.StringVal(secret), "key_wo_version": cty.NumberIntVal(1)}))
		if !strings.Contains(got, fails+": (sensitive)") {
			t.Errorf("the error is %q", got)
		}
	}
}
