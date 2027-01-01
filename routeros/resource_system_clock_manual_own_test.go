package routeros

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestValidateUtcOffset(t *testing.T) {
	for v, ok := range map[string]bool{
		"+00:00": true, "+01:00": true, "-03:30": true, "+14:00": true,
		"": false, "1": false, "01:00": false, "+1:00": false, "+01:60": false, "+24:00": false, "none": false, "+01:00:00": false,
	} {
		if _, errs := validateUtcOffset(v, "time_zone"); (len(errs) == 0) != ok {
			t.Errorf("%q: %v", v, errs)
		}
	}
}

// RouterOS takes none for an offset, and shows +00:00.
func TestAccSystemClockManualLeftOut(t *testing.T) {
	config := func(lines string) string {
		return providerConfig + "\nresource \"routeros_system_clock_manual\" \"test\" {\n" + lines + "\n}\n"
	}
	values := func(delta, start, end, zone string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			testCheckMenuValue("/system/clock/manual", "dst-delta", delta),
			testCheckMenuValue("/system/clock/manual", "dst-start", start),
			testCheckMenuValue("/system/clock/manual", "dst-end", end),
			testCheckMenuValue("/system/clock/manual", "time-zone", zone),
		)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			testWithUsed(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
					testRestoreItem(t, "/system/clock/manual", nil, "dst-delta", "dst-start", "dst-end", "time-zone")
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: config(`  time_zone = "-03:30"
  dst_delta = "+01:00"
  dst_start = "2027-03-28 02:00:00"
  dst_end   = "2027-10-31 03:00:00"`),
						Check: values("+01:00", "2027-03-28 02:00:00", "2027-10-31 03:00:00", "-03:30"),
					},
					{Config: config(""), Check: values("+00:00", "1970-01-01 00:00:00", "1970-01-01 00:00:00", "+00:00")},
				},
			})
		})
	}
}
