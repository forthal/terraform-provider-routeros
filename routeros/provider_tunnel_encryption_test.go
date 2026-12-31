package routeros

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

// The arguments that a tunnel of each menu of encryptedTunnels needs.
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
// does not. A secret that somebody writes as "" is a line, and one that was never configured stays.
func TestTunnelEncryptionOff(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	resources := map[string]string{}
	for name, r := range Provider().ResourcesMap {
		if path, _ := r.Schema[MetaResourcePath].Default.(string); encryptedTunnels[path] != "" {
			resources[path] = name
		}
	}
	for _, path := range slices.Sorted(maps.Keys(encryptedTunnels)) {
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
			warning := []string{encryptedTunnels[path] + " branch of ", "loses its encryption: ipsec_secret was removed from this " + name, "without encryption", "put the line back"}
			run(config(), plan, append(warning, "1 to change")...)
			run(config("ipsec_secret = null"), plan, append(warning, "1 to change")...)
			run(config(`ipsec_secret = ""`), plan, "!Warning")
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
		})
	}
}

// Every ipsec_secret is one that encrypts a tunnel alone, or on this list for a reason: a new resource has to be in one of them.
func TestTunnelsWithSecret(t *testing.T) {
	others := map[string]string{
		"/interface/l2tp-ether":         "use_ipsec turns IPsec on and off, and the secret is only the key for it",
		"/interface/l2tp-client":        "use_ipsec turns IPsec on and off, and the secret is only the key for it",
		"/interface/l2tp-server/server": "use_ipsec turns IPsec on and off, and the secret is only the key for it",
	}
	found := map[string]bool{}
	for name, r := range Provider().ResourcesMap {
		attr := r.Schema[KeyIpsecSecret]
		if attr == nil || !attr.Optional {
			continue
		}
		path, _ := r.Schema[MetaResourcePath].Default.(string)
		found[path] = true
		if (encryptedTunnels[path] == "") == (others[path] == "") {
			t.Errorf("%s: %s is in encryptedTunnels or on this list, and not in both or none", name, path)
		}
		_, fast := r.Schema[KeyAllowFastPath]
		if encryptedTunnels[path] != "" && fast != slices.Contains(fastPathOrIpsec, path) {
			t.Errorf("%s: allow_fast_path is there: %v, and fastPathOrIpsec says the other", name, fast)
		}
	}
	for _, menus := range []map[string]string{encryptedTunnels, others} {
		for path := range menus {
			if !found[path] {
				t.Errorf("%s: no resource has an ipsec_secret there", path)
			}
		}
	}
}
