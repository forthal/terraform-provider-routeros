package routeros

import (
	"fmt"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testSystemClockTask = "routeros_system_clock.set"

func TestAccSystemClockTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				Steps:             makeSteps(name),
			})

		})
	}
}

func makeSteps(name string) (res []resource.TestStep) {
	// RouterOS 7.25 refuses a date before its package build time ("cannot set
	// time before package build time"), so the steps use today's date.
	today := time.Now().UTC().Format("2006-01-02")
	params := map[string]map[string]string{
		"API": {
			"date":           today,
			"time":           `17:58:11`,
			"time_zone_name": `EST`,
		},
		"REST": {
			"date":           today,
			"time":           `18:58:11`,
			"time_zone_name": `UTC`,
		},
	}

	for k, v := range params[name] {
		res = append(res, resource.TestStep{
			Config: fmt.Sprintf(`%v
			resource "routeros_system_clock" "set" {
				%v = "%v"
			}`, providerConfig, k, v),
			Check: resource.ComposeTestCheckFunc(
				testResourcePrimaryInstanceId(testSystemClockTask),
				resource.TestCheckResourceAttr(testSystemClockTask, k, v),
			),
		})

	}
	return
}
