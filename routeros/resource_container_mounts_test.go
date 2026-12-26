package routeros

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const testContainerMounts = "routeros_container_mounts.test"

// Two mounts in one list, as RouterOS 7.20+ models them.
func TestAccContainerMountsTest_basic(t *testing.T) {
	t.Parallel()
	for _, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProtoV5ProviderFactories: testAccProviderFactories,
				CheckDestroy:             testCheckResourceDestroy("/container/mounts", "routeros_container_mounts"),
				Steps: []resource.TestStep{
					{
						Config: testAccContainerMountsConfig(name, "rw"),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testContainerMounts),
							resource.TestCheckResourceAttr(testContainerMounts, "name", "mounts-"+name),
							resource.TestCheckResourceAttr(testContainerMounts, "dst", "/data"),
							resource.TestCheckResourceAttr(testContainerMounts, "mode", "rw"),
							resource.TestCheckResourceAttr("routeros_container_mounts.second", "name", "mounts-"+name),
						),
					},
					{
						Config: testAccContainerMountsConfig(name, "ro"),
						Check:  resource.TestCheckResourceAttr(testContainerMounts, "mode", "ro"),
					},
					{
						Config: testAccContainerMountsConfig(name, "ro"),
						Check:  testContainerMountsNameId(name),
					},
					{
						// The name is found, as "list" on RouterOS 7.20+, and both mounts have it.
						ResourceName:  testContainerMounts,
						ImportState:   true,
						ImportStateId: "name=mounts-" + name,
						ExpectError:   regexp.MustCompile("more than one resource found"),
					},
				},
			})
		})
	}
}

// testContainerMountsNameId reads a mount whose state has the ID earlier
// versions kept, the list name: the mount of that list with the same dst
// takes over.
func testContainerMountsNameId(name string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		d := ResourceContainerMounts().TestResourceData()
		d.SetId("mounts-" + name)
		if err := d.Set("dst", "/config"); err != nil {
			return err
		}
		c, err := testProviderClient()
		if err != nil {
			return err
		}
		if diags := ResourceContainerMounts().ReadContext(context.Background(), d, c); diags.HasError() {
			return fmt.Errorf("%v", diags)
		}
		if !strings.HasPrefix(d.Id(), "*") || d.Get("src") != "/disk1/"+name+"/config" {
			return fmt.Errorf("read by list name: id %q, src %q", d.Id(), d.Get("src"))
		}
		return nil
	}
}

func testAccContainerMountsConfig(name, mode string) string {
	return fmt.Sprintf(`%v

resource "routeros_container_mounts" "test" {
  name = "mounts-%[2]v"
  src  = "/disk1/%[2]v/data"
  dst  = "/data"
  mode = %[3]q
}

resource "routeros_container_mounts" "second" {
  name = "mounts-%[2]v"
  src  = "/disk1/%[2]v/config"
  dst  = "/config"
}
`, providerConfig, name, mode)
}
