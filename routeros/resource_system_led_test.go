package routeros

import (
	"strings"
	"testing"
)

func TestAccSystemLedTest_basic(t *testing.T) {
	led := lookup{offline: []string{"led1"}, find: testFreeLed}
	testLifecycle(t, lifecycleSystemLed, lifecycleOwn{
		values:    map[string]ownValue{"leds": {pair{led, led}, "a LED of this board, free for the test"}},
		fixed:     why{"another LED would have to be freed, too": {"leds"}},
		refused:   why{refusesEmpty: {"leds"}},
		refusedAs: map[string]string{"leds": "failure: led required"},
		required:  why{"an add without it fails with missing =type=": {"type"}},
		untested: why{
			"no test router has a LED with colours":  {"color"},
			"of the LEDs of a modem, which none has": {"modem_signal_threshold"},
		},
	})
}

// testFreeLed disables what shows on one of the LEDs until the test ends, and
// returns the name of the LED, as a list: RouterOS refuses a second assignment.
func testFreeLed(t *testing.T) any {
	t.Helper()
	const path = "/system/leds"
	for _, item := range testRequireItem(t, path, "LEDs") {
		if led := item["leds"]; led != "" && !strings.Contains(led, ",") && item["disabled"] == "false" {
			if err := testSet(path, MikrotikItem{".id": item[".id"], "disabled": "yes"}); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := testSet(path, MikrotikItem{".id": item[".id"], "disabled": "no"}); err != nil {
					t.Errorf("enabling %s of %s again: %v", path, led, err)
				}
			})
			return []string{led}
		}
	}
	t.Skipf("needs a router with LEDs: %s has no enabled item with one LED", path)
	return nil
}

func TestAccSystemLedSettingsTest_basic(t *testing.T) {
	testLifecycle(t, lifecycleSystemLedSettings)
}
