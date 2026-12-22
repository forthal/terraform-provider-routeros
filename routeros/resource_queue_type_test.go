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
  fq_codel_ecn      = true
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
