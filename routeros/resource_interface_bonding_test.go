package routeros

import (
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

const testInterfaceBondingAddress = "routeros_interface_bonding.test"

func TestAccInterfaceBondingTest_basic(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/bonding", "routeros_interface_bonding"),
				Steps: []resource.TestStep{
					{
						Config: testAccInterfaceBondingConfig(),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testInterfaceBondingAddress),
							resource.TestCheckResourceAttr(testInterfaceBondingAddress, "name", "bonding-test"),
						),
					},
					{
						// RouterOS 7.26 takes lacp_strict; earlier releases do not have it.
						SkipFunc: func() (bool, error) { return !testCheckMinVersion(t, "7.26"), nil },
						Config:   testAccInterfaceBondingLacpStrictConfig("true"),
						Check:    resource.TestCheckResourceAttr(testInterfaceBondingAddress, "lacp_strict", "true"),
					},
					{
						SkipFunc: func() (bool, error) { return !testCheckMinVersion(t, "7.26"), nil },
						Config:   testAccInterfaceBondingLacpStrictConfig("false"),
						Check:    resource.TestCheckResourceAttr(testInterfaceBondingAddress, "lacp_strict", "false"),
					},
				},
			})
		})
	}
}

// bondingPrimarySteps set the primary interface and take it back, by its line in the configuration and without it. A plan
// after each step has no change.
func bondingPrimarySteps() []resource.TestStep {
	planned := func(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
		return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testInterfaceBondingAddress, action)}}
	}
	step := func(action plancheck.ResourceActionType, lines, primary string) resource.TestStep {
		return resource.TestStep{
			Config:           testAccInterfaceBondingPrimaryConfig(lines),
			ConfigPlanChecks: planned(action),
			Check:            resource.TestCheckResourceAttr(testInterfaceBondingAddress, "primary", primary),
		}
	}
	const (
		none  = `primary = "none"`
		ether = `primary = "ether3"`
	)
	return []resource.TestStep{
		step(plancheck.ResourceActionCreate, "", "none"),
		step(plancheck.ResourceActionNoop, none, "none"),
		step(plancheck.ResourceActionUpdate, `comment = "x"`, "none"), // It does not send an empty primary, which RouterOS refuses.
		step(plancheck.ResourceActionUpdate, ether, "ether3"),
		step(plancheck.ResourceActionUpdate, none, "none"),
		step(plancheck.ResourceActionUpdate, ether, "ether3"),
		step(plancheck.ResourceActionUpdate, "", "none"),
	}
}

func TestAccInterfaceBondingPrimary(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/interface/bonding", "routeros_interface_bonding"),
				Steps:                    bondingPrimarySteps(),
			})
		})
	}
}

// Some routers show an empty value for none. It is no change, and a change to another interface and back is one.
func TestInterfaceBondingPrimaryShownEmpty(t *testing.T) {
	if !testInOwnProcess(t) {
		return
	}
	if os.Getenv(resource.EnvTfAcc) != "" {
		t.Skip("unit test, skipped when TF_ACC is set")
	}
	f := testFakeRouter(t, &lifecycleRun{})
	f.refuses = map[string]string{"primary": "ambiguous value of primary"}
	f.empties = map[string]map[string]string{"/interface/bonding": {"primary": "none"}}
	resource.UnitTest(t, resource.TestCase{
		ProtoV5ProviderFactories: testAccProviderFactories,
		Steps:                    bondingPrimarySteps(),
	})
}

func testAccInterfaceBondingPrimaryConfig(lines string) string {
	return providerConfig + `

resource "routeros_interface_bonding" "test" {
  name   = "bonding-test"
  mode   = "active-backup"
  slaves = ["ether3", "ether4"]
  ` + lines + `
}
`
}

func testAccInterfaceBondingConfig() string {
	return providerConfig + `

resource "routeros_interface_bonding" "test" {
  name   = "bonding-test"
  slaves =  ["ether3", "ether4"]
}
`
}

func testAccInterfaceBondingLacpStrictConfig(lacpStrict string) string {
	return providerConfig + `

resource "routeros_interface_bonding" "test" {
  name        = "bonding-test"
  mode        = "802.3ad"
  slaves      =  ["ether3", "ether4"]
  lacp_strict = ` + lacpStrict + `
}
`
}
