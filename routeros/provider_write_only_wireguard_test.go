package routeros

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testWireguardKeys has the fake router do with the keys what RouterOS does: it calculates the public key from the private one, and
// drops the private key of a peer when it gets a public one alone. An interface without a key gets one. It returns the requests with a key.
func testWireguardKeys(t *testing.T, f *fakeRouter) *[]string {
	sent := &[]string{}
	f.broken = func(method, path string, item MikrotikItem) bool {
		if !strings.HasPrefix(path, "/interface/wireguard") || method != "PUT" && method != "PATCH" {
			return false
		}
		_, hasPublic := item["public-key"]
		private, hasPrivate := item["private-key"]
		if hasPublic || hasPrivate {
			*sent = append(*sent, fmt.Sprintf("private %t, public %t", hasPrivate, hasPublic))
		}
		switch {
		case private != "" && private != wireguardKeyAuto:
			item["public-key"] = testPublicKey(t, private)
		case hasPublic:
			item["private-key"] = ""
		case method == "PUT" && !strings.Contains(path, "/peers") || private == wireguardKeyAuto:
			item["private-key"], item["public-key"] = madeKey, testPublicKey(t, madeKey)
		}
		return false
	}
	return sent
}

// Keys of 32 bytes with the bits as WireGuard sets them.
const (
	peerKeyOne = "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAEE="
	peerKeyTwo = "IAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAEI="
	madeKey    = "KAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAEM="
)

// The private key of an interface through its twin, with what refers to the public key. Without the lines the router keeps the key,
// and the state never gets it. A key that RouterOS has made is in the state, as it was before the twins.
func TestWriteOnlyWireguardInterface(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const test, menu = "routeros_interface_wireguard.test", "/interface/wireguard"
	r := newWriteOnlyRun(t, writeOnlyTable, peerKeyOne, peerKeyTwo)
	testWireguardKeys(t, r.f)
	one, two, made := testPublicKey(t, peerKeyOne), testPublicKey(t, peerKeyTwo), testPublicKey(t, madeKey)
	config := func(lines string) string {
		return ephemeralSecret + "resource \"routeros_interface_wireguard\" \"test\" {\n  name = \"wg1\"\n  " + lines +
			"\n}\nresource \"routeros_ip_dns_record\" \"key\" {\n  name = \"a.example\"\n  type = \"TXT\"\n  text = routeros_interface_wireguard.test.public_key\n}\n"
	}
	version := func(n string) string { return config("private_key_wo = var.secret\n  private_key_wo_version = " + n) }
	const record = "routeros_ip_dns_record.key"

	r.secret(peerKeyOne).apply(version("1")).does("create "+test, "create "+record).quiet()
	r.onRouter(menu, "private-key", peerKeyOne)
	r.state(test, map[string]any{"private_key": nil, "private_key_wo": nil, "private_key_wo_version": 1, "public_key": one})
	r.secret(peerKeyTwo).plan(version("1")).does().quiet()

	// Another version: the record of the public key follows in the same apply.
	r.secret(peerKeyTwo).plan(version("2")).does("update "+test, "update "+record).quiet().
		changes(test, planned{"private_key_wo_version": {1, 2}, "public_key": {one, unknownValue}})
	r.secret(peerKeyTwo).apply(version("2")).does("update "+test, "update "+record).quiet()
	r.state(test, map[string]any{"private_key": nil, "public_key": two})
	r.secret(peerKeyTwo).plan(version("2")).does().quiet()
	r.nowhere()

	// The lines go, and nothing reads the key.
	stays := "private_key of routeros_interface_wireguard stays on the router"
	r.plan(config("")).does("update "+test).warns(test, stays).changes(test, planned{"private_key_wo_version": {2, nil}})
	r.apply(config("")).does("update "+test).warns(test, stays)
	for range 2 {
		r.onRouter(menu, "private-key", peerKeyTwo)
		r.state(test, map[string]any{"private_key": nil, "private_key_wo_version": nil, "public_key": two})
		r.plan(config("")).does().quiet()
		r.planRefresh(config("")).does().quiet()
		r.refresh(config("")).does().quiet()
	}
	r.updates(config("comment = \"b\""), test, planned{"comment": {nil, "b"}})
	r.state(test, map[string]any{"private_key": nil})
	r.nowhere()

	// A new interface, for which RouterOS makes a key: that one is in the state, also when the lines go in the same change.
	r.taint(test)
	r.apply(config("")).does("delete "+test, "create "+test, "update "+record).quiet()
	r.state(test, map[string]any{"private_key": madeKey, "public_key": made})
	r.plan(config("")).does().quiet()
	r.stateRm(test)
	r.imports(config(""), test, "name=wg1")
	r.state(test, map[string]any{"private_key": madeKey, "public_key": made})
	r.plan(config("")).does().quiet()
}

