package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

const testQueueType = "routeros_queue_type.test"

func TestAccQueueTypeTest_basic(t *testing.T) {
	t.Parallel()
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy("/queue/type", "routeros_queue_type"),
				Steps: []resource.TestStep{
					{
						Config: testAccQueueTypeConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testQueueType),
							resource.TestCheckResourceAttr(testQueueType, "name", "pcq-test"),
							resource.TestCheckResourceAttr(testQueueType, "kind", "pcq"),
							resource.TestCheckResourceAttr(testQueueType, "pcq_rate", "0"),
							resource.TestCheckResourceAttr(testQueueType, "pcq_limit", "50"),
							resource.TestCheckResourceAttr(testQueueType, "pcq_classifier.0", "dst-address"),
						),
					},
				},
			})

		})
	}
}

func testAccQueueTypeConfig() string {
	return fmt.Sprintf(`%v

resource "routeros_queue_type" "test" {
  name           = "pcq-test"
  kind           = "pcq"
  pcq_rate       = 0
  pcq_limit      = 50
  pcq_classifier = ["dst-address"]
}
`, providerConfig)
}

// A number without a unit is seconds to RouterOS, also for the times of CoDel,
// which are milliseconds in practice. The plan after each apply is empty.
func TestAccQueueTypeTest_times(t *testing.T) {
	config := func(time string) string {
		return fmt.Sprintf(`%s
resource "routeros_queue_type" "codel" {
  name           = "t049-codel"
  kind           = "codel"
  codel_interval = "%[2]s"
  codel_target   = "%[2]s"
}

resource "routeros_queue_type" "fq_codel" {
  name              = "t049-fq-codel"
  kind              = "fq-codel"
  fq_codel_interval = "%[2]s"
  fq_codel_target   = "%[2]s"
}

resource "routeros_queue_type" "cake" {
  name     = "t049-cake"
  kind     = "cake"
  cake_rtt = "%[2]s"
}
`, providerConfig, time)
	}
	onRouter := func(time string) resource.TestCheckFunc {
		var checks []resource.TestCheckFunc
		for _, c := range [][2]string{{"codel", "codel-interval"}, {"codel", "codel-target"},
			{"fq_codel", "fq-codel-interval"}, {"fq_codel", "fq-codel-target"}, {"cake", "cake-rtt"}} {
			checks = append(checks, testCheckRouterItemValues("routeros_queue_type."+c[0], "/queue/type", c[1], time))
		}
		return resource.ComposeTestCheckFunc(checks...)
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy("/queue/type", "routeros_queue_type"),
				Steps: []resource.TestStep{
					{Config: config("5ms"), Check: onRouter("5ms")},
					{Config: config("00:00:05"), Check: onRouter("5s")},
					{
						Config: config("5"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
					},
					{Config: config("100ms"), Check: onRouter("100ms")},
					{Config: config("100"), Check: onRouter("1m40s")},
				},
			})
		})
	}
}

// A queue type of every kind with nothing but its name shows no change, nor
// does one from which the attributes were removed: resource.Test expects an
// empty plan after each apply.
func TestAccQueueTypeTest_leftOut(t *testing.T) {
	kinds := []string{"bfifo", "cake", "codel", "fq-codel", "mq-pfifo", "none", "pcq", "pfifo", "red", "sfq"}
	config := func(attrs map[string]string) string {
		s := providerConfig
		for _, kind := range kinds {
			s += fmt.Sprintf(`
resource "routeros_queue_type" "%[1]s" {
  name = "t049-%[1]s"
  kind = "%[1]s"
  %[2]s
}
`, kind, attrs[kind])
		}
		return s
	}
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy("/queue/type", "routeros_queue_type"),
				Steps: []resource.TestStep{
					{Config: config(nil)},
					{Config: config(map[string]string{
						"cake":     "cake_atm = \"ptm\"\n  cake_rtt_scheme = \"lan\"\n  cake_nat = true\n  cake_wash = true",
						"codel":    "codel_ecn = true\n  codel_limit = 1001",
						"fq-codel": "fq_codel_ecn = false\n  fq_codel_flows = 512",
						"pcq":      "pcq_classifier = [\"dst-address\"]\n  pcq_rate = 1000",
						"red":      "red_limit = 61",
						"sfq":      "sfq_perturb = 6",
					})},
					{Config: config(nil)},
					// The scheme sets the overhead and the MPU.
					{Config: config(map[string]string{"cake": `cake_overhead_scheme = "docsis"`}),
						Check: testCheckRouterItemAttr("routeros_queue_type.cake", "/queue/type", "cake-mpu", "64")},
					{Config: config(nil)},
				},
			})
		})
	}
}
