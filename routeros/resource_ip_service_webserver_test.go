package routeros

import (
	"fmt"
	"strings"
	"testing"
)

// What the description says of a line that is removed: the plan shows it, the part is on again, and the others stay.
func TestRemovedWebserverParts(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycleIpServiceWebserver})
	have := f.menus["/ip/service/webserver"][0]
	parts := func(want string) {
		t.Helper()
		f.mu.Lock()
		defer f.mu.Unlock()
		if got := have["webfig-plain"] + " " + have["graphs-plain"] + " " + have["index-plain"]; got != want {
			t.Errorf("webfig-plain, graphs-plain and index-plain are %s, want %s", got, want)
		}
	}
	have.set(MikrotikItem{"webfig-plain": "yes", "graphs-plain": "yes", "index-plain": "yes"})
	web := func(off ...string) string {
		return fmt.Sprintf("resource \"routeros_ip_service_webserver\" \"test\" {\n  %s = false\n}\n", strings.Join(off, " = false\n  "))
	}
	tf := testTerraform{t, t.TempDir()}
	const apply = "apply -auto-approve"
	tf.contains(tf.run(NewProviderServer, web("webfig_plain", "graphs_plain"), apply), "1 added")
	parts("no no yes")
	tf.contains(tf.run(NewProviderServer, web("graphs_plain"), apply), "webfig_plain = false -> null", "!graphs_plain = false ->", "1 changed")
	parts("yes no yes")
	tf.contains(tf.run(NewProviderServer, web("graphs_plain"), "plan"), "No changes")
	tf.contains(tf.run(NewProviderServer, web("graphs_plain"), "destroy -auto-approve"), "1 destroyed")
	parts("yes no yes")
}
