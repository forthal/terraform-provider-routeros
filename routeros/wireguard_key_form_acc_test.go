package routeros

import (
	"encoding/base64"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Asks RouterOS when the private key of a WireGuard interface reads differently: after a
// change of another field, after the same key is written again, or for a key that has the
// bits that X25519 sets by itself in another way. It fails on purpose, so that the log of
// the job has the answers, and it writes no key there. Not to be merged.
func TestAccWireguardKeyForm(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
	testRequireTestRouter(t)
	testSetTransportEnv(t, "API")
	c, closeClient, err := testRouterClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeClient)
	api := c.(*ApiClient)
	const menu = "/interface/wireguard"
	var report []string
	note := func(format string, args ...any) { report = append(report, fmt.Sprintf(format, args...)) }

	type keys struct{ private, public string }
	read := func(id string) (k keys) {
		reply, err := api.run([]string{menu + "/print", "?.id=" + id})
		if err != nil || len(reply.Re) != 1 {
			t.Fatalf("reading the interface: %d items, %v", len(reply.Re), err)
		}
		return keys{reply.Re[0].Map["private-key"], reply.Re[0].Map["public-key"]}
	}
	set := func(id, word string) string {
		if _, err := api.run([]string{menu + "/set", "=.id=" + id, word}); err != nil {
			return "refused"
		}
		return "taken"
	}
	// form says of a key only how its fixed bits are.
	form := func(s string) string {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil || len(b) != 32 {
			return fmt.Sprintf("no key, %d characters", len(s))
		}
		return fmt.Sprintf("low bits %03b, high bits %02b", b[0]&7, b[31]>>6)
	}
	number := func(s string) string {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil || len(b) != 32 {
			return s
		}
		b[0] &= 248
		b[31] = b[31]&127 | 64
		return string(b)
	}
	compare := func(what string, was, is keys) {
		how := "ANOTHER KEY"
		switch {
		case was.private == is.private:
			how = "the same text"
		case number(was.private) == number(is.private):
			how = "the same number in another form"
		}
		note("%s: %s (%s), public one the same: %v", what, how, form(is.private), was.public == is.public)
	}

	add := func(name string, words ...string) string {
		reply, err := api.run(append([]string{menu + "/add", "=name=" + name, "=disabled=yes"}, words...))
		if err != nil {
			t.Fatal("adding an interface was refused") // The error may have the key.
		}
		id := reply.Done.Map["ret"]
		t.Cleanup(func() {
			if _, err := api.run([]string{menu + "/remove", "=.id=" + id}); err != nil {
				t.Errorf("removing %s: %v", name, err)
			}
		})
		return id
	}

	// As the interface of the test router: RouterOS makes the key.
	id := add("t072-made")
	first := read(id)
	note("a key of RouterOS: %s", form(first.private))
	time.Sleep(3 * time.Second)
	compare("3 s later", first, read(id))
	note("mtu=1400: %s", set(id, "=mtu=1400"))
	compare("after another mtu", first, read(id))
	note("the first key again: %s", set(id, "=private-key="+first.private))
	compare("after the first key again", first, read(id))
	note("disabled=no: %s", set(id, "=disabled=no"))
	compare("enabled", first, read(id))

	// A key of the user, with the fixed bits in the other way: what private_key may have.
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(37*i + 7)
	}
	raw[31] = 0x80 | raw[31]&63
	given := base64.StdEncoding.EncodeToString(raw)
	id = add("t072-given", "=private-key="+given)
	is := read(id)
	compare("a given key, "+form(given), keys{given, is.public}, is)
	note("mtu=1400: %s", set(id, "=mtu=1400"))
	compare("a given key after another mtu", is, read(id))

	// The check masks what looks like a secret. No key is in here.
	t.Errorf("not a failure, but the answers of RouterOS:\n%s", strings.Join(report, "\n"))
}
