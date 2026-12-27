package routeros

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

const vrfBefore, vrfAfter = "one", "two"

// testVrfUpdate changes a VRF of the name one, and may rename it to two and turn it on or off.
func testVrfUpdate(t *testing.T, c Client, wasOff, off bool, name string) (state map[string]string, message string) {
	t.Helper()
	interfaces := []cty.Value{cty.StringVal("a"), cty.StringVal("b")}
	got, diags := staticTestApplyTo(t, ResourceIPVrf(), &terraform.InstanceState{ID: "*1", Attributes: map[string]string{"id": "*1",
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
			{"renamed and turned off", false, true, vrfAfter, []string{"two  false", "two yes true"}},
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

// After an error the VRF has its old name, and the state is as before.
func TestUpdateVrfFails(t *testing.T) {
	staticTestSetVersion(t)
	for name, tt := range map[string]struct {
		refused func(n int, item MikrotikItem) bool
		names   []string // of the writes
		want    string
	}{
		"the new name": {func(n int, _ MikrotikItem) bool { return n == 1 }, []string{"two"}, "failure: refused"},
		"what turns it off": {func(n int, _ MikrotikItem) bool { return n == 2 }, []string{"two", "two", "one"},
			`the VRF has its old name "one" again, as the write that turns it off ended with an error: failure: refused`},
		"all after the new name": {func(n int, _ MikrotikItem) bool { return n > 1 }, []string{"two", "two", "one"},
			`the VRF got its new name "two", and the write that turns it off ended with an error. The old name "one" could not be put back: ` +
				"failure: refused\nfailure: refused"},
	} {
		c := &refusingClient{staticTestClient: staticTestClient{items: []MikrotikItem{{".id": "*1"}}}, refuses: tt.refused}
		state, message := testVrfUpdate(t, c, false, true, vrfAfter)
		if message != tt.want {
			t.Errorf("%s: %q, want %q", name, message, tt.want)
		}
		var names []string
		for _, w := range c.writes {
			names = append(names, w.item["name"])
		}
		if !reflect.DeepEqual(names, tt.names) {
			t.Errorf("%s: wrote the names %q, want %q", name, names, tt.names)
		}
		if state["name"] != vrfBefore || state["disabled"] != "false" || state["interfaces.#"] != "1" {
			t.Errorf("%s: the state is %v", name, state)
		}
	}
}

// With Safe Mode each of the writes has a check of its own, and the old name comes back after one that was undone.
func TestUpdateVrfSafeMode(t *testing.T) {
	staticTestSetVersion(t)
	for name, tt := range map[string]struct {
		second string // what the router answers to the second write
		sets   int
		want   MikrotikItem
		error  string
	}{
		"both kept":      {"", 2, MikrotikItem{"name": vrfAfter, "disabled": "yes"}, ""},
		"one refused":    {"failure: refused", 3, MikrotikItem{"name": vrfBefore, "disabled": "no"}, `has its old name "one" again`},
		"one is cut off": {"lost", 3, MikrotikItem{"name": vrfBefore, "disabled": "no"}, `has its old name "one" again`},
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
			if sets != tt.sets {
				t.Errorf("%d writes, want %d", sets, tt.sets)
			}
			for field, want := range tt.want {
				if got := r.items[0][field]; got != want {
					t.Errorf("the router has %s=%s, want %s", field, got, want)
				}
			}
			if want := tt.want["name"]; state["name"] != want {
				t.Errorf("the state has the name %s, want %s", state["name"], want)
			}
		})
	}
}

// The next apply after a refused write does the same again, and the old name is free for another VRF that is on.
func TestVrfAfterRefusedWrite(t *testing.T) {
	if !testInFakeProcess(t) {
		return
	}
	f := testFakeRouter(t, &lifecycleRun{lifecycle: lifecycleIpVrf})
	tf := testTerraform{t, t.TempDir()}
	vrf := func(label, name string, off bool) string {
		return fmt.Sprintf("resource \"routeros_ip_vrf\" %q {\n  name = %q\n  disabled = %v\n  interfaces = [\"a\"]\n}\n", label, name, off)
	}
	run := func(config, command string, want ...string) {
		t.Helper()
		tf.contains(tf.run(NewProviderServer, config, command), want...)
	}
	run(vrf("test", vrfBefore, false), "apply -auto-approve", "1 added")
	f.mu.Lock()
	f.refuses["disabled=yes"] = "failure: refused"
	f.mu.Unlock()
	for _, command := range []string{"!apply -auto-approve", "!apply -auto-approve -refresh=false"} {
		run(vrf("test", vrfAfter, true), command, `the VRF has its old name "one" again`, "failure: refused")
	}
	run(vrf("test", vrfAfter, true), "plan -refresh=false", "1 to change", "~ name", "~ disabled")
	f.mu.Lock()
	delete(f.refuses, "disabled=yes")
	f.mu.Unlock()
	run(vrf("test", vrfAfter, true), "apply -auto-approve", "1 changed")
	run(vrf("test", vrfAfter, true)+vrf("other", vrfBefore, false), "apply -auto-approve", "1 added")
}
