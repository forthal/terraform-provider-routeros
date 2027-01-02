package routeros

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
)

// The arguments that a tunnel of each menu with an ipsec_secret needs.
func tunnelArguments(path string) string {
	remote, id := "192.0.2.1", ""
	if strings.HasSuffix(path, "v6") || strings.HasSuffix(path, "gre6") {
		remote = "2001:db8::1"
	}
	if strings.Contains(path, "eoip") {
		id = "\n  tunnel_id = 7"
	}
	return fmt.Sprintf("name = \"branch\"\n  remote_address = %q%s", remote, id)
}

// A plan that takes the secret of a tunnel away because its line was removed warns, and one that does not take it away
// does not. One that is "" goes, too, and the warning says it in other words. A secret that was never configured stays.
func TestTunnelEncryptionOff(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	resources := map[string]string{}
	for name, r := range Provider().ResourcesMap {
		if path, _ := r.Schema[MetaResourcePath].Default.(string); encryptions[path].by == KeyIpsecSecret {
			resources[path] = name
		}
	}
	for _, path := range slices.Sorted(maps.Keys(resources)) {
		name := resources[path]
		t.Run(strings.ReplaceAll(path[1:], "/", "."), func(t *testing.T) {
			f := testFakeRouter(t, &lifecycleRun{path: path})
			r := Provider().ResourcesMap[name]
			_, sets := resetsOf(r.Schema)[KeyIpsecSecret]
			hidden := slices.Contains(hiddenWhenLeftOut(r.Schema), KeyIpsecSecret)
			fast := ""
			if slices.Contains(fastPathOrIpsec, path) {
				fast = "allow_fast_path = false"
			}
			config := func(lines ...string) string {
				return fmt.Sprintf("resource %q \"test\" {\n  %s\n}\n", name, strings.Join(append(lines, tunnelArguments(path), fast), "\n  "))
			}
			tf, test := newTerraformCLI(t).hiding("lifecycle-Test"), name+".test"
			const secret = `ipsec_secret = "lifecycle-Test-1"`
			tf.apply(config(secret)).does("create " + test).quiet()
			tf.plan(config(secret)).does().quiet()
			tf.plan(config(`ipsec_secret = "lifecycle-Test-2"`)).does("update "+test).quiet().
				changes(test, planned{"ipsec_secret": {"lifecycle-Test-1", "lifecycle-Test-2"}})
			if hidden && !sets {
				tf.plan(config()).does().quiet() // Nobody has measured it: it stays.
				return
			}
			warning := []string{encryptions[path].what + " branch of ", "loses its encryption: ipsec_secret was removed from this " + name, "without encryption", "put the line back"}
			for _, line := range []string{"", "ipsec_secret = null"} {
				tf.plan(config(line)).does("update "+test).warns(test, warning...)
			}
			empty := []string{encryptions[path].what + " branch of ", "loses its encryption: ipsec_secret is empty in this " + name, "without encryption", "give it a value"}
			tf.plan(config(`ipsec_secret = ""`)).does("update "+test).warns(test, empty...).omits("was removed")
			tf.apply(config(`ipsec_secret = ""`)).does("update "+test).warns(test, empty...).omits("was removed")
			tf.plan(config(`ipsec_secret = ""`)).does().quiet()
			tf.apply(config(secret)).does("update " + test).quiet()
			unknown := config("ipsec_secret = terraform_data.later.output") + "resource \"terraform_data\" \"later\" {\n  input = \"\"\n}\n"
			tf.plan(unknown).does("create terraform_data.later", "update "+test).quiet().
				changes(test, planned{"ipsec_secret": {"lifecycle-Test-1", unknownValue}})
			tf.apply(unknown).does("create terraform_data.later", "update "+test).warns(test, empty...).omits("was removed") // Terraform plans again when it knows the value.
			tf.apply(config(secret)).does("delete terraform_data.later", "update "+test).quiet()
			tf.apply(config()).does("update "+test).warns(test, warning...)
			f.mu.Lock()
			if got := f.menus[path][0]["ipsec-secret"]; got != "" {
				t.Errorf("the router has the secret %q", got)
			}
			f.menus[path][0]["ipsec-secret"] = "by-hand"
			f.mu.Unlock()
			if by := tf.plan(config()); hidden { // Of a shown one, the plan has what somebody has set by hand.
				by.does().quiet()
			}
		})
	}
}

