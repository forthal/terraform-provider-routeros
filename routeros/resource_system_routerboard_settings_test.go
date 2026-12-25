package routeros

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// An update sends one end of the time for a reformat without the other, which
// is not in the configuration. RouterOS keeps the other one, and refuses a
// value less than 10s away from it, which it also does when the write has both
// (measured on a hAP ax3 with 7.25.3): so sentWithEveryUpdate does not need them.
func TestAccRouterboardReformatHoldButton(t *testing.T) {
	testRequireHardware(t, "routerboard-settings")
	const path, hold, holdMax = "/system/routerboard/settings", "reformat-hold-button", "reformat-hold-button-max"
	tooClose := regexp.MustCompile(`there must be at least 10s\s+between`)
	outOfRange := regexp.MustCompile(`out of range`)
	set := func(t *testing.T, c Client, item MikrotikItem) error {
		t.Helper()
		url := &URL{Path: path}
		if c.GetTransport() == TransportREST {
			url.Path += "/set"
		}
		return c.SendRequest(crudPost, url, item, nil)
	}
	has := func(wantHold, wantMax string) error {
		item, err := testReadItem(path, nil)
		if err == nil && (item[hold] != wantHold || item[holdMax] != wantMax) {
			err = fmt.Errorf("%s = %q and %s = %q, want %q and %q", hold, item[hold], holdMax, item[holdMax], wantHold, wantMax)
		}
		return err
	}

	// Both in one write: RouterOS may refuse to take them back one by one, which testRestoreItem does.
	start := func(t *testing.T) Client {
		t.Helper()
		before, err := testReadItem(path, nil)
		if err != nil {
			t.Fatal(err)
		}
		c, closeClient, err := testRouterClient()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			defer closeClient()
			if err := set(t, c, MikrotikItem{hold: before[hold], holdMax: before[holdMax]}); err != nil {
				t.Errorf("putting back %s=%s %s=%s: %v", hold, before[hold], holdMax, before[holdMax], err)
			}
		})
		if err := set(t, c, MikrotikItem{hold: "1m", holdMax: "2m"}); err != nil {
			t.Fatal(err)
		}
		return c
	}

	for _, name := range testNames {
		t.Run("writes "+name, func(t *testing.T) {
			if os.Getenv(resource.EnvTfAcc) == "" {
				t.Skip("needs a router (TF_ACC)")
			}
			testAccPreCheck(t)
			testSetTransportEnv(t, name)
			c := start(t)
			for _, tt := range []struct {
				field, value string
				refused      *regexp.Regexp // nil: taken
			}{
				{hold, "5s", nil}, {hold, "1m50s", nil}, {hold, "1m51s", tooClose}, {hold, "2m", tooClose}, {hold, "5m", tooClose},
				{hold, "4s900ms", outOfRange}, {hold, "4s", outOfRange}, {hold, "5m1ms", outOfRange}, {hold, "5m1s", outOfRange},
				{holdMax, "10m", nil}, {holdMax, "1m10s", nil}, {holdMax, "1m9s", tooClose}, {holdMax, "1m", tooClose},
				{holdMax, "15s", tooClose}, {holdMax, "14s900ms", outOfRange}, {holdMax, "14s", outOfRange},
				{holdMax, "10m1ms", outOfRange}, {holdMax, "10m1s", outOfRange},
			} {
				both, other := MikrotikItem{hold: "1m", holdMax: "2m"}, holdMax
				if tt.field == holdMax {
					other = hold
				}
				want := MikrotikItem{hold: both[hold], holdMax: both[holdMax]}
				if tt.refused == nil {
					want[tt.field] = tt.value
				}
				for _, write := range []MikrotikItem{{tt.field: tt.value}, {tt.field: tt.value, other: both[other]}} {
					if err := set(t, c, both); err != nil {
						t.Fatal(err)
					}
					err := set(t, c, write)
					if tt.refused == nil && err != nil {
						t.Errorf("a write of %v to %v: %v", write, both, err)
					} else if tt.refused != nil && (err == nil || !tt.refused.MatchString(err.Error())) {
						t.Errorf("a write of %v to %v: %v, want an error with %q", write, both, err, tt.refused)
					}
					if err := has(want[hold], want[holdMax]); err != nil {
						t.Errorf("after a write of %v to %v: %v", write, both, err)
					}
				}
			}
		})

		t.Run(name, func(t *testing.T) {
			config := func(attribute, value string) string {
				return fmt.Sprintf(`%s
resource "routeros_system_routerboard_settings" "test" {
  %s = "%s"
}
`, providerConfig, attribute, value)
			}
			check := func(wantHold, wantMax string) resource.TestCheckFunc {
				return func(*terraform.State) error { return has(wantHold, wantMax) }
			}
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
					start(t)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{Config: config("reformat_hold_button", "30s"), Check: check("30s", "2m")},
					{Config: config("reformat_hold_button", "40s"), Check: check("40s", "2m")},
					{Config: config("reformat_hold_button_max", "50s"), Check: check("40s", "50s")},
					{Config: config("reformat_hold_button_max", "45s"), ExpectError: tooClose},
					{Config: config("reformat_hold_button_max", "3m"), Check: check("40s", "3m")},
				},
			})
		})
	}
}
