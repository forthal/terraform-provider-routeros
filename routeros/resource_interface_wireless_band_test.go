package routeros

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// An update sends the band or the width of a radio without the other one, which
// is not in the configuration. RouterOS keeps the other one, and refuses a band
// that lacks the width, which it also does when the write has both (measured on
// a hAP ac3 with 7.25.3): so sentWithEveryUpdate does not need them. It uses
// wlan1 (2.4 GHz), which has to be disabled and stays so: nothing is on the air.
func TestAccInterfaceWirelessBandAndWidth(t *testing.T) {
	testRequireHardware(t, "wireless")
	const path, radio, band, width = "/interface/wireless", "wlan1", "band", "channel-width"
	find := []string{"name=" + radio}
	incompatible := regexp.MustCompile(`incompatible band and\s+channel-width`)
	set := func(t *testing.T, c Client, id string, item MikrotikItem) error {
		t.Helper()
		_, err := UpdateItem(&ItemId{Id, id}, path, item, c)
		return err
	}
	has := func(wantBand, wantWidth string) error {
		item, err := testReadItem(path, find)
		if err == nil && (item[band] != wantBand || item[width] != wantWidth || item[KeyDisabled] != "true") {
			err = fmt.Errorf("band = %q, channel-width = %q and disabled = %q, want %q, %q and true",
				item[band], item[width], item[KeyDisabled], wantBand, wantWidth)
		}
		return err
	}
	// start sets a band and a width that both allow others, and puts back what the test changes.
	start := func(t *testing.T) (Client, string) {
		t.Helper()
		before, err := testReadItem(path, find)
		if err != nil {
			t.Fatal(err)
		}
		if before[KeyDisabled] != "true" {
			t.Fatalf("%s is on: disable it, so that the test does not transmit", radio)
		}
		c, closeClient, err := testRouterClient()
		if err != nil {
			t.Fatal(err)
		}
		id := before.GetID(Id)
		t.Cleanup(func() {
			defer closeClient()
			// Both in one write: RouterOS may refuse to take them back one by one.
			if err := set(t, c, id, MikrotikItem{band: before[band], width: before[width]}); err != nil {
				t.Errorf("putting back band=%s channel-width=%s: %v", before[band], before[width], err)
			}
			after, err := testReadItem(path, find)
			if err != nil {
				t.Fatal(err)
			}
			for field, v := range before {
				if after[field] != v {
					t.Errorf("%s was %q, and is %q", field, v, after[field])
				}
			}
		})
		if err := set(t, c, id, MikrotikItem{band: "2ghz-b/g/n", width: "20/40mhz-Ce"}); err != nil {
			t.Fatal(err)
		}
		return c, id
	}

	for _, name := range testNames {
		t.Run("writes "+name, func(t *testing.T) {
			if os.Getenv(resource.EnvTfAcc) == "" {
				t.Skip("needs a router (TF_ACC)")
			}
			testAccPreCheck(t)
			testSetTransportEnv(t, name)
			c, id := start(t)
			for _, tt := range []struct {
				band, width, field, value string
				taken                     bool
			}{
				{"2ghz-b/g/n", "20/40mhz-Ce", band, "2ghz-g/n", true},
				{"2ghz-b/g/n", "20/40mhz-Ce", band, "2ghz-onlyn", true},
				{"2ghz-b/g/n", "20/40mhz-Ce", band, "2ghz-b", false},
				{"2ghz-b/g/n", "20/40mhz-Ce", band, "2ghz-b/g", false},
				{"2ghz-b/g/n", "20/40mhz-Ce", width, "20mhz", true},
				{"2ghz-b/g/n", "20/40mhz-Ce", width, "20/40mhz-XX", true},
				{"2ghz-b/g/n", "20/40mhz-Ce", width, "20/40/80mhz-Ceee", false},
				{"2ghz-b", "20mhz", band, "2ghz-b/g/n", true},
				{"2ghz-b", "20mhz", width, "20/40mhz-Ce", false},
			} {
				both, want := MikrotikItem{band: tt.band, width: tt.width}, MikrotikItem{band: tt.band, width: tt.width}
				other := width
				if tt.field == width {
					other = band
				}
				if tt.taken {
					want[tt.field] = tt.value
				}
				for _, write := range []MikrotikItem{{tt.field: tt.value}, {tt.field: tt.value, other: both[other]}} {
					what := fmt.Sprintf("a write of %v to %v", write, both) // UpdateItem adds the .id
					if err := set(t, c, id, MikrotikItem{band: tt.band, width: tt.width}); err != nil {
						t.Fatal(err)
					}
					err := set(t, c, id, write)
					if tt.taken && err != nil {
						t.Errorf("%s: %v", what, err)
					} else if !tt.taken && (err == nil || !incompatible.MatchString(err.Error())) {
						t.Errorf("%s: %v, want an error with %q", what, err, incompatible)
					}
					if err := has(want[band], want[width]); err != nil {
						t.Errorf("after %s: %v", what, err)
					}
				}
			}
		})

		t.Run(name, func(t *testing.T) {
			config := func(attributes string) string {
				return fmt.Sprintf(`%s
resource "routeros_interface_wireless" "test" {
  name     = "%s"
  disabled = true
  %s
}
`, providerConfig, radio, attributes)
			}
			check := func(wantBand, wantWidth string) resource.TestCheckFunc {
				return func(*terraform.State) error { return has(wantBand, wantWidth) }
			}
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
					start(t)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{Config: config(`band = "2ghz-g/n"`), Check: check("2ghz-g/n", "20/40mhz-Ce")},
					{Config: config(`band = "2ghz-b"`), ExpectError: incompatible},
					{Config: config(`channel_width = "20mhz"`), Check: check("2ghz-g/n", "20mhz")},
					{Config: config(`band = "2ghz-b"`), Check: check("2ghz-b", "20mhz")},
					{Config: config(`channel_width = "20/40mhz-Ce"`), ExpectError: incompatible},
					{Config: config("band = \"2ghz-b/g/n\"\n  channel_width = \"20/40mhz-Ce\""), Check: check("2ghz-b/g/n", "20/40mhz-Ce")},
				},
			})
		})
	}
}
