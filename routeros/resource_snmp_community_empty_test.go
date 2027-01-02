package routeros

import (
	"fmt"
	"net/http"
	"testing"
)

// RouterOS makes ::/0 of an empty list, and then everybody may ask. So nothing of it reaches the router, also if only the
// apply knows that the list is empty.
func TestSNMPCommunityEmptyAddresses(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const menu, test = "/snmp/community", "routeros_snmp_community.test"
	f := testFakeRouter(t, &lifecycleRun{})
	writes := 0
	f.broken = func(method, _ string, _ MikrotikItem) bool {
		if method != http.MethodGet {
			writes++
		}
		return false
	}
	resource := func(addresses string) string {
		return fmt.Sprintf("resource \"routeros_snmp_community\" \"test\" {\n  name = \"ops\"\n%s}\n", addresses)
	}
	// The output of the other resource is known once it is there.
	later := func(addresses string) string {
		return resource("  addresses = terraform_data.list.output\n") +
			fmt.Sprintf("resource \"terraform_data\" \"list\" {\n  input = %s\n}\n", addresses)
	}
	tf := newTerraformCLI(t)
	tf.planFails(resource("  addresses = []\n")).refuses(test, "RouterOS would let everybody", "::/0", "192.0.2.10")
	tf.applyFails(later("toset([])")).does("create terraform_data.list").refuses(test, "RouterOS would let everybody")
	if f.mu.Lock(); writes != 0 || len(f.menus[menu]) != 0 {
		t.Errorf("%d writes reach the router: %v", writes, f.menus[menu])
	}
	f.mu.Unlock()

	tf.apply(later(`toset(["192.0.2.10/32"])`))
	tf.planFails(resource("  addresses = []\n")).refuses(test, "RouterOS would let everybody")
	tf.plan(resource("")).quiet().does("delete terraform_data.list")
	if f.mu.Lock(); f.menus[menu][0]["addresses"] != "192.0.2.10/32" {
		t.Errorf("the router has %v", f.menus[menu])
	}
	f.mu.Unlock()
}
