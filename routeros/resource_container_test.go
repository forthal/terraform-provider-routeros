package routeros

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const testContainer = "routeros_container.test"

// Needs device-mode container=yes. The image is busybox: the file
// ROS_TEST_CONTAINER_FILE on the router, which the test environment puts
// there, or without it pulled from Docker Hub, which needs internet. dns is
// set: a container does not start on a router without DNS servers (a real
// router without internet), and busybox needs none.
func TestAccContainerTest_basic(t *testing.T) {
	testRequireDeviceMode(t, "container")
	for i, name := range testNames {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck: func() {
					testAccPreCheck(t)
					testSetTransportEnv(t, name)
				},
				ProviderFactories: testAccProviderFactories,
				CheckDestroy:      testCheckResourceDestroy("/container", "routeros_container"),
				Steps: []resource.TestStep{
					{
						Config: testAccContainerConfig(name, i, "A=1"),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testContainer),
							resource.TestCheckResourceAttr(testContainer, "name", "test-"+name),
							resource.TestCheckResourceAttr(testContainer, "status", "running"),
							resource.TestCheckResourceAttr(testContainer, "running", "true"),
							resource.TestCheckResourceAttr(testContainer, "env.#", "2"),
							resource.TestCheckTypeSetElemAttr(testContainer, "env.*", "A=1"),
							resource.TestCheckTypeSetElemAttr(testContainer, "mount.*", "/test-"+name+":/data:rw"),
							resource.TestCheckResourceAttr(testContainer, "hosts", "router:172.17.0.1"),
							resource.TestCheckResourceAttr(testContainer, "dns", fmt.Sprintf("172.17.%v.1", 10+i)),
							resource.TestCheckResourceAttr(testContainer, "cpu_list", "cpu0"),
							resource.TestCheckResourceAttr(testContainer, "stop_time", "5s"),
							resource.TestCheckResourceAttr(testContainer, "restart_policy", "on-failure"),
							resource.TestCheckResourceAttrSet(testContainer, "image_id"),
							resource.TestCheckResourceAttrSet(testContainer, "memory_current"),
						),
					},
					{
						Config: testAccContainerConfig(name, i, "A=2"),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckTypeSetElemAttr(testContainer, "env.*", "A=2"),
							resource.TestCheckResourceAttr(testContainer, "status", "running"),
						),
					},
				},
			})
		})
	}
}

func testAccContainerConfig(name string, n int, env string) string {
	return fmt.Sprintf(`%v

resource "routeros_interface_veth" "test" {
  name    = "veth-%[2]v"
  address = ["172.17.%[3]v.2/24"]
  gateway = "172.17.%[3]v.1"
}

resource "routeros_container" "test" {
  name           = "test-%[2]v"
  interface      = routeros_interface_veth.test.name
  %[5]v
  cmd            = "sleep 3600"
  root_dir       = "/test-%[2]v-root"
  env            = [%[4]q, "B=b"]
  mount          = ["/test-%[2]v:/data:rw"]
  hosts          = "router:172.17.0.1"
  dns            = "172.17.%[3]v.1"
  cpu_list       = "cpu0"
  stop_time      = "5s"
  restart_policy = "on-failure"
}
`, providerConfig, name, 10+n, env, testContainerImage())
}

// testContainerImage is the image argument of the test's container.
func testContainerImage() string {
	if f := os.Getenv("ROS_TEST_CONTAINER_FILE"); f != "" {
		return fmt.Sprintf("file           = %q", f)
	}
	return `remote_image   = "library/busybox:latest"`
}
