package routeros

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testToolRomon = "routeros_tool_romon.test"

func TestAccToolRomonTest_basic(t *testing.T) {
	const path = "/tool/romon"
	testRestoreItem(t, path, nil, "enabled", "id", "secrets")
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: testAccToolRomonConfig(`enabled = true
romon_id = "02:00:00:00:00:ab"
secrets = ["t028-b", "t028-a"]`),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testToolRomon),
							resource.TestCheckResourceAttr(testToolRomon, "current_id", "02:00:00:00:00:AB"),
							testCheckRouterItemAttr(testToolRomon, path, "enabled", "true"),
							testCheckRouterItemAttr(testToolRomon, path, "id", "02:00:00:00:00:AB"),
							testCheckRouterItemList(testToolRomon, path, "secrets", []string{"t028-b", "t028-a"}, true),
						),
					},
					{
						ResourceName:      testToolRomon,
						ImportState:       true,
						ImportStateId:     ".",
						ImportStateVerify: true,
					},
					{
						// The first secret hashes the outgoing messages: the order is a change.
						Config: testAccToolRomonConfig(`enabled = true
secrets = ["t028-a", "t028-b"]`),
						Check: testCheckRouterItemList(testToolRomon, path, "secrets", []string{"t028-a", "t028-b"}, true),
					},
					{
						// Left out: unchanged on the router.
						Config: testAccToolRomonConfig(`enabled = false`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testToolRomon, path, "enabled", "false"),
							testCheckRouterItemAttr(testToolRomon, path, "id", "02:00:00:00:00:AB"),
							testCheckRouterItemList(testToolRomon, path, "secrets", []string{"t028-a", "t028-b"}, true),
						),
					},
					{
						// Outgoing messages without a hash, incoming ones also with one.
						Config: testAccToolRomonConfig(`secrets = ["", "t028-a"]`),
						Check:  testCheckRouterItemAttr(testToolRomon, path, "secrets", ",t028-a"),
					},
					{
						Config: testAccToolRomonConfig(`secrets = []
romon_id = "00:00:00:00:00:00"`),
						Check: resource.ComposeTestCheckFunc(
							testCheckRouterItemAttr(testToolRomon, path, "secrets", ""),
							testCheckRouterItemAttr(testToolRomon, path, "id", "00:00:00:00:00:00"),
						),
					},
					{
						// The same as no secrets.
						Config:   testAccToolRomonConfig(`secrets = [""]`),
						PlanOnly: true,
					},
				},
			})
		})
	}
}

func testAccToolRomonConfig(attributes string) string {
	return providerConfig + `
resource "routeros_tool_romon" "test" {
` + attributes + `
}
`
}

// The errors must not show the secret.
func TestRomonSecretsElement(t *testing.T) {
	validate := romonSecrets("").Elem.(*schema.Schema).ValidateFunc
	for value, valid := range map[string]bool{
		"": true, "secret": true, "two words": true,
		"hidden,secret": false, " hidden": false, "hidden ": false,
	} {
		_, errs := validate(value, "secrets.0")
		if (len(errs) == 0) != valid {
			t.Errorf("%q: errors %v, want valid %v", value, errs, valid)
		}
		for _, err := range errs {
			if strings.Contains(err.Error(), "hidden") {
				t.Errorf("%q: the error shows the secret: %v", value, err)
			}
		}
	}
}
