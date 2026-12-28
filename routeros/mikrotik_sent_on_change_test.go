package routeros

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// The PIN of a SIM card goes to the router with the first apply and when it is new, and not with every change of
// another attribute. After an apply that failed the next one sends it again without a change of the configuration, as
// long as the state does not know that the router has it.
func TestPinSentOnce(t *testing.T) {
	type menu struct {
		lifecycle lifecycle
		head      string // of each configuration
		attribute string
		other     string // an attribute, with a number for its value
	}
	menus := map[string]menu{
		"lte": {lifecycleInterfaceLte, "name = \"lte1\"\n", "pin", "mtu"},
		"sms": {lifecycleToolSms, "", "sim_pin", "channel"},
	}
	for _, name := range slices.Sorted(maps.Keys(menus)) {
		for _, transport := range testNames {
			t.Run(name+" "+transport, func(t *testing.T) {
				if !testInFakeProcess(t) {
					return
				}
				testPinSentOnce(t, menus[name].lifecycle, menus[name].head, menus[name].attribute, menus[name].other, transport)
			})
		}
	}
}

// testPinRouter is a router with one item in the menu.
func testPinRouter(t *testing.T, l lifecycle, transport string) (*fakeRouter, MikrotikItem) {
	f := testFakeRouter(t, &lifecycleRun{lifecycle: l})
	if transport == "API" {
		testFakeAPI(t, f)
	}
	if l.path == "/interface/lte" {
		f.settings = map[string]bool{}
		f.menus[l.path] = []MikrotikItem{{".id": "*1", "name": "lte1"}}
	}
	return f, f.menus[l.path][0]
}

func testPinSentOnce(t *testing.T, l lifecycle, head, attribute, other, transport string) {
	// Longer than a port, which is random: they are no part of anything else in the output.
	const one, two, three = "13551355", "24662466", "35773577"
	field := SnakeToKebab(attribute)
	f, item := testPinRouter(t, l, transport)
	var pins []string
	taken := false // The next write is done, and its answer lost, as all others until the end of the apply.
	f.broken = func(method, _ string, sent MikrotikItem) bool {
		if method == http.MethodGet {
			return false
		}
		pin, ok := sent[field]
		if !ok {
			pin = "none"
		}
		pins = append(pins, pin)
		if taken {
			taken, f.down = false, true
			item.set(sent)
		}
		return false
	}
	tf := testTerraform{t, t.TempDir()}
	run := func(command, pin string, n int) string {
		t.Helper()
		config := fmt.Sprintf("resource %q \"test\" {\n%s%s = %q\n%s = %d\n}\n", l.resource, head, attribute, pin, other, n)
		out := tf.run(NewProviderServer, config, command)
		tf.contains(out, "!"+one, "!"+two, "!"+three)
		return out
	}
	apply := func(why, pin string, n int, fails bool, want ...string) {
		t.Helper()
		f.mu.Lock()
		pins = nil
		f.mu.Unlock()
		command, says := "apply -auto-approve", "Apply complete"
		if fails {
			command, says = "!"+command, "Error"
		}
		tf.contains(run(command, pin, n), says)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.down = false
		if !slices.Equal(pins, want) {
			t.Errorf("%s: the writes had the PIN %q, want %q", why, pins, want)
		}
	}
	refuse := func(args ...string) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.refuses = map[string]string{}
		for _, arg := range args {
			f.refuses[arg] = "failure: refused"
		}
	}
	lose := func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		taken = true
	}

	refuse(field + "=" + one)
	apply("the first apply, refused", one, 1, true, one)
	// The interface is there, so the state has it, and the next apply replaces it. The settings for SMS are not in the state.
	if l.path == "/interface/lte" {
		tf.contains(run("state show "+l.resource+".test", one, 1), l.resource+".test: (tainted)")
	} else {
		tf.contains(run("state list", one, 1), "!"+l.resource)
	}
	refuse()
	apply("the first apply again", one, 1, false, one)
	apply("another attribute", one, 2, false, "none")
	apply("nothing", one, 2, false)
	refuse(field + "=" + two)
	apply("a new PIN, refused", two, 2, true, two)
	apply("the same again, refused", two, 2, true, two)
	refuse()
	apply("the same again", two, 2, false, two)
	refuse(SnakeToKebab(other) + "=3")
	apply("another attribute, refused", two, 3, true, "none")
	apply("a new PIN with another attribute that is refused", three, 3, true, three)
	refuse()
	apply("the same again", three, 3, false, three)
	apply("another attribute after that", three, 4, false, "none")

	lose()
	apply("a new PIN that the router takes, and the answer is lost", one, 4, true, one)
	apply("the same again: the router shows the PIN", one, 4, false)
	f.mu.Lock()
	f.hides = map[string]string{field: "*"}
	f.mu.Unlock()
	apply("another attribute, and the router does not show the PIN", one, 5, false, "none")
	lose()
	apply("a new PIN, the answer is lost, and the router does not show it", two, 5, true, two)
	apply("the same again: nobody knows", two, 5, false, two)
	if got := strings.TrimSpace(item[field]); got != two {
		t.Errorf("the router has the PIN %q, want %q", got, two)
	}
}