// A peer that has both keys in the configuration: another public key with the same version of the private one would take the private key
// off the router, which the provider does not know.
func TestWriteOnlyWireguardPeer(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const test, menu = "routeros_interface_wireguard_peer.test", "/interface/wireguard/peers"
	r := newWriteOnlyRun(t, writeOnlyTable, peerKeyOne, peerKeyTwo)
	sent := testWireguardKeys(t, r.f)
	one, two := testPublicKey(t, peerKeyOne), testPublicKey(t, peerKeyTwo)
	config := func(lines ...string) string {
		return ephemeralSecret + "variable \"public\" {}\nresource \"terraform_data\" \"public\" {\n  input = var.public\n}\n" +
			"resource \"routeros_interface_wireguard_peer\" \"test\" {\n  name = \"a\"\n  interface = \"wg1\"\n  allowed_address = [\"192.0.2.1/32\"]\n  " +
			strings.Join(lines, "\n  ") + "\n}\n"
	}
	version := func(n int) string {
		return fmt.Sprintf("private_key_wo = var.secret\n  private_key_wo_version = %d", n)
	}
	public := func(key string) string { return fmt.Sprintf("public_key = %q", key) }
	const made, known = "create terraform_data.public", "public_key = terraform_data.public.output"
	variable := func(key string) { // Terraform knows it in the plan, and what terraform_data makes of another one only in the apply.
		t.Helper()
		r.works(os.WriteFile(filepath.Join(r.exec.WorkingDir(), "public.auto.tfvars"), []byte("public = \""+key+"\"\n"), 0o600))
	}
	variable(one)
	sends := func(want ...string) {
		t.Helper()
		if got := strings.Join(*sent, "; "); got != strings.Join(want, "; ") {
			t.Errorf("sent %q, want %q", got, want)
		}
		*sent = nil
	}

	r.secret(peerKeyOne).apply(config(version(1), public(one))).does("create "+test, made).quiet()
	sends("private true, public true")
	r.onRouter(menu, "private-key", peerKeyOne)
	r.state(test, map[string]any{"private_key": nil, "private_key_wo_version": 1, "public_key": one})
	r.plan(config(version(1), public(one))).does().quiet()

	// The same version: the plan refuses, and so does the apply, where the plan has not known the key.
	says := "another public_key, and the same private_key_wo_version"
	r.secret(peerKeyTwo).planFails(config(version(1), public(two))).errors().refuses(test, says, "change private_key_wo_version, too")
	r.secret(peerKeyOne).apply(config(version(1), known)).does().quiet()
	variable(two)
	r.secret(peerKeyTwo).applyFails(config(version(1), known)).errors().refuses(test, says)
	sends()
	r.onRouter(menu, "private-key", peerKeyOne)
	r.state(test, map[string]any{"private_key": nil, "private_key_wo_version": 1, "public_key": one})

	// Another version, and both keys go together.
	r.secret(peerKeyTwo).apply(config(version(2), public(two))).does("update " + test).quiet()
	sends("private true, public true")
	r.onRouter(menu, "private-key", peerKeyTwo)
	r.state(test, map[string]any{"private_key": nil, "public_key": two})

	// Without the line of the public key RouterOS calculates it, and the plan says that it will be another one.
	r.secret(peerKeyOne).plan(config(version(3))).does("update "+test).quiet().includes(test, planned{"public_key": {two, unknownValue}})
	r.secret(peerKeyOne).apply(config(version(3))).does("update " + test).quiet()
	sends("private true, public false")
	r.state(test, map[string]any{"private_key": nil, "public_key": one})
	r.nowhere()

	// The lines go. The router keeps the key, and a new public key then drops it: the plan shows that.
	stays := "private_key of routeros_interface_wireguard_peer stays on the router"
	r.apply(config(public(one))).does("update "+test).warns(test, stays)
	sends()
	r.onRouter(menu, "private-key", peerKeyOne)
	r.refresh(config(public(one))).quiet()
	r.state(test, map[string]any{"private_key": nil, "private_key_wo_version": nil})
	r.updates(config(public(one), "comment = \"b\""), test, planned{"comment": {nil, "b"}})
	sends()
	// One that the plan does not know yet, and that is the old one after all, changes nothing. The state has no key either.
	variable(one)
	r.apply(config(public(one)))
	r.apply(config(known, "comment = \"c\"")).does("update " + test)
	r.onRouter(menu, "private-key", peerKeyOne)
	r.refresh(config(known, "comment = \"c\""))
	r.state(test, map[string]any{"private_key": nil})
	*sent = nil
	r.plan(config(public(two))).does("update "+test).includes(test, planned{"public_key": {one, two}, "private_key": {nil, unknownValue}})
	r.apply(config(public(two))).does("update " + test)
	sends("private false, public true")
	r.onRouter(menu, "private-key", "")
	r.refresh(config(public(two))).quiet()
	r.state(test, map[string]any{"private_key": nil, "public_key": two})
	r.plan(config(public(two))).does().quiet()

	// The lines go, and the public key is another one, in one change.
	r.secret(peerKeyOne).apply(config(version(1))).does("update " + test)
	r.apply(config(public(two))).does("update "+test).warns(test, "private_key of routeros_interface_wireguard_peer can go with this change")
	r.onRouter(menu, "private-key", "")
	r.state(test, map[string]any{"private_key": nil, "private_key_wo_version": nil, "public_key": two})

	// auto keeps a key that is there. One of a twin is not known, so the way goes over none.
	r.secret(peerKeyOne).apply(config(version(1))).does("update " + test)
	for _, lines := range []string{"", version(1)} {
		if lines == "" {
			r.apply(config(public(one)))
		} else {
			r.apply(config(lines))
		}
		r.planFails(config("private_key = \"auto\"")).errors().refuses(test, "private_key = \"auto\" keeps the key that the peer has", "\"none\" first")
	}
	r.apply(config("private_key = \"none\"", public(one))).does("update " + test)
	r.onRouter(menu, "private-key", "")
	r.apply(config("private_key = \"auto\"")).does("update " + test)
	r.state(test, map[string]any{"private_key": madeKey, "public_key": testPublicKey(t, madeKey)})
	r.plan(config("private_key = \"auto\"")).does().quiet()

	// From the key that RouterOS has made to the twin.
	r.secret(peerKeyOne).apply(config(version(1))).does("update " + test).quiet()
	r.onRouter(menu, "private-key", peerKeyOne)
	r.state(test, map[string]any{"private_key": nil, "public_key": one})
	r.nowhere()

	// The words are for the attribute itself.
	for _, word := range []string{"auto", "none", " auto\n", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="} {
		for _, key := range []string{"private_key", "preshared_key"} {
			lines := fmt.Sprintf("%[1]s_wo = %[2]q\n  %[1]s_wo_version = 9", key, word)
			r.planFails(config(public(one), lines)).errors().refuses(test, key+"_wo takes only a key: write auto or none into "+key)
		}
	}
}
