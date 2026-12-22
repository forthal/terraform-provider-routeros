package routeros

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

const testContainer = "routeros_container.test"

// Needs device-mode container=yes and the image of busybox on the router as
// the file ROS_TEST_CONTAINER_FILE, which the test environment puts there
// (make testenv-up DEVICE_MODE=container, or provision-hardware), so it
// needs no internet. dns is set: a container does not start on a router
// without DNS servers (a real router without internet), and busybox needs
// none. TestAccContainerTest_remoteImage pulls an image instead.
func TestAccContainerTest_basic(t *testing.T) {
	testRequireDeviceMode(t, "container")
	file := os.Getenv("ROS_TEST_CONTAINER_FILE")
	if file == "" {
		t.Skip("needs the image file on the router, ROS_TEST_CONTAINER_FILE " +
			"(make testenv-up DEVICE_MODE=container, or testenv provision-hardware)")
	}
	if os.Getenv("TF_ACC") != "" { // resource.Test skips without it
		testRequireRouterFile(t, file)
	}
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
						Config: testAccContainerConfig(t, name, i, file, "A=1", ":rw", ""),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testContainer),
							resource.TestCheckResourceAttr(testContainer, "name", "test-"+name),
							resource.TestCheckResourceAttr(testContainer, "file", file),
							resource.TestCheckResourceAttr(testContainer, "root_dir", "/test-"+name+"-root"),
							resource.TestCheckResourceAttr(testContainer, "status", "running"),
							resource.TestCheckResourceAttr(testContainer, "running", "true"),
							resource.TestCheckResourceAttr(testContainer, "env.#", "2"),
							resource.TestCheckTypeSetElemAttr(testContainer, "env.*", "A=1"),
							resource.TestCheckTypeSetElemAttr(testContainer, "mount.*", "/test-"+name+":/data:rw"),
							testCheckList(testContainer, "hosts", "router:172.17.0.1"),
							testCheckList(testContainer, "dns", fmt.Sprintf("172.17.%v.1", 10+i)),
							testCheckSet(testContainer, "cpu_list", "cpu0"),
							testCheckList(testContainer, "entrypoint", "/bin/busybox", "env"),
							testCheckList(testContainer, "shell", "/bin/sh", "-c"),
							testCheckList(testContainer, "envlist", "t046b-"+name, "t046a-"+name),
							resource.TestCheckResourceAttr(testContainer, "tmpfs.#", "2"),
							resource.TestCheckResourceAttr(testContainer, "stop_time", "5s"),
							resource.TestCheckResourceAttr(testContainer, "restart_policy", "on-failure"),
							resource.TestCheckResourceAttrSet(testContainer, "image_id"),
							resource.TestCheckResourceAttrSet(testContainer, "memory_current"),
						),
					},
					{
						// The mount without a mode, as after an upgrade from a
						// state with :rw: no change of the mount, RouterOS
						// keeps rw, and the plan after the apply is empty.
						Config: testAccContainerConfig(t, name, i, file, "A=2", "", ""),
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckTypeSetElemAttr(testContainer, "env.*", "A=2"),
							resource.TestCheckResourceAttr(testContainer, "status", "running"),
							resource.TestCheckTypeSetElemAttr(testContainer, "mount.*", "/test-"+name+":/data:rw"),
						),
					},
					{
						// rw to ro is a change, made in place.
						Config: testAccContainerConfig(t, name, i, file, "A=2", ":ro", ""),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{
								plancheck.ExpectResourceAction(testContainer, plancheck.ResourceActionUpdate),
							},
						},
						Check: resource.TestCheckTypeSetElemAttr(testContainer, "mount.*", "/test-"+name+":/data:ro"),
					},
					{
						// Without a mode again: no change, the router keeps
						// ro.
						Config: testAccContainerConfig(t, name, i, file, "A=2", "", ""),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
						Check: resource.TestCheckTypeSetElemAttr(testContainer, "mount.*", "/test-"+name+":/data:ro"),
					},
					{
						// RouterOS keeps the root directory a container was
						// added with: a new one is a new container.
						Config: testAccContainerConfig(t, name, i, file, "A=2", "", "-2"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{
								plancheck.ExpectResourceAction(testContainer, plancheck.ResourceActionReplace),
							},
						},
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testContainer, "root_dir", "/test-"+name+"-root-2"),
							resource.TestCheckResourceAttr(testContainer, "status", "running"),
						),
					},
				},
			})
		})
	}
}

