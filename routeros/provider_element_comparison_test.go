package routeros

import (
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

// A comparison of AlwaysPresentNotUserProvided on the elements of a list hides that the line is gone, and only a part of
// the change: the plan shows one, and the old values go to the router again. It belongs on the list.
func TestElementsAreNotKept(t *testing.T) {
	seen := 0
	var walk func(string, map[string]*schema.Schema)
	walk = func(name string, s map[string]*schema.Schema) {
		for attr, a := range s {
			switch e := a.Elem.(type) {
			case *schema.Schema:
				seen++
				if reflect.ValueOf(e.DiffSuppressFunc).Pointer() == reflect.ValueOf(AlwaysPresentNotUserProvided).Pointer() {
					t.Errorf("%s.%s: the comparison of an element keeps the one that is gone", name, attr)
				}
			case *schema.Resource:
				walk(name+"."+attr, e.Schema)
			}
		}
	}
	for name, r := range Provider().ResourcesMap {
		walk(name, r.Schema)
	}
	if seen < 100 {
		t.Errorf("only %d lists", seen)
	}
}

// Without new_dst_ports the switch forwards the packets, and with an empty list it drops them.
func TestSwitchRulePortsRemoved(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	const path = "/interface/ethernet/switch/rule"
	f := testFakeRouter(t, &lifecycleRun{})
	tf := newTerraformCLI(t)
	for _, step := range []struct {
		args, want string
		has        bool
	}{
		{`new_dst_ports = ["ether3", "ether4"]`, "ether3,ether4", true}, {`new_dst_ports = ["ether3"]`, "ether3", true}, {"", "", false},
		{`new_dst_ports = ["ether3"]`, "ether3", true}, {`new_dst_ports = []`, "", true},
	} {
		tf.apply("resource \"routeros_interface_ethernet_switch_rule\" \"test\" {\nswitch = \"switch1\"\nports = [\"ether1\"]\n" + step.args + "\n}\n")
		f.mu.Lock()
		got, has := f.menus[path][0]["new-dst-ports"]
		f.mu.Unlock()
		if got != step.want || has != step.has {
			t.Errorf("%q: the router has new-dst-ports %q (%v), want %q (%v)", step.args, got, has, step.want, step.has)
		}
	}
}
