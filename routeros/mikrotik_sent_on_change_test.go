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

func testPinSentOnce(t *testing.T, l lifecycle, head, attribute, other, transport string) {
	const one, two, three = "1355", "2466", "3577" // no part of anything else in the output
	field := SnakeToKebab(attribute)
	f := testFakeRouter(t, &lifecycleRun{lifecycle: l})
	if transport == "API" {
		testFakeAPI(t, f)
	}
	item := f.menus[l.path][0]
	if l.path == "/interface/lte" {
		f.settings = map[string]bool{}
		item = MikrotikItem{".id": "*1", "name": "lte1"}
		f.menus[l.path] = []MikrotikItem{item}
	}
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
