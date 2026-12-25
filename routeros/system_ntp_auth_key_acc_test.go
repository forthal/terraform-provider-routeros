package routeros

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Asks RouterOS in which form auth-key of an NTP server takes a key, as the probe had
// 101 and 102 refused with both keys there. It fails on purpose, so that the log of the
// job has the answers. Not to be merged.
func TestAccNtpAuthKeyForms(t *testing.T) {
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
	const keys, servers = "/system/ntp/key", "/system/ntp/client/servers"
	var report []string
	note := func(format string, args ...any) { report = append(report, fmt.Sprintf(format, args...)) }
	run := func(words ...string) (id string, err error) {
		reply, err := api.run(words)
		if err != nil {
			note("%s: %v", strings.Join(words, " "), err)
			return "", err
		}
		for _, re := range reply.Re {
			note("%s: %v", strings.Join(words, " "), re.Map)
		}
		note("%s: done %v", strings.Join(words, " "), reply.Done.Map)
		return reply.Done.Map["ret"], nil
	}
	remove := func(menu, id string) {
		if id != "" {
			if _, err := api.run([]string{menu + "/remove", "=.id=" + id}); err != nil {
				t.Errorf("removing %s %s: %v", menu, id, err)
			}
		}
	}
	complete := func(when string) {
		for _, input := range []string{servers + " add address=192.0.2.1 auth-key=", "/system/ntp/server set auth-key="} {
			note("completion, %s", when)
			_, _ = run("/console/inspect", "=request=completion", "=input="+input)
		}
	}
	// A server with the key, by the API and by the console.
	try := func(when, value string) {
		note("-- %s: auth-key=%s", when, value)
		id, err := run(servers+"/add", "=address=192.0.2.1", "=disabled=yes", "=auth-key="+value)
		if err == nil {
			_, _ = run(servers+"/print", "?.id="+id)
			remove(servers, id)
		}
	}
	console := func(script string) { _, _ = run("/execute", "=script="+script, "=as-string=") }

	complete("without a key")
	before, err := run(servers+"/add", "=address=192.0.2.9", "=disabled=yes") // an entry older than the keys
	if err != nil {
		t.Error(err)
	}
	t.Cleanup(func() { remove(servers, before) })
	// Texts of several kinds: letters only, 20 characters, 40 hexadecimal digits.
	for i, value := range []string{"t068", "abcdefghijklmnopqrst", strings.Repeat("0123456789", 4)} {
		number := fmt.Sprint(101 + i)
		id, err := run(keys+"/add", "=key-id="+number, "=key-val="+value, "=comment=t068-"+number)
		if err != nil {
			continue
		}
		t.Cleanup(func() { remove(keys, id) })
		try("at once", number)
		if i > 0 {
			continue
		}
		complete("with the key 101")
		_, _ = run(keys + "/print")
		_, _ = run(keys+"/print", "=detail=")
		for _, form := range []string{id, value, "t068-101", "key-101", "0x65", "0", "\"101\""} {
			try("another form", form)
		}
		_, _ = run(servers+"/set", "=.id="+before, "=auth-key="+number)
		console(":do {" + servers + " add address=192.0.2.2 disabled=yes auth-key=101} on-error={:put \"refused\"}")
		console(":do {" + servers + " add address=192.0.2.3 disabled=yes auth-key=[" + keys + " find key-id=101]} on-error={:put \"refused\"}")
		console(servers + " print detail")
		console(servers + " remove [find address~\"192.0.2.[23]\"]")
		for _, wait := range []time.Duration{2 * time.Second, 10 * time.Second, 30 * time.Second} {
			time.Sleep(wait)
			try("after another "+wait.String(), number)
		}
		_, _ = run("/system/ntp/server/set", "=auth-key="+number)
		_, _ = run("/system/ntp/server/print")
		_, _ = run("/system/ntp/server/set", "=auth-key=none")
	}
	// The check masks what looks like a secret. These are made up, and the names say what is what.
	text := strings.NewReplacer("auth-key", "auth-number", "key-val", "text", "key-id", "number", "/ntp/key", "/ntp/numbers").
		Replace(strings.Join(report, "\n"))
	t.Errorf("not a failure, but the answers of RouterOS:\n%s", text)
}
