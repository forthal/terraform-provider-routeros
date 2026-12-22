package routeros

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// eachMinVersionAttribute runs f for every attribute of minVersionAttributes in
// every resource of the provider that has it, with a value for the
// configuration and the same value as state attributes. An entry that no
// resource has (a misspelt path or attribute) fails the test.
func eachMinVersionAttribute(t *testing.T, f func(t *testing.T, res *schema.Resource, attr, min string, config cty.Value, state map[string]string)) {
	resources := Provider().ResourcesMap
	for path, attrs := range minVersionAttributes {
		for attr, min := range attrs {
			found := false
			for name, res := range resources {
				p, ok := res.Schema[MetaResourcePath]
				if !ok || p.Default.(string) != path || res.Schema[attr] == nil {
					continue
				}
				found = true
				var config cty.Value
				state := map[string]string{"id": "*1"}
				switch typ := res.Schema[attr].Type; typ {
				case schema.TypeString:
					config, state[attr] = cty.StringVal("x"), "x"
				case schema.TypeBool:
					config, state[attr] = cty.True, "true"
				case schema.TypeInt:
					config, state[attr] = cty.NumberIntVal(1), "1"
				case schema.TypeSet:
					config, state[attr+".#"], state[attr+".1"] = cty.SetVal([]cty.Value{cty.StringVal("x")}), "1", "x"
				default:
					t.Fatalf("%s.%s: no test value for a %s", name, attr, typ)
				}
				t.Run(name+"."+attr, func(t *testing.T) { f(t, res, attr, min, config, state) })
			}
			if !found {
				t.Errorf("no resource with the path %s has the attribute %s", path, attr)
			}
		}
	}
}

func TestMinVersionAttributes_schema(t *testing.T) {
	eachMinVersionAttribute(t, func(t *testing.T, res *schema.Resource, attr, min string, _ cty.Value, _ map[string]string) {
		s := res.Schema[attr]
		if !s.Optional || s.Default != nil {
			t.Errorf("Optional %v, Default %v: a value nobody configured must not be sent", s.Optional, s.Default)
		}
		if !strings.Contains(s.Description, "RouterOS "+min) {
			t.Errorf("the description does not name RouterOS %s: %q", min, s.Description)
		}
	})
}

// A configured attribute fails at plan on a release without it, and only there.
func TestMinVersionAttributes_plan(t *testing.T) {
	eachMinVersionAttribute(t, func(t *testing.T, res *schema.Resource, attr, min string, value cty.Value, _ map[string]string) {
		configured := map[string]cty.Value{attr: value}
		for _, tt := range []struct {
			version string
			config  map[string]cty.Value
			fails   bool
		}{
			{"7.24.8", configured, true},
			{"7.25.3", configured, true},
			{"7.25.3", nil, false},
			{"7.25.3", map[string]cty.Value{attr: cty.UnknownVal(value.Type())}, false},
			{min + "rc2", configured, false},
			{min, configured, false},
			{min + ".1", configured, false},
			{"", configured, false}, // not known: RouterOS decides
		} {
			setTestRouterOSVersion(t, tt.version)
			_, err := res.Diff(context.Background(), &terraform.InstanceState{
				ID:         "*1",
				Attributes: map[string]string{"id": "*1"},
				RawConfig:  rawConfigFor(res, tt.config),
			}, terraform.NewResourceConfigRaw(nil), nil)
			fails := err != nil && strings.Contains(err.Error(), attr+" needs RouterOS "+min+" or later")
			if fails != tt.fails || (err != nil && !fails) {
				t.Errorf("version %q, configured %v: got error %v, want an error: %v", tt.version, tt.config != nil, err, tt.fails)
			}
		}
	})
}

// The value read from the router is not sent back when the attribute is not
// configured: a router downgraded to a release without it would refuse it.
func TestMinVersionAttributes_sent(t *testing.T) {
	eachMinVersionAttribute(t, func(t *testing.T, res *schema.Resource, attr, min string, value cty.Value, state map[string]string) {
		setTestRouterOSVersion(t, min)
		for _, config := range []map[string]cty.Value{nil, {attr: value}} {
			item, _ := TerraformResourceDataToMikrotik(res.Schema, res.Data(&terraform.InstanceState{
				ID:         "*1",
				Attributes: state,
				RawConfig:  rawConfigFor(res, config),
			}))
			if v, sent := item[SnakeToKebab(attr)]; sent != (config != nil) {
				t.Errorf("configured %v: sent %v (%q)", config != nil, sent, v)
			}
		}
	})
}

// The error on a router without the attributes. The attributes themselves are
// tested with their resources.
func TestAccMinVersionAttributes_olderRelease(t *testing.T) {
	if testCheckMinVersion(t, "7.26") {
		t.Skip("RouterOS 7.26 and later have the attributes")
	}
	for attr, config := range map[string]string{
		"dhcp_snooping_option82_policy": `
resource "routeros_interface_bridge" "test" {
	name                          = "min-version"
	dhcp_snooping_option82_policy = "keep"
}`,
		"lacp_strict": `
resource "routeros_interface_bonding" "test" {
	name        = "min-version"
	mode        = "802.3ad"
	slaves      = ["ether3", "ether4"]
	lacp_strict = true
}`,
		"check_certificate": `
resource "routeros_interface_dot1x_client" "test" {
	interface         = "ether3"
	identity          = "min-version"
	eap_methods       = ["eap-peap", "eap-mschapv2"]
	check_certificate = "yes"
}`,
		"address_lists": `
resource "routeros_ipv6_pool" "test" {
	name          = "min-version"
	prefix        = "2001:db8::/56"
	prefix_length = 64
	address_lists = ["min-version"]
}`,
	} {
		for _, name := range testNames {
			t.Run(attr+"/"+name, func(t *testing.T) {
				resource.Test(t, resource.TestCase{
					PreCheck: func() {
						testAccPreCheck(t)
						testSetTransportEnv(t, name)
					},
					ProviderFactories: testAccProviderFactories,
					Steps: []resource.TestStep{{
						Config:      providerConfig + config,
						PlanOnly:    true,
						ExpectError: regexp.MustCompile(attr + ` needs RouterOS 7\.26`),
					}},
				})
			})
		}
	}
}