// The warning by what the plan knows. The plan hides the removal of an attribute that is not in names.
func TestEncryptionOffWarning(t *testing.T) {
	r := providerServer(Provider()).(*leftOutServer).resources["routeros_interface_gre"]
	object := func(secret cty.Value) cty.Value {
		v := nullAttributes(r.stateType)
		v[KeyName], v[KeyIpsecSecret] = cty.StringVal("branch"), secret
		return cty.ObjectVal(v)
	}
	null, empty, text, hidden := cty.NullVal(cty.String), cty.StringVal(""), cty.StringVal("a-secret"), cty.StringVal("*****")
	shown := []string{KeyIpsecSecret}
	for name, tt := range map[string]struct {
		before, line, planned cty.Value
		names                 []string
		record                bool
		want                  string
	}{
		"removed":                         {text, null, null, shown, true, "was removed from"},
		"removed, and the plan hides it":  {text, null, null, nil, false, "was removed from"},
		"the first apply names it itself": {text, null, null, shown, false, ""},
		"asterisks":                       {hidden, null, null, shown, true, ""},
		"empty":                           {text, empty, empty, shown, true, "is empty in"},
		"empty in the first apply":        {text, empty, empty, shown, false, "is empty in"},
		"empty after asterisks":           {hidden, empty, empty, shown, true, "is empty in"},
		"stays":                           {text, null, text, nil, true, ""},
		"not known yet":                   {text, cty.UnknownVal(cty.String), cty.UnknownVal(cty.String), shown, true, ""},
		"none before":                     {null, empty, empty, shown, true, ""},
	} {
		r.names = tt.names
		got := ""
		for _, d := range r.encryptionOffWarning("routeros_interface_gre", "", object(tt.before), object(tt.line), object(tt.planned), tt.record) {
			got += d.Summary
		}
		if tt.want == "" && got != "" || !strings.Contains(got, tt.want) {
			t.Errorf("%s: %q, want %q", name, got, tt.want)
		}
	}
}

// Next to a secret, the fast path is an error in the plan and not in the apply, whichever of the two lines goes or comes.
func TestFastPathNextToIpsec(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const secret, off, on = `ipsec_secret = "lifecycle-Test-1"`, "allow_fast_path = false", "allow_fast_path = true"
	const refused = "allow_fast_path cannot be true together with ipsec_secret"
	for _, path := range fastPathOrIpsec {
		t.Run(strings.ReplaceAll(path[1:], "/", "."), func(t *testing.T) {
			f := testFakeRouter(t, &lifecycleRun{path: path})
			name := "routeros_" + strings.ReplaceAll(path[1:], "/", "_")
			config := func(lines ...string) string {
				return fmt.Sprintf("resource %q \"test\" {\n  %s\n}\n", name, strings.Join(append(lines, tunnelArguments(path)), "\n  "))
			}
			tf, test := newTerraformCLI(t).hiding("lifecycle-Test", "by-hand"), name+".test"
			tf.planFails(config(secret)).refuses(test, refused, "allow_fast_path = false") // A new tunnel has it on.
			tf.planFails(config(secret, on)).refuses(test, refused).omits("Without a line")
			tf.apply(config(secret, off)).does("create " + test)
			tf.planFails(config(secret)).refuses(test, refused, "Without a line")
			tf.planFails(config(secret, on)).refuses(test, refused)
			tf.plan(config(on)).does("update " + test).omits(refused)
			tf.plan(config()).changes(test, planned{"allow_fast_path": {false, true}, "ipsec_secret": {"lifecycle-Test-1", nil}})
			tf.apply(config()).does("update "+test).warns(test, "loses its encryption") // Both lines go.
			tf.planFails(config(secret)).refuses(test, refused)
			f.mu.Lock()
			f.menus[path][0]["allow-fast-path"] = "no"
			f.mu.Unlock()
			tf.plan(config(secret)).does("update " + test).omits(refused) // Off by hand, and never in the configuration since: it stays.

			// A secret that only the router has goes with "", as there is no line to remove. And one that is known only in
			// the apply is no error before.
			f.mu.Lock()
			f.menus[path][0]["ipsec-secret"] = "by-hand"
			f.mu.Unlock()
			tf.planFails(config(on)).refuses(test, refused, "write ipsec_secret = \"\"").omits("remove ipsec_secret")
			tf.apply(config(on, `ipsec_secret = ""`)).does("update " + test)
			later := config(on, "ipsec_secret = terraform_data.later.output") + "resource \"terraform_data\" \"later\" {\n  input = \"known-later\"\n}\n"
			tf.plan(later).does("create terraform_data.later", "update "+test).quiet().
				changes(test, planned{"ipsec_secret": {"", unknownValue}})
			tf.applyFails(later).refuses(test, refused)
		})
	}
}