func testAccContainerConfig(t *testing.T, name string, n int, file, env, mountMode, rootSuffix string) string {
	labels := ""
	if testCheckMinVersion(t, "7.26") {
		labels = "\n  labels         = [\"b=2\", \"a=1\"]"
	}
	return fmt.Sprintf(`%v

resource "routeros_interface_veth" "test" {
  name    = "veth-%[2]v"
  address = ["172.17.%[3]v.2/24"]
  gateway = "172.17.%[3]v.1"
}

resource "routeros_container_envs" "a" {
  name  = "t046a-%[2]v"
  key   = "T046A"
  value = "a"
}

resource "routeros_container_envs" "b" {
  name  = "t046b-%[2]v"
  key   = "T046B"
  value = "b"
}

resource "routeros_container" "test" {
  name           = "test-%[2]v"
  interface      = [routeros_interface_veth.test.name]
  file           = %[5]q
  cmd            = "sleep 3600"
  root_dir       = "test-%[2]v-root%[7]v" # RouterOS reads it back as /test-...
  env            = [%[4]q, "B=b"]
  mount          = ["/test-%[2]v:/data%[6]v"]
  hosts          = ["router:172.17.0.1"]
  dns            = ["172.17.%[3]v.1"]
  cpu_list       = ["cpu0"]
  entrypoint     = ["/bin/busybox", "env"] # runs cmd
  shell          = ["/bin/sh", "-c"]
  envlist        = [routeros_container_envs.b.name, routeros_container_envs.a.name]
  tmpfs          = ["/scratch:1M:01777", "/run:64k"]%[8]v
  stop_time      = "5s"
  restart_policy = "on-failure"
}
`, providerConfig, name, 10+n, env, file, mountMode, rootSuffix, labels)
}

// Pulls busybox from Docker Hub with remote_image, so it needs internet on
// the router: ROS_TEST_INTERNET=1 says the router has it. It covers what
// file does not: the pull, the name of the image read back, a tag left out
// for latest (no change) and another image (a new container).
func TestAccContainerTest_remoteImage(t *testing.T) {
	testRequireDeviceMode(t, "container")
	if os.Getenv("ROS_TEST_INTERNET") != "1" {
		t.Skip("pulls from Docker Hub: needs internet on the router (ROS_TEST_INTERNET=1)")
	}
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
						Config: testAccContainerRemoteConfig(name, i, "library/busybox:latest"),
						Check: resource.ComposeTestCheckFunc(
							testResourcePrimaryInstanceId(testContainer),
							resource.TestCheckResourceAttr(testContainer, "remote_image", "library/busybox:latest"),
							resource.TestCheckResourceAttr(testContainer, "status", "running"),
							resource.TestCheckResourceAttrSet(testContainer, "image_id"),
						),
					},
					{
						// The same image: latest is the tag left out.
						Config: testAccContainerRemoteConfig(name, i, "library/busybox"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
						},
					},
					{
						// Another image: a new container.
						Config: testAccContainerRemoteConfig(name, i, "library/busybox:1.37"),
						ConfigPlanChecks: resource.ConfigPlanChecks{
							PreApply: []plancheck.PlanCheck{
								plancheck.ExpectResourceAction(testContainer, plancheck.ResourceActionReplace),
							},
						},
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(testContainer, "remote_image", "library/busybox:1.37"),
							resource.TestCheckResourceAttr(testContainer, "status", "running"),
						),
					},
				},
			})
		})
	}
}

func testAccContainerRemoteConfig(name string, n int, image string) string {
	return fmt.Sprintf(`%v

resource "routeros_interface_veth" "test" {
  name    = "veth-pull-%[2]v"
  address = ["172.17.%[3]v.2/24"]
  gateway = "172.17.%[3]v.1"
}

resource "routeros_container" "test" {
  name         = "test-pull-%[2]v"
  interface    = [routeros_interface_veth.test.name]
  remote_image = %[4]q
  cmd          = "sleep 3600"
  root_dir     = "/test-pull-%[2]v-root"
}
`, providerConfig, name, 20+n, image)
}

// testRequireRouterFile fails the test unless the router has the file, so a
// missing image is named before the test adds anything. It asks REST at
// ROS_HOSTURL's host and ROS_TEST_REST_PORT.
func testRequireRouterFile(t *testing.T, name string) {
	t.Helper()
	host := reHost.FindStringSubmatch(os.Getenv("ROS_HOSTURL"))
	if host == nil {
		t.Fatalf("ROS_HOSTURL %q: no host", os.Getenv("ROS_HOSTURL"))
	}
	u := "https://" + testHostPort(host[1], "ROS_TEST_REST_PORT", "") + "/rest/file?name=" + url.QueryEscape(name)
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth(os.Getenv("ROS_USERNAME"), os.Getenv("ROS_PASSWORD"))
	client := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{
		// The test router's certificate is self-signed, as with ROS_INSECURE.
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("looking up %s on the router: %v", name, err)
	}
	defer res.Body.Close()
	var files []map[string]string
	if err := json.NewDecoder(res.Body).Decode(&files); err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("looking up %s on the router: %s %v", name, res.Status, err)
	}
	if len(files) == 0 {
		t.Fatalf("ROS_TEST_CONTAINER_FILE=%s: no such file on the router "+
			"(make testenv-up DEVICE_MODE=container, or testenv provision-hardware, puts it there)", name)
	}
}
