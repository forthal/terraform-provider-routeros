package routeros

import "testing"

// RouterOS shows a keepalive of 0 as disabled, and the distance of the default route only together with that route. It
// keeps the distance all the same, so a line that is removed brings the 1 of a new client back.
func TestPptpClientValues(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const path = "/interface/pptp-client"
	f := testFakeRouter(t, &lifecycleRun{path: path})
	tf := newTerraformCLI(t)
	const test = "routeros_interface_pptp_client.test"
	client := func(lines string) string {
		return "resource \"routeros_interface_pptp_client\" \"test\" {\n  name = \"a\"\n  connect_to = \"192.0.2.1\"\n  user = \"u\"\n" + lines + "\n}\n"
	}
	router := func(field, value string) {
		t.Helper()
		f.mu.Lock()
		defer f.mu.Unlock()
		if got := f.menus[path][0][field]; got != value {
			t.Errorf("%s is %q on the router, want %q", field, got, value)
		}
	}
	f.hides = map[string]string{"default-route-distance": "*"}
	tf.apply(client("  default_route_distance = 5\n  keepalive_timeout = \"0\"")).does("create " + test)
	router("default-route-distance", "5")
	f.menus[path][0]["keepalive-timeout"] = "disabled"
	tf.plan(client("  default_route_distance = 5\n  keepalive_timeout = \"0\"")).does()
	tf.plan(client("  keepalive_timeout = \"0\"")).does("update "+test).changes(test, planned{"default_route_distance": {5, nil}})
	tf.apply(client("  keepalive_timeout = \"0\"")).does("update " + test)
	router("default-route-distance", "1")
	tf.plan(client("  keepalive_timeout = \"0\"")).does()
	tf.planFails(client("  keepalive_timeout = \"1m\"")).refuses(test, "keepalive_timeout")
	tf.apply(client("")).does("update " + test)
	router("keepalive-timeout", "60")
}

func TestPptpServerKeepalive(t *testing.T) {
	a := ResourceInterfacePptpServer().Schema["keepalive_timeout"]
	for v, want := range map[string]bool{"0": true, "disabled": true, "30": true, "2147483647": true, "2147483648": false, "1m": false, "": false} {
		if _, errs := a.ValidateFunc(v, "keepalive_timeout"); (len(errs) == 0) != want {
			t.Errorf("%q: %v", v, errs)
		}
	}
	if !a.DiffSuppressFunc("keepalive_timeout", "disabled", "0", nil) || a.DiffSuppressFunc("keepalive_timeout", "30", "0", nil) || a.DiffSuppressFunc("keepalive_timeout", "disabled", "", nil) {
		t.Error("0 is disabled, and nothing else is")
	}
}
