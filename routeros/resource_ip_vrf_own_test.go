package routeros

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-exec/tfexec"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

const vrfBefore, vrfAfter = "one", "two"

// testVrfUpdate changes a VRF of the name one, and may rename it to two and turn it on or off.
func testVrfUpdate(t *testing.T, c Client, wasOff, off bool, name string) (state map[string]string, message string) {
	t.Helper()
	r := ResourceIPVrf()
	keepUndoneState(map[string]*schema.Resource{"routeros_ip_vrf": r}) // as the provider does
	interfaces := []cty.Value{cty.StringVal("a"), cty.StringVal("b")}
	got, diags := staticTestApplyTo(t, r, &terraform.InstanceState{ID: "*1", Attributes: map[string]string{"id": "*1",
		"name": vrfBefore, "disabled": fmt.Sprint(wasOff), "interfaces.#": "1", "interfaces.0": "a"}},
		map[string]cty.Value{"name": cty.StringVal(name), "disabled": cty.BoolVal(off), "interfaces": cty.SetVal(interfaces)}, c)
	if diags.HasError() {
		message = diags[0].Summary
	}
	return got.Attributes, message
}

// Only a VRF that is on, and gets another name and goes off, takes two writes.
func TestUpdateVrfWrites(t *testing.T) {
	staticTestSetVersion(t)
	for _, transport := range []TransportType{TransportAPI, TransportREST} {
		for _, tt := range []struct {
			name        string
			wasOff, off bool
			to          string
			want        []string // the names and disabled of each write, and whether it has the interfaces
		}{
			{"renamed and turned off", false, true, vrfAfter, []string{" yes false", "two yes true"}},
			{"renamed", false, false, vrfAfter, []string{"two no true"}},
			{"turned off", false, true, vrfBefore, []string{"one yes true"}},
			{"renamed while off", true, true, vrfAfter, []string{"two yes true"}},
			{"renamed and turned on", true, false, vrfAfter, []string{"two no true"}},
			{"other interfaces", false, false, vrfBefore, []string{"one no true"}},
		} {
			c := &staticTestClient{transport: transport, items: []MikrotikItem{{".id": "*1"}}}
			if _, message := testVrfUpdate(t, c, tt.wasOff, tt.off, tt.to); message != "" {
				t.Errorf("%s: %s", tt.name, message)
			}
			var got []string
			for _, w := range c.writes {
				_, interfaces := w.item["interfaces"]
				got = append(got, fmt.Sprintf("%s %s %v", w.item["name"], w.item["disabled"], interfaces))
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("%s: sent %q, want %q", tt.name, got, tt.want)
			}
		}
	}
}

// The state has what the router took: nothing after an error in the first write, and only that the VRF is off after one
// in the second.
func TestUpdateVrfFails(t *testing.T) {
	staticTestSetVersion(t)
	for name, tt := range map[string]struct {
		refused func(n int, item MikrotikItem) bool
		writes  int
		off     string // disabled in the state
		want    string
	}{
		"the first write": {func(n int, _ MikrotikItem) bool { return n == 1 }, 1, "false", "failure: refused"},
		"the second write": {func(n int, _ MikrotikItem) bool { return n == 2 }, 2, "true",
			"the VRF was turned off, and then the write of its new name and its other values ended with an error: failure: refused"},
	} {
		c := &refusingClient{staticTestClient: staticTestClient{items: []MikrotikItem{{".id": "*1"}}}, refuses: tt.refused}
		state, message := testVrfUpdate(t, c, false, true, vrfAfter)
		if message != tt.want {
			t.Errorf("%s: %q, want %q", name, message, tt.want)
		}
		if len(c.writes) != tt.writes {
			t.Errorf("%s: %d writes, want %d", name, len(c.writes), tt.writes)
		}
		if state["name"] != vrfBefore || state["disabled"] != tt.off || state["interfaces.#"] != "1" {
			t.Errorf("%s: the state is %v", name, state)
		}
	}
}

