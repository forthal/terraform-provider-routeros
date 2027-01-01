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
			tf := testTerraform{t, t.TempDir()}
			run := func(config, command string, want ...string) string {
				t.Helper()
				out := tf.run(NewProviderServer, config, command)
				tf.contains(out, append(want, "!lifecycle-Test")...)
				return out
			}
			const secret, plan, apply = `ipsec_secret = "lifecycle-Test-1"`, "plan", "apply -auto-approve"
			run(config(secret), apply, "1 added", "!Warning")
			run(config(secret), plan, "No changes", "!Warning")
			run(config(`ipsec_secret = "lifecycle-Test-2"`), plan, "1 to change", "!Warning")
			if hidden && !sets {
				run(config(), plan, "No changes", "!Warning") // Nobody has measured it: it stays.
				return
			}
			warning := []string{encryptions[path].what + " branch of ", "loses its encryption: ipsec_secret was removed from this " + name, "without encryption", "put the line back"}
			run(config(), plan, append(warning, "1 to change")...)
			run(config("ipsec_secret = null"), plan, append(warning, "1 to change")...)
			empty := []string{encryptions[path].what + " branch of ", "loses its encryption: ipsec_secret is empty in this " + name, "without encryption", "give it a value", "!was removed"}
			run(config(`ipsec_secret = ""`), plan, append(empty, "1 to change")...)
			run(config(`ipsec_secret = ""`), apply, append(empty, "1 changed")...)
			run(config(`ipsec_secret = ""`), plan, "No changes", "!Warning")
			run(config(secret), apply, "1 changed", "!Warning")
			later := "ipsec_secret = terraform_data.later.output\n}\nresource \"terraform_data\" \"later\" {\n  input = %q\n}\nlocals {"
			unknown := strings.Replace(config("SECRET"), "SECRET", "", 1)
			unknown = strings.TrimSuffix(unknown, "}\n") + "  " + fmt.Sprintf(later, "") + "}\n"
			run(unknown, plan, "known after apply", "!Warning")
			run(unknown, apply, append(empty, "1 changed")...) // Terraform plans again when it knows the value.
			run(config(secret), apply, "!Warning")
			run(config(), apply, append(warning, "1 changed")...)
			f.mu.Lock()
			if got := f.menus[path][0]["ipsec-secret"]; got != "" {
				t.Errorf("the router has the secret %q", got)
			}
			f.menus[path][0]["ipsec-secret"] = "by-hand"
			f.mu.Unlock()
			out := run(config(), plan)
			if hidden { // Of a shown one, the plan has what somebody has set by hand.
				tf.contains(out, "No changes", "!Warning")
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
	const plan, apply, refused = "plan", "apply -auto-approve", "allow_fast_path cannot be true together with ipsec_secret"
	for _, path := range fastPathOrIpsec {
		t.Run(strings.ReplaceAll(path[1:], "/", "."), func(t *testing.T) {
			f := testFakeRouter(t, &lifecycleRun{path: path})
			name := "routeros_" + strings.ReplaceAll(path[1:], "/", "_")
			config := func(lines ...string) string {
				return fmt.Sprintf("resource %q \"test\" {\n  %s\n}\n", name, strings.Join(append(lines, tunnelArguments(path)), "\n  "))
			}
			tf := testTerraform{t, t.TempDir()}
			run := func(config, command string, want ...string) {
				t.Helper()
				tf.contains(tf.run(NewProviderServer, config, command), append(want, "!lifecycle-Test")...)
			}
			run(config(secret), "!"+plan, refused, "allow_fast_path = false") // A new tunnel has it on.
			run(config(secret, on), "!"+plan, refused, "!Without a line")
			run(config(secret, off), apply, "1 added")
			run(config(secret), "!"+plan, refused, "Without a line")
			run(config(secret, on), "!"+plan, refused)
			run(config(on), plan, "1 to change", "!"+refused)
			run(config(), apply, "allow_fast_path = false -> true", "loses its encryption", "1 changed") // Both lines go.
			run(config(secret), "!"+plan, refused)
			f.mu.Lock()
			f.menus[path][0]["allow-fast-path"] = "no"
			f.mu.Unlock()
			run(config(secret), plan, "1 to change", "!"+refused) // Off by hand, and never in the configuration since: it stays.

			// A secret that only the router has goes with "", as there is no line to remove. And one that is known only in
			// the apply is no error before.
			f.mu.Lock()
			f.menus[path][0]["ipsec-secret"] = "by-hand"
			f.mu.Unlock()
			run(config(on), "!"+plan, refused, "write ipsec_secret = \"\"", "!remove ipsec_secret", "!by-hand")
			run(config(on, `ipsec_secret = ""`), apply, "1 changed")
			later := config(on, "ipsec_secret = terraform_data.later.output") + "resource \"terraform_data\" \"later\" {\n  input = \"known-later\"\n}\n"
			run(later, plan, "known after apply", "!"+refused)
			run(later, "!"+apply, refused)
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
			tf := testTerraform{t, t.TempDir()}
			run := func(config, command string, want ...string) {
				t.Helper()
				tf.contains(tf.run(NewProviderServer, config, command), append(want, "!lifecycle-Test")...)
			}
			router := func(value string) string {
				f.mu.Lock()
				defer f.mu.Unlock()
				was := f.menus[tt.path][0][tt.field]
				f.menus[tt.path][0][tt.field] = value
				return was
			}
			const plan, apply = "plan", "apply -auto-approve"
			warning := append(slices.Clone(tt.warning), "put the line back", "1 to change")
			run(config(tt.on), apply, "1 added", "!Warning")
			run(config(tt.on), plan, "No changes", "!Warning")
			run(config(""), plan, warning...)
			if tt.field == "password" {
				run(config(tt.off), plan, "1 to change", "loses its encryption: password is empty in this routeros_file_sync", "give it a value")
			} else {
				run(config(tt.off), plan, "1 to change", "use_ipsec = true -> false", "!Warning") // In clear text.
			}
			run(config("comment = \"x\"\n  "+tt.on), plan, "1 to change", "!Warning")
			run(config(""), apply, append(warning, "1 changed")...)
			none := map[string]string{"password": "", "use-ipsec": "no"}[tt.field]
			if got := router(none); got != none {
				t.Errorf("the router has %s = %q, want %q", tt.field, got, none)
			}
			run(config(tt.on), apply, "1 changed", "!Warning")
			router(none)
			run(config(""), plan, "!Warning")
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
