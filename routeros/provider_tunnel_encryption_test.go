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
			tf, test := newTerraformCLI(t).hiding("lifecycle-Test"), name+".test"
			const secret = `ipsec_secret = "lifecycle-Test-1"`
			tf.apply(config(secret)).does("create " + test).quiet()
			tf.plan(config(secret)).does().quiet()
			tf.plan(config(`ipsec_secret = "lifecycle-Test-2"`)).does("update "+test).quiet().
				changes(test, map[string]attributeChange{"ipsec_secret": {"lifecycle-Test-1", "lifecycle-Test-2"}})
			if hidden && !sets {
				tf.plan(config()).does().quiet() // Nobody has measured it: it stays.
				return
			}
			warning := []string{encryptedTunnels[path] + " branch of ", "loses its encryption: ipsec_secret was removed from this " + name, "without encryption", "put the line back"}
			for _, line := range []string{"", "ipsec_secret = null"} {
				tf.plan(config(line)).does("update "+test).warns(test, warning...)
			}
			tf.plan(config(`ipsec_secret = ""`)).quiet()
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
			tf, test := newTerraformCLI(t).hiding("lifecycle-Test"), name+".test"
			tf.planFails(config(secret)).refuses(test, refused, "allow_fast_path = false") // A new tunnel has it on.
			tf.planFails(config(secret, on)).refuses(test, refused).omits("Without a line")
			tf.apply(config(secret, off)).does("create " + test)
			tf.planFails(config(secret)).refuses(test, refused, "Without a line")
			tf.planFails(config(secret, on)).refuses(test, refused)
			tf.plan(config(on)).does("update " + test)
			tf.plan(config()).changes(test, map[string]attributeChange{"allow_fast_path": {false, true}, "ipsec_secret": {"lifecycle-Test-1", nil}})
			tf.apply(config()).does("update "+test).warns(test, "loses its encryption") // Both lines go.
			tf.planFails(config(secret)).refuses(test, refused)
			f.mu.Lock()
			f.menus[path][0]["allow-fast-path"] = "no"
			f.mu.Unlock()
			tf.plan(config(secret)).does("update " + test) // Off by hand, and never in the configuration since: it stays.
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