// The name in the configuration selects the interface, so another name is another modem, which needs the PIN too. A write
// that it refuses leaves the state with the first one, so the next apply sends the PIN again, also when the router does
// not show it.
func TestPinOfAnotherModem(t *testing.T) {
	for _, transport := range testNames {
		for _, shown := range []string{"shown", "hidden"} {
			t.Run(transport+" "+shown, func(t *testing.T) {
				if !testInFakeProcess(t) {
					return
				}
				f, _ := testPinRouter(t, lifecycleInterfaceLte, transport)
				second := MikrotikItem{".id": "*2", "name": "lte2"}
				f.menus["/interface/lte"] = append(f.menus["/interface/lte"], second)
				if shown == "hidden" {
					f.hides = map[string]string{"pin": "*"}
				}
				var pins []string
				f.broken = func(method, _ string, sent MikrotikItem) bool {
					if method != http.MethodGet {
						pins = append(pins, sent["name"]+":"+sent["pin"])
					}
					return false
				}
				tf := testTerraform{t, t.TempDir()}
				apply := func(name string, mtu int, refused string, says string, want ...string) {
					t.Helper()
					f.mu.Lock()
					pins, f.refuses = nil, map[string]string{}
					if refused != "" {
						f.refuses[refused] = "failure: refused"
					}
					f.mu.Unlock()
					command := "apply -auto-approve"
					if refused != "" {
						command = "!" + command
					}
					tf.contains(tf.run(NewProviderServer, fmt.Sprintf(
						"resource \"routeros_interface_lte\" \"test\" {\nname = %q\npin = \"1355\"\nmtu = %d\n}\n", name, mtu), command), says)
					f.mu.Lock()
					defer f.mu.Unlock()
					if !slices.Equal(pins, want) {
						t.Errorf("%s with mtu %d: the writes were %q, want %q", name, mtu, pins, want)
					}
				}
				apply("lte1", 1400, "", "Apply complete", "lte1:1355")
				apply("lte1", 1401, "", "Apply complete", "lte1:")
				apply("lte2", 1401, "pin=1355", "refused", "lte2:1355")
				apply("lte2", 1401, "", "Apply complete", "lte2:1355")
				apply("lte2", 1401, "", "No changes")
				apply("lte2", 1402, "", "Apply complete", "lte2:")
				if second["pin"] != "1355" {
					t.Errorf("the second modem has the PIN %q", second["pin"])
				}
			})
		}
	}
}

// An empty PIN in the first apply clears the one that the router has, also when the router does not show it.
func TestEmptyPinInFirstApply(t *testing.T) {
	for _, l := range []lifecycle{lifecycleInterfaceLte, lifecycleToolSms} {
		for _, shown := range []string{"shown", "hidden"} {
			t.Run(l.resource+" "+shown, func(t *testing.T) {
				if !testInFakeProcess(t) {
					return
				}
				head, attribute := "name = \"lte1\"\n", "pin"
				if l.path == "/tool/sms" {
					head, attribute = "", "sim_pin"
				}
				field := SnakeToKebab(attribute)
				f, item := testPinRouter(t, l, testNames[0])
				item[field] = "1355"
				if shown == "hidden" {
					f.hides = map[string]string{field: "*"}
				}
				tf := testTerraform{t, t.TempDir()}
				config := fmt.Sprintf("resource %q \"test\" {\n%s%s = \"\"\n}\n", l.resource, head, attribute)
				tf.contains(tf.run(NewProviderServer, config, "apply -auto-approve"), "Apply complete")
				if item[field] != "" {
					t.Errorf("the router still has the PIN %q", item[field])
				}
				tf.contains(tf.run(NewProviderServer, config, "plan"), "No changes")
			})
		}
	}
}
