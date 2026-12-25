package routeros

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// /interface/bridge/mlag exists only before RouterOS 7.22 (and only on
// hardware with MLAG); on every supported release the resource refuses to
// create and points to the bridge attributes.
func TestAccInterfaceBridgeMlagTest_moved(t *testing.T) {
	if !testCheckMinVersion(t, "7.22") {
		t.Skip("RouterOS before 7.22 has /interface/bridge/mlag on hardware only")
	}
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
						Config: providerConfig + `
resource "routeros_bridge_mlag" "test" {
  bridge    = "bridge"
  peer_port = "ether2"
}
`,
						ExpectError: regexp.MustCompile(`RouterOS 7\.22 moved the MLAG settings to the bridge`),
					},
				},
			})
		})
	}
}

func TestRouterOSVersionAtLeast(t *testing.T) {
	saved := RouterOSVersion
	defer func() { RouterOSVersion = saved }()
	for _, tt := range []struct {
		current, min string
		want         bool
	}{
		{"7.24.8", "7.22", true}, {"7.26rc2", "7.22", true}, {"7.21.5", "7.22", false}, {"7.22", "7.22", true},
	} {
		RouterOSVersion = tt.current
		if got, err := routerOSVersionAtLeast(tt.min); err != nil || got != tt.want {
			t.Errorf("routerOSVersionAtLeast(%q) on %s = %v, %v; want %v", tt.min, tt.current, got, err, tt.want)
		}
	}
}
