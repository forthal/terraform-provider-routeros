package routeros

import (
	"fmt"
	"regexp"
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

	// The time comes first: the clock keeps running, so later refreshes read
	// a later time. ignore_changes keeps that out of the plan; on create the
	// configured time is still sent.
	for _, k := range []string{"time", "date", "time_zone_name"} {
		v := params[name][k]
		lifecycle, check := "", resource.TestCheckResourceAttr(testSystemClockTask, k, v)
		if k == "time" {
			lifecycle = "lifecycle {\n\t\t\t\t\tignore_changes = [time]\n\t\t\t\t}"
			check = resource.TestMatchResourceAttr(testSystemClockTask, k, regexp.MustCompile(`^`+v[:6]))
		}
		res = append(res, resource.TestStep{
			Config: fmt.Sprintf(`%v
			resource "routeros_system_clock" "set" {
				%v = "%v"
				%v
			}`, providerConfig, k, v, lifecycle),
			Check: resource.ComposeTestCheckFunc(
				testResourcePrimaryInstanceId(testSystemClockTask),
				check,
			),
		})
	}
	return
}
