package routeros

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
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
	r.state(test, map[string]any{"password": nil, "password_wo_version": 2})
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
	r.state(test, map[string]any{"password": nil, "password_wo_version": 3})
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

	// A change that fails leaves the state as it was.
	r.f.refuses["password="+one] = "busy"
	r.applyFails(twin).errors().refuses(test, "busy")
	r.state(test, map[string]any{"password": old, "password_wo_version": nil})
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
			r.secret(one).apply(config("disabled = true")).does("update " + test).about(test)
			r.onRouter(tt.menu, tt.field, "")
			r.secret(one).plan(config("disabled = true")).does().quiet()
		}
		r.secret(one).apply(ephemeralSecret)
	}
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
	first, second := providerServer(p).(*leftOutServer), serverWith(p, map[string][]string{"routeros_ppp_secret": {"password"}, "routeros_ip_socks_users": {"password"}}).(*leftOutServer)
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