// With Safe Mode each of the writes has a check of its own: what the first one did stays when the second is undone.
// The state then stays as it was, for the read before the next plan to correct.
func TestUpdateVrfSafeMode(t *testing.T) {
	staticTestSetVersion(t)
	for name, tt := range map[string]struct {
		second string // what the router answers to the second write
		want   MikrotikItem
		error  string
	}{
		"both kept":      {"", MikrotikItem{"name": vrfAfter, "disabled": "yes"}, ""},
		"one refused":    {"failure: refused", MikrotikItem{"name": vrfBefore, "disabled": "yes"}, "the VRF was turned off"},
		"one is cut off": {"lost", MikrotikItem{"name": vrfBefore, "disabled": "yes"}, "the VRF was turned off"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newSafeModeRouter(t)
			r.items = []MikrotikItem{{".id": "*1", "path": "/ip/vrf", "name": vrfBefore, "disabled": "no", "interfaces": "a"}}
			sets := 0
			r.answer = func(_, command string) string {
				if command != "/ip/vrf/set" {
					return ""
				}
				if sets++; sets == 2 {
					return tt.second
				}
				return ""
			}
			state, message := testVrfUpdate(t, r.client(), false, true, vrfAfter)
			if (message == "") != (tt.error == "") || !strings.Contains(message, tt.error) {
				t.Errorf("the error is %q, want %q", message, tt.error)
			}
			r.clean()
			r.mu.Lock()
			defer r.mu.Unlock()
			if sets != 2 {
				t.Errorf("%d writes, want 2", sets)
			}
			for field, want := range tt.want {
				if got := r.items[0][field]; got != want {
					t.Errorf("the router has %s=%s, want %s", field, got, want)
				}
			}
			if want, off := tt.want["name"], fmt.Sprint(tt.error == ""); state["name"] != want || state["disabled"] != off {
				t.Errorf("the state has the name %s and disabled=%s, want %s and %s", state["name"], state["disabled"], want, off)
			}
		})
	}
}

// The next apply after a refused write does the rest, and the old name is free for another VRF that is on. A VRF that is
// on can take a name that RouterOS keeps, as it goes off first.
func TestVrfAfterRefusedWrite(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycleIpVrf})
	tf, test := newTerraformCLI(t), "routeros_ip_vrf.test"
	vrf := func(label, name string, off bool) string {
		interfaces := `["a"]`
		if off {
			interfaces = `["a", "b"]`
		}
		return fmt.Sprintf("resource \"routeros_ip_vrf\" %q {\n  name = %q\n  disabled = %v\n  interfaces = %s\n}\n", label, name, off, interfaces)
	}
	tf.apply(vrf("test", vrfBefore, false)).does("create " + test)
	f.mu.Lock()
	f.refuses["name="+vrfAfter] = "failure: refused"
	f.mu.Unlock()
	tf.applyFails(vrf("test", vrfAfter, true)).refuses(test, "the VRF was turned off, and then", "failure: refused")
	// The SDK puts the planned interfaces into the state, and the read takes them out.
	name, interfaces := attributeChange{vrfBefore, vrfAfter}, attributeChange{[]string{"a"}, []string{"a", "b"}}
	tf.plan(vrf("test", vrfAfter, true), tfexec.Refresh(false)).does("update "+test).changes(test, planned{"name": name})
	tf.plan(vrf("test", vrfAfter, true)).does("update "+test).changes(test, planned{"name": name, "interfaces": interfaces})
	f.mu.Lock()
	delete(f.refuses, "name="+vrfAfter)
	f.mu.Unlock()
	tf.apply(vrf("test", vrfAfter, true)).does("update " + test)
	tf.apply(vrf("test", vrfAfter, true) + vrf("other", vrfBefore, false)).does("create routeros_ip_vrf.other")
	f.mu.Lock()
	f.heldVrfs = map[string]bool{"held": true}
	f.mu.Unlock()
	tf.apply(vrf("test", vrfAfter, true) + vrf("other", "held", true)).does("update routeros_ip_vrf.other")
}
