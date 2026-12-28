package routeros

import (
	"fmt"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	sdkterraform "github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestKidControlHours(t *testing.T) {
	for v, ok := range map[string]bool{
		"7h-21h": true, "07:00:00-21:30:00": true, "0s-24h": true, "0s-1d": true,
		"21h-7h": false, "7h-7h": false, "7h": false, "7h-25h": false, "-21h": false, "": false, "seven-nine": false,
	} {
		if _, errs := validateHours(v, "mon"); (len(errs) == 0) != ok {
			t.Errorf("validateHours(%q): %v, want it taken: %v", v, errs, ok)
		}
	}
}

// No hours are not the same as hours left out: RouterOS gives those, and lets the devices use the internet then.
func TestAccIpKidControlNoHours(t *testing.T) {
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			step := func(hours, mon, tue string) resource.TestStep {
				return resource.TestStep{
					Config: providerConfig + fmt.Sprintf(`
resource "routeros_ip_kid_control" "test" {
  name     = "lifecycle"
  disabled = true
%s
}
`, hours),
					Check: func(*terraform.State) error {
						item, err := testReadItem("/ip/kid-control", []string{"name=lifecycle"})
						if err != nil {
							return err
						}
						if item["mon"] != mon || item["tue"] != tue {
							return fmt.Errorf("RouterOS has mon=%q and tue=%q, want %q and %q", item["mon"], item["tue"], mon, tue)
						}
						return nil
					},
				}
			}
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/ip/kid-control", "routeros_ip_kid_control"),
				Steps: []resource.TestStep{
					step(`mon = []`+"\n"+`tue = ["7h-12h", "14h-20h"]`, "", "7h-12h,14h-20h"),
					step(`mon = ["8h-20h"]`+"\n"+`tue = []`, "8h-20h", ""),
					step(`tue = []`, "7h-21h", ""),
					step(``, "7h-21h", "7h-21h"),
				},
			})
		})
	}
}

// The provider sends no hours as an empty text, and nothing for hours that are left out.
func TestKidControlNoHoursAreSent(t *testing.T) {
	staticTestSetVersion(t)
	c := &staticTestClient{items: []MikrotikItem{{".id": "*1"}}}
	if _, diags := staticTestApplyTo(t, ResourceIpKidControl(), &sdkterraform.InstanceState{},
		map[string]cty.Value{"name": cty.StringVal("a"), "mon": cty.SetValEmpty(cty.String)}, c); diags.HasError() {
		t.Fatal(diags)
	}
	mon, hasMon := c.writes[0].item["mon"]
	if _, hasTue := c.writes[0].item["tue"]; !hasMon || mon != "" || hasTue {
		t.Errorf("sent %v, want an empty mon and no tue", c.writes[0].item)
	}
}