// The other two, which say it in other words: a yes, and a resource without a name. One that is written off is a line, and one
// that somebody turned off by hand has nothing to lose.
func TestOtherEncryptionOff(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	for _, tt := range []struct {
		name, path, arguments, on, off, field string
		warning                               []string
	}{
		{"routeros_interface_l2tp_client", "/interface/l2tp-client", "name = \"branch\"\n  connect_to = \"192.0.2.1\"\n  user = \"u\"", "use_ipsec = true", "use_ipsec = false", "use-ipsec",
			[]string{"The L2TP client branch of ", "loses IPsec: use_ipsec was removed from this routeros_interface_l2tp_client", "PPP profile"}},
		{"routeros_file_sync", "/file/sync", "mode = \"upload\"\n  local_path = \"a\"\n  remote_path = \"b\"\n  remote_address = \"192.0.2.1\"", `password = "lifecycle-Test-1"`, `password = ""`, "password",
			[]string{"The file sync with 192.0.2.1 of ", "loses its encryption: password was removed from this routeros_file_sync", "can be read on the way"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := testFakeRouter(t, &lifecycleRun{path: tt.path})
			config := func(lines string) string {
				return fmt.Sprintf("resource %q \"test\" {\n  %s\n  %s\n}\n", tt.name, tt.arguments, lines)
			}
			tf, test := newTerraformCLI(t).hiding("lifecycle-Test"), tt.name+".test"
			router := func(value string) string {
				f.mu.Lock()
				defer f.mu.Unlock()
				was := f.menus[tt.path][0][tt.field]
				f.menus[tt.path][0][tt.field] = value
				return was
			}
			warning := append(slices.Clone(tt.warning), "put the line back")
			tf.apply(config(tt.on)).does("create " + test).quiet()
			tf.plan(config(tt.on)).does().quiet()
			tf.plan(config("")).does("update "+test).warns(test, warning...)
			if off := tf.plan(config(tt.off)).does("update " + test); tt.field == "password" {
				off.warns(test, "loses its encryption: password is empty in this routeros_file_sync", "give it a value")
			} else {
				off.quiet().changes(test, planned{"use_ipsec": {true, false}}) // In clear text.
			}
			tf.plan(config("comment = \"x\"\n  "+tt.on)).does("update "+test).quiet().
				changes(test, planned{"comment": {nil, "x"}})
			tf.apply(config("")).does("update "+test).warns(test, warning...)
			none := map[string]string{"password": "", "use-ipsec": "no"}[tt.field]
			if got := router(none); got != none {
				t.Errorf("the router has %s = %q, want %q", tt.field, got, none)
			}
			tf.apply(config(tt.on)).does("update " + test).quiet()
			router(none)
			tf.plan(config("")).quiet()
		})
	}
}

// Every ipsec_secret and use_ipsec encrypts something alone, or is on this list for a reason: a new resource has to be in one
// of them.
func TestEncryptions(t *testing.T) {
	const key = "use_ipsec turns IPsec on and off, and the secret is only the key for it"
	others := map[string]map[string]string{
		"/interface/l2tp-ether":         {KeyIpsecSecret: key, "use_ipsec": ""}, // "" for one that a removed line leaves on the router.
		"/interface/l2tp-client":        {KeyIpsecSecret: key},
		"/interface/l2tp-server/server": {KeyIpsecSecret: key, "use_ipsec": ""},
	}
	found, server := map[string]bool{}, NewProviderServer().(*leftOutServer)
	for name, r := range Provider().ResourcesMap {
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		if e, ok := encryptions[path]; ok {
			found[path] = true
			if attr := r.Schema[e.by]; attr == nil || !attr.Optional || r.Schema[e.name] == nil {
				t.Errorf("%s has no %s that can be removed, or no %s", name, e.by, e.name)
			}
		}
		for _, by := range []string{KeyIpsecSecret, "use_ipsec"} {
			attr := r.Schema[by]
			if attr == nil || !attr.Optional {
				continue
			}
			why, other := others[path][by]
			if (encryptions[path].by == by) == other {
				t.Errorf("%s: %s is in encryptions or on this list, and not in both or none", name, by)
			}
			if other && why == "" && server.resources[name].takenAway(by) {
				t.Errorf("%s: a removed %s takes the encryption away now, so it needs a warning", name, by)
			}
		}
		_, fast := r.Schema[KeyAllowFastPath]
		if encryptions[path].by == KeyIpsecSecret && fast != slices.Contains(fastPathOrIpsec, path) {
			t.Errorf("%s: allow_fast_path is there: %v, and fastPathOrIpsec says the other", name, fast)
		}
	}
	for path := range encryptions {
		if !found[path] {
			t.Errorf("%s: no resource has this menu", path)
		}
	}
}
