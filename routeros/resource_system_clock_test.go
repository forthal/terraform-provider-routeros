package routeros

import (
	"fmt"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const testSystemClockTask = "routeros_system_clock.set"

// testAccSystemClockRelease is the last release that saves what the clock shows.
const testAccSystemClockRelease = "2.14.0"

func testAccSystemClockConfig(attributes string) string {
	return fmt.Sprintf(`%v
resource "routeros_system_clock" "set" {
	%v
}`, providerConfig, attributes)
}

// testAccSystemClockSince checks that the clock of the router shows a time of
// day at least min after start, and not much more: it was set to start, and not
// again since.
func testAccSystemClockSince(start string, min time.Duration) resource.TestCheckFunc {
	return func(*terraform.State) error {
		c, done, err := testRouterClient()
		if err != nil {
			return err
		}
		defer done()
		clock := MikrotikItem{}
		if err := c.SendRequest(crudRead, &URL{Path: "/system/clock"}, nil, &clock); err != nil {
			return err
		}
		from, err := time.Parse(time.TimeOnly, start)
		if err != nil {
			return err
		}
		now, err := time.Parse(time.TimeOnly, clock["time"])
		if err != nil {
			return err
		}
		if since := now.Sub(from); since < min || since > min+2*time.Minute {
			return fmt.Errorf("the clock shows %s, %v after %s, want at least %v", clock["time"], since, start, min)
		}
		return nil
	}
}

// Every step ends with a plan that has to be empty, although the clock runs.
func TestAccSystemClockTest_basic(t *testing.T) {
	// RouterOS 7.25 refuses a date before its package build time ("cannot set
	// time before package build time"), so the steps use today's date.
	today := time.Now().UTC().Format(time.DateOnly)
	const wait = 5 * time.Second
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: testAccSystemClockConfig(fmt.Sprintf(`date = %q
	time = "17:58:11"
	time_zone_name = "UTC"`, today)),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testSystemClockTask),
							resource.TestCheckResourceAttr(testSystemClockTask, "date", today),
							resource.TestCheckResourceAttr(testSystemClockTask, "time", "17:58:11"),
							testAccSystemClockSince("17:58:11", 0),
						),
					},
					{
						// An update of something else does not set the clock back.
						PreConfig: func() { time.Sleep(wait) },
						Config: testAccSystemClockConfig(fmt.Sprintf(`date = %q
	time = "17:58:11"
	time_zone_name = "Etc/UTC"`, today)),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testSystemClockTask, "time_zone_name", "Etc/UTC"),
							testAccSystemClockSince("17:58:11", wait),
						),
					},
					{
						// The time is one of the new time zone.
						Config: testAccSystemClockConfig("time = \"18:58:11\"\n\ttime_zone_name = \"EST\""),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testSystemClockTask, "time", "18:58:11"),
							testAccSystemClockSince("18:58:11", 0),
						),
					},
					{
						ResourceName:            testSystemClockTask,
						ImportState:             true,
						ImportStateId:           ".",
						ImportStateVerify:       true,
						ImportStateVerifyIgnore: []string{"date", "time"},
					},
					{
						Config: testAccSystemClockConfig(`time_zone_name = "UTC"`),
						Check:  resource.TestCheckResourceAttr(testSystemClockTask, "time_zone_name", "UTC"),
					},
				},
			})
		})
	}
}

// The state of testAccSystemClockRelease has what the clock showed. The first apply puts
// the values of the configuration there, and does not set the clock back.
func TestAccSystemClockTest_upgrade(t *testing.T) {
	// As in testAccStateUpgradeFromRelease.
	t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "forthal")
	config := testAccSystemClockConfig("time = \"17:58:11\"\n\ttime_zone_name = \"UTC\"")
	const wait = 5 * time.Second
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				Steps: []resource.TestStep{
					{
						ExternalProviders: map[string]resource.ExternalProvider{
							"routeros": {Source: "forthal/routeros", VersionConstraint: testAccSystemClockRelease},
						},
						Config: config,
						// The plan after it has the time that passes here as a change.
						Check:              func(*terraform.State) error { time.Sleep(2 * time.Second); return nil },
						ExpectNonEmptyPlan: true,
					},
					{
						PreConfig:                func() { time.Sleep(wait) },
						ProtoV5ProviderFactories: testAccProviderFactories,
						Config:                   config,
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testSystemClockTask, "time", "17:58:11"),
							testAccSystemClockSince("17:58:11", wait),
						),
					},
				},
			})
		})
	}
}
