package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// keepalive_time had the default 3m up to 2.12.0. RouterOS uses a third of the
// hold time without one, and a connection takes the one of its template.

// Left out, it plans nothing: neither a value where the router has none, nor
// another one where it has the 3m of an older provider.
func TestBGPKeepaliveLeftOut(t *testing.T) {
	server := schema.NewGRPCProviderServer(Provider())
	for _, name := range []string{"routeros_routing_bgp_connection", "routeros_routing_bgp_template"} {
		ty := Provider().ResourcesMap[name].CoreConfigSchema().ImpliedType()
		plan := func(old, config cty.Value) cty.Value {
			state := nullAttributes(ty)
			state["id"], state["keepalive_time"] = cty.StringVal("*1"), old
			return planAttribute(t, server, name, ty, cty.ObjectVal(state), "keepalive_time", config)
		}
		none := cty.NullVal(cty.String)
		for _, old := range []cty.Value{none, cty.StringVal("3m"), cty.StringVal("50s")} {
			if got := plan(old, none); !got.RawEquals(old) {
				t.Errorf("%s: %#v on the router, left out: planned %#v", name, old, got)
			}
		}
		if got := plan(cty.StringVal("3m"), cty.StringVal("")); !got.RawEquals(cty.StringVal("")) {
			t.Errorf("%s: 3m on the router, cleared: planned %#v", name, got)
		}
	}
}

func testAccBGPKeepaliveConfig(comment, template, connection string) string {
	return providerConfig + fmt.Sprintf(`
resource "routeros_routing_bgp_instance" "test" {
	as        = "65552"
	name      = "t035-keepalive"
	router_id = "0.0.0.1"
}
resource "routeros_routing_bgp_template" "test" {
	as      = "65552"
	name    = "t035-keepalive"
	comment = %[1]q
	%[2]s
}
resource "routeros_routing_bgp_connection" "test" {
	as        = "65552"
	name      = "t035-keepalive"
	comment   = %[1]q
	instance  = routeros_routing_bgp_instance.test.name
	templates = [routeros_routing_bgp_template.test.name]
	disabled  = true
	%[3]s
	local {
		role = "ebgp"
	}
	remote {
		address = "192.0.2.12"
	}
}
`, comment, template, connection)
}

func testCheckBGPKeepalive(template, connection string) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		testCheckRouterItemAttr("routeros_routing_bgp_template.test", "/routing/bgp/template", "keepalive-time", template),
		testCheckRouterItemAttr(testBGPConnectionAddress, "/routing/bgp/connection", "keepalive-time", connection),
	)
}

// A new connection follows its template, and neither gets a value that the
// configuration does not have.
func TestAccBGPKeepalive(t *testing.T) {
	config := testAccBGPKeepaliveConfig
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy("/routing/bgp/connection", "routeros_routing_bgp_connection"),
				Steps: []resource.TestStep{
					{Config: config("a", "", ""), Check: testCheckBGPKeepalive("", "")},
					{Config: config("b", `keepalive_time = "50s"`, ""), Check: testCheckBGPKeepalive("50s", "50s")},
					{Config: config("c", `keepalive_time = "40s"`, ""), Check: testCheckBGPKeepalive("40s", "40s")},
					{Config: config("c", `keepalive_time = "40s"`, `keepalive_time = "20s"`),
						Check: testCheckBGPKeepalive("40s", "20s")},
					// Removed, both keep what they have.
					{Config: config("d", "", ""), Check: testCheckBGPKeepalive("40s", "20s")},
				},
			})
		})
	}
}

// What an older provider created keeps its 3m until it is cleared.
func TestAccBGPKeepaliveFromRelease(t *testing.T) {
	// As in testAccStateUpgradeFromRelease.
	t.Setenv("TF_ACC_PROVIDER_NAMESPACE", "forthal")
	config := testAccBGPKeepaliveConfig
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				CheckDestroy: testCheckResourceDestroy("/routing/bgp/connection", "routeros_routing_bgp_connection"),
				Steps: []resource.TestStep{
					{
						ExternalProviders: map[string]resource.ExternalProvider{
							"routeros": {Source: "forthal/routeros", VersionConstraint: testAccLastRelease},
						},
						Config: config("a", "", ""),
					},
					{
						ProviderFactories: testAccProviderFactories,
						Config:            config("a", "", ""),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
						Check: testCheckBGPKeepalive("3m", "3m"),
					},
					{
						ProviderFactories: testAccProviderFactories,
						Config:            config("b", "", ""),
						Check:             testCheckBGPKeepalive("3m", "3m"),
					},
					{
						ProviderFactories: testAccProviderFactories,
						Config:            config("b", `keepalive_time = ""`, `keepalive_time = ""`),
						Check:             testCheckBGPKeepalive("", ""),
					},
					{
						ProviderFactories: testAccProviderFactories,
						Config:            config("b", `keepalive_time = "50s"`, ""),
						Check:             testCheckBGPKeepalive("50s", "50s"),
					},
				},
			})
		})
	}
}
